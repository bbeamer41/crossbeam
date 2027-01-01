// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/link"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func TestMailPageAndPrompt(t *testing.T) {
	running, st, client := startPanel(t)
	base := running.URL
	loginPanel(t, client, base)
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMail(context.Background(), "W1AW", "K5LEB", "from the other station", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveArticle(context.Background(), store.ArticleIn{
		Title: "Hello", Author: "K5LEB", Created: "2026-10-18T15:04:05Z", Body: "The net meets.",
	}); err != nil {
		t.Fatal(err)
	}
	page := getPage(t, client, base+"/prompt")
	if transcriptFrom(t, page) != "Crossbeam K5LEB\nYou have 1 messages.\nK5LEB>" {
		t.Fatalf("banner %q", transcriptFrom(t, page))
	}
	page = postPrompt(t, client, base, page, "SP N0CALL hello on the air")
	if !strings.Contains(transcriptFrom(t, page), "Message stored.") {
		t.Fatalf("sp %s", transcriptFrom(t, page))
	}
	page = postPrompt(t, client, base, page, "LIST")
	text := transcriptFrom(t, page)
	reply := text
	if i := strings.LastIndex(text, "LIST\n"); i >= 0 {
		reply = text[i+len("LIST\n"):]
	}
	if strings.Contains(reply, "hello on the air") || strings.Contains(reply, "from the other station") || !strings.Contains(reply, "Hello") {
		t.Fatalf("list %s", reply)
	}
	page = postPrompt(t, client, base, page, "LM")
	text = transcriptFrom(t, page)
	if !strings.Contains(text, "hello on the air") || !strings.Contains(text, "from the other station") {
		t.Fatalf("lm %s", text)
	}
	mail := getPage(t, client, base+"/mail")
	if !strings.Contains(mail, "Packet is not private. Anyone monitoring the frequency can read it as it is sent.") {
		t.Fatalf("privacy %s", mail)
	}
	if !strings.Contains(mail, "hello on the air") || !strings.Contains(mail, "from the other station") || !strings.Contains(mail, ">Mail<") {
		t.Fatalf("mail page %s", mail)
	}
}

