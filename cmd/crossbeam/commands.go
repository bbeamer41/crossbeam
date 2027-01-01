// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bbeamer41/crossbeam/internal/admin"
	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/article"
	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/bulletin"
	"github.com/bbeamer41/crossbeam/internal/fcc"
	"github.com/bbeamer41/crossbeam/internal/identity"
	"github.com/bbeamer41/crossbeam/internal/link"
	"github.com/bbeamer41/crossbeam/internal/meshcore"
	"github.com/bbeamer41/crossbeam/internal/page"
	"github.com/bbeamer41/crossbeam/internal/radio"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
	"golang.org/x/term"
)

const defaultState = "crossbeam-state"

func cmdServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	listen := fs.String("listen", "", "address for this start only; a public address still requires admin.public")
	linkFlag := fs.String("link", "", "AX/UDP address for this start only; does not change the saved setting")
	peersFlag := fs.String("peers", "", "peer list for this start only; does not change the saved setting")
	kissFlag := fs.String("kiss", "", "KISS TNC address for this start only; does not change the saved setting")
	telnetFlag := fs.String("telnet", "", "telnet address for this start only; does not change the saved setting")
	telnetPeersFlag := fs.String("telnet-peers", "", "telnet peer list for this start only; does not change the saved setting")
	fbbFlag := fs.String("fbb", "", "FBB TCP address for this start only; does not change the saved setting")
	fbbPeersFlag := fs.String("fbb-peers", "", "FBB TCP peer list for this start only; does not change the saved setting")
	socket := fs.String("socket", "", "unix socket path")
	modeText := fs.String("socket-mode", "0600", "0600 or 0660")
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "crossbeam: serve does not take arguments")
		return 2
	}
	mode, err := admin.ParseSocketMode(*modeText)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 2
	}
	st, err := store.Open(*state)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	defer st.Close()
	sock := *socket
	if sock == "" {
		sock = filepath.Join(st.Dir(), "crossbeam.sock")
	}
	if mode == 0o660 {
		parent, err := filepath.Abs(filepath.Dir(sock))
		if err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		if parent == st.Dir() {
			fmt.Fprintln(stderr, "crossbeam: socket mode 0660 needs a socket outside the state directory")
			return 2
		}
	}
	*socket = sock
	has, err := st.HasPassword(ctx)
	if err != nil {
		return serveFailed(ctx, stderr, err)
	}
	tuner := radio.New()
	defer tuner.Close()
	running, err := admin.Start(ctx, st, admin.Config{
		Listen:     *listen,
		SocketPath: *socket,
		SocketMode: mode,
		Radio:      tuner,
	})
	if err != nil {
		return serveFailed(ctx, stderr, err)
	}
	assistant := ai.New(st.Settings, st.Dir())
	// One FCC client serves the radio advisory and the identity tag, so
	// both share one copy of the weekly file.
	license := fcc.New()
	ids := identity.New(st, license.Active)
	if approved, blocked, err := ids.ImportLegacy(ctx, st.Dir()); err != nil {
		fmt.Fprintf(stderr, "crossbeam: ai sender import: %s\n", err)
	} else if approved+blocked > 0 {
		fmt.Fprintf(stdout, "identity import: %d approved sender(s) in grace, %d blocked\n", approved, blocked)
	}
	wireIdentity(assistant, ids, st, func(ctx context.Context) string { return stationName(ctx, st) })
	var (
		linkMu    sync.Mutex
		node      *link.Node
		linkReady bool
	)
	defer func() {
		linkMu.Lock()
		n := node
		node = nil
		linkMu.Unlock()
		if n != nil {
			n.Close()
		}
	}()
	running.SetDial(func(ctx context.Context, addr string) error {
		linkMu.Lock()
		defer linkMu.Unlock()
		if !linkReady {
			return errors.New("Crossbeam is still starting. Confirm this step again in a moment.")
		}
		if node == nil {
			started, err := startLink(ctx, st, assistant, ids, license, running.SocketPath, mode, fs, *linkFlag, *peersFlag, *kissFlag, *telnetFlag, *telnetPeersFlag, *fbbFlag, *fbbPeersFlag, running.RecordLink)
			if err != nil {
				return err
			}
			if started == nil {
				return errors.New("Save the callsign, then confirm this step again.")
			}
			node = started
		}
		if err := node.SetKiss(addr); err != nil {
			return err
		}
		running.RecordKiss(addr)
		return nil
	})
	running.SetRadioCall(func(ctx context.Context, call, via string) (io.ReadWriteCloser, error) {
		linkMu.Lock()
		n := node
		ready := linkReady
		linkMu.Unlock()
		if !ready || n == nil {
			return nil, errors.New("radio is off")
		}
		return n.DialRadio(ctx, call, via)
	})
	running.SetSessions(func() []link.Presence {
		linkMu.Lock()
		n := node
		linkMu.Unlock()
		if n == nil {
			return nil
		}
		return n.Sessions()
	})
	started, err := startLink(ctx, st, assistant, ids, license, running.SocketPath, mode, fs, *linkFlag, *peersFlag, *kissFlag, *telnetFlag, *telnetPeersFlag, *fbbFlag, *fbbPeersFlag, running.RecordLink)
	linkMu.Lock()
	node = started
	linkReady = true
	currentNode := node
	linkMu.Unlock()
	if err != nil {
		running.Close()
		return serveFailed(ctx, stderr, err)
	}
	fmt.Fprintf(stdout, "crossbeam %s\n%s\nunix socket %s\ncertificate sha256 %s\n", version, running.URL, running.SocketPath, running.CertSHA256)
	if !has {
		fmt.Fprintln(stdout, "sysop password is not set. Open the panel and set it there.")
		if code := running.SetupCode(ctx); code != "" {
			fmt.Fprintf(stdout, "setup code %s (needed only when the first page is opened from another computer)\n", code)
		}
	}
	if currentNode != nil {
		if addr := currentNode.LocalAddr(); addr != nil {
			fmt.Fprintf(stdout, "ax/udp %s\n", addr)
		}
		if currentNode.Kiss() != "" {
			fmt.Fprintf(stdout, "kiss %s\n", currentNode.Kiss())
		}
		if addr := currentNode.Telnet(); addr != "" {
			fmt.Fprintf(stdout, "telnet %s\n", addr)
		}
		if addr := currentNode.FBB(); addr != "" {
			fmt.Fprintf(stdout, "fbb %s\n", addr)
		}
		fmt.Fprintf(stdout, "terminal socket %s\n", currentNode.Terminal())
	}
	current, err := st.Settings(ctx)
	if err != nil {
		running.Close()
		return serveFailed(ctx, stderr, err)
	}
	if currentNode == nil && strings.TrimSpace(current[settings.KeyCallsign]) == "" && packetPortsConfigured(current) {
		fmt.Fprintln(stdout, "telnet and forwarding wait until the callsign is saved")
	}
	if err := tuner.Sync(ctx, current); err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
	} else if note, ok := tuner.Status(); ok && note != "" {
		fmt.Fprintf(stdout, "radio %s\n", note)
	}
	if current[settings.KeyAIEnabled] == "true" {
		fmt.Fprintf(stdout, "ai assistant on, model %s\n", current[settings.KeyAIModel])
	}
	if warn := ai.URLWarning(current[settings.KeyAIURL], nil); warn != "" {
		fmt.Fprintf(stdout, "ai warning: %s\n", warn)
	}
	// The LXMF bridge socket is always open, beside the admin socket and
	// with its mode. ai.reticulum decides on each message whether it is
	// answered, so the panel switch works without a restart.
	bridgePath := filepath.Join(filepath.Dir(running.SocketPath), ai.SocketName)
	if ln, err := ai.ListenBridge(bridgePath, mode); err != nil {
		fmt.Fprintf(stderr, "crossbeam: ai bridge socket: %s\n", err)
	} else {
		bridgeCtx, bridgeCancel := context.WithCancel(ctx)
		bridgeDone := make(chan struct{})
		go func() {
			defer close(bridgeDone)
			assistant.ServeBridge(bridgeCtx, ln)
		}()
		defer func() {
			bridgeCancel()
			<-bridgeDone
			_ = os.Remove(bridgePath)
		}()
		fmt.Fprintf(stdout, "ai bridge socket %s\n", bridgePath)
	}
	running.RecordMesh(current)
	if device := strings.TrimSpace(current[settings.KeyMesh]); device != "" {
		name := stationName(ctx, st)
		meshCtx, meshCancel := context.WithCancel(ctx)
		meshDone := make(chan struct{})
		go func() {
			defer close(meshDone)
			meshcore.RunWith(meshCtx, device, st, name, assistant, ids)
		}()
		defer func() {
			meshCancel()
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-meshDone:
			case <-timer.C:
			}
		}()
		fmt.Fprintf(stdout, "meshcore on\n")
	}
	err = waitServe(ctx, running)
	if err != nil {
		return serveFailed(ctx, stderr, err)
	}
	return 0
}

