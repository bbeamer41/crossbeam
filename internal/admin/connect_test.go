// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/kiss"
	"github.com/bbeamer41/crossbeam/internal/link"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

func TestConnectPageDoesNotDial(t *testing.T) {
	running, st, client := startPanel(t)
	base := running.URL
	loginPanel(t, client, base)
	var dials atomic.Int32
	running.SetRadioCall(func(context.Context, string, string) (io.ReadWriteCloser, error) {
		dials.Add(1)
		return nil, errors.New("open /var/lib/crossbeam/crossbeam.db: sqlite busy")
	})

	page := getPage(t, client, base+"/connect")
	if strings.Contains(page, `href="/connect"`) || !strings.Contains(page, "Save your callsign first.") {
		t.Fatalf("before a callsign %s", page)
	}
	code, page := postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	if code != http.StatusBadRequest || !strings.Contains(page, "Save your callsign first.") || dials.Load() != 0 {
		t.Fatalf("early connect %d dials %d %s", code, dials.Load(), page)
	}

	if _, err := st.Apply(context.Background(), map[string]string{
		settings.KeyCallsign: "K5LEB",
		settings.KeyKiss:     "",
	}); err != nil {
		t.Fatal(err)
	}
	page = getPage(t, client, base+"/connect")
	promptAt := strings.Index(page, `href="/prompt"`)
	connectAt := strings.Index(page, `href="/connect"`)
	if promptAt < 0 || connectAt < promptAt {
		t.Fatal("Connect is not next to Prompt")
	}
	if !strings.Contains(page, "The radio is not on yet.") || !strings.Contains(page, `href="/radio"`) || strings.Contains(page, `id="connect-call"`) || dials.Load() != 0 {
		t.Fatalf("empty modem %d %s", dials.Load(), page)
	}
	t.Logf("state radio-not-on: The radio is not on yet. Open the radio wizard. dials=%d", dials.Load())
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(page), "The radio is not on yet. Open the radio wizard.") || dials.Load() != 0 {
		t.Fatalf("empty post %d dials %d %s", code, dials.Load(), alertText(page))
	}

	closed := closedTCP(t)
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyKiss: closed}); err != nil {
		t.Fatal(err)
	}
	page = getPage(t, client, base+"/connect")
	if !strings.Contains(page, "The radio is not on yet.") || strings.Contains(page, `id="connect-call"`) || strings.Contains(page, "<button type=\"submit\">Connect</button>") || dials.Load() != 0 {
		t.Fatalf("unanswered modem %d %s", dials.Load(), page)
	}
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	if code != http.StatusBadRequest || dials.Load() != 0 || strings.Contains(page, closed) {
		t.Fatalf("unanswered post %d dials %d", code, dials.Load())
	}

	if _, err := st.Apply(context.Background(), map[string]string{
		settings.KeyKiss: "/dev/serial/by-id/usb-Mobilinkd_TNC3_ABC",
	}); err != nil {
		t.Fatal(err)
	}
	page = getPage(t, client, base+"/connect")
	if !strings.Contains(page, `id="connect-call"`) || !strings.Contains(page, "<button type=\"submit\">Connect</button>") || !strings.Contains(page, "Connect keys the radio on the packet frequency already set.") || !strings.Contains(page, "The radio stays on its current dial.") || !strings.Contains(page, "?, LIST, READ, and BYE") || dials.Load() != 0 {
		t.Fatalf("ready page %d %s", dials.Load(), page)
	}
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {" "}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(page), "callsign is empty") || dials.Load() != 0 {
		t.Fatalf("empty call %d %s", code, alertText(page))
	}
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-99"}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(page), "callsign must be 1 to 6 letters or digits with an optional SSID from 0 to 15") || dials.Load() != 0 {
		t.Fatalf("bad call %d %s", code, alertText(page))
	}

	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyRadioFrequency: "145.030"}); err != nil {
		t.Fatal(err)
	}
	page = getPage(t, client, base+"/connect")
	if !strings.Contains(page, "The packet frequency already set is 145.03 MHz.") || dials.Load() != 0 {
		t.Fatalf("frequency %s", page)
	}
	code, _ = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	if code != http.StatusOK {
		t.Fatalf("dial post %d", code)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return dials.Load() == 1 && strings.Contains(alertText(getPage(t, client, base+"/connect")), "The connection failed.")
	})
	page = getPage(t, client, base+"/connect")
	if strings.Contains(page, "/var/lib/crossbeam") || strings.Contains(page, "sqlite") || strings.Contains(page, "crossbeam.db") {
		t.Fatalf("path leaked %s", page)
	}
	remembered, err := os.ReadFile(filepath.Join(st.Dir(), "radio-calls"))
	if err != nil {
		t.Fatal(err)
	}
	if string(remembered) != "W1AW-1\n" || strings.Contains(string(remembered), "BBS") {
		t.Fatalf("remembered %q", remembered)
	}
	info, err := os.Stat(filepath.Join(st.Dir(), "radio-calls"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
	if !strings.Contains(page, `name="call" value="W1AW-1"`) {
		t.Fatalf("recent %s", page)
	}
}

func TestConnectOnTheRadio(t *testing.T) {
	kissLn := listenLocal(t)
	defer kissLn.Close()
	udpLn := listenLocalUDP(t)
	defer udpLn.Close()
	telnetLn := listenLocal(t)
	defer telnetLn.Close()
	var telnetN atomic.Int32
	go func() {
		for {
			c, err := telnetLn.Accept()
			if err != nil {
				return
			}
			telnetN.Add(1)
			c.Close()
		}
	}()
	box := newKissBox(t, kissLn, mustParse(t, "K5LEB"), mustParse(t, "W1AW-1"))
	var udpSABM atomic.Int32
	go countUDPSABM(udpLn, mustParse(t, "W1AW-1"), &udpSABM)

	running, st, client := startPanel(t)
	base := running.URL
	loginPanel(t, client, base)
	peer := "W1AW-1@" + udpLn.LocalAddr().String()
	telnetPeer := "W1AW-1@" + telnetLn.Addr().String()
	if _, err := st.Apply(context.Background(), map[string]string{
		settings.KeyCallsign:       "K5LEB",
		settings.KeyKiss:           kissLn.Addr().String(),
		settings.KeyLinkPeers:      peer,
		settings.KeyTelnetPeers:    telnetPeer,
		settings.KeyRadioFrequency: "145.030",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveArticle(context.Background(), store.ArticleIn{
		Title: "Hello", Author: "K5LEB", Created: "2026-10-18T15:04:05Z", Body: "The net meets.",
	}); err != nil {
		t.Fatal(err)
	}
	node, err := link.Listen(link.Config{
		Bind: "127.0.0.1:0", Local: mustParse(t, "K5LEB"),
		Kiss: kissLn.Addr().String(), KissRetry: 20 * time.Millisecond,
		Peers: peer, TelnetPeers: telnetPeer,
		T1: 200 * time.Millisecond, N2: 30,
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

	page := getPage(t, client, base+"/connect")
	if !strings.Contains(page, `id="connect-call"`) || strings.Contains(page, kissLn.Addr().String()) || dials.Load() != 0 {
		t.Fatalf("render dialed %d %s", dials.Load(), page)
	}
	started := time.Now()
	code, page := postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	elapsed := time.Since(started)
	if code != http.StatusOK || elapsed > 2*time.Second || !strings.Contains(page, "Calling W1AW-1 on the radio.") || !strings.Contains(page, ">Stop<") {
		t.Fatalf("calling %d %s %s", code, elapsed, page)
	}
	waitUntil(t, 4*time.Second, func() bool { return box.sabmCount() > 0 })
	snap := connectSnap(t, client, base)
	if snap.Phase != "calling" || snap.Call != "W1AW-1" {
		t.Fatalf("still calling %+v", snap)
	}
	code, page = postConnect(t, client, base, page, url.Values{"op": {"stop"}})
	if code != http.StatusOK || !strings.Contains(alertText(page), "The call was stopped.") || strings.Contains(page, "Connected to") {
		t.Fatalf("stop %d %s", code, page)
	}
	t.Logf("state calling-stopped: %s", alertText(page))
	snap = connectSnap(t, client, base)
	if snap.Phase != "ended" || dials.Load() != 1 {
		t.Fatalf("after stop %+v dials %d", snap, dials.Load())
	}

	box.allow.Store(true)
	page = getPage(t, client, base+"/connect")
	started = time.Now()
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"w1aw-1"}})
	if code != http.StatusOK || time.Since(started) > 2*time.Second {
		t.Fatalf("again %d %s %s", code, time.Since(started), page)
	}
	if !strings.Contains(page, "Calling W1AW-1 on the radio.") && !strings.Contains(page, "Connected to W1AW-1 on the radio.") {
		t.Fatalf("again %s", page)
	}
	snap = waitConnect(t, client, base, func(s connectJSON) bool {
		return s.Phase == "up" && strings.Contains(s.Transcript, "W1AW-1 BBS")
	})
	if strings.Contains(snap.Transcript, "LIST") {
		t.Fatalf("banner waited for Send %q", snap.Transcript)
	}
	page = getPage(t, client, base+"/connect")
	if !strings.Contains(page, "Connected to W1AW-1 on the radio.") || !strings.Contains(page, "W1AW-1 BBS") || !strings.Contains(page, "?, LIST, READ, and BYE") || !strings.Contains(page, "145.03 MHz") || !strings.Contains(page, ">Disconnect<") || strings.Contains(page, kissLn.Addr().String()) {
		t.Fatalf("connected %s", page)
	}
	t.Logf("state connected: %s | %s", "Connected to W1AW-1 on the radio.", snap.Transcript)
	if dials.Load() != 2 || udpSABM.Load() != 0 || telnetN.Load() != 0 {
		t.Fatalf("path dials %d udp %d telnet %d", dials.Load(), udpSABM.Load(), telnetN.Load())
	}

	bulletins := getPage(t, client, base+"/bulletins")
	if !strings.Contains(bulletins, "Hello") {
		t.Fatal("bulletins")
	}
	_ = getPage(t, client, base+"/settings")
	page = getPage(t, client, base+"/connect")
	if !strings.Contains(page, "W1AW-1 BBS") || !strings.Contains(page, "Connected to W1AW-1 on the radio.") {
		t.Fatalf("returned %s", page)
	}
	snap = connectSnap(t, client, base)
	if snap.Phase != "up" || !strings.Contains(snap.Transcript, "W1AW-1 BBS") {
		t.Fatalf("same session %+v", snap)
	}

	prompt := getPage(t, client, base+"/prompt")
	if !strings.Contains(prompt, "It stays on this computer.") {
		t.Fatalf("prompt lede %s", prompt)
	}
	prompt = postPrompt(t, client, base, prompt, "LIST")
	if !strings.Contains(transcriptFrom(t, prompt), "K5LEB> LIST") || !strings.Contains(transcriptFrom(t, prompt), "Hello") {
		t.Fatalf("local list %s", transcriptFrom(t, prompt))
	}
	if strings.Contains(box.text(), "LIST") || strings.Contains(box.text(), "The net meets.") || dials.Load() != 2 {
		t.Fatalf("prompt touched the radio %q dials %d", box.text(), dials.Load())
	}
	prompt = postPrompt(t, client, base, prompt, "BYE")
	if !strings.Contains(prompt, "Bye") || !strings.Contains(prompt, "This page stayed open.") {
		t.Fatalf("prompt bye %s", prompt)
	}
	snap = connectSnap(t, client, base)
	if snap.Phase != "up" || !strings.Contains(snap.Transcript, "W1AW-1 BBS") {
		t.Fatalf("prompt bye dropped the radio %+v", snap)
	}

	page = getPage(t, client, base+"/connect")
	code, page = postConnect(t, client, base, page, url.Values{"op": {"send"}, "line": {"LIST"}})
	if code != http.StatusOK {
		t.Fatalf("send %d %s", code, page)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(box.text(), "LIST") {
		if time.Now().After(deadline) {
			t.Fatalf("peer missed LIST\n%s", box.recent())
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap = connectSnap(t, client, base)
	if !strings.Contains(snap.Transcript, "> LIST") || snap.Phase != "up" {
		t.Fatalf("sent %+v", snap)
	}

	other := trustClient(t, filepath.Join(st.Dir(), "tls", "cert.pem"))
	loginPanel(t, other, base)
	otherPage := getPage(t, other, base+"/connect")
	if !strings.Contains(otherPage, "W1AW-1 BBS") || !strings.Contains(otherPage, "Connected to W1AW-1 on the radio.") {
		t.Fatalf("other browser %s", otherPage)
	}
	before := dials.Load()
	code, otherPage = postConnect(t, other, base, otherPage, url.Values{"op": {"connect"}, "call": {"N0CALL"}})
	if code != http.StatusBadRequest || !strings.Contains(alertText(otherPage), "A call is already in progress.") || dials.Load() != before || strings.Contains(box.sabms(), "N0CALL") {
		t.Fatalf("second %d dials %d %s sabm %s", code, dials.Load(), alertText(otherPage), box.sabms())
	}
	snap = connectSnap(t, client, base)
	if snap.Phase != "up" || snap.Call != "W1AW-1" {
		t.Fatalf("session replaced %+v", snap)
	}

	code, page = postConnect(t, client, base, page, url.Values{"op": {"disconnect"}})
	if code != http.StatusOK || strings.Contains(page, "Connected to") || !strings.Contains(page, `id="connect-call"`) {
		t.Fatalf("disconnect %d %s", code, page)
	}
	deadline = time.Now().Add(3 * time.Second)
	for box.discCount() == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no disc phase %s\n%s", connectSnap(t, client, base).Phase, box.recent())
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap = connectSnap(t, client, base)
	if snap.Phase != "ended" {
		t.Fatalf("disconnected %+v", snap)
	}
	page = getPage(t, client, base+"/connect")
	if !strings.Contains(page, `name="call" value="W1AW-1"`) {
		t.Fatalf("one click %s", page)
	}
	code, page = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	if code != http.StatusOK {
		t.Fatalf("recent connect %d %s", code, page)
	}
	_ = waitConnect(t, client, base, func(s connectJSON) bool {
		return s.Phase == "up" && strings.Contains(s.Transcript, "W1AW-1 BBS")
	})
	box.bye("Bye\r")
	snap = waitConnect(t, client, base, func(s connectJSON) bool {
		return s.Phase == "ended" && strings.Contains(s.Transcript, "Bye")
	})
	if snap.Error != "" {
		t.Fatalf("remote bye %q", snap.Error)
	}
	page = getPage(t, client, base+"/connect")
	if strings.Contains(page, "Connected to") || !strings.Contains(page, "Bye") || !strings.Contains(page, `id="connect-call"`) {
		t.Fatalf("after bye %s", page)
	}
	if udpSABM.Load() != 0 || telnetN.Load() != 0 {
		t.Fatalf("left the radio udp %d telnet %d", udpSABM.Load(), telnetN.Load())
	}

	box.refuse.Store(true)
	box.allow.Store(false)
	page = getPage(t, client, base+"/connect")
	code, _ = postConnect(t, client, base, page, url.Values{"op": {"connect"}, "call": {"W1AW-1"}})
	if code != http.StatusOK {
		t.Fatalf("refuse post %d", code)
	}
	snap = waitConnect(t, client, base, func(s connectJSON) bool {
		return s.Phase == "ended" && s.Error != ""
	})
	if snap.Error != "The station did not answer." || strings.Contains(snap.Error, kissLn.Addr().String()) {
		t.Fatalf("no answer %q", snap.Error)
	}
}

type connectJSON struct {
	Phase      string `json:"phase"`
	Call       string `json:"call"`
	Transcript string `json:"transcript"`
	Error      string `json:"error"`
}

func loginPanel(t *testing.T, client *http.Client, base string) {
	t.Helper()
	res, err := client.PostForm(base+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login %d", res.StatusCode)
	}
}

func getPage(t *testing.T, client *http.Client, rawURL string) string {
	t.Helper()
	res, err := client.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s %d %s", rawURL, res.StatusCode, body)
	}
	return body
}

func postConnect(t *testing.T, client *http.Client, base, page string, form url.Values) (int, string) {
	t.Helper()
	form.Set("csrf", csrfFrom(t, page))
	res, err := client.PostForm(base+"/connect", form)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, readAll(t, res)
}

func alertText(body string) string {
	const open = `<p class="error" role="alert">`
	i := strings.Index(body, open)
	if i < 0 {
		return ""
	}
	rest := body[i+len(open):]
	j := strings.Index(rest, "</p>")
	if j < 0 {
		return ""
	}
	return html.UnescapeString(rest[:j])
}

func connectSnap(t *testing.T, client *http.Client, base string) connectJSON {
	t.Helper()
	res, err := client.Get(base + "/api/connect")
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d %s", res.StatusCode, body)
	}
	var snap connectJSON
	if err := json.Unmarshal([]byte(body), &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

func waitConnect(t *testing.T, client *http.Client, base string, ok func(connectJSON) bool) connectJSON {
	t.Helper()
	var last connectJSON
	waitUntil(t, 4*time.Second, func() bool {
		last = connectSnap(t, client, base)
		return ok(last)
	})
	return last
}

func waitUntil(t *testing.T, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	for i := 0; i < 8; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		if forbiddenPort(ln.Addr().(*net.TCPAddr).Port) {
			ln.Close()
			continue
		}
		return ln
	}
	t.Fatal("no local port")
	return nil
}

func listenLocalUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	for i := 0; i < 8; i++ {
		pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			t.Fatal(err)
		}
		if forbiddenPort(pc.LocalAddr().(*net.UDPAddr).Port) {
			pc.Close()
			continue
		}
		return pc
	}
	t.Fatal("no udp port")
	return nil
}

func closedTCP(t *testing.T) string {
	t.Helper()
	ln := listenLocal(t)
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

func forbiddenPort(port int) bool {
	switch port {
	case 8443, 8010, 8011, 8001, 8080:
		return true
	default:
		return false
	}
}

func mustParse(t *testing.T, call string) ax25.Address {
	t.Helper()
	addr, err := ax25.Parse(call)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

func countUDPSABM(pc *net.UDPConn, remote ax25.Address, n *atomic.Int32) {
	buf := make([]byte, 2048)
	for {
		_ = pc.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		count, _, err := pc.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		frame, err := ax25.Decode(append([]byte(nil), buf[:count]...))
		if err == nil && ax25.IsSABM(frame.Control) && frame.Dest.Equal(remote) {
			n.Add(1)
		}
	}
}

// kissBox is a KISS TNC on an ephemeral port. It answers one AX.25 call
// when allow is set, and it can hold the handshake or refuse it.
type kissBox struct {
	local  ax25.Address
	remote ax25.Address
	allow  atomic.Bool
	refuse atomic.Bool

	mu      sync.Mutex
	writeMu sync.Mutex
	session net.Conn
	tnc     net.Conn
	vs      int
	vr      int
	sabm    []string
	paths   []string
	via     []ax25.Address
	discs   int
	infos   []string
	trace   []string
}

func newKissBox(t *testing.T, ln net.Listener, local, remote ax25.Address) *kissBox {
	t.Helper()
	box := &kissBox{local: local, remote: remote}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go box.serve(conn)
		}
	}()
	return box
}

func (k *kissBox) serve(conn net.Conn) {
	k.mu.Lock()
	k.tnc = conn
	k.mu.Unlock()
	defer conn.Close()
	dec := &kiss.Decoder{}
	buf := make([]byte, 2048)
	answered := false
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			for _, item := range dec.Push(buf[:n]) {
				if item.Command != kiss.CmdData || item.Port != 0 {
					continue
				}
				frame, decErr := ax25.DecodeBody(item.Data)
				if decErr != nil {
					continue
				}
				k.onFrame(conn, frame, &answered)
			}
		}
		if err != nil {
			return
		}
	}
}

