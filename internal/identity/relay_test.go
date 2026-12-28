// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func pinned(t *testing.T, patch map[string]string) *harness {
	t.Helper()
	h := newHarness(t, patch)
	if reply := h.svc.Claim(context.Background(), meshA, "K5ABC"); !strings.Contains(reply, "now pinned") {
		t.Fatalf("claim %q", reply)
	}
	return h
}

func (h *harness) articles(t *testing.T) []store.SavedArticle {
	t.Helper()
	list, err := h.st.AllArticles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestParseSend(t *testing.T) {
	cases := []struct {
		in            string
		to, at, title string
		body          string
		ok            bool
	}{
		{"SEND ALL @ TX Net tonight\nline one\nline two\n.\nafter", "ALL", "TX", "Net tonight", "line one\nline two", true},
		{"post @TX Net", "", "TX", "Net", "", true},
		{"SEND Swap meet Saturday\nbody", "", "", "Swap meet Saturday", "body", true},
		{"SEND ALL @", "", "", "", "", false},
		{"SEND", "", "", "", "", false},
		{"SEND A B @ TX x", "", "", "", "", false},
		{"LIST", "", "", "", "", false},
	}
	for _, c := range cases {
		d, ok := ParseSend(c.in)
		if ok != c.ok {
			t.Fatalf("%q ok %v", c.in, ok)
		}
		if ok && (d.To != c.to || d.At != c.at || d.Title != c.title || d.Body != c.body) {
			t.Fatalf("%q gave %+v", c.in, d)
		}
	}
	if !Ended("SEND x\nhi\n .") || Ended("SEND x\nhi.") {
		t.Fatal("Ended")
	}
}

func TestRelayNeedsAPin(t *testing.T) {
	h := newHarness(t, nil)
	reply := h.svc.Relay(context.Background(), meshA, "SEND ALL @ TX Hi\nhello\n.")
	if !strings.Contains(reply, "CALL") {
		t.Fatalf("reply %q", reply)
	}
	if len(h.articles(t)) != 0 {
		t.Fatal("an unpinned post was stored")
	}
}

func TestRelayedPostIsTheStationsWithAttribution(t *testing.T) {
	h := pinned(t, nil)
	ctx := context.Background()
	current, err := h.st.Settings(ctx)
	if err != nil || current[settings.KeyAIEnabled] != "false" {
		t.Fatalf("posting required the assistant %v %v", current[settings.KeyAIEnabled], err)
	}
	reply := h.svc.Relay(ctx, meshA, "SEND ALL @ TX Net tonight\nCheck in at 8.\n.")
	if !strings.Contains(reply, "goes out as K5LEB") {
		t.Fatalf("reply %q", reply)
	}
	list := h.articles(t)
	if len(list) != 1 {
		t.Fatalf("%d articles", len(list))
	}
	a := list[0]
	want := "Posted via MeshCore by K5ABC (id a1b2...e5f6). Relayed by K5LEB."
	if a.Article.Author != "K5LEB" || !strings.HasPrefix(a.Article.Body, want+"\n\nCheck in at 8.") {
		t.Fatalf("author %q body %q", a.Article.Author, a.Article.Body)
	}
	srcs, err := h.st.BulletinSources(ctx)
	if err != nil || len(srcs) != 1 || srcs[0].To != "ALL" || srcs[0].At != "TX" {
		t.Fatalf("sources %+v %v", srcs, err)
	}
	if !has(h.decisions(t), DecRelayed) {
		t.Fatal("no relayed audit row")
	}
}

func TestAttributionCannotBeSuppressed(t *testing.T) {
	h := pinned(t, nil)
	ctx := context.Background()
	// A body that starts with a forged attribution line still gets the
	// real one first.
	forged := "Posted via MeshCore by W1AW (id 0000...0000). Relayed by W1AW."
	h.svc.Relay(ctx, meshA, "SEND ALL @ TX Hello\n"+forged+"\nhi\n.")
	a := h.articles(t)[0]
	if !strings.HasPrefix(a.Article.Body, "Posted via MeshCore by K5ABC (id a1b2...e5f6)") {
		t.Fatalf("body %q", a.Article.Body)
	}
	// The store refuses a relayed post with no attribution line, or one
	// that a newline could split.
	for _, attrib := range []string{"", "Posted via X.\nfake"} {
		_, err := h.st.AddRelay(ctx, store.RelayPost{Network: NetMesh, Address: meshA.Address, Callsign: "K5ABC",
			Title: "t", To: "ALL", At: "TX", Body: "b", Attrib: attrib}, true)
		if err == nil {
			t.Fatalf("attribution %q was accepted", attrib)
		}
	}
	if len(h.articles(t)) != 1 {
		t.Fatal("a post without its attribution was stored")
	}
}

func TestRelayNeedsAStationCallsign(t *testing.T) {
	h := pinned(t, nil)
	ctx := context.Background()
	if _, err := h.st.Apply(ctx, map[string]string{settings.KeyCallsign: ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.st.AddRelay(ctx, store.RelayPost{Network: NetMesh, Address: meshA.Address, Callsign: "K5ABC",
		Title: "t", To: "ALL", At: "TX", Body: "b", Attrib: "Posted via MeshCore by K5ABC."}, true); err != store.ErrRelayAuthor {
		t.Fatalf("err %v", err)
	}
	if len(h.articles(t)) != 0 {
		t.Fatal("a relayed article was written with no station call")
	}
}

func TestRelayDailyLimit(t *testing.T) {
	h := pinned(t, map[string]string{settings.KeyRelayDaily: "2"})
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if reply := h.svc.Relay(ctx, meshA, "SEND ALL @ TX Post\nhello\n."); !strings.Contains(reply, "Thanks") {
			t.Fatalf("post %d: %q", i, reply)
		}
	}
	if reply := h.svc.Relay(ctx, meshA, "SEND ALL @ TX Post\nhello\n."); !strings.Contains(reply, "limit") {
		t.Fatalf("third post %q", reply)
	}
	h.now = h.now.Add(24 * time.Hour)
	if reply := h.svc.Relay(ctx, meshA, "SEND ALL @ TX Post\nhello\n."); !strings.Contains(reply, "Thanks") {
		t.Fatalf("next day %q", reply)
	}
	if n := len(h.articles(t)); n != 3 {
		t.Fatalf("%d articles", n)
	}
}

func TestRelayAllowlists(t *testing.T) {
	h := pinned(t, map[string]string{settings.KeyRelayToAllow: "ALL SWAP", settings.KeyRelayAtAllow: ""})
	ctx := context.Background()
	for _, text := range []string{"SEND ALL @ WW Hi\nx\n.", "SEND ALL @ USA Hi\nx\n.", "SEND NTS @ TX Hi\nx\n.", "SEND Hi\nx\n."} {
		if reply := h.svc.Relay(ctx, meshA, text); strings.Contains(reply, "Thanks") {
			t.Fatalf("%q was relayed: %q", text, reply)
		}
	}
	if reply := h.svc.Relay(ctx, meshA, "SEND SWAP @ TX Hi\nx\n."); !strings.Contains(reply, "Thanks") {
		t.Fatalf("allowed post %q", reply)
	}
	h2 := pinned(t, map[string]string{settings.KeyRelayAtAllow: "TX WW"})
	if reply := h2.svc.Relay(ctx, meshA, "SEND ALL @ WW Hi\nx\n."); !strings.Contains(reply, "Thanks") {
		t.Fatalf("WW allowed by the sysop: %q", reply)
	}
	if reply := h2.svc.Relay(ctx, meshA, "SEND ALL @ NTX Hi\nx\n."); strings.Contains(reply, "Thanks") {
		t.Fatalf("area outside the list: %q", reply)
	}
}

func TestRelayFilterAndSize(t *testing.T) {
	h := pinned(t, map[string]string{settings.KeyRelayBody: "256", settings.KeyRelayBannedWords: "frobnicate"})
	ctx := context.Background()
	for _, text := range []string{
		"SEND ALL @ TX Radio for sale\nOnly $50 today\n.",
		"SEND ALL @ TX Hi\n-----BEGIN PGP MESSAGE-----\nabc\n.",
		"SEND ALL @ TX Hi\nplease frobnicate\n.",
		"SEND ALL @ TX Hi\n" + strings.Repeat("x", 300) + "\n.",
		"SEND ALL @ TX " + strings.Repeat("t", 81) + "\nx\n.",
	} {
		if reply := h.svc.Relay(ctx, meshA, text); strings.Contains(reply, "Thanks") {
			t.Fatalf("%q was relayed", text[:30])
		}
	}
	if len(h.articles(t)) != 0 {
		t.Fatal("a filtered post was stored")
	}
}

func TestReviewHoldsThenApproves(t *testing.T) {
	h := pinned(t, map[string]string{settings.KeyRelayReview: "true"})
	ctx := context.Background()
	reply := h.svc.Relay(ctx, meshA, "SEND ALL @ TX Held\nhi\n.")
	if !strings.Contains(reply, "waiting for the sysop") {
		t.Fatalf("reply %q", reply)
	}
	if len(h.articles(t)) != 0 {
		t.Fatal("a held post became an article")
	}
	posts, _ := h.st.RelayPosts(ctx, 10)
	if len(posts) != 1 || posts[0].State != store.RelayPendingReview {
		t.Fatalf("posts %+v", posts)
	}
	p, err := h.svc.ApproveRelay(ctx, posts[0].ID)
	if err != nil || p.State != store.RelayQueued {
		t.Fatalf("approve %+v %v", p, err)
	}
	if a := h.articles(t); len(a) != 1 || a[0].Article.Author != "K5LEB" {
		t.Fatalf("articles %+v", a)
	}
	if _, err := h.svc.ApproveRelay(ctx, posts[0].ID); err == nil {
		t.Fatal("approved twice")
	}
	h.svc.Relay(ctx, meshA, "SEND ALL @ TX Second\nhi\n.")
	posts, _ = h.st.RelayPosts(ctx, 10)
	if _, err := h.svc.RejectRelay(ctx, posts[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(h.articles(t)) != 1 {
		t.Fatal("a rejected post became an article")
	}
}

func TestBlockRemovesUnforwardedPosts(t *testing.T) {
	h := pinned(t, nil)
	ctx := context.Background()
	h.svc.Relay(ctx, meshA, "SEND ALL @ TX One\nhi\n.")
	h.svc.Relay(ctx, meshA, "SEND ALL @ TX Two\nhi\n.")
	list := h.articles(t)
	if len(list) != 2 {
		t.Fatalf("%d articles", len(list))
	}
	if err := h.st.MarkForwarded(ctx, list[0].RowID); err != nil {
		t.Fatal(err)
	}
	dropped, err := h.svc.Block(ctx, "K5ABC", "spam")
	if err != nil || len(dropped) != 1 {
		t.Fatalf("block dropped %d %v", len(dropped), err)
	}
	left := h.articles(t)
	if len(left) != 1 || left[0].RowID != list[0].RowID {
		t.Fatalf("left %+v", left)
	}
}

func TestKillRemovesTheArticle(t *testing.T) {
	h := pinned(t, nil)
	ctx := context.Background()
	h.svc.Relay(ctx, meshA, "SEND ALL @ TX One\nhi\n.")
	posts, _ := h.st.RelayPosts(ctx, 10)
	if _, err := h.svc.KillRelay(ctx, posts[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(h.articles(t)) != 0 {
		t.Fatal("the killed post is still an article")
	}
}

func TestBoardDispatch(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	if _, ok := h.svc.Board(ctx, h.st, "K5LEB", rnsA, "hello there", false); ok {
		t.Fatal("plain text was treated as a command")
	}
	reply, ok := h.svc.Board(ctx, h.st, "K5LEB", rnsA, "?", false)
	if !ok || !strings.Contains(reply, "SEND") || strings.Contains(reply, "\r") || strings.HasSuffix(reply, "K5LEB>") {
		t.Fatalf("help %q", reply)
	}
	if reply, _ := h.svc.Board(ctx, h.st, "K5LEB", rnsA, "CALL K5ABC", false); !strings.Contains(reply, "now pinned") {
		t.Fatalf("call %q", reply)
	}
	if reply, _ := h.svc.Board(ctx, h.st, "K5LEB", rnsA, "SEND ALL @ TX Hi\nhello\n.", false); !strings.Contains(reply, "Thanks") {
		t.Fatalf("send %q", reply)
	}
	if reply, _ := h.svc.Board(ctx, h.st, "K5LEB", rnsA, "LIST", false); !strings.Contains(reply, "Hi") {
		t.Fatalf("list %q", reply)
	}
	h.svc.Block(ctx, "reticulum:"+rnsA.Address, "")
	if reply, ok := h.svc.Board(ctx, h.st, "K5LEB", rnsA, "LIST", false); !ok || reply != "" {
		t.Fatalf("blocked list %q %v", reply, ok)
	}
}
