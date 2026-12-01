// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func TestIdentityAndRelayCommands(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyCallsign: "K5LEB", settings.KeyRelayReview: "true"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	cli := func(want int, args ...string) string {
		t.Helper()
		var out, errb bytes.Buffer
		if code := run(context.Background(), append(args, "--state", dir), nil, &out, &errb); code != want {
			t.Fatalf("%v: code %d, stderr %q", args, code, errb.String())
		}
		return out.String() + errb.String()
	}
	cli(0, "identity", "pin", "meshcore:a1b2c3d4e5f6", "k5abc")
	if out := cli(0, "identity", "list"); !strings.Contains(out, "K5ABC") || !strings.Contains(out, "meshcore:a1b2c3d4e5f6") {
		t.Fatalf("list %q", out)
	}
	cli(1, "identity", "pin", "meshcore:0102030405ff", "K5ABC")
	cli(2, "identity", "pin", "K5ABC")
	cli(0, "identity", "block", "W5XYZ", "spam", "posts")
	if out := cli(0, "identity", "log", "-n", "5"); !strings.Contains(out, "pinned") {
		t.Fatalf("log %q", out)
	}
	if out := cli(0, "relay", "list"); !strings.Contains(out, "No relayed posts") {
		t.Fatalf("relay list %q", out)
	}
	cli(1, "relay", "approve", "7")
	cli(2, "relay", "approve", "x")
	cli(0, "identity", "unpin", "K5ABC")
	cli(0, "identity", "unblock", "W5XYZ")
}
