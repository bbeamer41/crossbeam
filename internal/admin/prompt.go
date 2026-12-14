// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bbeamer41/crossbeam/internal/bbs"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

const (
	modemDial           = 500 * time.Millisecond
	promptLineMax       = 236
	promptTranscriptMax = 24 << 10
)

// modemAnswers reports whether a TCP dial to the saved modem address
// completes. An empty address does not. The dial is short so the panel
// does not wait on a modem that is down.
func modemAnswers(addr string) bool {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.HasPrefix(addr, "/") {
		return false
	}
	conn, err := net.DialTimeout("tcp", addr, modemDial)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// radioPending reports whether the panel should show the radio steps.
// quiet is true when a modem address is saved and nothing answered it.
func radioPending(current map[string]string) (show, quiet bool) {
	if needsCallsign(current) {
		return false, false
	}
	addr := strings.TrimSpace(current[settings.KeyKiss])
	if addr == "" {
		return true, false
	}
	if modemAnswers(addr) {
		return false, false
	}
	return true, true
}

func promptName(current map[string]string) string {
	name := strings.TrimSpace(current[settings.KeyCallsign])
	if name == "" {
		return "BBS"
	}
	return name
}

func promptBanner(name string) string {
	return "Crossbeam " + name + "\n" + name + ">"
}

func (a *app) promptPage(w http.ResponseWriter, r *http.Request, local bool, transcript string, bye bool, msg string) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	name := promptName(current)
	if strings.TrimSpace(transcript) == "" {
		transcript = promptBanner(name)
	}
	status := http.StatusOK
	if msg != "" {
		status = http.StatusBadRequest
	}
	a.render(w, status, page{
		Title:      "Prompt",
		Station:    stationName(current),
		Authed:     true,
		CSRF:       csrf,
		Error:      msg,
		Kind:       "prompt",
		Version:    a.version,
		Transcript: transcript,
		PromptBye:  bye,
	})
}

func (a *app) promptPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	name := promptName(current)
	transcript := cleanTranscript(lastValue(r, "transcript"))
	if transcript == "" {
		transcript = promptBanner(name)
	}
	line := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(lastValue(r, "line"), "\r", ""), "\n", ""))
	if line == "" {
		a.promptPage(w, r, local, transcript, false, "")
		return
	}
	if len(line) > promptLineMax {
		a.promptPage(w, r, local, transcript, false, "The line is too long.")
		return
	}
	var buf strings.Builder
	bye, err := bbs.Command(r.Context(), a.st, name, line, &buf)
	if err != nil {
		a.promptPage(w, r, local, transcript, false, "The prompt could not answer.")
		return
	}
	out := strings.ReplaceAll(buf.String(), "\r", "\n")
	transcript = trimTranscript(strings.TrimRight(transcript, "\n") + " " + line + "\n" + out)
	a.promptPage(w, r, local, transcript, bye, "")
}

func cleanTranscript(raw string) string {
	raw = strings.ReplaceAll(raw, "\r", "")
	raw = strings.ReplaceAll(raw, "\x00", "")
	return trimTranscript(raw)
}

func trimTranscript(raw string) string {
	if len(raw) <= promptTranscriptMax {
		return raw
	}
	raw = raw[len(raw)-promptTranscriptMax:]
	for len(raw) > 0 && !utf8.RuneStart(raw[0]) {
		raw = raw[1:]
	}
	return raw
}
