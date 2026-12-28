// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package link

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The plan page is not the radio spec. It must not tell an operator that
// a transmission waits for an FCC listing. docs/radio.md is the spec:
// the lookup is advisory and never keeps the radio off.
func TestPlanFCCLookupIsAdvisory(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "docs", "PLAN.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "sent only when the FCC lists") {
		t.Fatal("docs/PLAN.md still says a transmission waits for an FCC listing")
	}
	if !strings.Contains(text, "The FCC lookup is advisory.") || !strings.Contains(text, "never keeps the radio off") {
		t.Fatal("docs/PLAN.md does not say the FCC lookup is advisory")
	}
}
