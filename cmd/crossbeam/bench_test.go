// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build bench

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestBenchNoRadio runs two real Crossbeam stations connected through two real
// Dire Wolf 1200-baud AFSK modems linked via an isolated PulseAudio daemon with
// two null sinks (no RF, no kernel loopback module).
//
// Run with:
//
//	go test -v -tags=bench -timeout=2m -run TestBenchNoRadio ./cmd/crossbeam
func TestBenchNoRadio(t *testing.T) {
	for _, bin := range []string{"direwolf", "pulseaudio", "pactl"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Fatalf("required tool %q not found in PATH (install direwolf pulseaudio pulseaudio-utils libasound2-plugins): %v", bin, err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "crossbeam")
	build := exec.CommandContext(ctx, "go", "build", "-o", binPath, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build crossbeam failed: %v\n%s", err, out)
	}

	kissA := freeTCPPort(t)
	kissB := freeTCPPort(t)
	httpA := freeTCPPort(t)
	httpB := freeTCPPort(t)
	fbbA := freeTCPPort(t)
	fbbB := freeTCPPort(t)

	// Isolated PulseAudio environment so host audio is untouched.
	runDir := filepath.Join(tmp, "run")
	pulseDir := filepath.Join(runDir, "pulse")
	if err := os.MkdirAll(pulseDir, 0o700); err != nil {
		t.Fatal(err)
	}
	pulseSock := filepath.Join(pulseDir, "native")
	baseEnv := filteredEnv("PULSE_SERVER", "PULSE_COOKIE", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS", "XDG_RUNTIME_DIR", "PULSE_RUNTIME_PATH")
	baseEnv = append(baseEnv,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent",
		"XDG_RUNTIME_DIR="+runDir,
		"PULSE_RUNTIME_PATH="+pulseDir,
		"PULSE_SERVER=unix:"+pulseSock,
	)

	paLog := filepath.Join(tmp, "pa.log")
	startDaemon(t, ctx, paLog, baseEnv, "pulseaudio",
		"--daemonize=no",
		"--exit-idle-time=-1",
		"--disallow-exit",
		"--disallow-module-loading=no",
		"--use-pid-file=no",
		"--load=module-native-protocol-unix socket="+pulseSock+" auth-anonymous=1",
		"--load=module-null-sink sink_name=dw_a_tx rate=44100 channels=1 format=s16le",
		"--load=module-null-sink sink_name=dw_b_tx rate=44100 channels=1 format=s16le",
		"-n",
	)

	waitUntil(t, 5*time.Second, "pulseaudio ready", func() bool {
		c := exec.CommandContext(ctx, "pactl", "info")
		c.Env = baseEnv
		return c.Run() == nil
	}, paLog)

	for _, sink := range []string{"dw_a_tx", "dw_b_tx"} {
		c := exec.CommandContext(ctx, "pactl", "set-sink-volume", sink, "65%")
		c.Env = baseEnv
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("pactl set-sink-volume %s failed: %v\n%s", sink, err, out)
		}
	}

	dwConf := func(call string, kissPort int) string {
		return fmt.Sprintf("ADEVICE pulse\nARATE 44100\nACHANNELS 1\nAGWPORT 0\nKISSPORT 0\nKISSPORT %d\nCHANNEL 0\nMYCALL %s\nMODEM 1200\n", kissPort, call)
	}
	dwAConf := filepath.Join(tmp, "dw_a.conf")
	dwBConf := filepath.Join(tmp, "dw_b.conf")
	writeText(t, dwAConf, dwConf("K5TST-1", kissA))
	writeText(t, dwBConf, dwConf("K5TST-2", kissB))

	dwALog := filepath.Join(tmp, "dw_a.log")
	dwBLog := filepath.Join(tmp, "dw_b.log")
	startDaemon(t, ctx, dwALog, append(append([]string{}, baseEnv...), "PULSE_SINK=dw_a_tx", "PULSE_SOURCE=dw_b_tx.monitor"),
		"direwolf", "-t", "0", "-c", dwAConf)
	startDaemon(t, ctx, dwBLog, append(append([]string{}, baseEnv...), "PULSE_SINK=dw_b_tx", "PULSE_SOURCE=dw_a_tx.monitor"),
		"direwolf", "-t", "0", "-c", dwBConf)

	waitForPort(t, kissA, 10*time.Second, dwALog)
	waitForPort(t, kissB, 10*time.Second, dwBLog)

	stateA := filepath.Join(tmp, "state-a")
	stateB := filepath.Join(tmp, "state-b")
	if err := os.MkdirAll(stateA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateB, 0o700); err != nil {
		t.Fatal(err)
	}

	runCLI(t, ctx, binPath, "settings", "set", "station.callsign", "K5TST-1", "--state", stateA)
	runCLI(t, ctx, binPath, "settings", "set", "telnet.listen", "", "--state", stateA)
	runCLI(t, ctx, binPath, "settings", "set", "fbb.listen", "", "--state", stateA)

	runCLI(t, ctx, binPath, "settings", "set", "station.callsign", "K5TST-2", "--state", stateB)
	runCLI(t, ctx, binPath, "settings", "set", "telnet.listen", "", "--state", stateB)
	runCLI(t, ctx, binPath, "settings", "set", "fbb.listen", "", "--state", stateB)

	runCLI(t, ctx, binPath, "article", "save",
		"--title", "Bench Bulletin",
		"--author", "K5TST-1",
		"--body", "Bench test bulletin body sent over 1200 baud AFSK.",
		"--state", stateA,
	)

	cbALog := filepath.Join(tmp, "cb_a.log")
	cbBLog := filepath.Join(tmp, "cb_b.log")
	startDaemon(t, ctx, cbALog, baseEnv, binPath, "serve",
		"--state", stateA,
		"--listen", fmt.Sprintf("127.0.0.1:%d", httpA),
		"--kiss", fmt.Sprintf("127.0.0.1:%d", kissA),
		"--fbb", fmt.Sprintf("127.0.0.1:%d", fbbA),
		"--fbb-peers", fmt.Sprintf("K5TST-2@127.0.0.1:%d", fbbB),
	)
	startDaemon(t, ctx, cbBLog, baseEnv, binPath, "serve",
		"--state", stateB,
		"--listen", fmt.Sprintf("127.0.0.1:%d", httpB),
		"--kiss", fmt.Sprintf("127.0.0.1:%d", kissB),
		"--fbb", fmt.Sprintf("127.0.0.1:%d", fbbB),
		"--fbb-peers", fmt.Sprintf("K5TST-1@127.0.0.1:%d", fbbA),
	)

	waitUntil(t, 10*time.Second, "crossbeam terminal sockets", func() bool {
		_, errA := os.Stat(filepath.Join(stateA, "terminal.sock"))
		_, errB := os.Stat(filepath.Join(stateB, "terminal.sock"))
		return errA == nil && errB == nil
	}, cbALog, cbBLog)

	waitUntil(t, 10*time.Second, "crossbeam attached to Dire Wolf KISS", func() bool {
		return fileContains(dwALog, "Attached to KISS TCP client") &&
			fileContains(dwBLog, "Attached to KISS TCP client")
	}, dwALog, dwBLog, cbALog, cbBLog)

	// Scenarios 1-3: K5TST-2 connects to K5TST-1 over KISS + Dire Wolf 1200-baud AFSK.
	t.Run("RF_BBS_Session", func(t *testing.T) {
		connCmd := exec.CommandContext(ctx, binPath, "connect", "K5TST-1", "--state", stateB)
		stdin, err := connCmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout, err := connCmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		connCmd.Stderr = &stderr
		if err := connCmd.Start(); err != nil {
			t.Fatalf("start crossbeam connect: %v", err)
		}

		reader := newPromptReader(stdout)

		banner := reader.readUntil(t, "K5TST-1>", 20*time.Second)
		assertContains(t, banner, "[CROSSBEAM-", "SID banner")
		assertContains(t, banner, "Crossbeam K5TST-1", "station greeting")

		sendLine(t, stdin, "LIST")
		listOut := reader.readUntil(t, "K5TST-1>", 15*time.Second)
		assertContains(t, listOut, "Bench Bulletin", "bulletin list")

		sendLine(t, stdin, "READ 1")
		readOut := reader.readUntil(t, "K5TST-1>", 15*time.Second)
		assertContains(t, readOut, "Title: Bench Bulletin", "bulletin title")
		assertContains(t, readOut, "Author: K5TST-1", "bulletin author")
		assertContains(t, readOut, "Bench test bulletin body sent over 1200 baud AFSK.", "bulletin body")

		sendLine(t, stdin, "SP K5TST-1 Hello from B over 1200 baud AFSK")
		spOut := reader.readUntil(t, "K5TST-1>", 15*time.Second)
		assertContains(t, spOut, "Message stored.", "SP confirmation")

		sendLine(t, stdin, "LM")
		lmOut := reader.readUntil(t, "K5TST-1>", 15*time.Second)
		assertContains(t, lmOut, "Hello from B over 1200 baud AFSK", "LM output")

		sendLine(t, stdin, "RM 1")
		rmOut := reader.readUntil(t, "K5TST-1>", 15*time.Second)
		assertContains(t, rmOut, "From: K5TST-2", "RM sender")
		assertContains(t, rmOut, "To: K5TST-1", "RM recipient")
		assertContains(t, rmOut, "Hello from B over 1200 baud AFSK", "RM body")

		sendLine(t, stdin, "HEARD")
		heardOut := reader.readUntil(t, "K5TST-1>", 15*time.Second)
		assertContains(t, heardOut, "K5TST-2", "HEARD list")

		sendLine(t, stdin, "BYE")
		byeOut := reader.readUntil(t, "Bye", 15*time.Second)
		assertContains(t, byeOut, "Bye", "BYE response")
		_ = stdin.Close()

		if err := connCmd.Wait(); err != nil {
			t.Fatalf("crossbeam connect exited with error: %v (stderr: %s)", err, stderr.String())
		}
	})

	// Verify real AX.25 AFSK frames were decoded by both Dire Wolf modems.
	t.Run("DireWolf_AFSK_Frames", func(t *testing.T) {
		dwA := readText(t, dwALog)
		dwB := readText(t, dwBLog)
		assertContains(t, dwA, "K5TST-2>K5TST-1:(SABM", "Dire Wolf A decoded SABM from AFSK audio")
		assertContains(t, dwB, "K5TST-1>K5TST-2:(UA", "Dire Wolf B decoded UA from AFSK audio")
		assertContains(t, dwA, "LIST<0x0d>", "Dire Wolf A decoded LIST I-frame from AFSK audio")
	})

	// Scenario 4: Bulletin forwarding over FBB TCP (crossbeam bulletin send uses
	// AX/UDP or FBB TCP; it does not initiate outbound forwarding over KISS RF).
	t.Run("FBB_TCP_Forwarding", func(t *testing.T) {
		fwdOut := runCLI(t, ctx, binPath, "bulletin", "send", "K5TST-2", "--state", stateA)
		assertContains(t, fwdOut, "sent 1 received 0", "bulletin send result")

		listB := runCLI(t, ctx, binPath, "article", "list", "--state", stateB)
		assertContains(t, listB, "Bench Bulletin", "forwarded bulletin on K5TST-2")
	})
}

type promptReader struct {
	ch  chan byte
	err chan error
}

func newPromptReader(r io.Reader) *promptReader {
	pr := &promptReader{
		ch:  make(chan byte, 4096),
		err: make(chan error, 1),
	}
	go func() {
		br := bufio.NewReader(r)
		for {
			b, err := br.ReadByte()
			if err != nil {
				pr.err <- err
				close(pr.ch)
				return
			}
			pr.ch <- b
		}
	}()
	return pr
}

func (p *promptReader) readUntil(t *testing.T, needle string, timeout time.Duration) string {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	var buf bytes.Buffer
	for {
		select {
		case b, ok := <-p.ch:
			if !ok {
				if strings.Contains(buf.String(), needle) {
					return buf.String()
				}
				t.Fatalf("EOF waiting for %q; got so far:\n%s", needle, strings.ReplaceAll(buf.String(), "\r", "\n"))
			}
			buf.WriteByte(b)
			if strings.Contains(buf.String(), needle) {
				return buf.String()
			}
		case <-deadline.C:
			t.Fatalf("timeout waiting for %q; got so far:\n%s", needle, strings.ReplaceAll(buf.String(), "\r", "\n"))
		}
	}
}

func sendLine(t *testing.T, w io.Writer, line string) {
	t.Helper()
	if _, err := io.WriteString(w, line+"\r"); err != nil {
		t.Fatalf("write %q: %v", line, err)
	}
}

func assertContains(t *testing.T, got, want, label string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("%s: expected output to contain %q, got:\n%s", label, want, strings.ReplaceAll(got, "\r", "\n"))
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func filteredEnv(drop ...string) []string {
	skip := make(map[string]bool, len(drop))
	for _, k := range drop {
		skip[k] = true
	}
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !skip[name] {
			out = append(out, kv)
		}
	}
	return out
}

func startDaemon(t *testing.T, ctx context.Context, logPath string, env []string, name string, args ...string) *exec.Cmd {
	t.Helper()
	f, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Start(); err != nil {
		_ = f.Close()
		t.Fatalf("start %s: %v", name, err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		_ = f.Close()
	})
	return cmd
}

func waitForPort(t *testing.T, port int, timeout time.Duration, logs ...string) {
	t.Helper()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	waitUntil(t, timeout, "TCP port "+addr, func() bool {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err != nil {
			return false
		}
		_ = c.Close()
		return true
	}, logs...)
}

func waitUntil(t *testing.T, timeout time.Duration, what string, cond func() bool, logs ...string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, p := range logs {
		if raw, err := os.ReadFile(p); err == nil {
			t.Logf("=== %s ===\n%s", filepath.Base(p), string(raw))
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func runCLI(t *testing.T, ctx context.Context, bin string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("crossbeam %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func writeText(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func fileContains(path, sub string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.Contains(string(raw), sub)
}