// serveFailed reports a serve error. A stop that arrives while serve is
// still starting cancels whatever step is running, and that step's error
// is the stop, not a failure, so serve exits 0 as it does once running.
func serveFailed(ctx context.Context, stderr io.Writer, err error) int {
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return 0
	}
	fmt.Fprintf(stderr, "crossbeam: %s\n", err)
	return 1
}

func packetPortsConfigured(current map[string]string) bool {
	for _, key := range []string{settings.KeyLinkListen, settings.KeyKiss, settings.KeyTelnetListen, settings.KeyFBBListen} {
		if strings.TrimSpace(current[key]) != "" {
			return true
		}
	}
	return false
}

// stationName is the name on the MeshCore and Reticulum prompt.
func stationName(ctx context.Context, st *store.Store) string {
	current, err := st.Settings(ctx)
	if err != nil {
		return "BBS"
	}
	name := strings.TrimSpace(current[settings.KeyCallsign])
	if name == "" {
		name = strings.TrimSpace(current[settings.KeyName])
	}
	if name == "" {
		name = "BBS"
	}
	return name
}

func startLink(ctx context.Context, st *store.Store, assistant *ai.Service, ids *identity.Service, fccClient *fcc.Client, socketPath string, mode os.FileMode, fs *flag.FlagSet, linkFlag, peersFlag, kissFlag, telnetFlag, telnetPeersFlag, fbbFlag, fbbPeersFlag string, record ...func(map[string]string)) (_ *link.Node, startErr error) {
	current, err := st.Settings(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if startErr == nil {
			for _, fn := range record {
				fn(current)
			}
		}
	}()
	linkText := current[settings.KeyLinkListen]
	peersText := current[settings.KeyLinkPeers]
	kissText := current[settings.KeyKiss]
	telnetText := current[settings.KeyTelnetListen]
	telnetPeers := current[settings.KeyTelnetPeers]
	fbbText := current[settings.KeyFBBListen]
	fbbPeers := current[settings.KeyFBBPeers]
	allowZero := false
	telnetZero := false
	fbbZero := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "link":
			linkText = linkFlag
			allowZero = true
		case "peers":
			peersText = peersFlag
		case "kiss":
			kissText = kissFlag
		case "telnet":
			telnetText = telnetFlag
			telnetZero = true
		case "telnet-peers":
			telnetPeers = telnetPeersFlag
		case "fbb":
			fbbText = fbbFlag
			fbbZero = true
		case "fbb-peers":
			fbbPeers = fbbPeersFlag
		}
	})
	if strings.TrimSpace(linkText) == "" && strings.TrimSpace(kissText) == "" &&
		strings.TrimSpace(telnetText) == "" && strings.TrimSpace(fbbText) == "" &&
		strings.TrimSpace(telnetPeers) == "" && strings.TrimSpace(fbbPeers) == "" {
		return nil, nil
	}
	bind := ""
	if strings.TrimSpace(linkText) != "" {
		bind, err = settings.ResolveLink(linkText, nil, allowZero)
		if err != nil {
			return nil, err
		}
	}
	kissAddr := ""
	if strings.TrimSpace(kissText) != "" {
		kissAddr, err = settings.ResolveKiss(kissText, nil)
		if err != nil {
			return nil, err
		}
	}
	telnetAddr := ""
	if strings.TrimSpace(telnetText) != "" {
		telnetAddr, err = settings.ResolveListen(settings.KeyTelnetListen, telnetText, nil, telnetZero)
		if err != nil {
			return nil, err
		}
	}
	fbbAddr := ""
	if strings.TrimSpace(fbbText) != "" {
		fbbAddr, err = settings.ResolveListen(settings.KeyFBBListen, fbbText, nil, fbbZero)
		if err != nil {
			return nil, err
		}
	}
	call, err := ax25.Parse(current[settings.KeyCallsign])
	if err != nil {
		if strings.TrimSpace(current[settings.KeyCallsign]) == "" {
			return nil, nil
		}
		switch {
		case strings.TrimSpace(linkText) != "":
			return nil, errors.New("station.callsign must be an AX.25 callsign when the link is on")
		case strings.TrimSpace(kissText) != "":
			return nil, errors.New("station.callsign must be an AX.25 callsign when the radio is on")
		case strings.TrimSpace(telnetText) != "" || strings.TrimSpace(telnetPeers) != "":
			return nil, errors.New("station.callsign must be an AX.25 callsign when telnet is on")
		default:
			return nil, errors.New("station.callsign must be an AX.25 callsign when FBB TCP is on")
		}
	}
	var license func(context.Context, string) (bool, error)
	if kissAddr != "" {
		license = fccClient.Active
	}
	return link.Listen(link.Config{
		Bind:         bind,
		Kiss:         kissAddr,
		Telnet:       telnetAddr,
		TelnetPeers:  telnetPeers,
		FBB:          fbbAddr,
		Store:        st,
		FBBPeers:     fbbPeers,
		License:      license,
		Local:        call,
		Peers:        peersText,
		TerminalPath: filepath.Join(filepath.Dir(socketPath), "terminal.sock"),
		TerminalMode: mode,
		Handler:      bulletin.AnswerWith(st, call, assistant, ids.IssueChallenge),
		ForwardReady: func(ctx context.Context) error {
			return bulletin.Check(ctx, st, call)
		},
		Forward: func(ctx context.Context, stream io.ReadWriteCloser) (string, error) {
			res, err := bulletin.Forward(ctx, st, call, stream)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("sent %d received %d", res.Sent, res.Received), nil
		},
	})
}

