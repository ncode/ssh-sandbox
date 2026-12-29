//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"syscall"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"golang.org/x/crypto/ssh"
)

//go:embed assets/bootstrap
var bootstrap []byte

func PrepareInitramfs(ctx context.Context, loginKey ssh.PublicKey, account guestconfig.Account, dotfiles []byte) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if loginKey == nil {
		return nil, errors.New("missing guest login key")
	}
	if len(bootstrap) == 0 {
		return nil, errors.New("guest bootstrap is not embedded; build the service with make")
	}
	hostKey, err := serviceHostKey(ctx)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(hostKey)
	if err != nil {
		return nil, err
	}
	log.Printf("SSH host key fingerprint: %s", ssh.FingerprintSHA256(signer.PublicKey()))
	return bootArchive(loginKey, hostKey, account, dotfiles)
}

func bootArchive(loginKey ssh.PublicKey, hostKey []byte, account guestconfig.Account, dotfiles []byte) (*os.File, error) {
	accountData, err := json.Marshal(account)
	if err != nil {
		return nil, err
	}
	var archive bytes.Buffer
	appendCPIO(&archive, "init", 0100755, bootstrap)
	appendCPIO(&archive, "authorized_key", 0100400, ssh.MarshalAuthorizedKey(loginKey))
	appendCPIO(&archive, "host_key", 0100400, hostKey)
	appendCPIO(&archive, "guest_account", 0100400, accountData)
	if account.SetupTimeout > 0 {
		appendCPIO(&archive, "dotfiles", 0100400, dotfiles)
	}
	appendCPIO(&archive, "TRAILER!!!", 0, nil)
	return anonymousArchive(&archive)
}

// ReadLoginKey selects the single authorized key for this service generation.
func ReadLoginKey(path string) (ssh.PublicKey, error) {
	if path == "" {
		return nil, errors.New("set the path to an OpenSSH public key file")
	}
	const limit = 64 << 10
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular public-key file")
	}
	if info.Size() > limit {
		return nil, errors.New("public key exceeds 64 KiB")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(b) > limit {
		return nil, errors.New("public key exceeds 64 KiB")
	}
	if err != nil {
		return nil, err
	}
	record := bytes.TrimSpace(b)
	// ParseAuthorizedKey searches for a usable line in an authorized_keys file.
	// This configuration selects exactly one key, so reject embedded line breaks.
	if bytes.ContainsAny(record, "\r\n") {
		return nil, errors.New("expected a single OpenSSH public-key record")
	}
	key, _, options, _, err := ssh.ParseAuthorizedKey(record)
	if err != nil || len(options) != 0 {
		return nil, errors.New("expected an OpenSSH public key without options")
	}
	return key, nil
}

// Open the read-only handle and unlink the empty file before writing private bytes.
func anonymousArchive(src io.Reader) (*os.File, error) {
	writer, err := os.CreateTemp("", "sshvm-initramfs-*")
	if err != nil {
		return nil, err
	}
	reader, err := os.Open(writer.Name())
	unlinkErr := os.Remove(writer.Name())
	if err != nil || unlinkErr != nil {
		writer.Close()
		if reader != nil {
			reader.Close()
		}
		return nil, errors.Join(err, unlinkErr)
	}
	_, writeErr := io.Copy(writer, src)
	if err := errors.Join(writeErr, writer.Close()); err != nil {
		reader.Close()
		return nil, err
	}
	return reader, nil
}

func appendCPIO(archive *bytes.Buffer, name string, mode int, data []byte) {
	archive.WriteString("070701")
	for _, value := range []int{0, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(name) + 1, 0} {
		fmt.Fprintf(archive, "%08x", value)
	}
	archive.WriteString(name)
	archive.WriteByte(0)
	for archive.Len()%4 != 0 {
		archive.WriteByte(0)
	}
	archive.Write(data)
	for archive.Len()%4 != 0 {
		archive.WriteByte(0)
	}
}
