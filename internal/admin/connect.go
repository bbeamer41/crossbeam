// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/link"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

const (
	radioCallsFile = "radio-calls"
	radioCallsKeep = 5
)

// radioCaller dials one station on the radio and returns the live
// session. The panel calls it from a goroutine so the HTTP request
// returns before the AX.25 handshake finishes.
type radioCaller func(context.Context, string, string) (io.ReadWriteCloser, error)

// sessionSource lists who is connected. The link node is installed
// after the panel starts, so the page reads this each time.
type sessionSource func() []link.Presence

// SetRadioCall installs the dial the Connect page uses. Nil leaves the
// page unable to call. serve sets this to the running node's radio dial.
func (r *Running) SetRadioCall(fn radioCaller) {
	if r == nil || r.app == nil {
		return
	}
	r.app.callMu.Lock()
	r.app.callRadio = fn
	r.app.callMu.Unlock()
}

// SetSessions installs the list the Bulletins and Connect pages show.
// Nil leaves the line off. Opening another page does not change it.
func (r *Running) SetSessions(fn sessionSource) {
	if r == nil || r.app == nil {
		return
	}
	r.app.callMu.Lock()
	r.app.sessions = fn
	r.app.callMu.Unlock()
}

// liveCall is the one radio session shared by every signed-in browser.
type liveCall struct {
	gen     int
	call    string
	phase   string
	text    string
	err     string
	cancel  context.CancelFunc
	stream  io.ReadWriteCloser
	stopped bool
	hangup  bool
	// done closes when the dial goroutine has released the callsign.
	done chan struct{}
}

func (a *app) connectPage(w http.ResponseWriter, r *http.Request, local bool, msg string) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	view := a.connectView(r, current, csrf, msg)
	status := http.StatusOK
	if msg != "" {
		status = http.StatusBadRequest
	}
	a.render(w, status, view)
}

func (a *app) connectView(r *http.Request, current map[string]string, csrf, msg string) page {
	snap := a.callSnapshot()
	freq := strings.TrimSpace(current[settings.KeyRadioFrequency])
	ready := !needsCallsign(current) && (snap.live() || a.radioConfigured(current))
	errText := msg
	if errText == "" {
		errText = snap.err
	}
	return page{
		Title:          "Connect",
		Station:        stationName(current),
		Authed:         true,
		CSRF:           csrf,
		Error:          errText,
		Kind:           "connect",
		Version:        a.version,
		WizardOffer:    a.wizardOffer(r, current),
		Transcript:     snap.text,
		ConnectReady:   ready,
		ConnectPhase:   snap.phase,
		ConnectCall:    snap.call,
		ConnectLive:    snap.live(),
		ConnectFreq:    freq,
		ConnectFreqSet: freq != "",
		ConnectFill:    connectFill(r, snap.live()),
		Recent:         a.recentCalls(),
	}
}

// connectFill is a callsign chosen on the Heard page. A live session
// keeps the call that is already up. An invalid callsign is ignored.
func connectFill(r *http.Request, live bool) string {
	if r == nil || live {
		return ""
	}
	raw := strings.TrimSpace(r.URL.Query().Get("call"))
	if raw == "" {
		return ""
	}
	addr, err := ax25.Parse(raw)
	if err != nil {
		return ""
	}
	return addr.String()
}

func (a *app) sessionLines() []string {
	a.callMu.Lock()
	fn := a.sessions
	a.callMu.Unlock()
	if fn == nil {
		return nil
	}
	var lines []string
	for _, item := range fn() {
		if item.Call == "" || item.Kind == "" {
			continue
		}
		lines = append(lines, item.Call+" "+item.Kind+" since "+item.Since.UTC().Format(time.RFC3339))
	}
	return lines
}

func (c liveCall) live() bool {
	return c.phase == "calling" || c.phase == "up"
}

func (a *app) callSnapshot() liveCall {
	a.callMu.Lock()
	defer a.callMu.Unlock()
	if a.call == nil {
		return liveCall{}
	}
	return liveCall{
		call:  a.call.call,
		phase: a.call.phase,
		text:  a.call.text,
		err:   a.call.err,
	}
}

