// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// callPanel sends one request straight to the panel handler with the
// given client address, so a test can act as another computer.
func callPanel(t *testing.T, running *Running, local bool, method, target, remote string, form url.Values, header http.Header) (int, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, "https://"+running.Listen+target, body)
	req.Host = running.Listen
	req.RemoteAddr = remote
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	running.app.handler(local).ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestSetupCodeLockdown(t *testing.T) {
	st := openState(t)
	running, err := Start(context.Background(), st, Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	code := running.SetupCode(context.Background())
	if len(code) != setupCodeLength+1 || code[setupCodeLength/2] != '-' {
		t.Fatalf("setup code shape %q", code)
	}
	const remote = "192.0.2.10:40000"
	password := url.Values{"password": {"test-password-1"}, "repeat": {"test-password-1"}}
	withCode := func(c string) url.Values {
		v := url.Values{"password": {"test-password-1"}, "repeat": {"test-password-1"}}
		if c != "" {
			v.Set("code", c)
		}
		return v
	}
	isForm := func(page string) bool { return strings.Contains(page, "Repeat the password") }
	isCodePage := func(page string) bool { return strings.Contains(page, "Enter the setup code") }

	// Loopback is allowed without a code, over IPv4 and IPv6.
	for _, addr := range []string{"127.0.0.1:50000", "[::1]:50000", "[::ffff:127.0.0.1]:50000"} {
		status, page := callPanel(t, running, false, http.MethodGet, "/setup", addr, nil, nil)
		if status != http.StatusOK || !isForm(page) {
			t.Fatalf("loopback %s GET %d %s", addr, status, page)
		}
	}

	// Another computer without the code gets the explanation page.
	status, page := callPanel(t, running, false, http.MethodGet, "/setup", remote, nil, nil)
	if status != http.StatusForbidden || !isCodePage(page) || isForm(page) || !strings.Contains(page, "journalctl") {
		t.Fatalf("remote GET without code %d %s", status, page)
	}
	// A code in the address does not count.
	status, page = callPanel(t, running, false, http.MethodGet, "/setup?code="+url.QueryEscape(code), remote, nil, nil)
	if status != http.StatusForbidden || isForm(page) {
		t.Fatalf("remote GET with code in query %d %s", status, page)
	}
	// Proxy headers do not make another computer look local.
	spoof := http.Header{"X-Forwarded-For": {"127.0.0.1"}, "X-Real-Ip": {"127.0.0.1"}, "Forwarded": {"for=127.0.0.1"}}
	status, page = callPanel(t, running, false, http.MethodGet, "/setup", remote, nil, spoof)
	if status != http.StatusForbidden || isForm(page) {
		t.Fatalf("remote GET with forwarded loopback %d %s", status, page)
	}
	status, page = callPanel(t, running, false, http.MethodPost, "/setup", remote, password, spoof)
	if status != http.StatusForbidden || isForm(page) {
		t.Fatalf("remote POST without code %d %s", status, page)
	}
	if has, _ := st.HasPassword(context.Background()); has {
		t.Fatal("remote POST without code set the password")
	}

	// A wrong code is refused, on the code form and on the password form.
	status, page = callPanel(t, running, false, http.MethodPost, "/setup", remote, url.Values{"code": {"AAAAA-AAAAA"}}, nil)
	if status != http.StatusForbidden || !strings.Contains(page, "That setup code is not right.") || isForm(page) {
		t.Fatalf("remote wrong code %d %s", status, page)
	}
	status, page = callPanel(t, running, false, http.MethodPost, "/setup", remote, withCode("AAAAA-AAAAA"), nil)
	if status != http.StatusForbidden || isForm(page) {
		t.Fatalf("remote password with wrong code %d %s", status, page)
	}
	if has, _ := st.HasPassword(context.Background()); has {
		t.Fatal("remote POST with wrong code set the password")
	}

	// The right code opens the password form, in any case and without the dash.
	lower := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	status, page = callPanel(t, running, false, http.MethodPost, "/setup", remote, url.Values{"code": {lower}}, nil)
	if status != http.StatusOK || !isForm(page) || !strings.Contains(page, `name="code" value="`+code+`"`) {
		t.Fatalf("remote right code %d %s", status, page)
	}
	// A bad password from another computer keeps the code on the form.
	bad := withCode(code)
	bad.Set("repeat", "test-password-2")
	status, page = callPanel(t, running, false, http.MethodPost, "/setup", remote, bad, nil)
	if status != http.StatusBadRequest || !isForm(page) || !strings.Contains(page, `name="code"`) {
		t.Fatalf("remote mismatch %d %s", status, page)
	}

	// The local socket reports the code to crossbeam status.
	status, body := callPanel(t, running, true, http.MethodGet, "/api/status", "@", nil, nil)
	if status != http.StatusOK || !strings.Contains(body, `"setup_code":"`+code+`"`) {
		t.Fatalf("local status %d %s", status, body)
	}

	// The right code saves the password.
	status, page = callPanel(t, running, false, http.MethodPost, "/setup", remote, withCode(code), nil)
	if status != http.StatusSeeOther {
		t.Fatalf("remote save with right code %d %s", status, page)
	}
	if ok, err := st.CheckPassword(context.Background(), "test-password-1"); err != nil || !ok {
		t.Fatalf("password not saved %v %v", ok, err)
	}

	// The code is dead after setup.
	if got := running.SetupCode(context.Background()); got != "" {
		t.Fatalf("setup code still live after setup: %q", got)
	}
	status, body = callPanel(t, running, true, http.MethodGet, "/api/status", "@", nil, nil)
	if status != http.StatusOK || strings.Contains(body, "setup_code") {
		t.Fatalf("local status after setup %d %s", status, body)
	}
	status, page = callPanel(t, running, false, http.MethodPost, "/setup", remote, url.Values{"code": {code}}, nil)
	if isForm(page) || strings.Contains(page, "Set the sysop password") {
		t.Fatalf("code accepted after setup %d %s", status, page)
	}
	status, page = callPanel(t, running, false, http.MethodGet, "/setup", remote, nil, nil)
	if status != http.StatusSeeOther {
		t.Fatalf("setup GET after setup %d %s", status, page)
	}
}

func TestSetupFromLoopbackNeedsNoCode(t *testing.T) {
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
	res, err := client.PostForm(running.URL+"/setup", url.Values{"password": {"test-password-1"}, "repeat": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/bulletins" {
		t.Fatalf("loopback save %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestNoSetupCodeWhenPasswordExists(t *testing.T) {
	running, _, _ := startPanel(t)
	if got := running.SetupCode(context.Background()); got != "" {
		t.Fatalf("setup code made although a password is set: %q", got)
	}
	status, body := callPanel(t, running, true, http.MethodGet, "/api/status", "@", nil, nil)
	if status != http.StatusOK || strings.Contains(body, "setup_code") {
		t.Fatalf("local status %d %s", status, body)
	}
}

func TestSetupCodeGuessesAreLimited(t *testing.T) {
	st := openState(t)
	running, err := Start(context.Background(), st, Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		running.Close()
		running.Wait()
	})
	last := 0
	for i := 0; i < maxFailures+1; i++ {
		last, _ = callPanel(t, running, false, http.MethodPost, "/setup", "192.0.2.10:40000", url.Values{"code": {"AAAAA-AAAAA"}}, nil)
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("after %d wrong codes status %d", maxFailures+1, last)
	}
	// During the lockout, even the right code is refused from that address.
	code := running.SetupCode(context.Background())
	for _, form := range []url.Values{
		{"code": {code}},
		{"code": {code}, "password": {"test-password-1"}, "repeat": {"test-password-1"}},
	} {
		status, page := callPanel(t, running, false, http.MethodPost, "/setup", "192.0.2.10:40000", form, nil)
		if status != http.StatusTooManyRequests || strings.Contains(page, "Repeat the password") {
			t.Fatalf("locked address with right code %d %s", status, page)
		}
	}
	if has, err := st.HasPassword(context.Background()); err != nil || has {
		t.Fatalf("locked address changed password: has=%t err=%v", has, err)
	}
	// Another address is not locked out, and the right code still works there.
	status, page := callPanel(t, running, false, http.MethodPost, "/setup", "192.0.2.11:40000", url.Values{"code": {code}}, nil)
	if status != http.StatusOK || !strings.Contains(page, "Repeat the password") {
		t.Fatalf("other address %d %s", status, page)
	}
}

func TestSetupCodeMatching(t *testing.T) {
	if setupCodeMatches("", "") || setupCodeMatches("ABCDE-FGHJK", "") {
		t.Fatal("empty code matched")
	}
	if !setupCodeMatches("abcde fghjk", "ABCDE-FGHJK") {
		t.Fatal("same code did not match")
	}
	if setupCodeMatches("ABCDE-FGHJL", "ABCDE-FGHJK") || setupCodeMatches("ABCDE", "ABCDE-FGHJK") {
		t.Fatal("different code matched")
	}
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		c, err := newSetupCode()
		if err != nil {
			t.Fatal(err)
		}
		for _, ch := range strings.ReplaceAll(c, "-", "") {
			if !strings.ContainsRune(setupCodeAlphabet, ch) {
				t.Fatalf("code %q has %q", c, ch)
			}
		}
		seen[c] = true
	}
	if len(seen) < 20 {
		t.Fatal("codes repeat")
	}
}