func TestAgeReviewDeletesOnlyChecked(t *testing.T) {
	running, st, client := startPanel(t)
	base := running.URL
	loginPanel(t, client, base)
	ctx := context.Background()
	if _, err := st.Apply(ctx, map[string]string{settings.KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveArticle(ctx, store.ArticleIn{
		Title: "Old news", Author: "K5LEB", Created: "2020-01-01T00:00:00Z", Body: "stored long ago",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveArticle(ctx, store.ArticleIn{
		Title: "Fresh news", Author: "K5LEB", Created: time.Now().UTC().Format(time.RFC3339), Body: "stored today",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMail(ctx, "K5LEB", "W1AW", "mailbox secret", time.Now()); err != nil {
		t.Fatal(err)
	}
	page := getPage(t, client, base+"/bulletins?older=30")
	older := between(page, `<ul class="older-list">`, `</ul>`)
	if !strings.Contains(older, "Old news") || strings.Contains(older, "Fresh news") || strings.Contains(page, "mailbox secret") {
		t.Fatalf("older %s", older)
	}
	page = postBulletins(t, client, base, page, url.Values{"op": {"delete"}, "older": {"30"}})
	if !strings.Contains(between(page, `<ul class="older-list">`, `</ul>`), "Old news") {
		t.Fatal("unchecked post deleted")
	}
	page = postBulletins(t, client, base, page, url.Values{"op": {"delete"}, "older": {"30"}, "id": {"99999"}})
	if !strings.Contains(between(page, `<ul class="older-list">`, `</ul>`), "Old news") {
		t.Fatal("mail id deleted a bulletin")
	}
	rows, err := st.ListArticles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var oldID int64
	for _, row := range rows {
		if row.Article.Title == "Old news" {
			oldID = row.RowID
		}
	}
	if oldID == 0 {
		t.Fatal("missing old bulletin")
	}
	page = postBulletins(t, client, base, page, url.Values{"op": {"delete"}, "older": {"30"}, "id": {itoa(oldID)}})
	if strings.Contains(between(page, `<ul class="older-list">`, `</ul>`), "Old news") || !strings.Contains(page, "Fresh news") {
		t.Fatalf("after delete %s", page)
	}
	left, err := st.ListArticles(ctx)
	if err != nil || len(left) != 1 || left[0].Article.Title != "Fresh news" {
		t.Fatalf("kept %+v %v", left, err)
	}
	still, err := st.ListMail(ctx, "")
	if err != nil || len(still) != 1 || still[0].Body != "mailbox secret" {
		t.Fatalf("mail %+v %v", still, err)
	}
	plain := getPage(t, client, base+"/bulletins")
	if strings.Contains(plain, "Old news") {
		t.Fatal("deleted bulletin came back")
	}
}

func TestHeardViaAndSession(t *testing.T) {
	kissLn := listenLocal(t)
	defer kissLn.Close()
	box := newKissBox(t, kissLn, mustParse(t, "K5LEB"), mustParse(t, "W1AW-1"))
	box.allow.Store(true)

	running, st, client := startPanel(t)
	base := running.URL
	loginPanel(t, client, base)
	if _, err := st.Apply(context.Background(), map[string]string{
		settings.KeyCallsign:       "K5LEB",
		settings.KeyKiss:           kissLn.Addr().String(),
		settings.KeyRadioFrequency: "145.030",
	}); err != nil {
		t.Fatal(err)
	}
	node, err := link.Listen(link.Config{
		Bind: "127.0.0.1:0", Local: mustParse(t, "K5LEB"),
		Kiss: kissLn.Addr().String(), KissRetry: 20 * time.Millisecond,
		T1: 200 * time.Millisecond, N2: 30, Store: st,
		License: func(context.Context, string) (bool, error) {
			return false, errors.New("fcc unavailable")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	var dials atomic.Int32
	running.SetRadioCall(func(ctx context.Context, call, via string) (io.ReadWriteCloser, error) {
		dials.Add(1)
		return node.DialRadio(ctx, call, via)
	})
	running.SetSessions(func() []link.Presence { return node.Sessions() })

	empty := getPage(t, client, base+"/heard")
	if !strings.Contains(empty, "No stations heard.") || strings.Contains(empty, "N0CALL") || dials.Load() != 0 {
		t.Fatalf("empty heard dialed %d %s", dials.Load(), empty)
	}
	emptyPrompt := postPrompt(t, client, base, getPage(t, client, base+"/prompt"), "HEARD")
	if !strings.Contains(transcriptFrom(t, emptyPrompt), "No stations heard.") || dials.Load() != 0 {
		t.Fatalf("empty heard command %s", transcriptFrom(t, emptyPrompt))
	}

	ui := ax25.Frame{
		Dest: mustParse(t, "CQ"), Src: mustParse(t, "N0CALL"), Command: true,
		Control: ax25.UI, PID: ax25.PIDText, Info: []byte("beacon"),
	}
	waitUntil(t, 3*time.Second, func() bool {
		box.inject(ui)
		return strings.Contains(getPage(t, client, base+"/heard"), `href="/connect?call=N0CALL"`)
	})
	if dials.Load() != 0 || box.sabmCount() != 0 {
		t.Fatalf("heard dialed %d sabm %d", dials.Load(), box.sabmCount())
	}
	filled := getPage(t, client, base+"/connect?call=N0CALL")
	if !strings.Contains(filled, `id="connect-call"`) || !strings.Contains(filled, `value="N0CALL"`) || !strings.Contains(filled, "keys the radio") || !strings.Contains(filled, `id="connect-via"`) {
		t.Fatalf("fill %s", filled)
	}
	if dials.Load() != 0 {
		t.Fatal("filling connect dialed")
	}
	prompt := postPrompt(t, client, base, getPage(t, client, base+"/prompt"), "HEARD")
	if !strings.Contains(transcriptFrom(t, prompt), "N0CALL") || dials.Load() != 0 {
		t.Fatalf("heard command %s", transcriptFrom(t, prompt))
	}

	code, page := postConnect(t, client, base, filled, url.Values{"op": {"connect"}, "call": {""}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(page), "callsign is empty") || dials.Load() != 0 {
		t.Fatalf("empty %d %s", code, alertText(page))
	}
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"!!!!"}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(page), "callsign must be 1 to 6 letters or digits with an optional SSID from 0 to 15") || dials.Load() != 0 {
		t.Fatalf("bad call %d %s", code, alertText(page))
	}
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}, "via": {"!!!!"}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(page), "callsign must be 1 to 6 letters or digits with an optional SSID from 0 to 15") || dials.Load() != 0 || box.sabmCount() != 0 {
		t.Fatalf("bad via %d %s", code, alertText(page))
	}

	code, page = postConnect(t, client, base, getPage(t, client, base+"/connect"), url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	if code != http.StatusOK {
		t.Fatalf("direct %d %s", code, page)
	}
	waitConnect(t, client, base, func(s connectJSON) bool {
		return s.Phase == "up" && strings.Contains(s.Transcript, "W1AW-1 BBS")
	})
	waitUntil(t, 2*time.Second, func() bool {
		paths := box.sabmPaths()
		return len(paths) > 0 && paths[0] == "-"
	})
	bulletins := getPage(t, client, base+"/bulletins")
	line := sessionLine(bulletins, "W1AW-1 radio since ")
	if line == "" || !strings.Contains(getPage(t, client, base+"/connect"), line) {
		t.Fatalf("line %q bulletins %s", line, bulletins)
	}
	_ = getPage(t, client, base+"/settings")
	if !strings.Contains(getPage(t, client, base+"/bulletins"), line) || !strings.Contains(getPage(t, client, base+"/connect"), line) {
		t.Fatal("settings dropped the session")
	}
	before := dials.Load()
	code, page = postConnect(t, client, base, getPage(t, client, base+"/connect"), url.Values{"op": {"connect"}, "call": {"N0CALL"}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(page), "A call is already in progress.") || dials.Load() != before {
		t.Fatalf("second %d %s dials %d", code, alertText(page), dials.Load())
	}

	code, page = postConnect(t, client, base, page, url.Values{"op": {"disconnect"}})
	if code != http.StatusOK {
		t.Fatalf("disconnect %d", code)
	}
	waitUntil(t, 3*time.Second, func() bool {
		return !strings.Contains(getPage(t, client, base+"/bulletins"), "W1AW-1 radio since ")
	})

	code, page = postConnect(t, client, base, getPage(t, client, base+"/connect"), url.Values{"op": {"connect"}, "call": {"W1AW-1"}, "via": {"N0DIG"}})
	if code != http.StatusOK {
		t.Fatalf("via %d %s", code, page)
	}
	waitConnect(t, client, base, func(s connectJSON) bool { return s.Phase == "up" })
	waitUntil(t, 2*time.Second, func() bool {
		for _, path := range box.sabmPaths() {
			if path == "N0DIG" {
				return true
			}
		}
		return false
	})
	recent, err := os.ReadFile(filepath.Join(st.Dir(), "radio-calls"))
	if err != nil || strings.Contains(string(recent), "N0DIG") || !strings.Contains(string(recent), "W1AW-1") {
		t.Fatalf("recent %q %v", recent, err)
	}
	if !strings.Contains(getPage(t, client, base+"/connect"), "keys the radio") {
		t.Fatal("keys the radio wording left")
	}
}

func sessionLine(page, prefix string) string {
	i := strings.Index(page, prefix)
	if i < 0 {
		return ""
	}
	rest := page[i:]
	j := strings.Index(rest, "</p>")
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	rest := s[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func postBulletins(t *testing.T, client *http.Client, base, page string, form url.Values) string {
	t.Helper()
	form.Set("csrf", csrfFrom(t, page))
	res, err := client.PostForm(base+"/bulletins", form)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("bulletins %d %s", res.StatusCode, body)
	}
	loc := res.Header.Get("Location")
	if loc == "" {
		t.Fatal("bulletins redirect has no location")
	}
	if !strings.HasPrefix(loc, "http") {
		loc = base + loc
	}
	return getPage(t, client, loc)
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
