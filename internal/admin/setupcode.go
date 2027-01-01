// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
)

// setupCodeAlphabet leaves out 0, O, 1, and I, which are easy to misread.
const setupCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

const setupCodeLength = 10

// newSetupCode returns a random code such as K7QM2-XR9TD.
func newSetupCode() (string, error) {
	buf := make([]byte, setupCodeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, 0, setupCodeLength+1)
	for i, b := range buf {
		if i == setupCodeLength/2 {
			out = append(out, '-')
		}
		// 256 is a multiple of 32, so the remainder is unbiased.
		out = append(out, setupCodeAlphabet[int(b)%len(setupCodeAlphabet)])
	}
	return string(out), nil
}

// normalizeSetupCode ignores case, spaces, and the dash.
func normalizeSetupCode(code string) string {
	code = strings.ToUpper(code)
	code = strings.ReplaceAll(code, "-", "")
	code = strings.ReplaceAll(code, " ", "")
	return strings.TrimSpace(code)
}

// setupCodeMatches compares in constant time. Both sides are hashed first
// so a different length does not end the comparison early.
func setupCodeMatches(got, want string) bool {
	if want == "" {
		return false
	}
	g := sha256.Sum256([]byte(normalizeSetupCode(got)))
	w := sha256.Sum256([]byte(normalizeSetupCode(want)))
	return subtle.ConstantTimeCompare(g[:], w[:]) == 1
}

// SetupCode is the one-time code a browser on another computer needs to
// open the first-run password page. It is empty once a password is set,
// and when this start found a password already saved.
func (r *Running) SetupCode(ctx context.Context) string {
	if r == nil || r.app == nil {
		return ""
	}
	return r.app.activeSetupCode(ctx)
}

func (a *app) activeSetupCode(ctx context.Context) string {
	if a.setupCode == "" {
		return ""
	}
	has, err := a.st.HasPassword(ctx)
	if err != nil || has {
		return ""
	}
	return a.setupCode
}

// fromThisComputer reports that the request came from this computer:
// over the local socket, or over TCP from 127.0.0.1 or ::1. Only the
// connection's own address counts. X-Forwarded-For and other proxy
// headers are not read.
func fromThisComputer(r *http.Request, local bool) bool {
	if local {
		return true
	}
	ip := net.ParseIP(remoteIP(r))
	return ip != nil && ip.IsLoopback()
}

// remoteSetup is what a request from another computer sent for setup.
type remoteSetup struct {
	open    bool
	code    string
	wrong   bool
	tooBig  bool
	badForm bool
	limited bool
}

// checkRemoteSetup reads the setup code a request from another computer
// sent in the form field "code". The code is never read from the
// address, so it does not end up in browser history. The caller
// has already ruled out requests from this computer.
func (a *app) checkRemoteSetup(r *http.Request) remoteSetup {
	var out remoteSetup
	if err := r.ParseForm(); err != nil {
		out.tooBig = tooLarge(err)
		out.badForm = !out.tooBig
		return out
	}
	if r.Method == http.MethodPost {
		out.code = lastValue(r, "code")
	}
	if out.code == "" {
		return out
	}
	// Reserve the attempt before comparing, so a locked address learns
	// nothing from a further guess and concurrent guesses stay limited.
	ip := remoteIP(r)
	if !a.setupLim.start(ip) {
		out.code = ""
		out.limited = true
		return out
	}
	code := a.activeSetupCode(r.Context())
	if code != "" && setupCodeMatches(out.code, code) {
		a.setupLim.cancel(ip)
		out.open = true
		out.code = code
		return out
	}
	a.setupLim.fail(ip)
	out.wrong = true
	return out
}