func cmdConnect(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("connect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	socket := fs.String("socket", "", "terminal socket path")
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam connect CALL [--state DIR | --socket PATH]")
		return 2
	}
	if _, err := ax25.Parse(fs.Arg(0)); err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 2
	}
	path := *socket
	if path == "" {
		path = filepath.Join(*state, "terminal.sock")
	}
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		fmt.Fprintln(stderr, "crossbeam:", terminalMessage(err))
		return 1
	}
	defer conn.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-stop:
		}
	}()
	if _, err := fmt.Fprintf(conn, "CONNECT %s\n", fs.Arg(0)); err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	_ = conn.SetDeadline(time.Now().Add(connectReplyWait))
	reply, err := readConnLine(conn)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", connectReadErr(err))
		return 1
	}
	_ = conn.SetDeadline(time.Time{})
	if strings.HasPrefix(reply, "ERR ") {
		fmt.Fprintf(stderr, "crossbeam: %s\n", reply[4:])
		return 1
	}
	if reply != "OK" {
		fmt.Fprintln(stderr, "crossbeam: the link did not accept the connection")
		return 1
	}
	if file, ok := stdin.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		return connectTerminal(file, conn, stdout, stderr)
	}
	go func() {
		_, _ = io.Copy(conn, stdin)
		if unixConn, ok := conn.(*net.UnixConn); ok {
			_ = unixConn.CloseWrite()
		}
	}()
	if _, err := io.Copy(stdout, conn); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF) {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	return 0
}