func (k *kissBox) onFrame(conn net.Conn, frame ax25.Frame, answered *bool) {
	k.note(fmt.Sprintf("%s->%s ctl=%02x cmd=%v %q", frame.Src, frame.Dest, frame.Control, frame.Command, frame.Info))
	switch {
	case ax25.IsSABM(frame.Control) && frame.Dest.Equal(k.remote) && frame.Src.Equal(k.local):
		k.mu.Lock()
		k.sabm = append(k.sabm, frame.Dest.String())
		k.paths = append(k.paths, digiText(frame))
		k.via = repeatedDigis(frame.Digis)
		k.mu.Unlock()
		if k.refuse.Load() {
			k.answer(conn, ax25.Frame{Dest: k.local, Src: k.remote, Command: false, Control: ax25.DM | 0x10})
			return
		}
		if !k.allow.Load() || *answered {
			return
		}
		*answered = true
		k.mu.Lock()
		k.session = conn
		ns := k.vs
		k.vs = (k.vs + 1) & 7
		nr := k.vr
		k.mu.Unlock()
		k.answer(conn, ax25.Frame{Dest: k.local, Src: k.remote, Command: false, Control: ax25.UA | 0x10})
		k.answer(conn, ax25.Frame{
			Dest: k.local, Src: k.remote, Command: true,
			Control: ax25.IControl(ns, nr, false), PID: ax25.PIDText, Info: []byte("W1AW-1 BBS\r"),
		})
	case ax25.IsI(frame.Control) && frame.Src.Equal(k.local):
		k.mu.Lock()
		k.infos = append(k.infos, string(frame.Info))
		k.vr = (ax25.NS(frame.Control) + 1) & 7
		nr := k.vr
		k.mu.Unlock()
		k.answer(conn, ax25.Frame{
			Dest: k.local, Src: k.remote, Command: false,
			Control: ax25.SControl(ax25.RR, nr, ax25.PF(frame.Control)),
		})
	case ax25.IsS(frame.Control) && frame.Src.Equal(k.local) && frame.Command && ax25.PF(frame.Control):
		k.mu.Lock()
		nr := k.vr
		k.mu.Unlock()
		k.answer(conn, ax25.Frame{
			Dest: k.local, Src: k.remote, Command: false,
			Control: ax25.SControl(ax25.RR, nr, true),
		})
	case ax25.IsDISC(frame.Control) && frame.Src.Equal(k.local):
		k.mu.Lock()
		k.discs++
		k.vs, k.vr = 0, 0
		k.mu.Unlock()
		*answered = false
		k.answer(conn, ax25.Frame{Dest: k.local, Src: k.remote, Command: false, Control: ax25.UA | 0x10})
	case ax25.IsUA(frame.Control):
		*answered = false
		k.mu.Lock()
		k.vs, k.vr = 0, 0
		k.mu.Unlock()
	}
}

