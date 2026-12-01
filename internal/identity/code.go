// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"strings"
)

// codeLetters leaves out 0, O, 1, and I, which read alike on a terminal.
const codeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// newCode is eight random characters as ABCD-EFGH.
func newCode() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	var b strings.Builder
	for i, v := range raw {
		if i == 4 {
			b.WriteByte('-')
		}
		b.WriteByte(codeLetters[int(v)%len(codeLetters)])
	}
	return b.String(), nil
}

func sameCode(want, got string) bool {
	want = strings.ReplaceAll(strings.ToUpper(want), "-", "")
	got = strings.ReplaceAll(strings.ToUpper(got), "-", "")
	return len(want) == len(got) && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}
