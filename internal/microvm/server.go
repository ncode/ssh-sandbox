//go:build linux || (darwin && cgo)

/*
Copyright © 2020 Juliano Martinez <juliano@martinez.io>

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package microvm

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/ncode/ssh-sandbox/internal/dotfiles"
	"github.com/ncode/ssh-sandbox/internal/proxy"
	"golang.org/x/sys/unix"
)

const WorkerCommand = "_microvm-worker"
const stateDirPrefix = "sshvm-"

// Server starts a disposable Linux microVM for each accepted connection.
type Server struct {
	broker         *broker
	executable     string
	image          *os.File
	kernel         *os.File
	initrd         *os.File
	resources      Resources
	maxConnections int
	bootTimeout    time.Duration
}

// ValidateAdmission checks the service flags that are independent of boot inputs.
func ValidateAdmission(maxConnections int, bootTimeout time.Duration) error {
	if maxConnections < 1 {
		return errors.New("max-connections must be positive")
	}
	if bootTimeout <= 0 {
		return errors.New("boot-timeout must be positive")
	}
	return nil
}

// NewServer validates the shared root filesystem and resolves the worker executable before serving.
func NewServer(ctx context.Context, image, kernel, initrd *os.File, payload dotfiles.Snapshot, resources Resources, maxConnections int, bootTimeout time.Duration) (*Server, error) {
	if image == nil {
		return nil, errors.New("cached root filesystem path is empty")
	}
	if err := ValidateAdmission(maxConnections, bootTimeout); err != nil {
		return nil, err
	}
	size, err := rootFSSize(image)
	if err != nil {
		return nil, err
	}
	if resources.DiskSizeMiB == 0 {
		page, err := guestPageSize(kernel)
		if err != nil {
			return nil, err
		}
		plan, err := planRAMRoot(ctx, image, page)
		if err != nil {
			return nil, err
		}
		plan.addSnapshot(payload, page)
		resources, err = plan.resolve(resources, size, maxConnections)
		if err != nil {
			return nil, err
		}
	} else {
		resources.bootBytes = snapshotMemory(payload)
		resources, err = resources.resolve(size, maxConnections)
		if err != nil {
			return nil, err
		}
		plan, err := planRootDisk(ctx, image, resources.DiskSizeMiB)
		if err != nil {
			return nil, fmt.Errorf("plan writable root disk: %w", err)
		}
		if err := plan.addSnapshot(payload, resources.DiskSizeMiB); err != nil {
			return nil, err
		}
		if err := plan.validate(ctx, resources.DiskSizeMiB); err != nil {
			return nil, err
		}
		resources.RootInodes = plan.inodes
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find worker executable: %w", err)
	}
	return &Server{executable: executable, image: image, kernel: kernel, initrd: initrd, resources: resources, maxConnections: maxConnections, bootTimeout: bootTimeout}, nil
}

// Serve owns listener and waits for all guests to be reaped before returning.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	return s.serve(ctx, listener, (*exec.Cmd).Start)
}

func (s *Server) serve(ctx context.Context, listener net.Listener, start func(*exec.Cmd) error) error {
	ctx, cancel := context.WithCancel(ctx)
	if s.broker != nil {
		s.broker.audit = newAudit(os.Stderr, s.broker.metrics)
		defer s.broker.audit.shutdown()
	}
	var active sync.WaitGroup
	defer func() {
		cancel()
		listener.Close()
		active.Wait()
	}()
	go func() {
		<-ctx.Done()
		listener.Close()
	}()
	slots := make(chan struct{}, s.maxConnections)
	var retry time.Duration
	for {
		client, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var temporary net.Error
			if (errors.As(err, &temporary) && temporary.Temporary()) || pendingAcceptError(err) {
				if retry == 0 {
					retry = 5 * time.Millisecond
				} else {
					retry = min(2*retry, time.Second)
				}
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(retry):
					continue
				}
			}
			return err
		}
		retry = 0
		select {
		case slots <- struct{}{}:
			active.Add(1)
			go func(client net.Conn) {
				defer active.Done()
				defer func() { <-slots }()
				if err := s.handle(ctx, client, start); err != nil && s.broker == nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
					log.Printf("microVM for %s: %v", client.RemoteAddr(), err)
				}
			}(client)
		default:
			client.Close()
		}
	}
}

func (s *Server) handle(parent context.Context, client net.Conn, start func(*exec.Cmd) error) (result error) {
	defer client.Close()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		<-ctx.Done()
		client.Close()
	}()
	stage := "boot_archive"
	var outer *connection
	var finishBuffering func() net.Conn
	initrd := s.initrd
	if s.broker == nil {
		finishBuffering = bufferClient(client, cancel)
	} else {
		var err error
		outer, err = s.broker.admit(ctx, client, cancel, 30*time.Second)
		if err != nil {
			return err
		}
		defer outer.Close()
		defer func() {
			cancel()
			if result != nil && !errors.Is(result, context.Canceled) {
				s.broker.record(outer.decision, "teardown", "error", stage)
				return
			}
			s.broker.record(outer.decision, "teardown", "closed", "owner_done")
		}()
	}

	boot, stopBoot := context.WithTimeout(ctx, s.bootTimeout)
	defer stopBoot()

	if outer != nil {
		var err error
		initrd, err = s.broker.prepare(outer)
		if err != nil {
			return err
		}
		defer initrd.Close()
		if err := boot.Err(); err != nil {
			return err
		}
	}
	stage = "worker_start"
	report, startup, err := os.Pipe()
	if err != nil {
		return err
	}
	defer report.Close()
	defer startup.Close()
	parentReader, parentWriter, err := os.Pipe()
	if err != nil {
		return err
	}
	defer parentReader.Close()
	defer parentWriter.Close()
	// Isolate native VM resources and allow cancellation even during native startup.
	vm := exec.CommandContext(ctx, s.executable, WorkerCommand,
		strconv.FormatUint(s.resources.CPUs, 10), strconv.FormatUint(s.resources.MemoryMiB, 10), strconv.FormatUint(s.resources.DiskSizeMiB, 10),
		strconv.FormatUint(uint64(s.resources.RootInodes), 10))
	vm.Stdout, vm.Stderr = os.Stderr, os.Stderr
	vm.ExtraFiles = []*os.File{parentReader, startup, initrd, s.kernel, s.image}
	vm.Cancel = parentWriter.Close
	vm.WaitDelay = 4 * time.Second
	if outer != nil && (ctx.Err() != nil || !outer.login.valid()) {
		return context.Canceled
	}
	if err := start(vm); err != nil {
		return fmt.Errorf("start microVM worker: %w", err)
	}
	parentReader.Close()
	startup.Close()
	exited := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = vm.Wait()
		close(exited)
	}()
	var state *workerState
	defer func() {
		cancel()
		<-exited
		if state == nil {
			return
		}
		defer state.root.Close()
		if exitErr != nil && !errors.Is(exitErr, context.Canceled) && !errors.Is(result, exitErr) {
			result = errors.Join(result, fmt.Errorf("microVM worker: %w", exitErr))
		}
		if err := removeWorkerState(state.dir, state.root, state.identity); err != nil {
			stage = "state_cleanup"
			result = errors.Join(result, fmt.Errorf("remove reaped worker state: %w", err))
		}
	}()

	stage = "worker_handoff"
	state, err = receiveWorkerState(boot, report)
	if err != nil {
		return fmt.Errorf("worker startup: %w", err)
	}
	serial, err := state.root.OpenFile("serial.log", os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("open worker diagnostics: %w", err)
	}
	defer serial.Close()
	if info, err := serial.Stat(); err != nil || !info.Mode().IsRegular() {
		return errors.New("worker diagnostics must be a regular file")
	}
	if _, err := parentWriter.Write([]byte{1}); err != nil {
		return fmt.Errorf("acknowledge worker startup: %w", err)
	}
	stage = "guest_readiness"
	guest, err := waitForSSH(boot, filepath.Join(state.dir, "ssh.sock"), exited)
	if err != nil {
		if errors.Is(err, errVMExited) && exitErr != nil {
			err = fmt.Errorf("microVM worker exited before guest SSH was ready: %w", exitErr)
		} else {
			err = fmt.Errorf("waiting for guest SSH on vsock port 22: %w", err)
		}
		if info, statErr := serial.Stat(); outer == nil && statErr == nil {
			tail := make([]byte, min(info.Size(), 4096))
			if n, _ := serial.ReadAt(tail, info.Size()-int64(len(tail))); n > 0 {
				return fmt.Errorf("%w; guest serial: %s", err, tail[:n])
			}
		}
		return err
	}
	stopBoot()
	go func() {
		select {
		case <-exited:
			cancel()
		case <-ctx.Done():
		}
	}()
	if outer != nil {
		defer guest.Close()
		if ctx.Err() != nil || !outer.login.valid() {
			return context.Canceled
		}
		stage = "session_bridge"
		return outer.bridge(ctx, guest)
	}
	return relayClient(client, finishBuffering(), guest)
}

func relayClient(client, buffered, guest net.Conn) error {
	tcp, ok := client.(*net.TCPConn)
	if !ok {
		return proxy.Bridge(buffered, guest)
	}
	socket, err := tcp.SyscallConn()
	if err != nil {
		guest.Close()
		return err
	}
	return proxy.Bridge(buffered, &guestRelay{Conn: guest, client: socket})
}

type guestRelay struct {
	net.Conn
	client syscall.RawConn
}

func (g *guestRelay) Write(p []byte) (int, error) {
	total := 0
	for total < len(p) {
		if err := g.SetWriteDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
			return total, err
		}
		n, err := g.Conn.Write(p[total:])
		total += n
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			return total, err
		}
		// While the guest write is blocked, the forward copy cannot read peer EOF.
		var stateErr error
		if err := g.client.Control(func(fd uintptr) { stateErr = checkTCPPeer(int(fd)) }); err != nil {
			return total, err
		}
		if stateErr != nil {
			return total, stateErr
		}
	}
	return total, nil
}

// Buffer the initial client bytes so we can notice disconnects during boot.
// ponytail: once 16 KiB are buffered, disconnect detection waits for relay or the boot timeout.
func bufferClient(client net.Conn, cancel context.CancelFunc) func() net.Conn {
	var pending bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := io.CopyN(&pending, client, 16*1024); err != nil {
			if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
				cancel()
			}
		}
	}()
	return func() net.Conn {
		client.SetReadDeadline(time.Now())
		<-done
		client.SetReadDeadline(time.Time{})
		return &readerConn{Conn: client, reader: io.MultiReader(&pending, client)}
	}
}

type readerConn struct {
	net.Conn
	reader io.Reader
}

func (c *readerConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

var errVMExited = errors.New("microVM worker exited before SSH was ready")

func waitForSSH(ctx context.Context, socket string, exited <-chan struct{}) (net.Conn, error) {
	const probeTimeout = 250 * time.Millisecond
	d := net.Dialer{Timeout: probeTimeout}
	retry := time.NewTicker(100 * time.Millisecond)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-exited:
			return nil, errVMExited
		default:
		}
		conn, err := dialGuestSSH(ctx, &d, socket)
		if err == nil {
			reader := bufio.NewReader(conn)
			probed := make(chan error, 1)
			go func() {
				prefix, err := reader.Peek(4)
				if err == nil && string(prefix) != "SSH-" {
					err = errors.New("unexpected SSH identification")
				}
				probed <- err
			}()
			select {
			case <-ctx.Done():
				conn.Close()
				return nil, ctx.Err()
			case <-exited:
				conn.Close()
				return nil, errVMExited
			case err := <-probed:
				if err == nil {
					return &readerConn{Conn: conn, reader: reader}, nil
				}
			}
			conn.Close()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-exited:
			return nil, errVMExited
		case <-retry.C:
		}
	}
}