func (k *kissBox) answer(conn net.Conn, frame ax25.Frame) {
	k.mu.Lock()
	if len(frame.Digis) == 0 {
		frame.Digis = append([]ax25.Address(nil), k.via...)
	}
	k.mu.Unlock()
	k.writeFrame(conn, frame)
}

func repeatedDigis(digis []ax25.Address) []ax25.Address {
	if len(digis) == 0 {
		return nil
	}
	out := make([]ax25.Address, len(digis))
	for i, digi := range digis {
		digi.Repeated = true
		out[i] = digi
	}
	return out
}

func digiText(frame ax25.Frame) string {
	if len(frame.Digis) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(frame.Digis))
	for _, digi := range frame.Digis {
		parts = append(parts, digi.String())
	}
	return strings.Join(parts, ",")
}

func (k *kissBox) inject(frame ax25.Frame) {
	k.mu.Lock()
	conn := k.tnc
	k.mu.Unlock()
	k.writeFrame(conn, frame)
}

func (k *kissBox) ready() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tnc != nil
}

func (k *kissBox) sabmPaths() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.paths...)
}

func (k *kissBox) writeFrame(conn net.Conn, frame ax25.Frame) {
	if conn == nil {
		return
	}
	k.writeMu.Lock()
	defer k.writeMu.Unlock()
	_, _ = conn.Write(kiss.Encode(kiss.CmdData, frame.EncodeBody()))
}

func (k *kissBox) bye(text string) {
	k.mu.Lock()
	conn := k.session
	ns := k.vs
	nr := k.vr
	k.vs = (k.vs + 1) & 7
	k.mu.Unlock()
	k.answer(conn, ax25.Frame{
		Dest: k.local, Src: k.remote, Command: true,
		Control: ax25.IControl(ns, nr, false), PID: ax25.PIDText, Info: []byte(text),
	})
	k.answer(conn, ax25.Frame{Dest: k.local, Src: k.remote, Command: true, Control: ax25.DISC | 0x10})
}

func (k *kissBox) sabmCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.sabm)
}

func (k *kissBox) sabms() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return strings.Join(k.sabm, " ")
}

func (k *kissBox) discCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.discs
}

func (k *kissBox) text() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return strings.Join(k.infos, "")
}

func (k *kissBox) note(line string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.trace = append(k.trace, line)
	if len(k.trace) > 30 {
		k.trace = append([]string(nil), k.trace[len(k.trace)-30:]...)
	}
}

func (k *kissBox) recent() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return strings.Join(k.trace, "\n")
}
