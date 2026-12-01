// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/settings"
)

// With a gate installed, the identity check replaces the old sender list
// for MeshCore and Reticulum.
func TestGateReplacesSenderApproval(t *testing.T) {
	fake := newFake(t, settings.AIBackendOllama, func(r fakeRequest) (int, string, time.Duration) { return 200, "answer", 0 })
	svc, _ := newService(t, map[string]string{settings.KeyAIURL: fake.URL, settings.KeyAIReticulum: "true", settings.KeyAIMesh: "true"})
	verdict := map[string]struct {
		allow bool
		note  string
	}{
		sender:         {true, "Reminder: send CALL."},
		"aabbccddeeff": {false, "Send CALL first."},
		"010203040506": {false, ""},
	}
	var seen []Caller
	svc.SetGate(func(ctx context.Context, who Caller) (bool, string) {
		seen = append(seen, who)
		v := verdict[who.Call]
		return v.allow, v.note
	})
	ctx := context.Background()
	got := svc.Bridge(ctx, BridgeRequest{From: sender, Text: "AI hi"})
	if got.Reply != "Reminder: send CALL.\nanswer" {
		t.Fatalf("allowed %+v", got)
	}
	reply, _ := svc.Message(ctx, Caller{Call: "aabbccddeeff", Mesh: true, Key: strings.Repeat("ab", 32)}, "AI hi")
	if reply != "Send CALL first." {
		t.Fatalf("refused %q", reply)
	}
	if reply, ok := svc.Message(ctx, Caller{Call: "010203040506", Mesh: true}, "AI hi"); !ok || reply != "" {
		t.Fatalf("blocked %q %v", reply, ok)
	}
	if len(fake.all()) != 1 {
		t.Fatalf("%d requests reached the server", len(fake.all()))
	}
	if len(seen) != 3 || seen[1].Key == "" {
		t.Fatalf("gate saw %+v", seen)
	}
}

func TestBridgeBoard(t *testing.T) {
	svc, _ := newService(t, map[string]string{settings.KeyAIEnabled: "false"})
	ctx := context.Background()
	if got := svc.Bridge(ctx, BridgeRequest{From: sender, Text: "LIST"}); !got.Ignore {
		t.Fatalf("no board: %+v", got)
	}
	svc.SetBoard(func(ctx context.Context, from, text string) (string, bool) {
		if strings.HasPrefix(text, "LIST") {
			return "1 Net tonight", true
		}
		return "", false
	})
	if got := svc.Bridge(ctx, BridgeRequest{From: strings.ToUpper(sender), Text: "LIST"}); got.Reply != "1 Net tonight" {
		t.Fatalf("list %+v", got)
	}
	if got := svc.Bridge(ctx, BridgeRequest{From: sender, Text: "hello"}); !got.Ignore {
		t.Fatalf("plain text %+v", got)
	}
	long := "LIST " + strings.Repeat("x", maxBoardText)
	if got := svc.Bridge(ctx, BridgeRequest{From: sender, Text: long}); !got.Ignore {
		t.Fatal("an oversized board message was answered")
	}
	// AI stays quiet while the assistant is off, board or not.
	if got := svc.Bridge(ctx, BridgeRequest{From: sender, Text: "AI hi"}); !got.Ignore {
		t.Fatalf("AI while off %+v", got)
	}
}
