// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"context"
	"strings"

	"github.com/bbeamer41/crossbeam/internal/bbs"
	"github.com/bbeamer41/crossbeam/internal/store"
)

// Command runs CALL, PIN, or a complete SEND or POST for who. handled is
// false for any other first word. An empty reply means stay silent.
func (s *Service) Command(ctx context.Context, who Who, text string) (reply string, handled bool) {
	switch firstWord(text) {
	case "CALL":
		line, _, _ := strings.Cut(text, "\n")
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return "Send CALL and your callsign, such as CALL N0CALL.", true
		}
		return s.Claim(ctx, who, fields[1]), true
	case "PIN":
		line, _, _ := strings.Cut(text, "\n")
		fields := strings.Fields(line)
		code := ""
		if len(fields) >= 2 {
			code = strings.Join(fields[1:], "")
		}
		return s.Prove(ctx, who, code), true
	case "SEND", "POST":
		return s.Relay(ctx, who, text), true
	}
	return "", false
}

// Board answers one Reticulum message that is not an AI question: CALL,
// PIN, SEND or POST, or the station prompt commands LIST, READ, ?, and
// BYE. A blocked sender gets no reply. Line breaks are LF. ok is false
// when the message is not a command, so the bridge stays quiet.
func (s *Service) Board(ctx context.Context, st *store.Store, name string, who Who, text string, aiOn bool) (reply string, ok bool) {
	word := firstWord(text)
	switch word {
	case "CALL", "PIN", "SEND", "POST", "?", "HELP", "LIST", "L", "READ", "R", "BYE", "QUIT", "EXIT":
	default:
		return "", false
	}
	if s.Blocked(ctx, who) {
		s.audit(ctx, store.Audit{Network: who.Network, Address: who.Address, Decision: DecBlocked, Via: who.Network, Detail: word})
		return "", true
	}
	if out, handled := s.Command(ctx, who, text); handled {
		return out, true
	}
	line, _, _ := strings.Cut(text, "\n")
	var buf strings.Builder
	if _, err := bbs.CommandWith(ctx, st, name, line, &buf, bbs.Options{AI: aiOn, Relay: true}); err != nil {
		return "", true
	}
	out := strings.TrimSuffix(buf.String(), name+">\r")
	out = strings.TrimRight(strings.ReplaceAll(out, "\r", "\n"), "\n")
	return out, true
}
