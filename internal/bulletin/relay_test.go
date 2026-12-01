// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package bulletin

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

// A relayed post is offered as a type B bulletin from this station, with
// the category and area its sender chose. The sender's callsign is never
// the FBB From.
func TestRelayedPostForwardsAsTheStation(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	if _, err := st.Apply(ctx, map[string]string{settings.KeyCallsign: "K5LEB-1"}); err != nil {
		t.Fatal(err)
	}
	saveArt(t, st, "", "Station news", "K5LEB", "hello", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	r, err := st.AddRelay(ctx, store.RelayPost{
		Network: "meshcore", Address: "a1b2c3d4e5f6", Callsign: "W1AW",
		Title: "Net tonight", To: "SWAP", At: "NTX", Body: "Check in.",
		Attrib: "Posted via MeshCore by W1AW (id a1b2...e5f6). Relayed by K5LEB.",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	local, _ := ax25.Parse("K5LEB-1")
	out, err := prepare(ctx, st, local)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("%d proposals", len(out))
	}
	var relayed bool
	for _, o := range out {
		if o.prop.Type != "B" || o.prop.From != "K5LEB" {
			t.Fatalf("proposal %+v", o.prop)
		}
		if o.row == r.ArticleRow {
			relayed = true
			if o.prop.To != "SWAP" || o.prop.At != "NTX" {
				t.Fatalf("relayed proposal %+v", o.prop)
			}
		} else if o.prop.To == "SWAP" {
			t.Fatalf("station article took the relay route: %+v", o.prop)
		}
	}
	if !relayed {
		t.Fatal("the relayed article was not offered")
	}
	saved, err := st.Article(ctx, r.ArticleRow)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Article.Author != "K5LEB" || strings.Contains(saved.Article.Author, "W1AW") ||
		!strings.HasPrefix(saved.Article.Body, "Posted via MeshCore by W1AW") {
		t.Fatalf("article %+v", saved.Article)
	}
}

// heardConn is a session on the KISS radio whose license is not
// confirmed: HeardOnRadio is true, ViaRadio is false.
type heardConn struct {
	io.ReadWriteCloser
	heard bool
}

func (c heardConn) ForwardAllowed() bool { return false }
func (c heardConn) PeerLabel() string    { return "W5ABC-7 radio" }
func (c heardConn) ViaRadio() bool       { return false }
func (c heardConn) HeardOnRadio() bool   { return c.heard }

func TestPinOnThePacketPromptOnlyOnTheRadio(t *testing.T) {
	for _, heard := range []bool{true, false} {
		st := openStore(t)
		var asked []string
		challenge := func(ctx context.Context, call string) string {
			asked = append(asked, call)
			return "Code for " + call + ": ABCD-EFGH."
		}
		a, b := net.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = serve(context.Background(), st, mustCall(t, "K5LEB"), heardConn{ReadWriteCloser: b, heard: heard}, mustCall(t, "W5ABC-7"), nil, challenge)
		}()
		sc := &screen{}
		go sc.pump(a)
		sc.wait(t, "K5LEB>\r", 1)
		if _, err := io.WriteString(a, "PIN\r"); err != nil {
			t.Fatal(err)
		}
		sc.wait(t, "K5LEB>\r", 2)
		if _, err := io.WriteString(a, "BYE\r"); err != nil {
			t.Fatal(err)
		}
		<-done
		a.Close()
		if heard {
			if len(asked) != 1 || asked[0] != "W5ABC" || !strings.Contains(sc.text(), "ABCD-EFGH") {
				t.Fatalf("on the radio: asked %q, screen %q", asked, sc.text())
			}
		} else if len(asked) != 0 || strings.Contains(sc.text(), "ABCD-EFGH") {
			t.Fatalf("off the radio a code was given: %q", sc.text())
		}
	}
}

// A relayed post is marked forwarded once a peer takes it, so a later
// block or kill no longer counts it as waiting.
func TestRelayedPostIsMarkedForwarded(t *testing.T) {
	stA := openStore(t)
	stB := openStore(t)
	ctx := context.Background()
	if _, err := stA.Apply(ctx, map[string]string{settings.KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	r, err := stA.AddRelay(ctx, store.RelayPost{
		Network: "reticulum", Address: "00112233445566778899aabbccddeeff", Callsign: "W5XYZ",
		Title: "Swap meet", To: "ALL", At: "TX", Body: "Saturday.",
		Attrib: "Posted via Reticulum by W5XYZ (id 0011...eeff). Relayed by K5LEB.",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	res := exchange(t, stA, stB, "K5LEB", "W1AW")
	if res.Sent != 1 {
		t.Fatalf("result %+v", res)
	}
	got, err := stA.RelayByID(ctx, r.ID)
	if err != nil || got.State != store.RelayForwarded || got.ForwardedAt.IsZero() {
		t.Fatalf("relay %+v %v", got, err)
	}
	if a := findArt(t, stB, "Swap meet").Article; a.Author != "K5LEB" {
		t.Fatalf("peer stored author %q", a.Author)
	}
}
