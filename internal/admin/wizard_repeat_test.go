// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Back, and a later Detect, start steps over. Confirming a Graywolf step
// again must not add a second copy of the sound devices or the channel.
func TestWizardRepeatDoesNotDuplicateGraywolf(t *testing.T) {
	env := startWiz(t, ic7300(), nil)
	page := env.openRadio(t)
	_, page = env.post(t, page, url.Values{"op": {"detect"}})
	_, page = env.post(t, page, url.Values{"op": {"confirm"}})
	_, page = env.post(t, page, url.Values{"op": {"confirm"}, "password": {"test-password-1"}, "repeat": {"test-password-1"}})
	_, page = env.post(t, page, url.Values{"op": {"confirm"}}) // audio
	_, page = env.post(t, page, url.Values{"op": {"confirm"}}) // channel
	if a, c := env.gw.count(http.MethodPost, "/api/audio-devices"), env.gw.count(http.MethodPost, "/api/channels"); a != 2 || c != 1 {
		t.Fatalf("first pass audio %d channels %d", a, c)
	}

	_, page = env.post(t, page, url.Values{"op": {"back"}})
	_, page = env.post(t, page, url.Values{"op": {"back"}})
	code, page := env.post(t, page, url.Values{"op": {"confirm"}}) // audio again
	if code != http.StatusOK || !strings.Contains(page, "not added again") {
		t.Fatalf("audio again %d %s", code, page)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}}) // channel again
	if code != http.StatusOK || !strings.Contains(page, "not added again") {
		t.Fatalf("channel again %d %s", code, page)
	}

	// Back to the password step with empty boxes keeps the password.
	_, page = env.post(t, page, url.Values{"op": {"back"}})
	_, page = env.post(t, page, url.Values{"op": {"back"}})
	_, page = env.post(t, page, url.Values{"op": {"back"}})
	code, page = env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "already set") {
		t.Fatalf("password again %d %s", code, page)
	}

	// A new Detect keeps what Graywolf already has.
	_, page = env.post(t, page, url.Values{"op": {"detect"}})
	for i := 0; i < 6; i++ {
		_, page = env.post(t, page, url.Values{"op": {"confirm"}})
	}
	a := env.gw.count(http.MethodPost, "/api/audio-devices")
	c := env.gw.count(http.MethodPost, "/api/channels")
	if a != 2 || c != 1 || env.gw.pttCount() != 1 || env.gw.count(http.MethodPost, "/api/kiss") != 1 {
		t.Fatalf("after repeats: audio %d channels %d ptt %d kiss %d: %v", a, c, env.gw.pttCount(), env.gw.count(http.MethodPost, "/api/kiss"), env.gw.hitList())
	}
}
