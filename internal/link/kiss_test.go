// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package link

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/kiss"
)

func TestKissWriteErrorDropsTheConnection(t *testing.T) {
	a, b := net.Pipe()
	node := &Node{}
	node.setKissConn(a)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := node.writeKissRaw([]byte{0x01}); err == nil {
		t.Fatal("write succeeded on a closed pipe")
	}
	node.kissMu.Lock()
	current := node.kissConn
	node.kissMu.Unlock()
	if current != nil {
		t.Fatal("wedged connection was kept")
	}
}

func TestRadioPromptCrossesKiss(t *testing.T) {
	addr := startCable(t)
	a := startKiss(t, "K5LEB", addr, true)
	startKiss(t, "W1AW-1", addr, true)
	deadline := time.Now().Add(6 * time.Second)
	var text string
	var err error
	for {
		text, err = sessionTextWithin(a, "W1AW-1", "?\rBYE\r", 3*time.Second)
		if err == nil && strings.Contains(text, "Crossbeam W1AW-1\r") && strings.Contains(text, "Bye\r") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("radio %q %v", text, err)
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func TestKissUIAndDigipeatDoNotOpenASession(t *testing.T) {
	ln := listenTCP(t)
	got := acceptOne(t, ln)
	node := startKiss(t, "K5LEB", ln.Addr().String(), false)
	conn := waitConn(t, got, 2*time.Second)
	defer conn.Close()
	dec := &kiss.Decoder{}
	frames := readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
		return countCmd(all, kiss.CmdFullDuplex) > 0 && countCmd(all, kiss.CmdTXDelay) > 0
	})
	if frames[len(frames)-1].Command == kiss.CmdFullDuplex && len(frames[len(frames)-1].Data) == 1 && frames[len(frames)-1].Data[0] != kiss.HalfDuplex {
		t.Fatalf("duplex %+v", frames[len(frames)-1])
	}
	digi := ax25.Frame{
		Dest: node.Local(), Src: mustCall(t, "N0CALL"), Command: true,
		Digis: []ax25.Address{mustCall(t, "WIDE1")}, Control: ax25.SABM | 0x10,
	}
	if _, err := conn.Write(kiss.Encode(kiss.CmdData, digi.EncodeBody())); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < ax25.MaxSessions+8; i++ {
		call := mustCall(t, "N"+pad5(i))
		ui := ax25.Frame{Dest: node.Local(), Src: call, Command: true, Control: ax25.UI, PID: ax25.PIDText, Info: []byte("beacon")}
		if _, err := conn.Write(kiss.Encode(kiss.CmdData, ui.EncodeBody())); err != nil {
			t.Fatal(err)
		}
	}
	sabm := ax25.Frame{Dest: node.Local(), Src: mustCall(t, "N0CALL"), Command: true, Control: ax25.SABM | 0x10}
	otherPort := kiss.Encode(kiss.CmdData, sabm.EncodeBody())
	otherPort[1] = 0x10
	if _, err := conn.Write(otherPort); err != nil {
		t.Fatal(err)
	}
	// The digipeated SABM, the beacons, and the SABM on another port get
	// no answer at all.
	quiet := readKissUntil(t, conn, dec, 400*time.Millisecond, func([]kiss.Frame) bool { return false })
	if n := countUA(quiet); n != 0 {
		t.Fatalf("ua count before the direct SABM %d", n)
	}
	// A direct SABM on port 0 opens one session. The FCC lookup is
	// advisory, so the first SABM is answered. It is sent again only if
	// the radio was not ready yet, and the loop stops at the first UA.
	uas := 0
	for try := 0; try < 4 && uas == 0; try++ {
		if _, err := conn.Write(kiss.Encode(kiss.CmdData, sabm.EncodeBody())); err != nil {
			t.Fatal(err)
		}
		_ = readKissUntil(t, conn, dec, 500*time.Millisecond, func(all []kiss.Frame) bool {
			uas = countUA(all)
			return uas > 0
		})
	}
	if uas != 1 {
		t.Fatalf("ua count %d", uas)
	}
}

