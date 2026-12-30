//go:build cgo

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

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/SecTask.h>

static int hasVirtualizationEntitlement(void) {
	SecTaskRef task = SecTaskCreateFromSelf(NULL);
	if (task == NULL) return 0;
	CFTypeRef value = SecTaskCopyValueForEntitlement(task, CFSTR("com.apple.security.virtualization"), NULL);
	CFRelease(task);
	if (value == NULL) return 0;
	int enabled = value == kCFBooleanTrue;
	CFRelease(value);
	return enabled;
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"

	"github.com/Code-Hex/vz/v3"
	"github.com/ncode/ssh-sandbox/internal/proxy"
	"golang.org/x/sys/unix"
)

// CheckBackend checks prerequisites before the server prepares its image.
func CheckBackend() error {
	if runtime.GOARCH != "arm64" {
		return errors.New("serving on macOS requires Apple silicon")
	}
	if C.hasVirtualizationEntitlement() == 0 {
		return errors.New("the running service requires com.apple.security.virtualization; sign the executable with the virtualization entitlement or rebuild with make")
	}
	return nil
}

func hostResourceLimits() (minCPU, maxCPU, minMemory, maxMemory uint64, source string, err error) {
	return uint64(vz.VirtualMachineConfigurationMinimumAllowedCPUCount()),
		uint64(vz.VirtualMachineConfigurationMaximumAllowedCPUCount()),
		(vz.VirtualMachineConfigurationMinimumAllowedMemorySize() + mib - 1) / mib,
		vz.VirtualMachineConfigurationMaximumAllowedMemorySize() / mib, "Virtualization.framework", nil
}

func validateHostMemory(memory, frameworkMax uint64, slots int, source string) error {
	if err := validateGuestMemory(memory, frameworkMax, 1, source); err != nil {
		return err
	}
	physical, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return fmt.Errorf("read physical RAM (hw.memsize): %w", err)
	}
	return validateGuestMemory(memory, physical/mib, slots, "physical RAM")
}

func dialGuestSSH(ctx context.Context, dialer *net.Dialer, socket string) (net.Conn, error) {
	return dialer.DialContext(ctx, "unix", socket)
}

func runWorkerVM(ctx context.Context, dir string, kernel, initrd, rootfs *os.File, resources Resources, hostname string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cfg, err := workerConfiguration(ctx, dir, kernel, initrd, rootfs, resources, hostname)
	if err != nil {
		return fmt.Errorf("configure Apple Virtualization VM: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	vm, err := vz.NewVirtualMachine(cfg)
	if err != nil {
		return fmt.Errorf("create Apple Virtualization VM: %w", err)
	}
	if err := vm.Start(); err != nil {
		return fmt.Errorf("start Apple Virtualization VM: %w", err)
	}
	defer func() {
		if vm.CanStop() {
			_ = vm.Stop()
		}
	}()
	listener, err := exposeSSH(vm, filepath.Join(dir, "ssh.sock"))
	if err != nil {
		return fmt.Errorf("expose SSH vsock: %w", err)
	}
	defer listener.Close()
	states := vm.StateChangedNotify()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case state, ok := <-states:
			if !ok {
				return errors.New("lost Apple Virtualization VM state notifications")
			}
			switch state {
			case vz.VirtualMachineStateStopped:
				return nil
			case vz.VirtualMachineStateError:
				return errors.New("Apple Virtualization VM failed")
			}
		}
	}
}

func bootFilePath(file *os.File) string {
	return fmt.Sprintf("/dev/fd/%d", file.Fd())
}

func retryBootLookup[T any](ctx context.Context, configure func() (T, error), files ...*os.File) (T, error) {
	result, err := configure()
	var lookup *os.PathError
	if !errors.As(err, &lookup) || lookup.Op != "stat" || !errors.Is(lookup.Err, unix.EBADF) {
		return result, err
	}
	// Concurrent macOS starts can fail a /dev/fd lookup while the file is still open.
	for _, file := range files {
		if lookup.Path != bootFilePath(file) {
			continue
		}
		if _, statErr := file.Stat(); statErr != nil {
			break
		}
		if cancelled := ctx.Err(); cancelled != nil {
			return result, cancelled
		}
		return configure()
	}
	return result, err
}

