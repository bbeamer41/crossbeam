// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package link

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/kiss"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

const (
	kissDialTimeout = 5 * time.Second
	kissWriteWait   = 2 * time.Second
	kissRetry       = 2 * time.Second
)

// kissLoop dials the TNC, sends the 1200 baud parameters, and reads frames
// until the connection drops. It dials again until the node stops.
// Each pass reads the current address, so SetKiss can point it at a new TNC.
func (n *Node) kissLoop() {
	wait := n.kissWait
	if wait <= 0 {
		wait = kissRetry
	}
	for {
		if !n.alive() {
			return
		}
		addr, snap := n.kissSnapshot()
		if addr == "" {
			if !n.waitKiss(wait) {
				return
			}
			continue
		}
		conn, err := n.dialKiss(addr)
		if err != nil {
			if !n.waitKiss(wait) {
				return
			}
			continue
		}
		if !n.kissSame(snap) {
			_ = conn.Close()
			continue
		}
		n.setKissConn(conn)
		if !n.alive() {
			n.clearKissConn(conn)
			_ = conn.Close()
			return
		}
		gen := n.beginRadio()
		go n.approveSelf(gen)
		// Timing bytes are modem setup. The FCC lookup for this station
		// is advisory and runs in the background.
		err = n.writeKissRaw(kiss.Parameters())
		ctx, cancel := n.kissLife()
		if err == nil && n.waitRadio(ctx) {
			n.readKiss(conn)
		}
		cancel()
		n.clearKissConn(conn)
		_ = conn.Close()
		if !n.waitKiss(wait) {
			return
		}
	}
}

func (n *Node) dialKiss(addr string) (net.Conn, error) {
	ch := make(chan struct {
		c   net.Conn
		err error
	}, 1)
	go func() {
		var c net.Conn
		var err error
		if strings.HasPrefix(addr, "/") {
			c, err = dialSerial(addr)
		} else {
			c, err = net.DialTimeout("tcp", addr, kissDialTimeout)
		}
		ch <- struct {
			c   net.Conn
			err error
		}{c, err}
	}()
	select {
	case <-n.quit:
		go func() {
			r := <-ch
			if r.c != nil {
				_ = r.c.Close()
			}
		}()
		return nil, errors.New("link is closed")
	case r := <-ch:
		if !n.alive() {
			if r.c != nil {
				_ = r.c.Close()
			}
			return nil, errors.New("link is closed")
		}
		if r.err == nil && r.c != nil {
			enableKeepalive(r.c)
		}
		return r.c, r.err
	}
}

func enableKeepalive(conn net.Conn) {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return
	}
	_ = tcp.SetKeepAlive(true)
	_ = tcp.SetKeepAlivePeriod(30 * time.Second)
}

func (n *Node) waitKiss(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-n.quit:
		return false
	case <-timer.C:
		return true
	}
}

func (n *Node) alive() bool {
	select {
	case <-n.quit:
		return false
	default:
		return true
	}
}

func (n *Node) setKissConn(conn net.Conn) {
	n.kissMu.Lock()
	old := n.kissConn
	n.kissConn = conn
	n.kissMu.Unlock()
	if old != nil && old != conn {
		_ = old.Close()
	}
}

func (n *Node) clearKissConn(conn net.Conn) {
	n.kissMu.Lock()
	if n.kissConn == conn {
		n.kissConn = nil
	}
	n.kissMu.Unlock()
}

func (n *Node) writeKissRaw(p []byte) error {
	n.kissMu.Lock()
	conn := n.kissConn
	n.kissMu.Unlock()
	if conn == nil {
		return errors.New("radio is not connected")
	}
	n.kissWrite.Lock()
	defer n.kissWrite.Unlock()
	n.kissMu.Lock()
	current := n.kissConn
	n.kissMu.Unlock()
	if current != conn {
		return errors.New("radio is not connected")
	}
	_ = conn.SetWriteDeadline(time.Now().Add(kissWriteWait))
	_, err := conn.Write(p)
	if err != nil {
		// A wedged TNC must not keep the reader blocked. Closing the
		// connection lets the dial loop start again.
		n.clearKissConn(conn)
		_ = conn.Close()
	}
	return err
}

func (n *Node) writeKiss(frame ax25.Frame) {
	// CmdData is what keys the transmitter. The address has to be an
	// AX.25 callsign. The FCC lookup is advisory and does not gate it.
	if !n.radioUp() || !n.radioGranted(frame.Dest.Call) {
		return
	}
	_ = n.writeKissRaw(kiss.Encode(kiss.CmdData, frame.EncodeBody()))
}

func (n *Node) readKiss(conn net.Conn) {
	dec := &kiss.Decoder{}
	buf := make([]byte, 2048)
	for {
		count, err := conn.Read(buf)
		if count > 0 {
			for _, item := range dec.Push(buf[:count]) {
				n.takeKiss(item)
			}
		}
		if err != nil {
			return
		}
	}
}