func cmdBulletin(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "send" {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam bulletin send CALL [--state DIR | --socket PATH]")
		if len(args) == 1 && isHelp(args[0]) {
			return 0
		}
		return 2
	}
	fs := flag.NewFlagSet("bulletin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	socket := fs.String("socket", "", "terminal socket path")
	if err := parseArgs(fs, args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam bulletin send CALL [--state DIR | --socket PATH]")
		return 2
	}
	if _, err := ax25.Parse(fs.Arg(0)); err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 2
	}
	path := *socket
	if path == "" {
		path = filepath.Join(*state, "terminal.sock")
	}
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		fmt.Fprintln(stderr, "crossbeam:", terminalMessage(err))
		return 1
	}
	defer conn.Close()
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-stop:
		}
	}()
	if _, err := fmt.Fprintf(conn, "FORWARD %s\n", fs.Arg(0)); err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	// The reply arrives when the exchange finishes. A read deadline
	// would close this socket and abort a slow forward. Stopping the
	// command is what releases the callsign.
	_ = conn.SetDeadline(time.Time{})
	reply, err := readConnLine(conn)
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "crossbeam: forward stopped")
			return 1
		}
		fmt.Fprintln(stderr, "crossbeam: the AX/UDP link is not running")
		return 1
	}
	if strings.HasPrefix(reply, "ERR ") {
		fmt.Fprintf(stderr, "crossbeam: %s\n", reply[4:])
		return 1
	}
	if !strings.HasPrefix(reply, "OK ") {
		fmt.Fprintln(stderr, "crossbeam: the link did not accept the forward")
		return 1
	}
	fmt.Fprintln(stdout, reply[3:])
	return 0
}

func connectTerminal(in *os.File, conn net.Conn, stdout, stderr io.Writer) int {
	old, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	defer term.Restore(int(in.Fd()), old)
	done := make(chan struct{})
	go func() {
		one := []byte{0}
		var last byte
		for {
			if _, err := conn.Read(one); err != nil {
				close(done)
				return
			}
			switch one[0] {
			case '\r':
				_, _ = stdout.Write([]byte("\r\n"))
			case '\n':
				if last != '\r' {
					_, _ = stdout.Write([]byte("\r\n"))
				}
			default:
				_, _ = stdout.Write(one)
			}
			last = one[0]
		}
	}()
	one := []byte{0}
	var line []byte
	for {
		if _, err := in.Read(one); err != nil {
			break
		}
		switch one[0] {
		case 3, 4:
			return 0
		case '\r', '\n':
			_, _ = stdout.Write([]byte("\r\n"))
			line = append(line, '\r')
			if _, err := conn.Write(line); err != nil {
				return 1
			}
			line = line[:0]
		case 8, 127:
			if len(line) > 0 {
				line = line[:len(line)-1]
				_, _ = stdout.Write([]byte("\b \b"))
			}
		default:
			if one[0] >= 32 && one[0] < 127 && len(line) < 236 {
				line = append(line, one[0])
				_, _ = stdout.Write(one)
			}
		}
	}
	<-done
	return 0
}

