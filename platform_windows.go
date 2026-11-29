//go:build windows

package main

import (
	"errors"
	"net"
	"os"
	"syscall"
)

func detachSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

func terminateProcess(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func killProcess(pid int) {
	p, err := os.FindProcess(pid)
	if err == nil {
		_ = p.Kill()
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	return true
}

// Windows has no portable urgent-data path through Go's syscall package, so
// the oob technique is unavailable there. The proxy logs and falls back to a
// plain write instead of failing the connection.
func sendUrgentByte(c net.Conn, b byte) error {
	return errors.New("urgent data (oob) is not supported on windows")
}

func setConnTTL(c net.Conn, ttl int) error {
	return withRawConn(c, func(fd uintptr) error {
		return syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, syscall.IP_TTL, ttl)
	})
}

func connTTL(c net.Conn) (int, error) {
	ttl := 0
	err := withRawConn(c, func(fd uintptr) error {
		v, err := syscall.GetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, syscall.IP_TTL)
		if err == nil {
			ttl = v
		}
		return err
	})
	return ttl, err
}

// Raw-socket packet injection is implemented for Unix only.
func sendRawPacket(pkt []byte, dstIP string) error {
	return errors.New("fake packets are not supported on windows")
}
