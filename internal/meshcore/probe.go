// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package meshcore

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Companion is what a companion radio says about itself to the
// app-start and device-query commands. Neither command transmits. The
// BLE PIN in the device answer is never kept.
type Companion struct {
	Name     string `json:"name,omitempty"`
	Model    string `json:"model,omitempty"`
	Version  string `json:"version,omitempty"`
	Build    string `json:"build,omitempty"`
	Firmware int    `json:"firmware,omitempty"`
}

// ErrQuiet means the port opened and nothing answered as a companion.
var ErrQuiet = errors.New("no MeshCore answer")

// probeConn is a port with a deadline. An *os.File on a serial port and
// a net.Conn both have one.
type probeConn interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	SetDeadline(time.Time) error
}

// The waits are variables so tests can shorten them.
var (
	probeFirstWait = 1500 * time.Millisecond
	probeLastWait  = 2 * time.Second
)

const (
	probeFrames = 32
	selfNameAt  = 58
)

// probe sends app-start and waits for the self-info answer. A board that
// reset when the port opened can miss the first one, so it is sent once
// more. A device-query follows. A firmware that refuses that query is
// still a companion.
func probe(ctx context.Context, c probeConn) (Companion, error) {
	var info Companion
	self, err := probeAsk(ctx, c, appStart(), respSelfInfo, probeFirstWait)
	if errors.Is(err, ErrQuiet) {
		self, err = probeAsk(ctx, c, appStart(), respSelfInfo, probeLastWait)
	}
	if err != nil {
		return info, err
	}
	info.Name = selfName(self)
	clearBytes(self)
	dev, err := probeAsk(ctx, c, deviceQuery(), respDeviceInfo, probeLastWait)
	if err == nil {
		parseDeviceInfo(dev, &info)
	}
	clearBytes(dev)
	return info, nil
}

func probeAsk(ctx context.Context, c probeConn, cmd []byte, want byte, wait time.Duration) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := c.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if err := writeFrame(c, markToRadio, cmd); err != nil {
		return nil, quiet(err)
	}
	for i := 0; i < probeFrames; i++ {
		frame, err := readFrame(c, markFromRadio)
		if err != nil {
			return nil, quiet(err)
		}
		if len(frame) == 0 {
			continue
		}
		if frame[0] == want {
			return frame, nil
		}
		if frame[0] == respError && want == respDeviceInfo {
			return nil, ErrQuiet
		}
		clearBytes(frame)
	}
	return nil, ErrQuiet
}

func quiet(err error) error {
	if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, errFrame) || isTimeout(err) {
		return ErrQuiet
	}
	return err
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}

// selfName is the node name at the end of a self-info answer.
func selfName(frame []byte) string {
	if len(frame) <= selfNameAt || frame[0] != respSelfInfo {
		return ""
	}
	return cString(frame[selfNameAt:])
}

// parseDeviceInfo reads a device-query answer: firmware code, contact and
// channel limits, the BLE PIN (bytes 4 to 7, skipped), a 12-byte build
// date, a 40-byte model, and a 20-byte version.
func parseDeviceInfo(frame []byte, info *Companion) {
	if len(frame) < 2 || frame[0] != respDeviceInfo {
		return
	}
	info.Firmware = int(frame[1])
	if len(frame) > 8 {
		info.Build = cString(field(frame, 8, 12))
	}
	if len(frame) > 20 {
		info.Model = cString(field(frame, 20, 40))
	}
	if len(frame) > 60 {
		info.Version = cString(field(frame, 60, 20))
	}
}

func field(frame []byte, at, n int) []byte {
	if at >= len(frame) {
		return nil
	}
	end := at + n
	if end > len(frame) {
		end = len(frame)
	}
	return frame[at:end]
}

// cString is the text up to the first NUL, printable and at most 40
// characters, since it came from the radio.
func cString(b []byte) string {
	if i := indexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	text := strings.ToValidUTF8(string(b), "")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, text)
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > 40 {
		text = string(r[:40])
	}
	return text
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}
