// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/wizard"
)

func twoInterfaces() wizard.Snapshot {
	return wizard.Snapshot{Sounds: []wizard.Sound{
		{Path: "plughw:CARD=Digirig,DEV=0", Label: "Digirig Mobile", Product: "USB PnP Sound", VendorID: "0d8c", Parent: "1-4"},
		{Path: "plughw:CARD=SignaLink,DEV=0", Label: "SignaLink USB", Parent: "1-5"},
	}}
}

// interfaceWizardSteps is one pass of the sound-interface wizard. sound
// is the device picked on the sound step, or empty for the first one.
func interfaceWizardSteps(sound string) []url.Values {
	audio := url.Values{"op": {"confirm"}}
	if sound != "" {
		audio.Set("sound", sound)
	}
	return []url.Values{
		{"op": {"detect"}},
		{"op": {"confirm"}},
		{"op": {"confirm"}, "password": {"test-password-1"}, "repeat": {"test-password-1"}},
		audio,
		{"op": {"confirm"}},
		{"op": {"confirm"}},
		{"op": {"confirm"}},
		{"op": {"confirm"}},
	}
}

func runInterfaceWizard(t *testing.T, env wizEnv, sound string) string {
	t.Helper()
	page := env.openRadio(t)
	var pages []string
	for _, form := range interfaceWizardSteps(sound) {
		code, next := env.post(t, page, form)
		pages = append(pages, next)
		page = next
		if code != http.StatusOK {
			t.Fatalf("wizard step %v returned %d: %s", form["op"], code, next)
		}
	}
	if strings.Contains(strings.Join(pages, "\n"), "POST /api/kiss returned 500") {
		t.Fatalf("modem step hit POST /api/kiss returned 500")
	}
	if !strings.Contains(page, "Saved modem address 127.0.0.1:8001") {
		t.Fatalf("wizard did not save the modem address: %s", page)
	}
	return page
}

type gwState struct {
	audioIn, audioOut int
	channels, ptts    int
	kisses            int
	audioPaths        []string
	channelIn         uint32
	channelOut        uint32
	pttMethod         string
	kissChannel       uint32
}

func (g *gwCapture) state() gwState {
	g.mu.Lock()
	defer g.mu.Unlock()
	var st gwState
	for _, dev := range g.audios {
		switch dev.Direction {
		case "input":
			st.audioIn++
		case "output":
			st.audioOut++
		}
		st.audioPaths = append(st.audioPaths, dev.Path)
	}
	st.channels = len(g.channels)
	st.ptts = len(g.ptts)
	st.kisses = len(g.kisses)
	if len(g.channels) > 0 {
		st.channelIn, st.channelOut = g.channels[0].Input, g.channels[0].Output
	}
	if len(g.ptts) > 0 {
		st.pttMethod = g.ptts[0].Method
	}
	if len(g.kisses) > 0 {
		st.kissChannel = g.kisses[0].Channel
	}
	return st
}

func wantOne(t *testing.T, st gwState, when string) {
	t.Helper()
	if st.audioIn != 1 || st.audioOut != 1 || st.channels != 1 || st.ptts != 1 || st.kisses != 1 {
		t.Fatalf("%s: graywolf has input %d output %d channels %d ptt %d kiss %d, want one of each",
			when, st.audioIn, st.audioOut, st.channels, st.ptts, st.kisses)
	}
}

// TestWizardRestartSameSoundKeepsOneGraywolfCopy is the reported re-run:
// finish the sound-interface wizard, restart the panel, run it again.
func TestWizardRestartSameSoundKeepsOneGraywolfCopy(t *testing.T) {
	env := startWiz(t, twoInterfaces(), func(context.Context, string) error { return nil })
	runInterfaceWizard(t, env, "")
	wantOne(t, env.gw.state(), "first run")
	env = env.restart(t)
	runInterfaceWizard(t, env, "")
	wantOne(t, env.gw.state(), "after restart and re-run")
	if n := env.gw.count(http.MethodPost, "/api/kiss"); n != 1 {
		t.Fatalf("POST /api/kiss count %d, want 1", n)
	}
}

