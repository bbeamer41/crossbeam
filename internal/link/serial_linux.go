// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package link

import (
	"fmt"
	"net"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// crtscts is the Linux CRTSCTS bit. Hardware flow control stays off so a
// TNC that does not drive CTS can still pass KISS bytes.
const crtscts uint32 = 0x80000000

// dialSerial opens a hardware KISS TNC at 9600 8N1. TCP is used instead
// when the TNC is already a host:port. This does not key the transmitter.
func dialSerial(path string) (net.Conn, error) {
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	if err := serialRaw(int(f.Fd())); err != nil {
		f.Close()
		return nil, err
	}
	return &portConn{f: f}, nil
}

func serialRaw(fd int) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR {
		return fmt.Errorf("kiss serial device is not a character device")
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	termios, err := unix.IoctlGetTermios(fd, unix.TCGETS2)
	if err != nil {
		return err
	}
	termios.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	termios.Oflag &^= unix.OPOST
	termios.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	termios.Cflag &^= unix.CSIZE | unix.PARENB | unix.CSTOPB | unix.CBAUD | unix.CBAUDEX | crtscts
	termios.Cflag |= unix.CS8 | unix.CREAD | unix.CLOCAL | unix.B9600
	termios.Ispeed = unix.B9600
	termios.Ospeed = unix.B9600
	termios.Cc[unix.VMIN] = 1
	termios.Cc[unix.VTIME] = 0
	return unix.IoctlSetTermios(fd, unix.TCSETS2, termios)
}

type portConn struct{ f *os.File }

func (p *portConn) Read(b []byte) (int, error)  { return p.f.Read(b) }
func (p *portConn) Write(b []byte) (int, error) { return p.f.Write(b) }
func (p *portConn) Close() error                { return p.f.Close() }
func (p *portConn) LocalAddr() net.Addr         { return portAddr(p.f.Name()) }
func (p *portConn) RemoteAddr() net.Addr        { return portAddr(p.f.Name()) }
func (p *portConn) SetDeadline(t time.Time) error {
	return p.f.SetDeadline(t)
}
func (p *portConn) SetReadDeadline(t time.Time) error {
	return p.f.SetReadDeadline(t)
}
func (p *portConn) SetWriteDeadline(t time.Time) error {
	return p.f.SetWriteDeadline(t)
}

type portAddr string

func (p portAddr) Network() string { return "serial" }
func (p portAddr) String() string  { return string(p) }
