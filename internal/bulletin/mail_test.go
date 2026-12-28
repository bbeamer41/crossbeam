// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package bulletin

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/fbb"
	"github.com/bbeamer41/crossbeam/internal/version"
)

func TestUnreadGreetingOnThePrompt(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	if _, err := st.AddMail(ctx, "K5LEB", "W1AW", "first note", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMail(ctx, "K5LEB", "W1AW", "second note", time.Now()); err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	defer a.Close()
	errc := make(chan error, 1)
	go func() {
		errc <- ServeAI(ctx, st, mustCall(t, "K5LEB"), b, mustCall(t, "W1AW"), nil)
	}()
	rd := bufio.NewReader(a)
	sid, err := readCR(rd)
	if err != nil {
		t.Fatal(err)
	}
	wantSID, err := fbb.SID(version.String)
	if err != nil || sid != wantSID {
		t.Fatalf("sid %q %v", sid, err)
	}
	welcome, err := readCR(rd)
	if err != nil || welcome != "Crossbeam K5LEB" {
		t.Fatalf("welcome %q %v", welcome, err)
	}
	unread, err := readCR(rd)
	if err != nil || unread != "You have 2 messages." {
		t.Fatalf("unread %q %v", unread, err)
	}
	prompt, err := readCR(rd)
	if err != nil || prompt != "K5LEB>" {
		t.Fatalf("prompt %q %v", prompt, err)
	}
	if _, err := io.WriteString(a, "LIST\r"); err != nil {
		t.Fatal(err)
	}
	list := readPromptText(t, rd)
	if strings.Contains(list, "first note") || strings.Contains(list, "second note") {
		t.Fatalf("list saw mail %q", list)
	}
	if _, err := io.WriteString(a, "LM\r"); err != nil {
		t.Fatal(err)
	}
	lm := readPromptText(t, rd)
	if !strings.Contains(lm, "first note") || !strings.Contains(lm, "second note") {
		t.Fatalf("lm %q", lm)
	}
	if _, err := io.WriteString(a, "?\r"); err != nil {
		t.Fatal(err)
	}
	help := readPromptText(t, rd)
	for _, word := range []string{"SP c m", "LM", "RM n", "KM n", "HEARD"} {
		if !strings.Contains(help, word) {
			t.Fatalf("help missing %s in %q", word, help)
		}
	}
	if _, err := io.WriteString(a, "BYE\r"); err != nil {
		t.Fatal(err)
	}
	bye, err := readCR(rd)
	if err != nil || bye != "Bye" {
		t.Fatalf("bye %q %v", bye, err)
	}
	a.Close()
	if err := <-errc; err != nil {
		t.Fatal(err)
	}

	c, d := net.Pipe()
	defer c.Close()
	errc = make(chan error, 1)
	go func() {
		errc <- ServeAI(ctx, st, mustCall(t, "K5LEB"), d, mustCall(t, "N0CALL"), nil)
	}()
	rd = bufio.NewReader(c)
	for {
		line, err := readCR(rd)
		if err != nil {
			t.Fatal(err)
		}
		if line == "You have 2 messages." {
			t.Fatal("other caller saw the mail")
		}
		if line == "K5LEB>" {
			break
		}
	}
	if _, err := io.WriteString(c, "LM\r"); err != nil {
		t.Fatal(err)
	}
	other := readPromptText(t, rd)
	if strings.Contains(other, "first note") || strings.Contains(other, "second note") || !strings.Contains(other, "No mail.") {
		t.Fatalf("other lm %q", other)
	}
	c.Close()
	<-errc
}

func TestPersonalMailIsNotOffered(t *testing.T) {
	st := openStore(t)
	ctx := context.Background()
	saveArt(t, st, "", "Hello", "K5LEB", "The net meets.", time.Date(2026, 10, 18, 15, 4, 5, 0, time.UTC))
	if _, err := st.AddMail(ctx, "K5LEB", "W1AW", "not a bulletin body", time.Now()); err != nil {
		t.Fatal(err)
	}
	local := mustCall(t, "K5LEB")
	out, err := prepare(ctx, st, local)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("offered %d", len(out))
	}
	saved, err := st.Article(ctx, out[0].row)
	if err != nil || strings.Contains(saved.Article.Body, "not a bulletin body") || saved.Article.Title != "Hello" {
		t.Fatalf("offered article %+v %v", saved, err)
	}
}

func readPromptText(t *testing.T, rd *bufio.Reader) string {
	t.Helper()
	var b strings.Builder
	for {
		line, err := readCR(rd)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(line, ">") && !strings.Contains(line, " ") {
			break
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}