// TestWizardRestartOtherSoundUpdatesGraywolf re-runs the wizard after a
// restart and picks the other sound device. The rows the wizard named
// "Packet input", "Packet output", and "Packet" are reused and pointed
// at the new device instead of being added a second time, and PTT and
// the KISS listen follow.
func TestWizardRestartOtherSoundUpdatesGraywolf(t *testing.T) {
	env := startWiz(t, twoInterfaces(), func(context.Context, string) error { return nil })
	runInterfaceWizard(t, env, "plughw:CARD=Digirig,DEV=0")
	first := env.gw.state()
	wantOne(t, first, "first run")
	if first.pttMethod != "cm108" {
		t.Fatalf("first run ptt %q, want cm108", first.pttMethod)
	}
	env = env.restart(t)
	runInterfaceWizard(t, env, "plughw:CARD=SignaLink,DEV=0")
	st := env.gw.state()
	wantOne(t, st, "after restart and re-run with the other sound device")
	for _, p := range st.audioPaths {
		if p != "plughw:CARD=SignaLink,DEV=0" {
			t.Fatalf("sound device path %q, want the SignaLink: %v", p, st.audioPaths)
		}
	}
	if st.pttMethod != "vox" {
		t.Fatalf("ptt %q after choosing the SignaLink, want vox", st.pttMethod)
	}
	if n := env.gw.count(http.MethodPost, "/api/audio-devices"); n != 2 {
		t.Fatalf("POST /api/audio-devices count %d, want 2", n)
	}
	if n := env.gw.count(http.MethodPost, "/api/channels"); n != 1 {
		t.Fatalf("POST /api/channels count %d, want 1", n)
	}
}

// TestWizardRestartWithOldDuplicatesAddsNoMore starts from a Graywolf
// that an older wizard already filled twice, as the tester found it.
// A re-run reuses the first copy and adds nothing, and the modem step
// finishes.
func TestWizardRestartWithOldDuplicatesAddsNoMore(t *testing.T) {
	env := startWiz(t, twoInterfaces(), func(context.Context, string) error { return nil })
	g := env.gw
	g.mu.Lock()
	g.setup = true
	g.nextAudio = 4
	g.audios = []gwAudio{
		{ID: 1, Name: "Packet input", Direction: "input", Path: "plughw:CARD=Digirig,DEV=0"},
		{ID: 2, Name: "Packet output", Direction: "output", Path: "plughw:CARD=Digirig,DEV=0", Gain: -12},
		{ID: 3, Name: "Packet input", Direction: "input", Path: "plughw:CARD=Digirig,DEV=0"},
		{ID: 4, Name: "Packet output", Direction: "output", Path: "plughw:CARD=Digirig,DEV=0", Gain: -12},
	}
	g.channels = []gwChannel{
		{ID: 1, Name: "Packet", Input: 1, Output: 2, BitRate: 1200},
		{ID: 2, Name: "Packet", Input: 3, Output: 4, BitRate: 1200},
	}
	g.ptts = []gwPTT{{ChannelID: 1, Method: "cm108", Path: "plughw:CARD=Digirig,DEV=0", GPIO: 3}, {ChannelID: 2, Method: "cm108"}}
	g.kisses = []gwKiss{{ID: 1, Type: "tcp", TCPPort: 8001, Channel: 1}}
	g.mu.Unlock()

	runInterfaceWizard(t, env, "")
	st := env.gw.state()
	if st.audioIn != 2 || st.audioOut != 2 || st.channels != 2 || st.ptts != 2 || st.kisses != 1 {
		t.Fatalf("re-run changed the old duplicates: input %d output %d channels %d ptt %d kiss %d", st.audioIn, st.audioOut, st.channels, st.ptts, st.kisses)
	}
	for _, key := range []string{"/api/audio-devices", "/api/channels", "/api/ptt", "/api/kiss"} {
		if n := env.gw.count(http.MethodPost, key); n != 0 {
			t.Fatalf("POST %s count %d, want 0: %v", key, n, env.gw.hitList())
		}
	}
}