// connectReplyWait is a routed dial at the default timers, plus a margin.
// A direct dial is T1*(N2+2). A NET/ROM connect is allowed three of those.
const connectReplyWait = ax25.DefaultT1*time.Duration(ax25.DefaultN2+2)*3 + 15*time.Second

func connectReadErr(err error) string {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return "the connection timed out"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "the connection timed out"
	}
	return "the link dropped the reply"
}

func readConnLine(conn net.Conn) (string, error) {
	var b []byte
	one := []byte{0}
	for {
		if _, err := conn.Read(one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(b), nil
		}
		if one[0] == '\r' {
			continue
		}
		if len(b) >= 200 {
			return "", errors.New("reply is too long")
		}
		b = append(b, one[0])
	}
}

func waitServe(ctx context.Context, running *admin.Running) error {
	done := make(chan error, 1)
	go func() { done <- running.Wait() }()
	select {
	case <-ctx.Done():
		running.Close()
		return <-done
	case err := <-done:
		running.Close()
		return err
	}
}

func cmdSysop(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "password" || (len(args) > 1 && isHelp(args[1])) {
		if len(args) == 1 && isHelp(args[0]) {
			fmt.Fprintln(stderr, "crossbeam: usage: crossbeam sysop password [--state DIR]")
			return 0
		}
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam sysop password [--state DIR]")
		return 2
	}
	fs := flag.NewFlagSet("sysop", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	if err := parseArgs(fs, args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam sysop password [--state DIR]")
		return 2
	}
	password, err := readPassword(stdin, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	st, err := store.Open(*state)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	defer st.Close()
	if err := st.SetPassword(ctx, password); err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Sysop password saved.")
	return 0
}

func readPassword(stdin io.Reader, stderr io.Writer) (string, error) {
	first, err := readPasswordLine(stdin, stderr, "Sysop password: ")
	if err != nil {
		return "", err
	}
	second, err := readPasswordLine(stdin, stderr, "Repeat sysop password: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New(store.PasswordMatchRule())
	}
	return first, nil
}

func readPasswordLine(stdin io.Reader, stderr io.Writer, prompt string) (string, error) {
	fmt.Fprint(stderr, prompt)
	if file, ok := stdin.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		password, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		if len(password) > 256 {
			return "", errors.New("password is too long")
		}
		return trimCRLF(string(password)), nil
	}
	var buf []byte
	one := []byte{0}
	for {
		n, err := stdin.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			buf = append(buf, one[0])
			if len(buf) > 256 {
				return "", errors.New("password is too long")
			}
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", err
		}
	}
	return trimCRLF(string(buf)), nil
}

func trimCRLF(value string) string {
	for len(value) > 0 {
		last := value[len(value)-1]
		if last != '\n' && last != '\r' {
			break
		}
		value = value[:len(value)-1]
	}
	return value
}

