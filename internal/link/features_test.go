// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package link

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/kiss"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func TestKissHeardAndNoDigipeat(t *testing.T) {
	ln := listenSafe(t)
	got := acceptOne(t, ln)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	held := make(chan struct{})
	node, err := Listen(Config{
		Local: mustCall(t, "K5LEB"), Kiss: ln.Addr().String(), KissRetry: 20 * time.Millisecond,
		T1: 150 * time.Millisecond, N2: 8, Store: st,
		License: func(context.Context, string) (bool, error) {
			return false, errors.New("fcc unavailable")
		},
		Handler: func(ax25.Address, io.ReadWriteCloser) {
			<-held
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		close(held)
		node.Close()
	})
	conn := waitConn(t, got, 2*time.Second)
	defer conn.Close()
	dec := &kiss.Decoder{}
	_ = readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
		return countCmd(all, kiss.CmdTXDelay) > 0
	})

	digi := ax25.Frame{
		Dest: node.Local(), Src: mustCall(t, "W1AW"), Command: true,
		Digis: []ax25.Address{mustCall(t, "N0DIG")}, Control: ax25.SABM | 0x10,
	}
	if _, err := conn.Write(kiss.Encode(kiss.CmdData, digi.EncodeBody())); err != nil {
		t.Fatal(err)
	}
	quiet := readKissUntil(t, conn, dec, 300*time.Millisecond, func([]kiss.Frame) bool { return false })
	if countUA(quiet) != 0 {
		t.Fatal("unrepeated digipeater was answered")
	}
	if len(node.Sessions()) != 0 {
		t.Fatalf("session from a digipeat %v", node.Sessions())
	}

	relay := ax25.Frame{
		Dest: mustCall(t, "N0CALL"), Src: mustCall(t, "W1AW"), Command: true,
		Digis:   []ax25.Address{{Call: "K5LEB"}},
		Control: ax25.UI, PID: ax25.PIDText, Info: []byte("relay me"),
	}
	if _, err := conn.Write(kiss.Encode(kiss.CmdData, relay.EncodeBody())); err != nil {
		t.Fatal(err)
	}
	out := readKissUntil(t, conn, dec, 300*time.Millisecond, func([]kiss.Frame) bool { return false })
	for _, item := range out {
		if item.Command != kiss.CmdData {
			continue
		}
		frame, err := ax25.DecodeBody(item.Data)
		if err != nil {
			continue
		}
		for _, hop := range frame.Digis {
			if hop.Call == "K5LEB" && hop.Repeated {
				t.Fatal("this station digipeated")
			}
		}
		if frame.Src.Equal(node.Local()) && frame.Dest.Call == "N0CALL" {
			t.Fatal("this station retransmitted the frame")
		}
	}

	ui := ax25.Frame{
		Dest: mustCall(t, "CQ"), Src: mustCall(t, "N0CALL"), Command: true,
		Control: ax25.UI, PID: ax25.PIDText, Info: []byte("beacon"),
	}
	own := ui
	own.Src = node.Local()
	deadline := time.Now().Add(3 * time.Second)
	var heard []store.Heard
	var heardErr error
	for {
		_, _ = conn.Write(kiss.Encode(kiss.CmdData, own.EncodeBody()))
		_, _ = conn.Write(kiss.Encode(kiss.CmdData, ui.EncodeBody()))
		heard, heardErr = st.ListHeard(context.Background(), time.Now())
		if heardErr == nil && heardCall(heard, "N0CALL") && !heardCall(heard, "K5LEB") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("heard %+v %v", heard, heardErr)
		}
		time.Sleep(20 * time.Millisecond)
	}

	sabm := ax25.Frame{Dest: node.Local(), Src: mustCall(t, "W1AW"), Command: true, Control: ax25.SABM | 0x10}
	if _, err := conn.Write(kiss.Encode(kiss.CmdData, sabm.EncodeBody())); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		for _, item := range node.Sessions() {
			if item.Call == "W1AW" && item.Kind == "radio" && !item.Since.IsZero() {
				return true
			}
		}
		return false
	})
}

func TestTelnetSessionLine(t *testing.T) {
	var node *Node
	for i := 0; i < 8; i++ {
		started, err := Listen(Config{
			Local: mustCall(t, "K5LEB"), Telnet: "127.0.0.1:0",
			TelnetPeers: "N0CALL@127.0.0.1:9",
		})
		if err != nil {
			t.Fatal(err)
		}
		if forbidden(portOf(started.Telnet())) {
			started.Close()
			continue
		}
		node = started
		break
	}
	if node == nil {
		t.Fatal("no telnet port")
	}
	t.Cleanup(func() { node.Close() })
	conn, err := net.Dial("tcp", node.Telnet())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	waitUntil(t, 2*time.Second, func() bool {
		for _, item := range node.Sessions() {
			if item.Call == "N0CALL" && item.Kind == "telnet" {
				return true
			}
		}
		return false
	})
	conn.Close()
	waitUntil(t, 2*time.Second, func() bool { return len(node.Sessions()) == 0 })
}

func TestAXUDPSessionLine(t *testing.T) {
	a := startEcho(t, "K5LEB")
	b := startNode(t, "W1AW-1", false)
	mustPeers(t, a, b)
	mustPeers(t, b, a)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stream, err := a.Dial(ctx, b.Local().String())
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !hasSession(a, "W1AW-1", "AX/UDP") || !hasSession(b, "K5LEB", "AX/UDP") {
		t.Fatalf("a %v b %v", a.Sessions(), b.Sessions())
	}
	_ = stream.Close()
	waitUntil(t, 2*time.Second, func() bool {
		return !hasSession(a, "W1AW-1", "AX/UDP") && !hasSession(b, "K5LEB", "AX/UDP")
	})
}

func heardCall(rows []store.Heard, call string) bool {
	for _, row := range rows {
		if row.Call == call {
			return true
		}
	}
	return false
}

func hasSession(n *Node, call, kind string) bool {
	for _, item := range n.Sessions() {
		if item.Call == call && item.Kind == kind && strings.Contains(item.Since.UTC().Format(time.RFC3339), "T") {
			return true
		}
	}
	return false
}

func listenSafe(t *testing.T) net.Listener {
	t.Helper()
	for i := 0; i < 8; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		if forbidden(ln.Addr().(*net.TCPAddr).Port) {
			ln.Close()
			continue
		}
		t.Cleanup(func() { ln.Close() })
		return ln
	}
	t.Fatal("no local port")
	return nil
}

func forbidden(port int) bool {
	switch port {
	case 8443, 8010, 8011, 8001, 8080:
		return true
	default:
		return false
	}
}

func portOf(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range port {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func waitUntil(t *testing.T, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(15 * time.Millisecond)
	}
}