func TestListedCallStaysOnUDP(t *testing.T) {
	ln := listenTCP(t)
	got := acceptOne(t, ln)
	checked := make(chan string, 8)
	node, err := Listen(Config{
		Bind: "127.0.0.1:0", Local: mustCall(t, "K5LEB"), Kiss: ln.Addr().String(),
		KissRetry: 30 * time.Millisecond, T1: 150 * time.Millisecond, N2: 4,
		License: func(_ context.Context, call string) (bool, error) {
			select {
			case checked <- call:
			default:
			}
			return true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	peer := listenUDP(t, "127.0.0.1")
	mustPeers(t, node, peerNode(t, peer, "W1AW-1"))
	done := make(chan error, 1)
	go func() {
		done <- answerSABM(peer, node.Local(), mustCall(t, "W1AW-1"), []byte("W1AW-1>\r"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	stream, err := node.Dial(ctx, "W1AW-1")
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	conn := waitConn(t, got, 2*time.Second)
	defer conn.Close()
	dec := &kiss.Decoder{}
	frames := readKissUntil(t, conn, dec, 300*time.Millisecond, func(all []kiss.Frame) bool {
		return countCmd(all, kiss.CmdData) > 0
	})
	if countCmd(frames, kiss.CmdData) != 0 {
		t.Fatal("listed call went to the radio")
	}
	for {
		select {
		case call := <-checked:
			if call == "W1AW" {
				t.Fatal("udp station was checked for the radio")
			}
		default:
			return
		}
	}
}

func TestListedCallerOnTheRadioIsIgnored(t *testing.T) {
	ln := listenTCP(t)
	got := acceptOne(t, ln)
	node, err := Listen(Config{
		Bind: "127.0.0.1:0", Local: mustCall(t, "K5LEB"), Kiss: ln.Addr().String(),
		KissRetry: 30 * time.Millisecond, T1: 150 * time.Millisecond, N2: 4,
		License: allowRadio,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	peer := listenUDP(t, "127.0.0.1")
	mustPeers(t, node, peerNode(t, peer, "W1AW-1"))
	conn := waitConn(t, got, 2*time.Second)
	defer conn.Close()
	dec := &kiss.Decoder{}
	_ = readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
		return countCmd(all, kiss.CmdTXDelay) > 0
	})
	drainUDP(peer)
	sabm := ax25.Frame{Dest: node.Local(), Src: mustCall(t, "W1AW-1"), Command: true, Control: ax25.SABM | 0x10}
	if _, err := conn.Write(kiss.Encode(kiss.CmdData, sabm.EncodeBody())); err != nil {
		t.Fatal(err)
	}
	frames := readKissUntil(t, conn, dec, 400*time.Millisecond, func(all []kiss.Frame) bool {
		return countUA(all) > 0
	})
	if countUA(frames) != 0 {
		t.Fatal("listed call was answered on the radio")
	}
	if n := udpWaiting(peer); n != 0 {
		t.Fatalf("listed call produced %d udp bytes", n)
	}
}

func TestKissOnlyDoesNotMoveAListedCall(t *testing.T) {
	ln := listenTCP(t)
	got := acceptOne(t, ln)
	node, err := Listen(Config{
		Local: mustCall(t, "K5LEB"), Kiss: ln.Addr().String(),
		KissRetry: 30 * time.Millisecond, T1: 150 * time.Millisecond, N2: 4,
		License: allowRadio,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	peer := listenUDP(t, "127.0.0.1")
	mustPeers(t, node, peerNode(t, peer, "W1AW-1"))
	conn := waitConn(t, got, 2*time.Second)
	defer conn.Close()
	dec := &kiss.Decoder{}
	_ = readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
		return countCmd(all, kiss.CmdTXDelay) > 0
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	_, err = node.Dial(ctx, "W1AW-1")
	cancel()
	if err == nil {
		t.Fatal("listed call connected without udp")
	}
	frames := readKissUntil(t, conn, dec, 300*time.Millisecond, func(all []kiss.Frame) bool {
		return countCmd(all, kiss.CmdData) > 0
	})
	if countCmd(frames, kiss.CmdData) != 0 {
		t.Fatal("listed call went to the radio")
	}
}

func TestKissDialsAgain(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	node := startKiss(t, "K5LEB", addr, false)
	ln, err = net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := acceptOne(t, ln)
	select {
	case conn := <-got:
		defer conn.Close()
		dec := &kiss.Decoder{}
		frames := readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
			return countCmd(all, kiss.CmdTXDelay) > 0 && countCmd(all, kiss.CmdFullDuplex) > 0
		})
		if countCmd(frames, kiss.CmdTXDelay) == 0 || countCmd(frames, kiss.CmdFullDuplex) == 0 {
			t.Fatalf("params %+v", frames)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tnc was not dialed again")
	}
	_ = node
}

// The FCC lookup is advisory. A station the FCC does not list, or a
// lookup that fails, still gets an answer on the radio.
func TestUnlistedStationStaysOnTheAir(t *testing.T) {
	for _, tc := range []struct {
		name    string
		license func(context.Context, string) (bool, error)
	}{
		{"not active", func(context.Context, string) (bool, error) { return false, nil }},
		{"lookup failed", func(context.Context, string) (bool, error) { return false, errors.New("403") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln := listenTCP(t)
			got := acceptOne(t, ln)
			node, err := Listen(Config{
				Local: mustCall(t, "K5LEB"), Kiss: ln.Addr().String(),
				KissRetry: time.Minute, T1: 150 * time.Millisecond, N2: 4,
				License: tc.license,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { node.Close() })
			conn := waitConn(t, got, 2*time.Second)
			defer conn.Close()
			dec := &kiss.Decoder{}
			_ = readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
				return countCmd(all, kiss.CmdTXDelay) > 0
			})
			sabm := ax25.Frame{Dest: node.Local(), Src: mustCall(t, "EOC"), Command: true, Control: ax25.SABM | 0x10}
			if _, err := conn.Write(kiss.Encode(kiss.CmdData, sabm.EncodeBody())); err != nil {
				t.Fatal(err)
			}
			frames := readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
				return countUA(all) > 0
			})
			if countUA(frames) == 0 {
				t.Fatalf("advisory lookup kept the radio quiet %+v", frames)
			}
		})
	}
}

func TestRadioLookupUsesTheBaseCallOnce(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	node := &Node{
		quit:     make(chan struct{}),
		local:    mustCall(t, "K5LEB-1"),
		kissAddr: "127.0.0.1:9",
		license: func(_ context.Context, call string) (bool, error) {
			mu.Lock()
			seen[call]++
			mu.Unlock()
			return call == "W1AW", nil
		},
	}
	t.Cleanup(func() { close(node.quit) })
	for _, call := range []string{"N0CALL-2", "W1AW-1"} {
		if !node.radioAdmit(call) {
			t.Fatalf("%s was not admitted", call)
		}
	}
	waitLookups(t, node)
	for _, call := range []string{"N0CALL", "W1AW-3"} {
		if !node.radioAdmit(call) {
			t.Fatalf("%s was not admitted", call)
		}
	}
	waitLookups(t, node)
	mu.Lock()
	if seen["N0CALL"] != 1 || seen["W1AW"] != 1 || len(seen) != 2 {
		t.Fatalf("lookups %v", seen)
	}
	mu.Unlock()
	if !node.radioLicensed("W1AW-7") || node.radioLicensed("N0CALL") || node.radioLicensed("K1JT") {
		t.Fatal("advisory answers were not kept")
	}
	if !node.radioGranted("N0CALL-2") || node.radioGranted("not a call") {
		t.Fatal("grant follows the callsign syntax only")
	}
}

// ViaRadio is what the AI assistant reads. It stays true only for a radio
// caller the advisory lookup found active.
func TestViaRadioNeedsAConfirmedLicense(t *testing.T) {
	node := &Node{
		quit:     make(chan struct{}),
		local:    mustCall(t, "K5LEB"),
		kissAddr: "127.0.0.1:9",
		license: func(_ context.Context, call string) (bool, error) {
			if call == "W1AW" {
				return true, nil
			}
			return false, errors.New("fcc down")
		},
	}
	t.Cleanup(func() { close(node.quit) })
	good := node.gateStream(mustCall(t, "W1AW-1"), nopRWC{}).(*sessionGate)
	bad := node.gateStream(mustCall(t, "N0CALL"), nopRWC{}).(*sessionGate)
	if good.ViaRadio() || bad.ViaRadio() || good.ForwardAllowed() {
		t.Fatal("radio caller counted before any lookup")
	}
	node.radioAdmit("W1AW-1")
	node.radioAdmit("N0CALL")
	waitLookups(t, node)
	if !good.ViaRadio() || !good.ForwardAllowed() {
		t.Fatal("confirmed caller was not marked")
	}
	if bad.ViaRadio() || bad.ForwardAllowed() {
		t.Fatal("failed lookup counted as a license")
	}
}

func TestConnectedFrameNeedsAReadyRadio(t *testing.T) {
	left, right := net.Pipe()
	t.Cleanup(func() {
		_ = left.Close()
		_ = right.Close()
	})
	node := &Node{
		quit:     make(chan struct{}),
		local:    mustCall(t, "K5LEB"),
		kissAddr: "127.0.0.1:9",
		peers:    map[string]*net.UDPAddr{"N0CALL": {IP: net.ParseIP("127.0.0.1"), Port: 10093}},
	}
	node.setKissConn(left)
	remote := mustCall(t, "N0CALL")
	frame := ax25.Frame{Dest: remote, Src: node.local, Command: true, Control: ax25.SABM | 0x10}
	// A listed station stays on UDP.
	quiet := make(chan []kiss.Frame, 1)
	go func() { quiet <- readPipe(right, 80*time.Millisecond) }()
	node.radioMu.Lock()
	node.radioReady = true
	node.radioDecided = true
	node.radioMu.Unlock()
	node.transmit(remote, frame)
	if frames := <-quiet; len(frames) != 0 {
		t.Fatalf("listed station keyed the radio %+v", frames)
	}
	delete(node.peers, remote.String())
	got := make(chan []kiss.Frame, 1)
	go func() { got <- readPipe(right, time.Second) }()
	node.transmit(remote, frame)
	if frames := <-got; countCmd(frames, kiss.CmdData) != 1 {
		t.Fatalf("unlisted station %+v", frames)
	}
	node.radioMu.Lock()
	node.radioReady = false
	node.radioMu.Unlock()
	quiet = make(chan []kiss.Frame, 1)
	go func() { quiet <- readPipe(right, 80*time.Millisecond) }()
	node.transmit(remote, frame)
	if frames := <-quiet; len(frames) != 0 {
		t.Fatalf("radio was not ready %+v", frames)
	}
}

func waitLookups(t *testing.T, node *Node) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		node.radioMu.Lock()
		busy := len(node.radioJobs)
		node.radioMu.Unlock()
		if busy == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("lookups did not finish")
}

type nopRWC struct{}

func (nopRWC) Read([]byte) (int, error)    { return 0, io.EOF }
func (nopRWC) Write(p []byte) (int, error) { return len(p), nil }
func (nopRWC) Close() error                { return nil }

func readPipe(conn net.Conn, d time.Duration) []kiss.Frame {
	_ = conn.SetReadDeadline(time.Now().Add(d))
	dec := &kiss.Decoder{}
	var frames []kiss.Frame
	buf := make([]byte, 1024)
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			frames = append(frames, dec.Push(buf[:n])...)
			if len(frames) > 0 {
				return frames
			}
		}
		if err != nil {
			return frames
		}
	}
}

func allowRadio(context.Context, string) (bool, error) { return true, nil }

func startKiss(t *testing.T, call, tnc string, terminal bool) *Node {
	t.Helper()
	cfg := Config{
		Local: mustCall(t, call), Kiss: tnc, KissRetry: 30 * time.Millisecond,
		T1: 150 * time.Millisecond, N2: 6, Paclen: 128, Window: 4,
		License: allowRadio,
	}
	if terminal {
		cfg.TerminalPath = filepath.Join(t.TempDir(), "terminal.sock")
		cfg.TerminalMode = 0o600
	}
	node, err := Listen(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	return node
}

func startCable(t *testing.T) string {
	t.Helper()
	ln := listenTCP(t)
	go func() {
		a, err := ln.Accept()
		if err != nil {
			return
		}
		b, err := ln.Accept()
		if err != nil {
			_ = a.Close()
			return
		}
		go func() {
			_, _ = io.Copy(b, a)
			_ = a.Close()
			_ = b.Close()
		}()
		_, _ = io.Copy(a, b)
		_ = a.Close()
		_ = b.Close()
	}()
	return ln.Addr().String()
}

func listenTCP(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

func acceptOne(t *testing.T, ln net.Listener) <-chan net.Conn {
	t.Helper()
	ch := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		ch <- conn
	}()
	return ch
}

func waitConn(t *testing.T, ch <-chan net.Conn, d time.Duration) net.Conn {
	t.Helper()
	select {
	case conn := <-ch:
		if conn == nil {
			t.Fatal("tnc did not accept")
		}
		return conn
	case <-time.After(d):
		t.Fatal("tnc did not accept")
	}
	return nil
}

func drainUDP(pc *net.UDPConn) {
	buf := make([]byte, 2048)
	for {
		_ = pc.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		_, _, err := pc.ReadFromUDP(buf)
		if err != nil {
			return
		}
	}
}

func udpWaiting(pc *net.UDPConn) int {
	buf := make([]byte, 2048)
	_ = pc.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	n, _, err := pc.ReadFromUDP(buf)
	if err != nil {
		return 0
	}
	return n
}

func readKissUntil(t *testing.T, conn net.Conn, dec *kiss.Decoder, d time.Duration, done func([]kiss.Frame) bool) []kiss.Frame {
	t.Helper()
	deadline := time.Now().Add(d)
	buf := make([]byte, 2048)
	var all []kiss.Frame
	for {
		if done(all) || time.Now().After(deadline) {
			return all
		}
		_ = conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		n, err := conn.Read(buf)
		if n > 0 {
			all = append(all, dec.Push(buf[:n])...)
		}
		if err != nil && done(all) {
			return all
		}
	}
}

func countCmd(frames []kiss.Frame, cmd byte) int {
	n := 0
	for _, frame := range frames {
		if frame.Command == cmd && frame.Port == 0 {
			n++
		}
	}
	return n
}

func countUA(frames []kiss.Frame) int {
	n := 0
	for _, frame := range frames {
		if frame.Command != kiss.CmdData {
			continue
		}
		ax, err := ax25.DecodeBody(frame.Data)
		if err == nil && ax25.IsUA(ax.Control) {
			n++
		}
	}
	return n
}

func pad5(n int) string {
	text := ""
	for i := 0; i < 5; i++ {
		text = string(rune('0'+n%10)) + text
		n /= 10
	}
	return text
}

// peerNode adapts a UDP socket into the shape mustPeers expects.
func peerNode(t *testing.T, pc *net.UDPConn, call string) *Node {
	t.Helper()
	return &Node{local: mustCall(t, call), pc: pc}
}

func TestDialRadioUsesKissForAListedStation(t *testing.T) {
	ln := listenTCP(t)
	got := acceptOne(t, ln)
	udp := listenUDP(t, "127.0.0.1")
	node, err := Listen(Config{
		Bind: "127.0.0.1:0", Local: mustCall(t, "K5LEB"), Kiss: ln.Addr().String(),
		KissRetry: 30 * time.Millisecond, T1: 150 * time.Millisecond, N2: 8,
		TelnetPeers: "W1AW-1@127.0.0.1:9",
		License: func(context.Context, string) (bool, error) {
			return false, errors.New("fcc unavailable")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	mustPeers(t, node, peerNode(t, udp, "W1AW-1"))
	conn := waitConn(t, got, 2*time.Second)
	defer conn.Close()
	dec := &kiss.Decoder{}
	_ = readKissUntil(t, conn, dec, 2*time.Second, func(all []kiss.Frame) bool {
		return countCmd(all, kiss.CmdTXDelay) > 0
	})
	drainUDP(udp)

	watch, stopWatch := context.WithCancel(context.Background())
	udpSABM := make(chan struct{}, 4)
	go func() {
		buf := make([]byte, 2048)
		for watch.Err() == nil {
			_ = udp.SetReadDeadline(time.Now().Add(40 * time.Millisecond))
			n, _, err := udp.ReadFromUDP(buf)
			if err != nil || watch.Err() != nil {
				continue
			}
			frame, err := ax25.Decode(append([]byte(nil), buf[:n]...))
			if err == nil && ax25.IsSABM(frame.Control) && frame.Dest.String() == "W1AW-1" {
				select {
				case udpSABM <- struct{}{}:
				default:
				}
			}
		}
	}()

	listed := make(chan struct{}, 1)
	disconnected := make(chan struct{}, 1)
	ours := node.Local()
	peerCall := mustCall(t, "W1AW-1")
	go func() {
		buf := make([]byte, 2048)
		answered := false
		for {
			_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			n, err := conn.Read(buf)
			if n > 0 {
				for _, item := range dec.Push(buf[:n]) {
					if item.Command != kiss.CmdData {
						continue
					}
					frame, decErr := ax25.DecodeBody(item.Data)
					if decErr != nil {
						continue
					}
					if ax25.IsSABM(frame.Control) && frame.Dest.Equal(peerCall) && !answered {
						answered = true
						ua := ax25.Frame{Dest: ours, Src: peerCall, Command: false, Control: ax25.UA | 0x10}
						_, _ = conn.Write(kiss.Encode(kiss.CmdData, ua.EncodeBody()))
						banner := ax25.Frame{
							Dest: ours, Src: peerCall, Command: true,
							Control: ax25.IControl(0, 0, false), PID: ax25.PIDText, Info: []byte("W1AW-1 BBS\r"),
						}
						_, _ = conn.Write(kiss.Encode(kiss.CmdData, banner.EncodeBody()))
					}
					if ax25.IsI(frame.Control) && strings.Contains(string(frame.Info), "LIST") {
						rr := ax25.Frame{
							Dest: ours, Src: peerCall, Command: false,
							Control: ax25.SControl(ax25.RR, (ax25.NS(frame.Control)+1)&7, false),
						}
						_, _ = conn.Write(kiss.Encode(kiss.CmdData, rr.EncodeBody()))
						select {
						case listed <- struct{}{}:
						default:
						}
					}
					if ax25.IsDISC(frame.Control) {
						ua := ax25.Frame{Dest: ours, Src: peerCall, Command: false, Control: ax25.UA | 0x10}
						_, _ = conn.Write(kiss.Encode(kiss.CmdData, ua.EncodeBody()))
						select {
						case disconnected <- struct{}{}:
						default:
						}
					}
				}
			}
			if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) && !isTimeout(err) {
				return
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	stream, err := node.DialRadio(ctx, "W1AW-1", "")
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	_ = readSome(t, stream, buf, 2*time.Second)
	if !strings.Contains(string(buf), "W1AW-1 BBS") {
		t.Fatalf("banner %q", buf)
	}
	if _, err := io.WriteString(stream, "LIST\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-listed:
	case <-time.After(2 * time.Second):
		t.Fatal("peer did not receive LIST")
	}
	select {
	case <-udpSABM:
		t.Fatal("listed station was called on UDP")
	default:
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-disconnected:
	case <-time.After(800 * time.Millisecond):
		t.Fatal("disconnect did not go out on KISS")
	}
	stopWatch()
	time.Sleep(80 * time.Millisecond)

	done := make(chan error, 1)
	go func() {
		done <- answerSABM(udp, node.Local(), mustCall(t, "W1AW-1"), []byte("udp\r"))
	}()
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	again, err := node.Dial(ctx, "W1AW-1")
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	_ = again.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func readSome(t *testing.T, r io.Reader, buf []byte, d time.Duration) int {
	t.Helper()
	type got struct {
		n   int
		err error
	}
	ch := make(chan got, 1)
	go func() {
		n, err := r.Read(buf)
		ch <- got{n, err}
	}()
	select {
	case result := <-ch:
		if result.n == 0 && result.err != nil {
			t.Fatal(result.err)
		}
		return result.n
	case <-time.After(d):
		t.Fatal("read timed out")
	}
	return 0
}