func cmdSettings(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	sub, rest := splitSub(args)
	fs := flag.NewFlagSet("settings", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	socket := fs.String("socket", "", "unix socket path")
	if err := parseArgs(fs, rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	switch sub {
	case "":
		if fs.NArg() != 0 {
			fmt.Fprintln(stderr, "crossbeam: usage: crossbeam settings [--state DIR | --socket PATH]")
			return 2
		}
	case "get":
		if fs.NArg() != 1 {
			fmt.Fprintln(stderr, "crossbeam: usage: crossbeam settings get KEY [--state DIR | --socket PATH]")
			return 2
		}
	case "set":
		if fs.NArg() != 2 {
			fmt.Fprintln(stderr, "crossbeam: usage: crossbeam settings set KEY VALUE [--state DIR | --socket PATH]")
			return 2
		}
	default:
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam settings [get KEY | set KEY VALUE]")
		return 2
	}
	back, code := openBackend(fs, *state, *socket, stderr, sub == "set")
	if code != 0 {
		return code
	}
	defer back.close()
	switch sub {
	case "":
		current, err := back.settings(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		for _, field := range settings.Schema {
			fmt.Fprintf(stdout, "%s=%s\n", field.Key, current[field.Key])
		}
		return 0
	case "get":
		key := fs.Arg(0)
		if _, ok := settings.ByKey(key); !ok {
			fmt.Fprintf(stderr, "crossbeam: unknown setting %q\n", key)
			return 1
		}
		current, err := back.settings(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		fmt.Fprintln(stdout, current[key])
		return 0
	case "set":
		if _, err := back.apply(ctx, map[string]string{fs.Arg(0): fs.Arg(1)}); err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		return 0
	default:
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam settings [get KEY | set KEY VALUE]")
		return 2
	}
}

func cmdStatus(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	socket := fs.String("socket", "", "unix socket path")
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "crossbeam: status does not take arguments")
		return 2
	}
	back, code := openBackend(fs, *state, *socket, stderr, false)
	if code != 0 {
		return code
	}
	defer back.close()
	if back.client != nil {
		res, err := back.do(ctx, http.MethodGet, "/api/status", nil)
		if err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			fmt.Fprintf(stderr, "crossbeam: %s\n", httpErr(res))
			return 1
		}
		var body struct {
			Version string `json:"version"`
			Listen  string `json:"listen"`
			Public  bool   `json:"public"`
			URL     string `json:"url"`
			Cert    string `json:"cert_sha256"`
			Setup   string `json:"setup_code"`
		}
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "crossbeam %s\nlisten: %s\npublic: %t\nurl: %s\ncertificate sha256: %s\n", body.Version, body.Listen, body.Public, body.URL, body.Cert)
		if body.Setup != "" {
			fmt.Fprintf(stdout, "setup code: %s (needed only when the first page is opened from another computer)\n", body.Setup)
		}
		return 0
	}
	current, err := back.st.Settings(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	listen := current[settings.KeyListen]
	if listen == "" {
		listen = "(chosen at start)"
	}
	sha := "(none)"
	if fp, err := admin.Fingerprint(back.state); err == nil {
		sha = fp
	}
	fmt.Fprintf(stdout, "crossbeam %s\nlisten: %s\npublic: %s\nurl: (running process)\ncertificate sha256: %s\n", version, listen, current[settings.KeyPublic], sha)
	return 0
}

func cmdArticle(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam article preview|save|list|delete")
		return 2
	}
	switch args[0] {
	case "preview":
		return cmdPreview(args[1:], stdout, stderr)
	case "save":
		return cmdSave(ctx, args[1:], stdout, stderr)
	case "list":
		return cmdList(ctx, args[1:], stdout, stderr)
	case "delete":
		return cmdDelete(ctx, args[1:], stdout, stderr)
	default:
		return unknown(append([]string{"article"}, args...), stderr)
	}
}

func cmdDelete(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam article delete ROW [--state DIR]")
		return 2
	}
	row, err := strconv.ParseInt(fs.Arg(0), 10, 64)
	if err != nil || row <= 0 {
		fmt.Fprintln(stderr, "crossbeam: article row must be a positive integer")
		return 2
	}
	st, err := store.Open(*state)
	if err != nil {
		fmt.Fprintln(stderr, "crossbeam: the article could not be deleted")
		return 1
	}
	defer st.Close()
	if err := st.DeleteArticle(ctx, row); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fmt.Fprintln(stderr, "crossbeam: article not found")
			return 1
		}
		fmt.Fprintln(stderr, "crossbeam: the article could not be deleted")
		return 1
	}
	fmt.Fprintf(stdout, "deleted %d\n", row)
	return 0
}

func cmdPage(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam page publish|ingest")
		return 2
	}
	switch args[0] {
	case "publish":
		return cmdPageRun(ctx, args[1:], stdout, stderr, true)
	case "ingest":
		return cmdPageRun(ctx, args[1:], stdout, stderr, false)
	default:
		return unknown(append([]string{"page"}, args...), stderr)
	}
}

func cmdPageRun(ctx context.Context, args []string, stdout, stderr io.Writer, publish bool) int {
	name := "ingest"
	verb := "imported"
	if publish {
		name = "publish"
		verb = "published"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "crossbeam: usage: crossbeam page %s [--state DIR]\n", name)
		return 2
	}
	st, err := store.OpenExisting(*state)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", pageOpenMessage(err, verb))
		return 1
	}
	defer st.Close()
	current, err := st.Settings(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: the pages could not be %s\n", verb)
		return 1
	}
	var n, failed int
	if publish {
		n, failed, err = page.Publish(ctx, st, current[settings.KeyPages])
	} else {
		n, failed, err = page.Ingest(ctx, st, current[settings.KeyPages])
	}
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", pageMessage(err, verb))
		return 1
	}
	if publish {
		fmt.Fprintf(stdout, "wrote %d\n", n)
	} else {
		fmt.Fprintf(stdout, "read %d\n", n)
	}
	if failed > 0 {
		action := "imported"
		if publish {
			action = "written"
		}
		fmt.Fprintf(stderr, "crossbeam: %d pages could not be %s\n", failed, action)
		return 1
	}
	return 0
}

func pageOpenMessage(err error, verb string) string {
	if errors.Is(err, store.ErrNoState) || errors.Is(err, store.ErrNoDatabase) {
		return err.Error()
	}
	return "the pages could not be " + verb
}

func pageMessage(err error, verb string) string {
	if errors.Is(err, page.ErrPagesOff) || errors.Is(err, page.ErrPagesUnavailable) {
		return err.Error()
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err.Error()
	}
	msg := err.Error()
	if msg == "" || len(msg) > 120 || strings.ContainsAny(msg, "\r\n/\\") {
		return "the pages could not be " + verb
	}
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "sqlite") || strings.Contains(lower, ".db") {
		return "the pages could not be " + verb
	}
	return msg
}

