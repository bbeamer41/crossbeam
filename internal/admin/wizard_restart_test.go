// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// usbWizardSteps is one pass of the shipped USB-radio wizard: detect,
// leave the dial alone, set the Graywolf password, then confirm the
// sound device, channel, PTT, KISS listen, and modem address.
func usbWizardSteps() []url.Values {
	return []url.Values{
		{"op": {"detect"}},
		{"op": {"confirm"}, "frequency": {""}},
		{"op": {"confirm"}, "password": {"test-password-1"}, "repeat": {"test-password-1"}},
		{"op": {"confirm"}},
		{"op": {"confirm"}},
		{"op": {"confirm"}},
		{"op": {"confirm"}},
		{"op": {"confirm"}},
	}
}

func runUSBWizard(t *testing.T, env wizEnv) string {
	t.Helper()
	page := env.openRadio(t)
	for _, form := range usbWizardSteps() {
		code, next := env.post(t, page, form)
		if code != http.StatusOK {
			t.Fatalf("wizard step %v returned %d: %s", form["op"], code, next)
		}
		page = next
	}
	if !strings.Contains(page, "Saved modem address 127.0.0.1:8001") {
		t.Fatalf("wizard did not save the modem address: %s", page)
	}
	return page
}

// TestWizardRestartDoesNotDuplicateGraywolf runs the shipped radio
// wizard, restarts the panel on the same saved state, and runs it
// again. Graywolf keeps the devices from the first pass. The second
// pass must leave a single sound device and must not fail the modem
// step with POST /api/kiss returned 500.
func TestWizardRestartDoesNotDuplicateGraywolf(t *testing.T) {
	env := startWiz(t, ic7300(), func(context.Context, string) error { return nil })
	runUSBWizard(t, env)
	env = env.restart(t)

	page := env.openRadio(t)
	var pages []string
	pages = append(pages, page)
	for _, form := range usbWizardSteps() {
		code, next := env.post(t, page, form)
		pages = append(pages, next)
		page = next
		if code != http.StatusOK {
			break
		}
	}
	blob := strings.Join(pages, "\n")
	in, out := env.gw.audioEnds()
	if in != 1 || out != 1 {
		t.Fatalf("graywolf sound device input %d output %d, want one of each: %v", in, out, env.gw.hitList())
	}
	if strings.Contains(blob, "POST /api/kiss returned 500") {
		t.Fatalf("modem step returned POST /api/kiss returned 500: %s", page)
	}
	if env.gw.count(http.MethodPost, "/api/kiss") != 1 {
		t.Fatalf("POST /api/kiss count %d, want 1: %v", env.gw.count(http.MethodPost, "/api/kiss"), env.gw.hitList())
	}
	if !strings.Contains(page, "Saved modem address 127.0.0.1:8001") {
		t.Fatalf("second wizard run did not finish: %s", page)
	}
}
