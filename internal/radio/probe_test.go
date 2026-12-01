// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package radio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseFrequency(t *testing.T) {
	cases := map[string]int64{
		"14074000\n":           14074000,
		"\n145030000\n":        145030000,
		"Frequency: 7074000\n": 7074000,
		"0\n":                  0,
		"":                     0,
		"Unknown command\n":    0,
		"-5\n":                 0,
		"get_freq: error = Communication timed out\n": 0,
	}
	for text, want := range cases {
		got, ok := ParseFrequency(text)
		if got != want || ok != (want > 0) {
			t.Errorf("%q: %d %v", text, got, ok)
		}
	}
}

func TestProbeArgsOnlyReadTheDial(t *testing.T) {
	args := ProbeArgs("3073", "/dev/ttyUSB0")
	want := []string{"-m", "3073", "-r", "/dev/ttyUSB0", "-C", "rts_state=OFF,dtr_state=OFF,ptt_type=None", "f"}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Fatalf("%v", args)
	}
	for _, a := range args {
		switch a {
		case "T", "F", "M", "set_ptt", "set_freq", "\\set_ptt":
			t.Fatalf("set command %q", a)
		}
	}
}

func fakeRigctl(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "rigctl")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProbeWith(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	cmd := fakeRigctl(t, `echo "$@" > `+argsFile+`; echo 14074000`)
	hz, err := probeWith(context.Background(), cmd, "3073", "/dev/ttyUSB0")
	if err != nil || hz != 14074000 {
		t.Fatalf("%d %v", hz, err)
	}
	got, _ := os.ReadFile(argsFile)
	if strings.TrimSpace(string(got)) != "-m 3073 -r /dev/ttyUSB0 -C rts_state=OFF,dtr_state=OFF,ptt_type=None f" {
		t.Fatalf("args %q", got)
	}
	quiet := fakeRigctl(t, `echo "rig_open: error = Communication timed out" >&2; exit 2`)
	if _, err := probeWith(context.Background(), quiet, "3073", "/dev/ttyUSB0"); !errors.Is(err, ErrRigQuiet) {
		t.Fatalf("quiet %v", err)
	}
	if _, err := probeWith(context.Background(), filepath.Join(t.TempDir(), "missing"), "3073", "/dev/ttyUSB0"); !errors.Is(err, ErrNoRigctl) {
		t.Fatalf("missing %v", err)
	}
	if _, err := probeWith(context.Background(), cmd, "x", "/dev/ttyUSB0"); err == nil {
		t.Fatal("bad model accepted")
	}
}

func TestProbeWithKillsAHang(t *testing.T) {
	hang := fakeRigctl(t, `sleep 30 & wait`)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := probeWith(ctx, hang, "3073", "/dev/ttyUSB0"); !errors.Is(err, ErrRigQuiet) {
		t.Fatalf("%v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("hang took %s", time.Since(start))
	}
}

func TestFindModel(t *testing.T) {
	models := []Model{{ID: "3073", Label: "Icom IC-7300"}, {ID: "2045", Label: "Elecraft KX3"}}
	if m, ok := FindModel(models, "icom  ic-7300"); !ok || m.ID != "3073" {
		t.Fatalf("%+v %v", m, ok)
	}
	if _, ok := FindModel(models, "Icom IC-730"); ok {
		t.Fatal("prefix matched")
	}
	if _, ok := FindModel(models, ""); ok {
		t.Fatal("empty matched")
	}
}
