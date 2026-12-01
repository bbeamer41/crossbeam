// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package meshcore

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeCompanion answers the probe on the radio end of a pipe. skip is
// how many app-start commands it ignores first. noDevice answers the
// device query with an error.
func fakeCompanion(t *testing.T, radio net.Conn, skip int, noDevice bool) <-chan [][]byte {
	t.Helper()
	got := make(chan [][]byte, 1)
	go func() {
		var cmds [][]byte
		defer func() { got <- cmds }()
		for {
			cmd, err := readFrame(radio, markToRadio)
			if err != nil {
				return
			}
			cmds = append(cmds, cmd)
			switch cmd[0] {
			case cmdAppStart:
				if skip > 0 {
					skip--
					continue
				}
				_ = writeFrame(radio, markFromRadio, []byte{pushLog, 1, 2})
				self := make([]byte, selfNameAt)
				self[0] = respSelfInfo
				self = append(self, "K5LEB BBS\x00junk"...)
				_ = writeFrame(radio, markFromRadio, self)
			case cmdDeviceQuery:
				if noDevice {
					_ = writeFrame(radio, markFromRadio, []byte{respError, 1})
					continue
				}
				dev := make([]byte, 80)
				dev[0] = respDeviceInfo
				dev[1] = 8
				copy(dev[4:8], "9876")
				copy(dev[8:20], "30 Jun 2025")
				copy(dev[20:60], "Heltec V3\x1b")
				copy(dev[60:80], "v1.7.2")
				_ = writeFrame(radio, markFromRadio, dev)
			}
		}
	}()
	return got
}

func shortWaits(t *testing.T) {
	t.Helper()
	first, last := probeFirstWait, probeLastWait
	probeFirstWait, probeLastWait = 200*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { probeFirstWait, probeLastWait = first, last })
}

func TestProbeCompanion(t *testing.T) {
	shortWaits(t)
	host, radio := net.Pipe()
	got := fakeCompanion(t, radio, 0, false)
	info, err := probe(context.Background(), host)
	host.Close()
	radio.Close()
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "K5LEB BBS" || info.Model != "Heltec V3" || info.Version != "v1.7.2" || info.Build != "30 Jun 2025" || info.Firmware != 8 {
		t.Fatalf("%+v", info)
	}
	if strings.Contains(info.Name+info.Model+info.Version+info.Build, "9876") {
		t.Fatal("BLE PIN kept")
	}
	cmds := <-got
	if len(cmds) != 2 || cmds[0][0] != cmdAppStart || !bytes.Equal(cmds[1], deviceQuery()) {
		t.Fatalf("commands %x", cmds)
	}
	// Only the two query commands. Nothing that sends, adverts, or sets.
	for _, c := range cmds {
		if c[0] != cmdAppStart && c[0] != cmdDeviceQuery {
			t.Fatalf("probe sent command %#x", c[0])
		}
	}
}

func TestProbeRetriesAfterReset(t *testing.T) {
	shortWaits(t)
	host, radio := net.Pipe()
	got := fakeCompanion(t, radio, 1, true)
	info, err := probe(context.Background(), host)
	host.Close()
	radio.Close()
	if err != nil || info.Name != "K5LEB BBS" || info.Model != "" {
		t.Fatalf("%+v %v", info, err)
	}
	if cmds := <-got; len(cmds) != 3 {
		t.Fatalf("commands %x", cmds)
	}
}

func TestProbeQuiet(t *testing.T) {
	shortWaits(t)
	host, radio := net.Pipe()
	go func() {
		buf := make([]byte, 64)
		for {
			if _, err := radio.Read(buf); err != nil {
				return
			}
		}
	}()
	start := time.Now()
	_, err := probe(context.Background(), host)
	host.Close()
	radio.Close()
	if !errors.Is(err, ErrQuiet) {
		t.Fatalf("%v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("quiet probe did not time out")
	}
}

func TestProbeNoise(t *testing.T) {
	shortWaits(t)
	host, radio := net.Pipe()
	go func() {
		buf := make([]byte, 64)
		_, _ = radio.Read(buf)
		_, _ = radio.Write(bytes.Repeat([]byte("14074000\n"), 600))
	}()
	_, err := probe(context.Background(), host)
	host.Close()
	radio.Close()
	if !errors.Is(err, ErrQuiet) {
		t.Fatalf("%v", err)
	}
}

func TestParseDeviceInfoShort(t *testing.T) {
	for n := 0; n < 81; n++ {
		frame := make([]byte, n)
		if n > 0 {
			frame[0] = respDeviceInfo
		}
		var info Companion
		parseDeviceInfo(frame, &info)
	}
	if selfName([]byte{respSelfInfo}) != "" {
		t.Fatal("short self info has a name")
	}
}
