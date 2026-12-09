package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func main() {
	if err := probe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func probe() error {
	if len(os.Args) == 2 {
		if os.Args[1] == "loopback" {
			return loopback()
		}
		if os.Args[1] == "size" {
			size, err := unix.IoctlGetWinsize(1, unix.TIOCGWINSZ)
			if err != nil {
				return err
			}
			fmt.Println(size.Col, size.Row, size.Xpixel, size.Ypixel)
			return nil
		}
		if os.Args[1] == "foreground" {
			return foreground()
		}
		term, err := unix.IoctlGetTermios(1, unix.TCGETS)
		if err != nil {
			return err
		}
		if os.Args[1] == "inspect" {
			fmt.Printf("echo=%t opost=%t erase=%d\n", term.Lflag&unix.ECHO != 0, term.Oflag&unix.OPOST != 0, term.Cc[unix.VERASE])
			return nil
		}
		if os.Args[1] == "cooked" {
			term.Oflag = unix.OPOST | unix.ONLCR
		} else {
			term.Oflag = 0
		}
		if err := unix.IoctlSetTermios(1, unix.TCSETS, term); err != nil {
			return err
		}
		for _, part := range []string{"A\nB\r\nC\r", "\nD"} {
			if _, err := io.WriteString(os.Stdout, part); err != nil {
				return err
			}
			time.Sleep(40 * time.Millisecond)
		}
		os.Exit(23)
	}
	master, slave, err := pty.Open()
	if err != nil {
		return err
	}
	defer master.Close()
	defer slave.Close()
	if _, err := io.WriteString(slave, "pty-ok"); err != nil {
		return err
	}
	var got [6]byte
	if _, err := io.ReadFull(master, got[:]); err != nil {
		return err
	}
	if string(got[:]) != "pty-ok" {
		return fmt.Errorf("unexpected terminal data %q", got[:])
	}
	fmt.Println("nested PTY passed")
	return nil
}

func loopback() error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	client, err := net.DialTimeout("tcp4", listener.Addr().String(), 2*time.Second)
	if err != nil {
		return err
	}
	defer client.Close()
	if _, err := io.WriteString(client, "L"); err != nil {
		return err
	}
	peer, err := listener.Accept()
	if err != nil {
		return err
	}
	defer peer.Close()
	var data [1]byte
	if _, err := io.ReadFull(peer, data[:]); err != nil {
		return err
	}
	fmt.Println(string(data[:]))
	return nil
}

func foreground() error {
	signal.Ignore(syscall.SIGHUP, syscall.SIGTTOU)
	leader := exec.Command("sleep", "15")
	leader.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := leader.Start(); err != nil {
		return err
	}
	defer leader.Process.Kill()
	group := leader.Process.Pid
	member := exec.Command("sleep", "15")
	member.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: group}
	if err := member.Start(); err != nil {
		return err
	}
	defer member.Process.Kill()
	if err := unix.IoctlSetPointerInt(0, unix.TIOCSPGRP, group); err != nil {
		return err
	}
	if err := leader.Process.Kill(); err != nil {
		return err
	}
	if err := leader.Wait(); err == nil {
		return fmt.Errorf("fixture leader exited before synchronization")
	}
	background := exec.Command("sleep", "15")
	background.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := background.Start(); err != nil {
		return err
	}
	fmt.Println(os.Getpid(), group, member.Process.Pid, background.Process.Pid)
	return member.Wait()
}
