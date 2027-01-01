// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"maps"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func TestFirstRunCleanup(t *testing.T) {
	ctx := context.Background()
	running, st, client := startPanel(t)
	base := running.URL
	post := func(path string, form url.Values) (int, string, string) {
		t.Helper()
		res, err := client.PostForm(base+path, form)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, res.Header.Get("Location"), readAll(t, res)
	}
	code, _, _ := post("/login", url.Values{"password": {"test-password-1"}})
	if code != http.StatusSeeOther {
		t.Fatalf("login %d", code)
	}
	get := func(path string) string {
		t.Helper()
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		return readAll(t, res)
	}
	has := func(label, body string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s missing %q", label, want)
			}
		}
	}
	lacks := func(label, body string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if strings.Contains(body, want) {
				t.Errorf("%s unexpectedly contains %q", label, want)
			}
		}
	}

	initial := get("/settings")
	lacks("initial settings", initial, "Settings saved.", "Restart needed.", `class="brand-station"`)
	advanced := `<details class="advanced-settings">`
	has("initial settings", initial, advanced)
	split := strings.SplitN(initial, advanced, 2)
	if len(split) != 2 {
		t.Fatal("no advanced section")
	}
	if !strings.Contains(split[1], "Save settings") {
		t.Fatal("advanced section has no save button after it")
	}
	for _, f := range settings.Schema {
		needle := `<p class="setting-key">` + f.Key
		total := strings.Count(initial, needle+"<") + strings.Count(initial, needle+" <")
		if total != 1 {
			t.Errorf("%s rendered %d times", f.Key, total)
		}
		inEssential := strings.Contains(split[0], needle+"<") || strings.Contains(split[0], needle+" <")
		if inEssential != settings.Essential(f.Key) {
			t.Errorf("%s in wrong section", f.Key)
		}
	}
	q := func(s string) string { return strings.ReplaceAll(s, `'`, `"`) }
	has("restart labels", initial,
		q("kiss.tnc <span class='restart-note'>· Needs restart</span>"),
		q("telnet.listen <span class='restart-note'>· Needs restart</span>"),
		"bulletin.to</p>")
	has("initial home", get("/bulletins"), "Start here", "The sysop password is set.", "save your callsign")

	token := csrfFrom(t, initial)
	save := func(form url.Values) string {
		t.Helper()
		form.Set("csrf", token)
		code, location, body := post("/settings", form)
		if code != http.StatusSeeOther || location != "/settings?saved=1" {
			t.Fatalf("save %d %q %s", code, location, body)
		}
		return get(location)
	}

	live := save(url.Values{"station.name": {"Home"}, "bulletin.to": {"ALL"}})
	has("live save", live, "Settings saved.", q("<span class='brand-station'>Home</span>"))
	lacks("live save", live, "Restart needed.")

	saved := save(url.Values{"station.callsign": {" k5leb-1 "}})
	has("callsign save", saved, "Settings saved.", "Restart needed.", "Callsign (station.callsign)", "sudo systemctl restart crossbeam", q("<span class='brand-full'>K5LEB-1</span>"))
	current, err := st.Settings(ctx)
	if err != nil || current[settings.KeyCallsign] != "K5LEB-1" {
		t.Fatalf("saved callsign %q, %v", current[settings.KeyCallsign], err)
	}
	lacks("plain settings", get("/settings"), "Settings saved.")
	has("persisting notice", get("/settings"), "Restart needed.")
	has("home after callsign", get("/bulletins"), "Start here", "Your callsign is saved.", "one bulletin", "sudo systemctl restart crossbeam")

	code, _, rejected := post("/settings", url.Values{"csrf": {token}, "telnet.listen": {"invalid"}})
	if code != http.StatusBadRequest {
		t.Fatalf("rejected save %d", code)
	}
	lacks("rejected save", rejected, "Settings saved.")
	has("rejected save", rejected, q("<details class='advanced-settings' open>"))

	// Use a modem address that does not answer, even if this computer
	// already runs a modem on the default port.
	unused, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unusedAddr := unused.Addr().String()
	unused.Close()
	save(url.Values{"kiss.tnc": {unusedAddr}})

	if _, err := st.SaveArticle(ctx, store.ArticleIn{Title: "Hello", Body: "One bulletin.", Now: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	has("home after bulletin", get("/bulletins"), "Start here", "A bulletin is on the board.", q("href='/radio'"))

	modem, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer modem.Close()
	addr := modem.Addr().String()
	if _, err := st.Apply(ctx, map[string]string{settings.KeyKiss: addr}); err != nil {
		t.Fatal(err)
	}
	running.RecordKiss(addr)
	lacks("wizard applied modem", get("/settings"), "Modem address (kiss.tnc)")
	complete := get("/bulletins")
	lacks("completed home", complete, "<h2>Start here</h2>")
	has("completed home with pending restart", complete, "Restart needed.")

	if err := running.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := Start(ctx, st, Config{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		restarted.Close()
		restarted.Wait()
	}()
	client = trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	base = restarted.URL
	post("/login", url.Values{"password": {"test-password-1"}})
	lacks("after restart", get("/settings"), "Restart needed.")
	lacks("after restart home", get("/bulletins"), "<h2>Start here</h2>", "Restart needed.")
}

func TestRestartDependsOnRunningConnections(t *testing.T) {
	initial := settings.Defaults()
	a := &app{}
	a.recordInitial(initial)

	off := maps.Clone(initial)
	off[settings.KeyKiss] = ""
	off[settings.KeyTelnetListen] = ""
	off[settings.KeyFBBListen] = ""
	off[settings.KeyCallsign] = "K5LEB"
	if got := a.pendingRestart(off); len(got) != 0 {
		t.Errorf("local-only station asked for restart: %v", got)
	}

	mesh := maps.Clone(off)
	mesh[settings.KeyCallsign] = ""
	mesh[settings.KeyMesh] = "/dev/ttyACM0"
	mesh[settings.KeyName] = "Home"
	a.recordInitial(mesh)
	changed := maps.Clone(mesh)
	changed[settings.KeyName] = "Club"
	got := a.pendingRestart(changed)
	if len(got) != 1 || !strings.Contains(got[0], "station.name") {
		t.Errorf("MeshCore name change: %v", got)
	}
	if got := a.pendingRestart(mesh); len(got) != 0 {
		t.Errorf("reverted change: %v", got)
	}
}
