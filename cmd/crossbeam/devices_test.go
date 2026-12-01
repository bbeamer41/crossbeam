// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/devices"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func TestDevicesCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyMesh: "/dev/ttyACM0"}); err != nil {
		t.Fatal(err)
	}
	st.Close()

	board := devices.Port{Path: "/dev/ttyACM0", TTY: "ttyACM0", VendorID: "239a", ProductID: "8029", Driver: "cdc_acm", Label: "RAK4631 (ttyACM0)"}
	board.Hint = devices.Guess(board)
	other := devices.Port{Path: "/dev/ttyUSB0", TTY: "ttyUSB0", Label: "ttyUSB0"}
	var got devices.Options
	oldList, oldDetect := listPorts, detectPorts
	listPorts = func() []devices.Port { return []devices.Port{board, other} }
	detectPorts = func(_ context.Context, ports []devices.Port, opts devices.Options) ([]devices.Result, error) {
		got = opts
		return []devices.Result{
			{Path: ports[0].Path, Status: devices.StatusInUse, Detail: "Saved as mesh.device. Not probed."},
			{Path: ports[1].Path, Status: devices.StatusQuiet, Detail: "No MeshCore answer."},
		}, nil
	}
	t.Cleanup(func() { listPorts, detectPorts = oldList, oldDetect })

	stdout, stderr, code := capture([]string{"devices", "--state", dir})
	if code != 0 || stderr != "" {
		t.Fatalf("list code=%d stderr=%q", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "PORT") || !strings.Contains(lines[0], "GUESS") {
		t.Fatalf("table %q", stdout)
	}
	if !strings.Contains(lines[1], "/dev/ttyACM0") || !strings.Contains(lines[1], "cdc_acm") || !strings.Contains(lines[1], "239a:8029") || !strings.Contains(lines[1], "mesh.device") || !strings.Contains(lines[1], "maybe nRF52840 board") {
		t.Fatalf("row %q", lines[1])
	}
	if !strings.Contains(lines[2], "/dev/ttyUSB0") || !strings.Contains(lines[2], " - ") {
		t.Fatalf("row %q", lines[2])
	}

	stdout, stderr, code = capture([]string{"devices", "--detect", "--port", "/dev/ttyUSB0", "--model", "3073", "--state", dir})
	if code != 0 || !strings.Contains(stderr, "asking the ports") {
		t.Fatalf("detect code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "RESULT") || !strings.Contains(stdout, "in use") || !strings.Contains(stdout, "No MeshCore answer.") {
		t.Fatalf("detect %q", stdout)
	}
	if got.Port != "/dev/ttyUSB0" || got.Model != "3073" || got.Current[settings.KeyMesh] != "/dev/ttyACM0" {
		t.Fatalf("options %+v", got)
	}

	for _, args := range [][]string{
		{"devices", "extra", "--state", dir},
		{"devices", "--port", "/dev/ttyUSB0", "--state", dir},
		{"devices", "--model", "3073", "--state", dir},
	} {
		if _, _, code := capture(args); code != 2 {
			t.Fatalf("%v code=%d", args, code)
		}
	}
	listPorts = func() []devices.Port { return nil }
	if stdout, _, code := capture([]string{"devices", "--state", dir}); code != 0 || !strings.Contains(stdout, "No USB serial ports") {
		t.Fatalf("empty %q", stdout)
	}
	stdout, _, _ = capture([]string{"help"})
	if !strings.Contains(stdout, "crossbeam devices [--detect") {
		t.Fatal("help does not list devices")
	}
}