func workerConfiguration(ctx context.Context, dir string, kernel, initrd, rootfs *os.File, resources Resources, hostname string) (*vz.VirtualMachineConfiguration, error) {
	size, err := rootFSSize(rootfs)
	if err != nil {
		return nil, err
	}
	resources, err = resources.resolve(size, 1)
	if err != nil {
		return nil, err
	}
	if !hostnamePattern.MatchString(hostname) {
		return nil, errors.New("invalid guest hostname")
	}
	cmdline := "console=hvc0 rdinit=/init panic=1 sshvm.hostname=" + hostname
	tmpfs, err := resources.tmpfsCommandLine()
	if err != nil {
		return nil, err
	}
	cmdline += tmpfs
	if resources.DiskSizeMiB != 0 {
		cmdline += " sshvm.disk=ext4"
	}
	boot, err := retryBootLookup(ctx, func() (*vz.LinuxBootLoader, error) {
		return vz.NewLinuxBootLoader(bootFilePath(kernel), vz.WithInitrd(bootFilePath(initrd)), vz.WithCommandLine(cmdline))
	}, kernel, initrd)
	if err != nil {
		return nil, err
	}
	cfg, err := vz.NewVirtualMachineConfiguration(boot, uint(resources.CPUs), resources.MemoryMiB*mib)
	if err != nil {
		return nil, err
	}
	id, err := vz.NewGenericMachineIdentifier()
	if err != nil {
		return nil, err
	}
	platform, err := vz.NewGenericPlatformConfiguration(vz.WithGenericMachineIdentifier(id))
	if err != nil {
		return nil, err
	}
	cfg.SetPlatformVirtualMachineConfiguration(platform)

	disk, err := retryBootLookup(ctx, func() (*vz.VirtioBlockDeviceConfiguration, error) {
		return diskDevice(bootFilePath(rootfs), true)
	}, rootfs)
	if err != nil {
		return nil, err
	}
	disks := []vz.StorageDeviceConfiguration{disk}
	if resources.DiskSizeMiB != 0 {
		scratch := filepath.Join(dir, "rootfs.ext4")
		if err := createRootDisk(ctx, scratch, int64(resources.DiskSizeMiB)*mib, resources.RootInodes); err != nil {
			return nil, err
		}
		writable, err := diskDevice(scratch, false)
		if err != nil {
			return nil, err
		}
		disks = append(disks, writable)
	}
	cfg.SetStorageDevicesVirtualMachineConfiguration(disks)
	rng, err := vz.NewVirtioEntropyDeviceConfiguration()
	if err != nil {
		return nil, err
	}
	cfg.SetEntropyDevicesVirtualMachineConfiguration([]*vz.VirtioEntropyDeviceConfiguration{rng})
	sock, err := vz.NewVirtioSocketDeviceConfiguration()
	if err != nil {
		return nil, err
	}
	cfg.SetSocketDevicesVirtualMachineConfiguration([]vz.SocketDeviceConfiguration{sock})
	attachment, err := vz.NewFileSerialPortAttachment(filepath.Join(dir, "serial.log"), true)
	if err != nil {
		return nil, err
	}
	console, err := vz.NewVirtioConsoleDeviceSerialPortConfiguration(attachment)
	if err != nil {
		return nil, err
	}
	cfg.SetSerialPortsVirtualMachineConfiguration([]*vz.VirtioConsoleDeviceSerialPortConfiguration{console})
	valid, err := cfg.Validate()
	if err != nil {
		return nil, err
	}
	if !valid {
		return nil, errors.New("invalid configuration")
	}
	return cfg, nil
}

func diskDevice(path string, readOnly bool) (*vz.VirtioBlockDeviceConfiguration, error) {
	attachment, err := vz.NewDiskImageStorageDeviceAttachmentWithCacheAndSync(path, readOnly,
		vz.DiskImageCachingModeCached, vz.DiskImageSynchronizationModeFsync)
	if err != nil {
		return nil, err
	}
	return vz.NewVirtioBlockDeviceConfiguration(attachment)
}

func exposeSSH(vm *vz.VirtualMachine, socket string) (net.Listener, error) {
	devices := vm.SocketDevices()
	if len(devices) != 1 {
		return nil, fmt.Errorf("expected one virtio-vsock device, got %d", len(devices))
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			guest, err := devices[0].Connect(22)
			if err != nil || guest == nil {
				client.Close()
				continue
			}
			go proxy.Bridge(client, guest)
		}
	}()
	return listener, nil
}