type articleFlags struct {
	title    *string
	author   *string
	id       *string
	created  *string
	body     *string
	bodyFile *string
	state    *string
	socket   *string
	fs       *flag.FlagSet
}

func newArticleFlags(name string, withStore bool, stderr io.Writer) *articleFlags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := &articleFlags{
		title:    fs.String("title", "", "article title"),
		author:   fs.String("author", "", "article author"),
		id:       fs.String("id", "", "bulletin id"),
		created:  fs.String("created", "", "RFC3339 time"),
		body:     fs.String("body", "", "article body"),
		bodyFile: fs.String("body-file", "", "file to use as the body"),
		fs:       fs,
	}
	if withStore {
		out.state = fs.String("state", defaultState, "state directory")
		out.socket = fs.String("socket", "", "unix socket path")
	}
	return out
}

func (a *articleFlags) text(stderr io.Writer) (string, int) {
	if *a.body != "" && *a.bodyFile != "" {
		fmt.Fprintln(stderr, "crossbeam: use either --body or --body-file")
		return "", 2
	}
	if *a.bodyFile == "" {
		return *a.body, 0
	}
	file, err := os.Open(*a.bodyFile)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return "", 1
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, article.MaxBodyBytes+1))
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return "", 1
	}
	return string(raw), 0
}

func cmdPreview(args []string, stdout, stderr io.Writer) int {
	flags := newArticleFlags("preview", false, stderr)
	if err := parseArgs(flags.fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.fs.NArg() != 0 {
		fmt.Fprintln(stderr, "crossbeam: article preview does not take arguments")
		return 2
	}
	body, code := flags.text(stderr)
	if code != 0 {
		return code
	}
	created, err := store.ParseCreated(*flags.created, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	item := article.Article{ID: *flags.id, Title: *flags.title, Author: *flags.author, Created: created, Body: body}
	packet, err := item.RenderPacket()
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	micron, err := item.RenderMicron()
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "--- packet ---\n%s--- micron ---\n%s", packet, micron)
	return 0
}

func cmdSave(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := newArticleFlags("save", true, stderr)
	if err := parseArgs(flags.fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.fs.NArg() != 0 {
		fmt.Fprintln(stderr, "crossbeam: article save does not take arguments")
		return 2
	}
	body, code := flags.text(stderr)
	if code != 0 {
		return code
	}
	back, code := openBackend(flags.fs, *flags.state, *flags.socket, stderr, true)
	if code != 0 {
		return code
	}
	defer back.close()
	in := store.ArticleIn{
		ID: *flags.id, Title: *flags.title, Author: *flags.author,
		Created: *flags.created, Body: body, Now: time.Now(),
	}
	rowID, err := back.save(ctx, in)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "saved %d\n", rowID)
	return 0
}

func cmdList(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	socket := fs.String("socket", "", "unix socket path")
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "crossbeam: article list does not take arguments")
		return 2
	}
	back, code := openBackend(fs, *state, *socket, stderr, false)
	if code != 0 {
		return code
	}
	defer back.close()
	rows, err := back.list(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	for _, row := range rows {
		fmt.Fprintf(stdout, "%d\t%s\t%s\t%s\n", row.RowID, row.Created, row.Author, row.Title)
	}
	return 0
}

func splitSub(args []string) (string, []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", args
	}
	return args[0], args[1:]
}

type backend struct {
	state  string
	st     *store.Store
	client *http.Client
}

func (b *backend) close() {
	if b != nil && b.st != nil {
		b.st.Close()
	}
}

func openBackend(fs *flag.FlagSet, state, socket string, stderr io.Writer, create bool) (*backend, int) {
	stateSet, socketSet := false, false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "state":
			stateSet = true
		case "socket":
			socketSet = true
		}
	})
	if socketSet {
		if socket == "" {
			socket = filepath.Join(state, "crossbeam.sock")
		}
		if err := dialSocket(socket); err != nil {
			fmt.Fprintln(stderr, "crossbeam:", socketMessage(err))
			return nil, 1
		}
		return &backend{state: state, client: socketClient(socket)}, 0
	}
	if !stateSet {
		path := filepath.Join(state, "crossbeam.sock")
		err := dialSocket(path)
		if err == nil {
			return &backend{state: state, client: socketClient(path)}, 0
		}
		if !socketMissing(err) {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return nil, 1
		}
	}
	var st *store.Store
	var err error
	if create {
		st, err = store.Open(state)
	} else {
		st, err = store.OpenExisting(state)
	}
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return nil, 1
	}
	return &backend{state: state, st: st}, 0
}

