// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package bbs

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestPersonalMailCommands(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	var help strings.Builder
	if _, err := Command(ctx, st, "K5LEB", "?", &help); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"SP c m", "LM", "RM n", "KM n", "HEARD"} {
		if !strings.Contains(help.String(), word) {
			t.Fatalf("help missing %s in %q", word, help.String())
		}
	}
	if !strings.Contains(help.String(), "LIST") || !strings.Contains(help.String(), "BYE      Disconnect\r") {
		t.Fatalf("help %q", help.String())
	}

	var sent strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "SP W1AW meet at the park", &sent, Options{Caller: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent.String(), "Message stored.\r") {
		t.Fatalf("sp %q", sent.String())
	}
	var again strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "SP N0CALL second note", &again, Options{Caller: "W1AW"}); err != nil {
		t.Fatal(err)
	}

	var list strings.Builder
	if _, err := Command(ctx, st, "K5LEB", "LIST", &list); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(list.String(), "meet at the park") || strings.Contains(list.String(), "second note") || !strings.Contains(list.String(), "No bulletins.\r") {
		t.Fatalf("list %q", list.String())
	}

	var lm strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "LM", &lm, Options{Caller: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lm.String(), "meet at the park") || strings.Contains(lm.String(), "second note") {
		t.Fatalf("lm %q", lm.String())
	}
	var other strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "LM", &other, Options{Caller: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(other.String(), "meet at the park") || !strings.Contains(other.String(), "second note") {
		t.Fatalf("other lm %q", other.String())
	}

	var read strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "RM 1", &read, Options{Caller: "W1AW"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read.String(), "From: K5LEB\r") || !strings.Contains(read.String(), "meet at the park") {
		t.Fatalf("rm %q", read.String())
	}
	var hidden strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "RM 1", &hidden, Options{Caller: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hidden.String(), "The message is not there.\r") {
		t.Fatalf("hidden %q", hidden.String())
	}

	var kill strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "KM 1", &kill, Options{Caller: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(kill.String(), "Message deleted.\r") {
		t.Fatalf("km %q", kill.String())
	}
	left, err := st.ListMail(ctx, "K5LEB")
	if err != nil || len(left) != 0 {
		t.Fatalf("left %+v %v", left, err)
	}

	var none strings.Builder
	if _, err := Command(ctx, st, "K5LEB", "SP W1AW hi", &none); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(none.String(), "This session has no callsign.\r") {
		t.Fatalf("no caller %q", none.String())
	}
	var bad strings.Builder
	if _, err := CommandWith(ctx, st, "K5LEB", "SP !!! hi", &bad, Options{Caller: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bad.String(), "callsign must be 1 to 6 letters or digits with an optional SSID from 0 to 15") {
		t.Fatalf("bad call %q", bad.String())
	}
	if g := Greeting("K5LEB", 2); g != "Crossbeam K5LEB\rYou have 2 messages.\r" {
		t.Fatalf("greeting %q", g)
	}
	if g := Greeting("K5LEB", 0); g != "Crossbeam K5LEB\r" {
		t.Fatalf("quiet %q", g)
	}

	now := time.Now().UTC()
	if err := st.NoteHeard(ctx, "N0CALL", now); err != nil {
		t.Fatal(err)
	}
	var heard strings.Builder
	if _, err := Command(ctx, st, "K5LEB", "HEARD", &heard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(heard.String(), "N0CALL  "+now.Format("02-Jan 15:04")) {
		t.Fatalf("heard %q", heard.String())
	}
}