func (n *Node) takeKiss(item kiss.Frame) {
	if n.sw == nil || item.Port != 0 || item.Command != kiss.CmdData {
		return
	}
	frame, err := ax25.DecodeBody(item.Data)
	if err != nil {
		return
	}
	n.hearCall(frame.Src)
	// An unrepeated digipeater is not for this station. This station
	// does not digipeat. A path that is already repeated is the station
	// that sent the frame.
	if !ax25.AcceptRepeated(&frame) || ax25.IsUI(frame.Control) {
		return
	}
	if !frame.Dest.Equal(n.local) || frame.Src.Equal(n.local) {
		return
	}
	n.mu.Lock()
	udp := n.lookupAddr(frame.Src) != nil
	n.mu.Unlock()
	// A listed station is normally ignored on the radio. A panel call
	// pins that callsign so the answer can come back on KISS.
	if udp && !n.radioPinned(frame.Src) {
		return
	}
	// The FCC lookup for the caller is advisory and runs in the
	// background. It never drops the frame.
	if !n.radioUp() || !n.radioAdmit(frame.Src.Call) {
		return
	}
	n.sw.Inject(frame)
}

func (n *Node) hearCall(src ax25.Address) {
	if n == nil || n.board == nil || src.Call == "" || src.Equal(n.local) {
		return
	}
	_ = n.board.NoteHeard(context.Background(), src.String(), time.Now())
}

// Kiss returns the TNC address. It is empty when the radio is off.
func (n *Node) Kiss() string { return n.kissAddress() }

func (n *Node) kissAddress() string {
	n.kissMu.Lock()
	defer n.kissMu.Unlock()
	return n.kissAddr
}

func (n *Node) kissSnapshot() (string, int) {
	n.kissMu.Lock()
	defer n.kissMu.Unlock()
	return n.kissAddr, n.kissGen
}

func (n *Node) kissSame(gen int) bool {
	n.kissMu.Lock()
	defer n.kissMu.Unlock()
	return n.kissGen == gen
}

// SetKiss points the KISS client at addr and dials it. A serial path is
// used only when the address is a device path. TCP is dialed otherwise.
func (n *Node) SetKiss(addr string) error {
	resolved, err := settings.ResolveKiss(addr, n.lookup)
	if err != nil {
		return err
	}
	n.kissMu.Lock()
	n.kissAddr = resolved
	n.kissGen++
	conn := n.kissConn
	start := !n.kissStarted
	n.kissStarted = true
	n.kissMu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	if start {
		go n.kissLoop()
	}
	return nil
}

// DialRadio opens an AX.25 session on the KISS port. It does not use a
// listed AX/UDP peer, a telnet peer, or a NET/ROM route. The call stays
// on the radio until the caller closes the session. The FCC lookup is
// advisory and is logged. Bulletin forwarding does not use this path.
func (n *Node) DialRadio(ctx context.Context, call, via string) (io.ReadWriteCloser, error) {
	addr, err := ax25.Parse(call)
	if err != nil {
		return nil, err
	}
	var hop ax25.Address
	if strings.TrimSpace(via) != "" {
		hop, err = ax25.Parse(via)
		if err != nil {
			return nil, err
		}
	}
	n.pinRadio(addr)
	st, err := n.dialRadio(ctx, addr, hop)
	if err != nil {
		n.unpinRadio(addr)
		return nil, err
	}
	return &pinnedRadio{ReadWriteCloser: st, release: func() { n.unpinRadio(addr) }}, nil
}

// dialRadio opens an AX.25 session on the KISS port. The callsign does
// not have to be listed. The FCC lookup is advisory and is logged.
// Bulletin forwarding does not use this path.
func (n *Node) dialRadio(ctx context.Context, addr, via ax25.Address) (*ax25.Stream, error) {
	if n.kissAddress() == "" || n.sw == nil {
		return nil, errors.New("radio is off")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !n.waitRadio(ctx) || !n.approveRadio(ctx, addr.Call) {
		return nil, errors.New("radio is not ready")
	}
	if via.Call == "" {
		return n.sw.Dial(ctx, addr)
	}
	return n.sw.DialVia(ctx, addr, via)
}

func (n *Node) pinRadio(addr ax25.Address) {
	n.radioPinMu.Lock()
	defer n.radioPinMu.Unlock()
	if n.radioPins == nil {
		n.radioPins = map[string]int{}
	}
	n.radioPins[addr.String()]++
}

func (n *Node) unpinRadio(addr ax25.Address) {
	n.radioPinMu.Lock()
	defer n.radioPinMu.Unlock()
	key := addr.String()
	n.radioPins[key]--
	if n.radioPins[key] <= 0 {
		delete(n.radioPins, key)
	}
}

func (n *Node) radioPinned(addr ax25.Address) bool {
	n.radioPinMu.Lock()
	defer n.radioPinMu.Unlock()
	return n.radioPins[addr.String()] > 0
}

// pinnedRadio drops the radio pin when the panel closes the session.
type pinnedRadio struct {
	io.ReadWriteCloser
	once    sync.Once
	release func()
}

func (p *pinnedRadio) Close() error {
	// The peer's acknowledgement has to be accepted on KISS. Dropping
	// the pin first would hide that frame when the callsign is also a
	// listed AX/UDP station, and the disconnect would never be sent.
	err := p.ReadWriteCloser.Close()
	p.once.Do(func() {
		if p.release != nil {
			p.release()
		}
	})
	return err
}