func (a *app) connectPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	switch lastValue(r, "op") {
	case "stop":
		a.stopRadio(false)
		a.connectPage(w, r, local, "")
	case "disconnect":
		a.stopRadio(true)
		a.connectPage(w, r, local, "")
	case "send":
		a.sendRadio(w, r, local)
	default:
		a.startRadio(w, r, local)
	}
}

func (a *app) startRadio(w http.ResponseWriter, r *http.Request, local bool) {
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	if needsCallsign(current) {
		a.connectPage(w, r, local, "Save your callsign first.")
		return
	}
	addr, err := ax25.Parse(lastValue(r, "call"))
	if err != nil {
		a.connectPage(w, r, local, err.Error())
		return
	}
	via := ""
	if text := strings.TrimSpace(lastValue(r, "via")); text != "" {
		hop, err := ax25.Parse(text)
		if err != nil {
			a.connectPage(w, r, local, err.Error())
			return
		}
		via = hop.String()
	}
	a.callMu.Lock()
	busy := a.call != nil && (a.call.phase == "calling" || a.call.phase == "up")
	fn := a.callRadio
	a.callMu.Unlock()
	if busy {
		a.connectPage(w, r, local, "A call is already in progress.")
		return
	}
	if fn == nil || !a.radioConfigured(current) {
		a.connectPage(w, r, local, "The radio is not on yet. Open the radio wizard.")
		return
	}
	call := addr.String()
	a.rememberCall(call)
	// A Stop that just ended may still be leaving the AX.25 setup. Wait
	// for that release so this call does not find the callsign taken.
	a.callMu.Lock()
	var linger <-chan struct{}
	if a.call != nil && a.call.phase != "calling" && a.call.phase != "up" {
		linger = a.call.done
	}
	a.callMu.Unlock()
	if linger != nil {
		select {
		case <-linger:
		case <-time.After(3 * time.Second):
			a.connectPage(w, r, local, "A call is already in progress.")
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.callMu.Lock()
	if a.call != nil && (a.call.phase == "calling" || a.call.phase == "up") {
		a.callMu.Unlock()
		cancel()
		a.connectPage(w, r, local, "A call is already in progress.")
		return
	}
	a.callGen++
	gen := a.callGen
	a.call = &liveCall{gen: gen, call: call, phase: "calling", cancel: cancel, done: done}
	a.callMu.Unlock()
	go a.placeCall(gen, ctx, cancel, fn, call, via, done)
	a.connectPage(w, r, local, "")
}

func (a *app) placeCall(gen int, ctx context.Context, cancel context.CancelFunc, fn radioCaller, call, via string, done chan struct{}) {
	defer func() {
		a.callMu.Lock()
		if a.call != nil && a.call.gen == gen {
			a.call.done = nil
		}
		a.callMu.Unlock()
		close(done)
	}()
	stream, err := fn(ctx, call, via)
	cancel()
	if err != nil {
		a.failCall(gen, err)
		return
	}
	a.callMu.Lock()
	if a.call == nil || a.call.gen != gen || a.call.phase == "ended" {
		a.callMu.Unlock()
		_ = stream.Close()
		return
	}
	a.call.stream = stream
	a.call.phase = "up"
	a.callMu.Unlock()
	a.readCall(gen, stream)
}

func (a *app) failCall(gen int, err error) {
	a.callMu.Lock()
	defer a.callMu.Unlock()
	if a.call == nil || a.call.gen != gen || a.call.phase == "ended" {
		return
	}
	stopped := a.call.stopped
	a.call.phase = "ended"
	a.call.err = explainRadio(err, stopped)
}

func (a *app) readCall(gen int, stream io.ReadWriteCloser) {
	buf := make([]byte, 512)
	for {
		n, err := stream.Read(buf)
		if n > 0 {
			a.addCallText(gen, buf[:n])
		}
		if err != nil {
			_ = stream.Close()
			a.finishRead(gen, err)
			return
		}
	}
}

func (a *app) addCallText(gen int, raw []byte) {
	text := radioText(string(raw))
	if text == "" {
		return
	}
	a.callMu.Lock()
	defer a.callMu.Unlock()
	if a.call == nil || a.call.gen != gen {
		return
	}
	a.call.text = trimTranscript(a.call.text + text)
}

func (a *app) finishRead(gen int, err error) {
	a.callMu.Lock()
	defer a.callMu.Unlock()
	if a.call == nil || a.call.gen != gen || a.call.phase == "ended" {
		return
	}
	a.call.phase = "ended"
	if a.call.stopped || a.call.hangup || err == nil || errors.Is(err, io.EOF) {
		return
	}
	a.call.err = explainRadio(err, false)
}

func (a *app) sendRadio(w http.ResponseWriter, r *http.Request, local bool) {
	line := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(lastValue(r, "line"), "\r", ""), "\n", ""))
	if line == "" {
		a.connectPage(w, r, local, "")
		return
	}
	if len(line) > promptLineMax {
		a.connectPage(w, r, local, "The line is too long.")
		return
	}
	a.callMu.Lock()
	var stream io.ReadWriteCloser
	phase := ""
	gen := 0
	if a.call != nil {
		phase = a.call.phase
		stream = a.call.stream
		gen = a.call.gen
	}
	a.callMu.Unlock()
	if phase != "up" || stream == nil {
		msg := ""
		if phase == "calling" {
			msg = "A call is already in progress."
		}
		a.connectPage(w, r, local, msg)
		return
	}
	if _, err := io.WriteString(stream, line+"\r"); err != nil {
		a.failCall(gen, err)
		a.connectPage(w, r, local, "")
		return
	}
	a.addCallText(gen, []byte("\n> "+line+"\n"))
	a.connectPage(w, r, local, "")
}

