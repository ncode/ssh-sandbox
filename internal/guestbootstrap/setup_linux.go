package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/ncode/ssh-sandbox/internal/guestconfig"
	"github.com/ncode/ssh-sandbox/internal/snapshot"
)

func copyDotfiles(install string) error {
	files, err := snapshot.Decode(os.Stdin, install)
	if err != nil {
		return err
	}
	home, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer home.Close()
	return files.Apply(home, install != "")
}

func setupHome(ctx context.Context, account guestconfig.Account) error {
	data, err := os.Open("/dotfiles")
	if err != nil {
		return err
	}
	defer data.Close()
	// Run the bootstrap helper outside the image with only an unprivileged home as its working directory.
	copyCmd := exec.CommandContext(ctx, "/init", "copy-dotfiles", account.Install)
	copyCmd.Dir = guestRoot + account.Home()
	copyCmd.Stdin = data
	copyCmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(account.UID), Gid: uint32(account.UID)}}
	if err = copyCmd.Run(); err != nil || account.Install == "" {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, account.SetupTimeout)
	defer cancel()
	cmd := guestShell(ctx, account, "/bin/sh", "./"+account.Install)
	cmd.Dir += "/.dotfiles"
	// A private PID namespace tears down background children with the installer.
	cmd.SysProcAttr.Cloneflags = syscall.CLONE_NEWPID
	cmd.WaitDelay = time.Second
	return errors.Join(cmd.Run(), ctx.Err())
}
