// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/article"
	"github.com/bbeamer41/crossbeam/internal/identity"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func TestPanelFlow(t *testing.T) {
	running, st, client := startPanel(t)
	base := running.URL

	anon := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	anon.Jar = nil
	res, err := anon.Get(base + "/api/settings")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "Sign in is required.") {
		t.Fatalf("unauth %d %s", res.StatusCode, body)
	}
	res, err = anon.Get(base + "/app.css")
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "#f7f4ef") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("css %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	res, err = anon.Get(base + "/mark.svg")
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, res)
	if res.StatusCode == http.StatusOK {
		t.Fatalf("mark %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	res, err = anon.Get(base + "/fonts/source-sans-3-latin.woff2")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "font/woff2" {
		t.Fatalf("font %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	res, err = anon.Get(base + "/app.js")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("script %d", res.StatusCode)
	}
	res, err = anon.Get(base + "/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "crossbeam-theme") || res.Header.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("theme %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}

	res, err = client.PostForm(base+"/login", url.Values{"password": {"not-the-password"}})
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, res)
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "The password is not right.") || strings.Contains(body, "Texas Packet Radio Society") || !strings.Contains(body, `<span class="brand-full">Crossbeam</span>`) || !strings.Contains(body, `id="theme-toggle"`) || !strings.Contains(body, "Dark mode") {
		t.Fatalf("bad login %d %s", res.StatusCode, body)
	}

	res, err = client.PostForm(base+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/bulletins" {
		t.Fatalf("login %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	raw := res.Header.Get("Set-Cookie")
	for _, part := range []string{"Secure", "HttpOnly", "SameSite=Strict", "Path=/"} {
		if !strings.Contains(raw, part) {
			t.Fatalf("cookie %q missing %s", raw, part)
		}
	}
	res, err = client.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/bulletins" {
		t.Fatalf("home %d %s", res.StatusCode, res.Header.Get("Location"))
	}

	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("settings %d %s", res.StatusCode, page)
	}
	for _, field := range settings.Schema {
		if !strings.Contains(page, field.Key) || !strings.Contains(page, field.Help) || !strings.Contains(page, field.Label) || !strings.Contains(page, `aria-label="About `+field.Label+`"`) {
			t.Fatalf("settings page missing %s", field.Key)
		}
		if field.Example != "" && !strings.Contains(page, `placeholder="`+field.Example+`"`) {
			t.Fatalf("settings page missing example for %s", field.Key)
		}
	}
	if !strings.Contains(page, "Save your callsign first.") {
		t.Fatal("settings hid the first-hour line")
	}
	if !strings.Contains(page, `<span class="brand-full">Crossbeam</span>`) {
		t.Fatal("header changed before a callsign was saved")
	}
	if !strings.Contains(page, `id="theme-toggle"`) || !strings.Contains(page, "Dark mode") {
		t.Fatal("settings hid the theme toggle")
	}
	if strings.Contains(page, "Turn on the radio") {
		t.Fatal("radio steps showed before the callsign was saved")
	}
	res, err = client.Get(base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	board := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(board, "Start here") || !strings.Contains(board, "save your callsign") || !strings.Contains(board, "LIST") {
		t.Fatalf("start %d %s", res.StatusCode, board)
	}
	if strings.Contains(board, "Turn on the radio") {
		t.Fatal("radio steps showed before the callsign was saved")
	}
	token := csrfFrom(t, page)

	res, err = client.PostForm(base+"/settings", url.Values{"station.name": {"ignored"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf %d", res.StatusCode)
	}
	res, err = client.PostForm(base+"/settings", url.Values{
		"csrf":         {token},
		"admin.public": {"false", "true"},
	})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("checkbox %d", res.StatusCode)
	}
	got, err := st.Settings(context.Background())
	if err != nil || got[settings.KeyPublic] != "true" {
		t.Fatalf("checkbox value %v %v", got, err)
	}
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyPublic: "false"}); err != nil {
		t.Fatal(err)
	}

	_, storeErr := st.Apply(context.Background(), map[string]string{settings.KeyPublic: "yes"})
	if storeErr == nil {
		t.Fatal("store accepted yes")
	}
	req, err := http.NewRequest(http.MethodPut, base+"/api/settings", strings.NewReader(`{"admin.public":"yes"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rejected := readAll(t, res)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(rejected, storeErr.Error()) {
		t.Fatalf("put reject %d %s, store %v", res.StatusCode, rejected, storeErr)
	}
	req, err = http.NewRequest(http.MethodPut, base+"/api/settings", strings.NewReader(`{"admin.public":"yes"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("missing header %d", res.StatusCode)
	}

	req, err = http.NewRequest(http.MethodPut, base+"/api/settings", strings.NewReader(`{"station.name":"Home"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("put %d", res.StatusCode)
	}
	got, err = st.Settings(context.Background())
	if err != nil || got[settings.KeyName] != "Home" {
		t.Fatalf("store %v %v", got, err)
	}

	created := time.Date(2026, 10, 18, 15, 4, 5, 0, time.UTC)
	payload := `{"title":"Hello","author":"K5LEB","created":"2026-10-18T15:04:05Z","body":"The net meets."}`
	want, err := (article.Article{Title: "Hello", Author: "K5LEB", Created: created, Body: "The net meets."}).RenderPacket()
	if err != nil {
		t.Fatal(err)
	}
	wantMicron, err := (article.Article{Title: "Hello", Author: "K5LEB", Created: created, Body: "The net meets."}).RenderMicron()
	if err != nil {
		t.Fatal(err)
	}
	req, err = http.NewRequest(http.MethodPost, base+"/api/preview", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Packet string `json:"packet"`
		Micron string `json:"micron"`
	}
	if err := json.NewDecoder(res.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if preview.Packet != want || preview.Micron != wantMicron {
		t.Fatalf("preview\n%q\n%q", preview.Packet, preview.Micron)
	}

	res, err = client.PostForm(base+"/compose", url.Values{
		"csrf":    {token},
		"title":   {"Hello"},
		"author":  {"K5LEB"},
		"created": {"2026-10-18T15:04:05Z"},
		"body":    {"The net meets."},
		"action":  {"preview"},
	})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `id="packet"`) || !strings.Contains(page, `id="micron"`) || !strings.Contains(page, "Title: Hello") || !strings.Contains(page, "----") {
		t.Fatalf("compose %d %s", res.StatusCode, page)
	}

	res, err = client.PostForm(base+"/compose", url.Values{
		"csrf":    {csrfFrom(t, page)},
		"title":   {"Hello"},
		"author":  {"K5LEB"},
		"created": {"2026-10-18T15:04:05Z"},
		"body":    {"The net meets."},
		"action":  {"save"},
	})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save %d", res.StatusCode)
	}
	loc := res.Header.Get("Location")
	res, err = client.Get(base + loc)
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Title: Hello") || !strings.Contains(page, "----") || !strings.Contains(page, "The net meets.") || !strings.Contains(page, "/compose?row=") {
		t.Fatalf("reopen %d %s", res.StatusCode, page)
	}
	res, err = client.Get(base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, `class="pin-card"`) || !strings.Contains(page, `href="`+loc+`"`) || !strings.Contains(page, "The net meets.") || strings.Contains(page, "<table") {
		t.Fatalf("board %d %s", res.StatusCode, page)
	}
	res, err = client.Get(base + "/articles")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/bulletins" {
		t.Fatalf("old board %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = client.Get(base + "/articles/" + strings.TrimPrefix(loc, "/bulletins/"))
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != loc {
		t.Fatalf("old card %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = client.Get(base + "/compose?row=" + strings.TrimPrefix(loc, "/bulletins/"))
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, ">Edit<") || !strings.Contains(page, `value="Hello"`) {
		t.Fatalf("edit %d %s", res.StatusCode, page)
	}

	info, err := os.Stat(running.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %o", info.Mode().Perm())
	}
	unixClient := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", running.SocketPath)
		},
	}}
	unixPut := func(header bool) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPut, "http://crossbeam/api/settings", strings.NewReader(`{"station.callsign":"K5LEB"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Host = "evil.example"
		if header {
			req.Header.Set("X-Crossbeam-Request", "1")
		}
		res, err := unixClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res = unixPut(false)
	readAll(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unix without header %d", res.StatusCode)
	}
	res = unixPut(true)
	readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("unix put %d", res.StatusCode)
	}
	got, err = st.Settings(context.Background())
	if err != nil || got[settings.KeyCallsign] != "K5LEB" {
		t.Fatalf("callsign %v %v", got, err)
	}
	res, err = client.Get(base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if !strings.Contains(page, "Start here") || !strings.Contains(page, "Turn on the radio") || !strings.Contains(page, "127.0.0.1:8001") || !strings.Contains(page, "0.0.0.0:8000") || !strings.Contains(page, "connected mode") {
		t.Fatalf("radio steps after the callsign: %s", page)
	}
	if !strings.Contains(page, `<span class="brand-full">K5LEB</span>`) {
		t.Fatal("header did not show the callsign after it was saved")
	}
	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if strings.Contains(page, "Save your callsign first.") || !strings.Contains(page, "Every setting is on this page.") || !strings.Contains(page, "Turn on the radio") {
		t.Fatal("settings missed the radio steps")
	}
	quiet, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	quietAddr := quiet.Addr().String()
	quiet.Close()
	req, err = http.NewRequest(http.MethodPut, "http://crossbeam/api/settings", strings.NewReader(`{"kiss.tnc":"`+quietAddr+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = unixClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("kiss put %d", res.StatusCode)
	}
	res, err = client.Get(base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if !strings.Contains(page, "Turn on the radio") || !strings.Contains(page, "Nothing is listening") || !strings.Contains(page, "Start here") {
		t.Fatalf("radio steps hid before the modem answered: %s", page)
	}
	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if !strings.Contains(page, "Turn on the radio") || !strings.Contains(page, "Nothing is listening") || strings.Contains(page, "Save your callsign first.") || !strings.Contains(page, "Every setting is on this page.") {
		t.Fatal("settings hid the radio steps before the modem answered")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	req, err = http.NewRequest(http.MethodPut, "http://crossbeam/api/settings", strings.NewReader(`{"kiss.tnc":"`+ln.Addr().String()+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = unixClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("kiss listen put %d", res.StatusCode)
	}
	res, err = client.Get(base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if strings.Contains(page, "Turn on the radio") || strings.Contains(page, "Start here") {
		t.Fatalf("radio steps remained after the modem answered: %s", page)
	}
	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if strings.Contains(page, "Turn on the radio") || strings.Contains(page, "Save your callsign first.") || !strings.Contains(page, "Every setting is on this page.") {
		t.Fatal("settings still showed the radio steps")
	}

	req, err = http.NewRequest(http.MethodGet, base+"/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("evil host %d", res.StatusCode)
	}
}

func TestPracticePrompt(t *testing.T) {
	running, st, client := startPanel(t)
	base := running.URL
	anon := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	anon.Jar = nil
	res, err := anon.Get(base + "/prompt")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "Sign in is required.") {
		t.Fatalf("anon prompt %d %s", res.StatusCode, body)
	}
	res, err = client.PostForm(base+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login %d", res.StatusCode)
	}
	res, err = client.Get(base + "/prompt")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Crossbeam BBS") || !strings.Contains(page, "BBS&gt;") || !strings.Contains(page, `name="line"`) {
		t.Fatalf("empty prompt %d %s", res.StatusCode, page)
	}
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveArticle(context.Background(), store.ArticleIn{
		Title:   "Hello",
		Author:  "K5LEB",
		Created: "2026-10-18T15:04:05Z",
		Body:    "The net meets.",
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err = client.Get(base + "/prompt")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Crossbeam K5LEB") || !strings.Contains(page, "K5LEB&gt;") || !strings.Contains(page, `maxlength="236"`) {
		t.Fatalf("prompt %d %s", res.StatusCode, page)
	}
	if transcriptFrom(t, page) != "Crossbeam K5LEB\nK5LEB>" {
		t.Fatalf("banner %q", transcriptFrom(t, page))
	}
	res, err = client.PostForm(base+"/prompt", url.Values{
		"csrf":       {csrfFrom(t, page)},
		"transcript": {"Crossbeam K5LEB\nK5LEB>\x00"},
		"line":       {""},
	})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || strings.Contains(page, `class="error"`) || strings.Contains(transcriptFrom(t, page), "\x00") || transcriptFrom(t, page) != "Crossbeam K5LEB\nK5LEB>" {
		t.Fatalf("empty line %d %q", res.StatusCode, transcriptFrom(t, page))
	}
	page = postPrompt(t, client, base, page, "LIST")
	if !strings.Contains(page, "Hello") || !strings.Contains(transcriptFrom(t, page), "K5LEB> LIST") {
		t.Fatalf("list %s", transcriptFrom(t, page))
	}
	page = postPrompt(t, client, base, page, "READ "+strconv.FormatInt(saved.RowID, 10))
	got := transcriptFrom(t, page)
	if !strings.Contains(got, "Title: Hello") || !strings.Contains(got, "The net meets.") {
		t.Fatalf("read %s", got)
	}
	page = postPrompt(t, client, base, page, `say "hi"`)
	got = transcriptFrom(t, page)
	if !strings.Contains(got, "Unknown command.") || !strings.Contains(got, `say "hi"`) {
		t.Fatalf("unknown %s", got)
	}
	page = postPrompt(t, client, base, page, "AI what is a repeater")
	if !strings.Contains(transcriptFrom(t, page), "Unknown command.") {
		t.Fatalf("ai %s", transcriptFrom(t, page))
	}
	longLine := strings.Repeat("A", 237)
	res, err = client.PostForm(base+"/prompt", url.Values{
		"csrf":       {csrfFrom(t, page)},
		"transcript": {transcriptFrom(t, page)},
		"line":       {longLine},
	})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(page, "The line is too long.") || strings.Contains(transcriptFrom(t, page), longLine) {
		t.Fatalf("long line %d %s", res.StatusCode, page)
	}
	res, err = client.PostForm(base+"/prompt", url.Values{
		"csrf":       {"not-the-token"},
		"transcript": {transcriptFrom(t, page)},
		"line":       {"LIST"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, res)
	if res.StatusCode != http.StatusForbidden || !strings.Contains(body, "The form token is missing or wrong.") {
		t.Fatalf("csrf %d %s", res.StatusCode, body)
	}
	page = postPrompt(t, client, base, page, "BYE")
	if !strings.Contains(page, "Bye") || !strings.Contains(page, "Start again") || strings.Contains(page, `name="line"`) {
		t.Fatalf("bye %s", page)
	}
	res, err = client.Get(base + "/prompt")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || transcriptFrom(t, page) != "Crossbeam K5LEB\nK5LEB>" || !strings.Contains(page, `name="line"`) {
		t.Fatalf("again %d %s", res.StatusCode, page)
	}
}

func postPrompt(t *testing.T, client *http.Client, base, page, line string) string {
	t.Helper()
	res, err := client.PostForm(base+"/prompt", url.Values{
		"csrf":       {csrfFrom(t, page)},
		"transcript": {transcriptFrom(t, page)},
		"line":       {line},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("prompt %q %d %s", line, res.StatusCode, body)
	}
	return body
}

func transcriptFrom(t *testing.T, body string) string {
	t.Helper()
	const open = `<textarea name="transcript" readonly hidden>`
	i := strings.Index(body, open)
	if i < 0 {
		t.Fatalf("transcript not in %s", body)
	}
	rest := body[i+len(open):]
	j := strings.Index(rest, "</textarea>")
	if j < 0 {
		t.Fatal("transcript end")
	}
	return html.UnescapeString(rest[:j])
}

func TestPublicBindRejected(t *testing.T) {
	for _, listen := range []string{"1.2.3.4:8443", "8.8.8.8:53"} {
		st := openState(t)
		_, err := Start(context.Background(), st, Config{Listen: listen})
		if err == nil {
			t.Fatalf("%s was bound", listen)
		}
	}
	st := openState(t)
	_, err := Start(context.Background(), st, Config{
		Listen: "panel.test:9",
		Lookup: func(context.Context, string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("8.8.8.8")}, nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "public address") {
		t.Fatalf("public name: %v", err)
	}
}

func TestWildcardPanelBind(t *testing.T) {
	st := openState(t)
	if err := st.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	running, err := Start(context.Background(), st, Config{Listen: "0.0.0.0:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	host, port, err := net.SplitHostPort(running.Listen)
	if err != nil {
		t.Fatalf("listen %s", running.Listen)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsUnspecified() {
		t.Fatalf("listen %s", running.Listen)
	}
	res, err := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem")).Get("https://127.0.0.1:" + port + "/login")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Sign in") {
		t.Fatalf("login %d %s", res.StatusCode, body)
	}
	got := panelURL("", []string{"0.0.0.0:8443"})
	if chosen := preferredPanelHost(); chosen != "" && got != "https://"+net.JoinHostPort(chosen, "8443") {
		t.Fatalf("panel url %s", got)
	}
}

func TestHostnameBind(t *testing.T) {
	st := openState(t)
	if err := st.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	var calls int
	running, err := Start(context.Background(), st, Config{
		Listen: "panel.test:0",
		Lookup: func(context.Context, string) ([]net.IP, error) {
			calls++
			return []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.2")}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	if calls != 1 {
		t.Fatalf("lookups %d", calls)
	}
	if !strings.HasPrefix(running.URL, "https://panel.test:") {
		t.Fatalf("url %s", running.URL)
	}
	bounds := strings.Split(running.Listen, ", ")
	if len(bounds) != 2 {
		t.Fatalf("listen %s", running.Listen)
	}
	pemBytes, err := os.ReadFile(filepath.Join(st.Dir(), "tls", "cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		t.Fatal("certificate pem")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"panel.test", "127.0.0.1", "127.0.0.2"} {
		if !sanMatches(leaf, name) {
			t.Fatalf("certificate missing %s", name)
		}
	}
	client := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	baseTransport := client.Transport.(*http.Transport)
	baseTransport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		var d net.Dialer
		return d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	}
	res, err := client.Get(running.URL + "/login")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("hostname %d", res.StatusCode)
	}
	req, err := http.NewRequest(http.MethodGet, running.URL+"/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("evil host %d", res.StatusCode)
	}
	_, port, err := net.SplitHostPort(bounds[1])
	if err != nil {
		t.Fatal(err)
	}
	second := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	second.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, bounds[1])
	}
	res, err = second.Get("https://panel.test:" + port + "/login")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("second address %d", res.StatusCode)
	}
}

func TestHostRules(t *testing.T) {
	hosts := accessHosts("", []string{"192.0.2.10:443"})
	req := httptest.NewRequest(http.MethodPost, "https://192.0.2.10/login", strings.NewReader("password=x"))
	req.Host = "192.0.2.10"
	req.Header.Set("Origin", "https://192.0.2.10")
	if !hostAllowed(req, hosts) {
		t.Fatal("bare 443 host was rejected")
	}
	req.Host = "192.0.2.10:443"
	req.Header.Set("Origin", "https://192.0.2.10:443")
	if !hostAllowed(req, hosts) {
		t.Fatal("explicit 443 host was rejected")
	}
	req.Header.Set("Origin", "https://evil.example")
	if hostAllowed(req, hosts) {
		t.Fatal("evil origin was accepted")
	}

	v6 := accessHosts("", []string{"[::1]:443"})
	req.Host = "[::1]"
	req.Header.Set("Origin", "https://[::1]")
	if !hostAllowed(req, v6) {
		t.Fatal("ipv6 port 443 host was rejected")
	}

	wild := accessHosts("", []string{"0.0.0.0:8443"})
	req = httptest.NewRequest(http.MethodGet, "https://192.0.2.10:8443/login", nil)
	req.Host = "192.0.2.10:8443"
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, fakeAddr("192.0.2.10:8443")))
	if !hostAllowed(req, wild) {
		t.Fatal("unspecified bind rejected its own address")
	}
	mapped := req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, fakeAddr("[::ffff:192.0.2.10]:8443")))
	if !hostAllowed(mapped, wild) {
		t.Fatal("mapped local address was rejected")
	}
	other := req.Clone(req.Context())
	other.Host = "198.51.100.2:8443"
	if hostAllowed(other, wild) {
		t.Fatal("unspecified bind accepted a different host")
	}

	named := accessHosts("panel.test", []string{"192.0.2.10:8443"})
	req = httptest.NewRequest(http.MethodPost, "https://panel.test:8443/login", nil)
	req.Host = "panel.test:8443"
	req.Header.Set("Origin", "https://panel.test:8443")
	if !hostAllowed(req, named) {
		t.Fatal("hostname was rejected")
	}
	req.Host = "192.0.2.10:8443"
	req.Header.Set("Origin", "https://192.0.2.10:8443")
	if !hostAllowed(req, named) {
		t.Fatal("bound address was rejected")
	}
	req.Host = "panel.test:8443"
	req.Header.Set("Origin", "null")
	if !hostAllowed(req, named) {
		t.Fatal("null origin was rejected")
	}
	setup := httptest.NewRequest(http.MethodPost, "https://panel.test:8443/setup", nil)
	setup.Host = "panel.test:8443"
	setup.Header.Set("Origin", "null")
	if !hostAllowed(setup, named) {
		t.Fatal("null origin was rejected on the first password")
	}
	api := httptest.NewRequest(http.MethodPost, "https://panel.test:8443/api/login", nil)
	api.Host = "panel.test:8443"
	api.Header.Set("Origin", "null")
	if !hostAllowed(api, named) {
		t.Fatal("null origin was rejected on api login")
	}
	out := httptest.NewRequest(http.MethodPost, "https://panel.test:8443/logout", nil)
	out.Host = "panel.test:8443"
	out.Header.Set("Origin", "null")
	if !hostAllowed(out, named) {
		t.Fatal("null origin was rejected on logout")
	}
	out.URL.Path = "/api/logout"
	if !hostAllowed(out, named) {
		t.Fatal("null origin was rejected on api logout")
	}
	// A certificate warning makes the browser send Origin "null" on every
	// form, not only sign-in. Saving the callsign is one of those forms.
	raw, err := os.ReadFile("web/templates.html")
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]struct{}{}
	for _, part := range strings.Split(string(raw), `action="`)[1:] {
		action, _, _ := strings.Cut(part, `"`)
		if strings.HasPrefix(action, "/") {
			actions[action] = struct{}{}
		}
	}
	for _, part := range strings.Split(string(script), `fetch("`)[1:] {
		action, _, _ := strings.Cut(part, `"`)
		if strings.HasPrefix(action, "/") {
			actions[action] = struct{}{}
		}
	}
	if len(actions) < 5 {
		t.Fatalf("panel posts %v", actions)
	}
	for action := range actions {
		form := httptest.NewRequest(http.MethodPost, "https://panel.test:8443"+action, nil)
		form.Host = "panel.test:8443"
		form.Header.Set("Origin", "null")
		if !hostAllowed(form, named) {
			t.Fatalf("null origin was rejected on %s", action)
		}
		form.Header.Set("Origin", "https://evil.example")
		if hostAllowed(form, named) {
			t.Fatalf("evil origin was accepted on %s", action)
		}
	}
	off := httptest.NewRequest(http.MethodPost, "https://panel.test:8443/settings", nil)
	off.Host = "panel.test:8443"
	off.Header.Del("Origin")
	if !hostAllowed(off, named) {
		t.Fatal("empty origin was rejected")
	}
	loop := accessHosts("", []string{"0.0.0.0:8443"})
	localPage := httptest.NewRequest(http.MethodPost, "https://localhost:8443/settings", nil)
	localPage.Host = "localhost:8443"
	localPage.Header.Set("Origin", "null")
	localPage = localPage.WithContext(context.WithValue(localPage.Context(), http.LocalAddrContextKey, fakeAddr("127.0.0.1:8443")))
	if !hostAllowed(localPage, loop) {
		t.Fatal("localhost was rejected on a loopback connection")
	}
	lan := localPage.Clone(context.WithValue(localPage.Context(), http.LocalAddrContextKey, fakeAddr("10.0.35.106:8443")))
	lan.Host = "127.0.0.1:8443"
	lan.Header.Set("Origin", "null")
	if hostAllowed(lan, loop) {
		t.Fatal("loopback host was accepted on a LAN connection")
	}
	req.Host = "panel.test"
	req.Header.Del("Origin")
	if hostAllowed(req, named) {
		t.Fatal("hostname without its port was accepted")
	}
}

func TestSettingsSaveFromUntrustedCertificate(t *testing.T) {
	running, st, client := startPanel(t)
	res, err := client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	res, err = client.Get(running.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	token := csrfFrom(t, readAll(t, res))
	save := url.Values{
		"csrf":             {token},
		"station.callsign": {"N0CALL"},
		"radio.frequency":  {"145.030"},
	}
	req, err := http.NewRequest(http.MethodPost, running.URL+"/settings", strings.NewReader(save.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "null")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || strings.Contains(body, "host is not allowed") {
		t.Fatalf("save %d %s", res.StatusCode, body)
	}
	got, err := st.Settings(context.Background())
	if err != nil || got[settings.KeyCallsign] != "N0CALL" || got[settings.KeyRadioFrequency] != "145.03" {
		t.Fatalf("stored %v %v", got, err)
	}
	res, err = client.Get(running.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	token = csrfFrom(t, readAll(t, res))
	evil := url.Values{
		"csrf":             {token},
		"station.callsign": {"W1AW"},
	}
	req, err = http.NewRequest(http.MethodPost, running.URL+"/settings", strings.NewReader(evil.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body = readAll(t, res)
	if res.StatusCode != http.StatusForbidden || !strings.Contains(body, "host is not allowed") {
		t.Fatalf("evil save %d %s", res.StatusCode, body)
	}
	got, err = st.Settings(context.Background())
	if err != nil || got[settings.KeyCallsign] != "N0CALL" {
		t.Fatalf("evil save stored %v %v", got, err)
	}
}

type fakeAddr string

func (fakeAddr) Network() string  { return "tcp" }
func (a fakeAddr) String() string { return string(a) }

func TestLogoutReturnsToSignIn(t *testing.T) {
	running, _, client := startPanel(t)
	base := running.URL
	res, err := client.PostForm(base+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	res, err = client.Get(base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("board %d %s", res.StatusCode, page)
	}
	req, err := http.NewRequest(http.MethodPost, base+"/logout", strings.NewReader(url.Values{
		"csrf": {csrfFrom(t, page)},
	}.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "null")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" || strings.Contains(body, "host is not allowed") {
		t.Fatalf("logout %d %s %s", res.StatusCode, res.Header.Get("Location"), body)
	}
}

func TestRateLimit(t *testing.T) {
	running, _, client := startPanel(t)
	for i := 0; i < 8; i++ {
		res, err := client.PostForm(running.URL+"/api/login", url.Values{"password": {"not-the-password"}})
		if err != nil {
			t.Fatal(err)
		}
		body := readAll(t, res)
		if res.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "The password is not right.") {
			t.Fatalf("attempt %d: %d %s", i, res.StatusCode, body)
		}
	}
	res, err := client.PostForm(running.URL+"/api/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("locked %d %s", res.StatusCode, body)
	}
}

func TestSocketLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	st := openAt(t, dir)
	if err := st.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "crossbeam.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	running, err := Start(context.Background(), st, Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	st2 := openAt(t, filepath.Join(t.TempDir(), "other"))
	if err := st2.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	_, err = Start(context.Background(), st2, Config{Listen: "127.0.0.1:0", SocketPath: running.SocketPath})
	if err == nil || !strings.Contains(err.Error(), "socket is already in use") {
		t.Fatalf("second start: %v", err)
	}
	conn, err := net.Dial("unix", running.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestCertificate(t *testing.T) {
	dir := t.TempDir()
	pair, sha, err := EnsureCert(dir, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sha) != 32*2+31 || !strings.Contains(sha, ":") {
		t.Fatalf("fingerprint %s", sha)
	}
	leaf := pair.Leaf
	if leaf.NotBefore.After(time.Now()) || leaf.NotBefore.Before(time.Now().Add(-2*time.Minute)) {
		t.Fatalf("not before %s", leaf.NotBefore)
	}
	life := time.Until(leaf.NotAfter)
	if life < 396*24*time.Hour || life > 398*24*time.Hour {
		t.Fatalf("lifetime %s", life)
	}
	if leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || leaf.KeyUsage&x509.KeyUsageKeyEncipherment == 0 {
		t.Fatalf("usage %v", leaf.KeyUsage)
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("eku %v", leaf.ExtKeyUsage)
	}
	if !sanMatches(leaf, "127.0.0.1") || !sanMatches(leaf, "localhost") {
		t.Fatal("san")
	}
	info, err := os.Stat(filepath.Join(dir, "tls", "key.pem"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v %v", info, err)
	}
	again, sha2, err := EnsureCert(dir, "127.0.0.1")
	if err != nil || sha2 != sha || again.Leaf.SerialNumber.Cmp(leaf.SerialNumber) != 0 {
		t.Fatal("cert was regenerated")
	}
	if err := os.Chmod(filepath.Join(dir, "tls", "key.pem"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, _, err := EnsureCert(dir, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(filepath.Join(dir, "tls", "key.pem"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key stayed group-readable: %v", info.Mode().Perm())
	}
	_, sha3, err := EnsureCert(dir, "127.0.0.2")
	if err != nil || sha3 == sha {
		t.Fatal("host change did not replace the cert")
	}
	short := &x509.Certificate{
		NotAfter:    time.Now().Add(3 * 24 * time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	if certReusable(short, "127.0.0.1", time.Now()) {
		t.Fatal("expiring cert reused")
	}
	long := strings.Repeat("a", 50) + "." + strings.Repeat("b", 20)
	longPair, _, err := EnsureCert(t.TempDir(), long)
	if err != nil {
		t.Fatal(err)
	}
	if !sanMatches(longPair.Leaf, long) || len(longPair.Leaf.Subject.CommonName) > 64 {
		t.Fatalf("long name cn %q", longPair.Leaf.Subject.CommonName)
	}
}

func TestCardExcerpt(t *testing.T) {
	if cardExcerpt("  The   net\nmeets. ") != "The net meets." {
		t.Fatalf("short %q", cardExcerpt("  The   net\nmeets. "))
	}
	long := strings.Repeat("word ", 40)
	got := cardExcerpt(long)
	if !strings.HasSuffix(got, "…") || strings.Contains(got, "  ") || len([]rune(strings.TrimSuffix(got, "…"))) > 140 {
		t.Fatalf("long %q", got)
	}
}

func TestWebAssets(t *testing.T) {
	js, err := webFS.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(js), "form.title") || !strings.Contains(string(js), "namedItem") || !strings.Contains(string(js), "previewGen") {
		t.Fatal("compose script should read fields with namedItem and ignore a stale preview")
	}
	theme, err := webFS.ReadFile("web/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{"crossbeam-theme", "data-theme", "localStorage", "theme-toggle"} {
		if !strings.Contains(string(theme), needle) {
			t.Errorf("theme script missing %s", needle)
		}
	}
	css, err := webFS.ReadFile("web/app.css")
	if err != nil {
		t.Fatal(err)
	}
	text := string(css)
	for _, needle := range []string{"#f7f4ef", "#1a2332", "#002868", "color-scheme: dark", `html[data-theme="light"]`, "focus-visible", "max-width: 800px"} {
		if !strings.Contains(text, needle) {
			t.Errorf("css missing %s", needle)
		}
	}
	html, err := webFS.ReadFile("web/templates.html")
	if err != nil {
		t.Fatal(err)
	}
	pageText := string(html)
	for _, needle := range []string{"/theme.js", `id="theme-toggle"`, "Dark mode"} {
		if !strings.Contains(pageText, needle) {
			t.Errorf("template missing %s", needle)
		}
	}
	for _, needle := range []string{"Texas Packet Radio Society", "Presented by", "/mark.svg", "/favicon.svg"} {
		if strings.Contains(pageText, needle) {
			t.Errorf("template still has %s", needle)
		}
	}
	if strings.Index(pageText, "/theme.js") > strings.Index(pageText, "/app.css") {
		t.Fatal("theme script must load before the stylesheet")
	}
	if strings.Index(pageText, `id="theme-toggle"`) > strings.Index(pageText, "{{if .Authed}}") {
		t.Fatal("theme toggle must stay outside the signed-in nav")
	}
	if _, err := ParseSocketMode("0666"); err == nil {
		t.Fatal("0666 accepted")
	}
	if _, err := ParseSocketMode("0600"); err != nil {
		t.Fatal(err)
	}
}

func TestLimiterKeepsLock(t *testing.T) {
	l := newLimiter()
	for i := 0; i < maxFailures; i++ {
		l.fail("victim")
	}
	if !l.locked("victim") {
		t.Fatal("victim was not locked")
	}
	id := make([]byte, 4)
	for i := 0; i < maxClients; i++ {
		id[0] = byte(i)
		id[1] = byte(i >> 8)
		l.fail(string(id))
	}
	if !l.locked("victim") {
		t.Fatal("a full table cleared the lock")
	}
}

func TestLimiterCountsInFlight(t *testing.T) {
	l := newLimiter()
	for i := 0; i < maxFailures; i++ {
		if !l.start("burst") {
			t.Fatalf("start %d", i)
		}
	}
	if l.start("burst") {
		t.Fatal("a burst passed the cap")
	}
	l.cancel("burst")
	if !l.start("burst") {
		t.Fatal("cancel did not free a sign-in slot")
	}
}

func TestRemoteIPIgnoresForwardedHeader(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "192.0.2.10:40000"
	req.Header.Set("X-Forwarded-For", "198.51.100.2")
	req.Header.Set("X-Real-IP", "203.0.113.5")
	if remoteIP(req) != "192.0.2.10" {
		t.Fatalf("remote %s", remoteIP(req))
	}
}

func TestCleanErrHidesInternals(t *testing.T) {
	if cleanErr(errors.New("title is empty")) != "title is empty" {
		t.Fatal("validation error was hidden")
	}
	for _, text := range []string{"sqlite: no such table", "open /var/lib/crossbeam/crossbeam.db", "bad\nline"} {
		if cleanErr(errors.New(text)) != "The change was rejected." {
			t.Fatalf("echoed %q", text)
		}
	}
}

func TestUntrustedRequestEdges(t *testing.T) {
	running, st, client := startPanel(t)
	anon := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	anon.Jar = nil
	for _, path := range []string{"/api/articles/1", "/api/articles/nope", "/articles/1", "/articles/no", "/bulletins/1", "/bulletins/no"} {
		res, err := anon.Get(running.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		readAll(t, res)
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %d", path, res.StatusCode)
		}
	}
	req, err := http.NewRequest(http.MethodPut, running.URL+"/api/articles/nope", strings.NewReader(`{"title":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "198.51.100.9")
	res, err := anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("put %d", res.StatusCode)
	}
	req, err = http.NewRequest(http.MethodPost, running.URL+"/login?password=test-password-1", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err = anon.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "The password is not right.") {
		t.Fatalf("query password %d %s", res.StatusCode, body)
	}

	res, err = client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	res, err = client.Get(running.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	token := csrfFrom(t, readAll(t, res))
	res, err = client.PostForm(running.URL+"/settings?csrf="+url.QueryEscape(token)+"&station.name=Evil", url.Values{
		"station.name": {"Kept"},
	})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("query csrf %d", res.StatusCode)
	}
	got, err := st.Settings(context.Background())
	if err != nil || got[settings.KeyName] == "Evil" || got[settings.KeyName] == "Kept" {
		t.Fatalf("query settings applied: %v %v", got, err)
	}
	res, err = client.PostForm(running.URL+"/settings?station.name=Evil", url.Values{
		"csrf":         {token},
		"station.name": {"Kept"},
	})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("body save %d", res.StatusCode)
	}
	got, err = st.Settings(context.Background())
	if err != nil || got[settings.KeyName] != "Kept" {
		t.Fatalf("stored %v %v", got, err)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache %s", res.Header.Get("Cache-Control"))
	}
}

func TestSavedRadioStaysOnTheForm(t *testing.T) {
	a := &app{tmpl: pageTmpl, version: "test"}
	current := settings.Defaults()
	current[settings.KeyRadioModel] = "999999"
	current[settings.KeyRadioDevice] = "/dev/serial/by-id/usb-saved-radio"
	current[settings.KeyRadioFrequency] = "145.03"
	current[settings.KeyRadioMode] = "USB"
	var buf strings.Builder
	err := a.tmpl.ExecuteTemplate(&buf, "page", page{
		Kind:        "settings",
		Fields:      a.fieldViews(context.Background(), current),
		RadioStatus: "the radio did not open",
		RadioOK:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{
		"Radio dial",
		"the radio did not open",
		`<option value="999999" selected>`,
		`<option value="/dev/serial/by-id/usb-saved-radio" selected>usb-saved-radio</option>`,
		`<option value="USB" selected>`,
		`name="radio.frequency" type="text" value="145.03"`,
		`<h2 class="group">AI assistant</h2>`,
		`<option value="ollama" selected>Ollama</option>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %s\n%s", want, html)
		}
	}
	if strings.Index(html, `<h2 class="group">MeshCore</h2>`) > strings.Index(html, `<h2 class="group">AI assistant</h2>`) {
		t.Fatal("AI settings are under the MeshCore heading")
	}
	if strings.Index(html, `<h2 class="group">AI assistant</h2>`) > strings.Index(html, `id="field-ai.enabled"`) {
		t.Fatal("AI heading is below the AI fields")
	}
	if strings.Count(html, `value="999999"`) != 1 || strings.Count(html, `value="/dev/serial/by-id/usb-saved-radio"`) != 1 {
		t.Fatal("saved radio was listed twice")
	}
}

func TestRejectedSettingsKeepTheDraft(t *testing.T) {
	st := openState(t)
	if err := st.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	running, err := Start(context.Background(), st, Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	client := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	res, err := client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	res, err = client.Get(running.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	token := csrfFrom(t, readAll(t, res))
	res, err = client.PostForm(running.URL+"/settings", url.Values{
		"csrf":             {token},
		"station.callsign": {"N0CALL"},
		"radio.frequency":  {"99999"},
	})
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d", res.StatusCode)
	}
	if !strings.Contains(page, `name="station.callsign"`) || !strings.Contains(page, `value="N0CALL"`) || !strings.Contains(page, `value="99999"`) {
		t.Fatalf("draft was dropped\n%s", page)
	}
	got, err := st.Settings(context.Background())
	if err != nil || got[settings.KeyCallsign] != "" || got[settings.KeyRadioFrequency] != "" {
		t.Fatalf("stored %v %v", got, err)
	}
}

func TestRadioFailureDoesNotUndoTheSave(t *testing.T) {
	st := openState(t)
	if err := st.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	tuner := &fakeRadio{err: errors.New("the radio did not open"), note: "the radio did not open"}
	running, err := Start(context.Background(), st, Config{Listen: "127.0.0.1:0", Radio: tuner})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	client := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	res, err := client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	res, err = client.Get(running.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	token := csrfFrom(t, page)
	res, err = client.PostForm(running.URL+"/settings", url.Values{
		"csrf":         {token},
		"station.name": {"Home"},
	})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save %d", res.StatusCode)
	}
	if tuner.calls != 1 || tuner.last[settings.KeyName] != "Home" {
		t.Fatalf("sync %+v", tuner)
	}
	got, err := st.Settings(context.Background())
	if err != nil || got[settings.KeyName] != "Home" {
		t.Fatalf("stored %v %v", got, err)
	}
	res, err = client.Get(running.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if !strings.Contains(page, "the radio did not open") {
		t.Fatalf("status missing\n%s", page)
	}
	req, err := http.NewRequest(http.MethodPut, running.URL+"/api/settings", strings.NewReader(`{"station.name":"Away"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Away") {
		t.Fatalf("put %d %s", res.StatusCode, body)
	}
	if tuner.calls != 2 {
		t.Fatalf("calls %d", tuner.calls)
	}
	tuner.err = nil
	req, err = http.NewRequest(http.MethodPut, running.URL+"/api/settings", strings.NewReader(`{"radio.model":"nope"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusBadRequest || tuner.calls != 2 {
		t.Fatalf("bad model synced the radio: %d calls %d", res.StatusCode, tuner.calls)
	}
}

type fakeRadio struct {
	err   error
	note  string
	ok    bool
	calls int
	last  map[string]string
}

func (f *fakeRadio) Sync(_ context.Context, current map[string]string) error {
	f.calls++
	f.last = current
	if f.err != nil {
		f.note = f.err.Error()
		f.ok = false
		return f.err
	}
	f.ok = true
	return nil
}

func (f *fakeRadio) Status() (string, bool) {
	return f.note, f.ok
}

func TestIdentitiesAndPublicURL(t *testing.T) {
	running, st, client := startPanel(t)
	base := running.URL
	res, err := client.PostForm(base+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if _, err := st.Apply(context.Background(), map[string]string{
		settings.KeyAIEnabled: "true",
		settings.KeyAIMesh:    "true",
		settings.KeyAIURL:     "http://203.0.113.5:11434",
	}); err != nil {
		t.Fatal(err)
	}
	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if !strings.Contains(page, ai.URLWarningText) || !strings.Contains(page, "No one is pinned.") || !strings.Contains(page, "No relayed posts.") {
		t.Fatalf("settings warning %s", page)
	}
	token := csrfFrom(t, page)
	res, err = client.PostForm(base+"/identity", url.Values{"op": {"pin"}, "target": {"meshcore:aabbccddeeff"}, "call": {"K5ABC"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf %d", res.StatusCode)
	}
	post := func(path string, form url.Values, want int) string {
		t.Helper()
		form.Set("csrf", token)
		res, err := client.PostForm(base+path, form)
		if err != nil {
			t.Fatal(err)
		}
		body := readAll(t, res)
		if res.StatusCode != want {
			t.Fatalf("%s %v: %d %s", path, form, res.StatusCode, body)
		}
		res, err = client.Get(base + "/settings")
		if err != nil {
			t.Fatal(err)
		}
		page := readAll(t, res)
		token = csrfFrom(t, page)
		return page
	}
	page = post("/identity", url.Values{"op": {"pin"}, "target": {"meshcore:aabbccddeeff"}, "call": {"k5abc"}}, http.StatusSeeOther)
	if !strings.Contains(page, "K5ABC") || !strings.Contains(page, "meshcore:aabbccddeeff") {
		t.Fatalf("pinned page %s", page)
	}
	post("/identity", url.Values{"op": {"pin"}, "target": {"meshcore:010203040506"}, "call": {"K5ABC"}}, http.StatusBadRequest)
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyCallsign: "K5LEB", settings.KeyRelayReview: "true"}); err != nil {
		t.Fatal(err)
	}
	ids := identity.New(st, nil)
	who := identity.Who{Network: identity.NetMesh, Address: "aabbccddeeff"}
	if reply := ids.Relay(context.Background(), who, "SEND ALL @ TX Held post\nhello there\n."); !strings.Contains(reply, "waiting") {
		t.Fatalf("relay %q", reply)
	}
	page = post("/identity", url.Values{"op": {"unpin"}, "target": {"nonsense"}}, http.StatusBadRequest)
	if !strings.Contains(page, "Held post") || !strings.Contains(page, "hello there") || !strings.Contains(page, "Approve") {
		t.Fatalf("held page %s", page)
	}
	posts, _ := st.RelayPosts(context.Background(), 5)
	page = post("/relay", url.Values{"op": {"approve"}, "id": {strconv.FormatInt(posts[0].ID, 10)}}, http.StatusSeeOther)
	if !strings.Contains(page, "queued") {
		t.Fatalf("approved page %s", page)
	}
	page = post("/identity", url.Values{"op": {"block"}, "target": {"K5ABC"}, "reason": {"test"}}, http.StatusSeeOther)
	if !strings.Contains(page, "Unblock") {
		t.Fatalf("blocked page %s", page)
	}
	if all, _ := st.AllArticles(context.Background()); len(all) != 0 {
		t.Fatalf("the blocked user's queued post is still an article: %d", len(all))
	}
	post("/identity", url.Values{"op": {"unblock"}, "target": {"K5ABC"}}, http.StatusSeeOther)
	page = post("/identity", url.Values{"op": {"unpin"}, "target": {"K5ABC"}}, http.StatusSeeOther)
	if !strings.Contains(page, "No one is pinned.") {
		t.Fatalf("unpinned page %s", page)
	}
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyAIURL: "http://127.0.0.1:11434"}); err != nil {
		t.Fatal(err)
	}
	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if strings.Contains(page, ai.URLWarningText) {
		t.Fatal("a private address was warned")
	}
}

func TestFirstPassword(t *testing.T) {
	st := openState(t)
	running, err := Start(context.Background(), st, Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	client := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	base := running.URL
	res, err := client.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/setup" {
		t.Fatalf("home %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = client.Get(base + "/login")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/setup" {
		t.Fatalf("login %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/setup" {
		t.Fatalf("settings %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = client.Get(base + "/setup")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("setup %d %s", res.StatusCode, page)
	}
	for _, rule := range store.PasswordRules() {
		if !strings.Contains(page, rule) {
			t.Fatalf("setup page missing %q", rule)
		}
	}
	if !strings.Contains(page, "Set the sysop password") || !strings.Contains(page, "Repeat the password") || !strings.Contains(page, `id="theme-toggle"`) || !strings.Contains(page, "Dark mode") {
		t.Fatalf("setup page %s", page)
	}
	res, err = client.PostForm(base+"/setup", url.Values{"password": {"short"}, "repeat": {"short"}})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(page, "at least 8") {
		t.Fatalf("short %d %s", res.StatusCode, page)
	}
	res, err = client.PostForm(base+"/setup", url.Values{"password": {"test-password-1"}, "repeat": {"test-password-2"}})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(page, store.PasswordMatchRule()) {
		t.Fatalf("mismatch %d %s", res.StatusCode, page)
	}
	has, err := st.HasPassword(context.Background())
	if err != nil || has {
		t.Fatalf("password stored early %v %v", has, err)
	}
	res, err = client.PostForm(base+"/setup", url.Values{"password": {"test-password-1"}, "repeat": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/bulletins" || !strings.Contains(res.Header.Get("Set-Cookie"), "Secure") {
		t.Fatalf("save %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = client.Get(base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "Start here") {
		t.Fatalf("board %d %s", res.StatusCode, page)
	}
	other := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	res, err = other.PostForm(base+"/setup", url.Values{"password": {"replacement-1"}, "repeat": {"replacement-1"}})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusConflict || !strings.Contains(page, "already set") {
		t.Fatalf("second %d %s", res.StatusCode, page)
	}
	ok, err := st.CheckPassword(context.Background(), "test-password-1")
	if err != nil || !ok {
		t.Fatalf("first password %v %v", ok, err)
	}
	ok, err = st.CheckPassword(context.Background(), "replacement-1")
	if err != nil || ok {
		t.Fatalf("replacement stored %v %v", ok, err)
	}
	res, err = other.Get(base + "/setup")
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("setup after save %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = other.PostForm(base+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/bulletins" {
		t.Fatalf("later login %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func startPanel(t *testing.T) (*Running, *store.Store, *http.Client) {
	t.Helper()
	st := openState(t)
	if err := st.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	running, err := Start(context.Background(), st, Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	return running, st, trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
}

func openState(t *testing.T) *store.Store {
	t.Helper()
	return openAt(t, filepath.Join(t.TempDir(), "state"))
}

func openAt(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func trustClient(t *testing.T, certPath string) *http.Client {
	t.Helper()
	pemBytes, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		t.Fatal("certificate")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		},
	}
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func csrfFrom(t *testing.T, body string) string {
	t.Helper()
	const needle = `name="csrf" value="`
	i := strings.Index(body, needle)
	if i < 0 {
		t.Fatalf("csrf not in %s", body)
	}
	rest := body[i+len(needle):]
	j := strings.Index(rest, `"`)
	if j != 64 {
		t.Fatalf("csrf length %d", j)
	}
	return rest[:j]
}