// stopRadio ends the attempt. hangup is the Disconnect button on a
// session that is already up. Stop during the dial uses stopped so the
// page says the call was stopped.
func (a *app) stopRadio(hangup bool) {
	a.callMu.Lock()
	if a.call == nil || (a.call.phase != "calling" && a.call.phase != "up") {
		a.callMu.Unlock()
		return
	}
	if hangup && a.call.phase == "up" {
		a.call.hangup = true
	} else {
		a.call.stopped = true
		a.call.err = "The call was stopped."
	}
	a.call.phase = "ended"
	cancel := a.call.cancel
	stream := a.call.stream
	done := a.call.done
	a.callMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if stream != nil {
		_ = stream.Close()
	}
	if done != nil {
		<-done
	}
}

func (a *app) connectStatus(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	snap := a.callSnapshot()
	writeJSON(w, http.StatusOK, map[string]string{
		"phase":      snap.phase,
		"call":       snap.call,
		"transcript": snap.text,
		"error":      snap.err,
	})
}

// radioConfigured reports whether a call can be attempted. An empty
// address cannot. A serial KISS path has no TCP port to probe, so the
// saved path is enough. A TCP address has to accept a short dial.
func (a *app) radioConfigured(current map[string]string) bool {
	addr := strings.TrimSpace(current[settings.KeyKiss])
	if addr == "" {
		return false
	}
	if strings.HasPrefix(addr, "/") {
		return true
	}
	return modemAnswers(addr)
}

func explainRadio(err error, stopped bool) string {
	if stopped || errors.Is(err, context.Canceled) {
		if stopped {
			return "The call was stopped."
		}
		return "The station did not answer."
	}
	msg := link.TerminalError(err)
	switch msg {
	case "connection timed out", "connection refused", "link failed":
		return "The station did not answer."
	case "radio is off", "radio is not ready":
		return "The radio is not on yet. Open the radio wizard."
	default:
		return msg
	}
}

func radioText(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	var b strings.Builder
	for _, r := range raw {
		if r == '\n' || r == '\t' || (r >= 32 && r != 127 && utf8.ValidRune(r)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (a *app) recentCalls() []string {
	b, err := os.ReadFile(filepath.Join(a.st.Dir(), radioCallsFile))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		addr, err := ax25.Parse(line)
		if err != nil {
			continue
		}
		out = append(out, addr.String())
		if len(out) == radioCallsKeep {
			break
		}
	}
	return out
}

func (a *app) rememberCall(call string) {
	addr, err := ax25.Parse(call)
	if err != nil {
		return
	}
	call = addr.String()
	have := a.recentCalls()
	next := make([]string, 0, radioCallsKeep)
	next = append(next, call)
	for _, item := range have {
		if item == call || len(next) == radioCallsKeep {
			continue
		}
		next = append(next, item)
	}
	body := strings.Join(next, "\n")
	if body != "" {
		body += "\n"
	}
	_ = os.WriteFile(filepath.Join(a.st.Dir(), radioCallsFile), []byte(body), 0o600)
}
