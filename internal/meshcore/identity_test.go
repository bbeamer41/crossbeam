// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package meshcore

import (
	"context"
	"strings"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/identity"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func identitySession(t *testing.T) (*session, *identity.Service, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	ids := identity.New(st, nil)
	return &session{st: st, name: "K5LEB", id: ids}, ids, st
}

func TestMeshSendOverSeveralMessages(t *testing.T) {
	s, _, st := identitySession(t)
	ctx := context.Background()
	const prefix = "010203040506"
	if reply, handled, _ := s.identityReply(ctx, prefix, "SEND ALL @ TX Hi"); !handled || !strings.Contains(reply, "CALL") {
		t.Fatalf("unpinned send %q %v", reply, handled)
	}
	if reply, _, _ := s.identityReply(ctx, prefix, "CALL K5ABC"); !strings.Contains(reply, "now pinned") {
		t.Fatalf("call %q", reply)
	}
	if reply, _, _ := s.identityReply(ctx, prefix, "SEND ALL @ TX Net tonight"); !strings.Contains(reply, "next messages") {
		t.Fatalf("start %q", reply)
	}
	if reply, handled, _ := s.identityReply(ctx, prefix, "Check in at 8."); !handled || reply != "" {
		t.Fatalf("middle %q %v", reply, handled)
	}
	reply, _, _ := s.identityReply(ctx, prefix, ".")
	if !strings.Contains(reply, "Thanks") {
		t.Fatalf("end %q", reply)
	}
	all, err := st.AllArticles(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("articles %d %v", len(all), err)
	}
	if a := all[0].Article; a.Author != "K5LEB" || !strings.HasSuffix(a.Body, "\n\nCheck in at 8.") {
		t.Fatalf("article %+v", a)
	}
	if _, handled, _ := s.identityReply(ctx, prefix, "LIST"); handled {
		t.Fatal("LIST was taken by the identity layer")
	}
}

func TestMeshDraftCancel(t *testing.T) {
	s, ids, _ := identitySession(t)
	ctx := context.Background()
	const prefix = "010203040506"
	ids.Claim(ctx, identity.Who{Network: identity.NetMesh, Address: prefix}, "K5ABC")
	s.identityReply(ctx, prefix, "SEND ALL @ TX Hi")
	if reply, _, _ := s.identityReply(ctx, prefix, "/cancel"); !strings.Contains(reply, "dropped") {
		t.Fatalf("cancel %q", reply)
	}
	if len(s.drafts) != 0 {
		t.Fatal("the draft is still open")
	}
}

func TestMeshBlockedIdentityGetsNothing(t *testing.T) {
	s, ids, _ := identitySession(t)
	ctx := context.Background()
	const prefix = "010203040506"
	if _, err := ids.Block(ctx, "meshcore:"+prefix, ""); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"LIST", "AI hello", "CALL K5ABC", "hi"} {
		if _, _, silent := s.identityReply(ctx, prefix, text); !silent {
			t.Fatalf("%q was answered", text)
		}
	}
}

func TestAdvertKeyIsKeptByPrefix(t *testing.T) {
	s := &session{}
	frame := make([]byte, contactPushLen)
	frame[0] = pushNewAdvert
	for i := 1; i <= 32; i++ {
		frame[i] = byte(i)
	}
	frame[advertTypeAt] = advTypeChat
	s.noteAdvert(frame)
	key := s.keys["010203040506"]
	if len(key) != 64 || !strings.HasPrefix(key, "010203040506") {
		t.Fatalf("key %q", key)
	}
}
