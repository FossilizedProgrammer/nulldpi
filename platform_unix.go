//go:build !windows

package main

import (
	"errors"
	"fmt"
	"net"
	"syscall"
)

func detachSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func terminateProcess(pid int) error {
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func killProcess(pid int) {
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// sendUrgentByte sends one TCP urgent byte. It consumes a sequence number but
// is removed from the peer's normal stream, so the payload stays intact.
func sendUrgentByte(c net.Conn, b byte) error {
	tcp, ok := c.(*net.TCPConn)
	if !ok {
		return errors.New("not a TCP connection")
	}
	sc, err := tcp.SyscallConn()
	if err != nil {
		return err
	}
	var werr error
	if err := sc.Write(func(fd uintptr) bool {
		werr = syscall.Sendmsg(int(fd), []byte{b}, nil, nil, syscall.MSG_OOB)
		return true
	}); err != nil {
		return err
	}
	return werr
}

// setConnTTL changes the outgoing TTL of this socket only; this needs no
// privileges and is how userspace "disorder" makes a segment expire before
// the server while the DPI still sees it.
func setConnTTL(c net.Conn, ttl int) error {
	v4 := withRawConn(c, func(fd uintptr) error {
		return syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL, ttl)
	})
	v6 := withRawConn(c, func(fd uintptr) error {
		return syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_UNICAST_HOPS, ttl)
	})
	if v4 != nil && v6 != nil {
		return v4
	}
	return nil
}

func connTTL(c net.Conn) (int, error) {
	ttl := 0
	err := withRawConn(c, func(fd uintptr) error {
		v, err := syscall.GetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL)
		if err == nil {
			ttl = v
		}
		return err
	})
	return ttl, err
}

func sendRawPacket(pkt []byte, dstIP string) error {
	ip := net.ParseIP(dstIP).To4()
	if ip == nil {
		return fmt.Errorf("fake: bad destination %q", dstIP)
	}
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_RAW, syscall.IPPROTO_TCP)
	if err != nil {
		return fmt.Errorf("fake: raw socket: %w", err)
	}
	defer syscall.Close(fd)

	// We build the IP header ourselves.
	if err := syscall.SetsockoptInt(fd, syscall.IPPROTO_IP, syscall.IP_HDRINCL, 1); err != nil {
		return fmt.Errorf("fake: IP_HDRINCL: %w", err)
	}
	sa := &syscall.SockaddrInet4{Port: 0}
	copy(sa.Addr[:], ip)
	if err := syscall.Sendto(fd, pkt, 0, sa); err != nil {
		return fmt.Errorf("fake: sendto: %w", err)
	}
	return nil
}