func dialSocket(path string) error {
	conn, err := net.DialTimeout("unix", path, 200*time.Millisecond)
	if err != nil {
		return err
	}
	conn.Close()
	return nil
}

func terminalMessage(err error) string {
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
		return "permission denied"
	}
	return "the AX/UDP link is not running"
}

func socketMessage(err error) string {
	if socketMissing(err) {
		return "socket is not running"
	}
	if err == nil {
		return "socket is not running"
	}
	return err.Error()
}

func socketMissing(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}

func parseArgs(fs *flag.FlagSet, args []string) error {
	return fs.Parse(flagsFirst(fs, args))
}

// flagsFirst moves flags in front of positional arguments so a documented
// command such as `settings set KEY VALUE --state DIR` parses.
func flagsFirst(fs *flag.FlagSet, args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		name, attached, ok := flagName(arg)
		if !ok {
			pos = append(pos, arg)
			continue
		}
		flags = append(flags, arg)
		if attached || name == "h" || name == "help" {
			continue
		}
		f := fs.Lookup(name)
		if f != nil && !takesValue(f) {
			continue
		}
		if i+1 >= len(args) {
			continue
		}
		if f == nil && isFlagArg(args[i+1]) {
			continue
		}
		i++
		flags = append(flags, args[i])
	}
	return append(flags, pos...)
}

func flagName(arg string) (string, bool, bool) {
	if len(arg) < 2 || arg[0] != '-' {
		return "", false, false
	}
	raw := strings.TrimLeft(arg, "-")
	if raw == "" {
		return "", false, false
	}
	name, _, attached := strings.Cut(raw, "=")
	if name == "" {
		return "", false, false
	}
	return name, attached, true
}

func isFlagArg(arg string) bool {
	return len(arg) > 1 && arg[0] == '-'
}

func takesValue(f *flag.Flag) bool {
	type boolFlag interface{ IsBoolFlag() bool }
	bf, ok := f.Value.(boolFlag)
	return !ok || !bf.IsBoolFlag()
}

func socketClient(path string) *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, "unix", path)
			},
		},
	}
}

func (b *backend) settings(ctx context.Context) (map[string]string, error) {
	if b.st != nil {
		return b.st.Settings(ctx)
	}
	res, err := b.do(ctx, http.MethodGet, "/api/settings", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, httpErr(res)
	}
	var out map[string]string
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (b *backend) apply(ctx context.Context, patch map[string]string) (map[string]string, error) {
	if b.st != nil {
		return b.st.Apply(ctx, patch)
	}
	res, err := b.do(ctx, http.MethodPut, "/api/settings", patch)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, httpErr(res)
	}
	var out map[string]string
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

type listedArticle struct {
	RowID   int64
	Title   string
	Author  string
	Created string
}

func (b *backend) save(ctx context.Context, in store.ArticleIn) (int64, error) {
	if b.st != nil {
		saved, err := b.st.SaveArticle(ctx, in)
		if err != nil {
			return 0, err
		}
		return saved.RowID, nil
	}
	res, err := b.do(ctx, http.MethodPost, "/api/articles", map[string]string{
		"id": in.ID, "title": in.Title, "author": in.Author, "created": in.Created, "body": in.Body,
	})
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, httpErr(res)
	}
	var body struct {
		RowID int64 `json:"row_id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return 0, err
	}
	return body.RowID, nil
}

func (b *backend) list(ctx context.Context) ([]listedArticle, error) {
	if b.st != nil {
		rows, err := b.st.ListArticles(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]listedArticle, 0, len(rows))
		for _, row := range rows {
			out = append(out, listedArticle{
				RowID: row.RowID, Title: row.Article.Title, Author: row.Article.Author,
				Created: row.Article.Created.Format(time.RFC3339),
			})
		}
		return out, nil
	}
	res, err := b.do(ctx, http.MethodGet, "/api/articles", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, httpErr(res)
	}
	var body struct {
		Articles []struct {
			RowID   int64  `json:"row_id"`
			Title   string `json:"title"`
			Author  string `json:"author"`
			Created string `json:"created"`
		} `json:"articles"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]listedArticle, 0, len(body.Articles))
	for _, row := range body.Articles {
		out = append(out, listedArticle{RowID: row.RowID, Title: row.Title, Author: row.Author, Created: row.Created})
	}
	return out, nil
}

func (b *backend) do(ctx context.Context, method, path string, payload any) (*http.Response, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://crossbeam"+path, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("X-Crossbeam-Request", "1")
	}
	return b.client.Do(req)
}

func httpErr(res *http.Response) error {
	var body struct {
		Error string `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
	_ = json.Unmarshal(raw, &body)
	if body.Error == "" {
		return fmt.Errorf("the panel returned %s", res.Status)
	}
	return errors.New(body.Error)
}
