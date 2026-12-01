// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

// Package identity is the trust layer for MeshCore and Reticulum users.
// A user claims a callsign once with CALL, which pins that callsign to
// their network identity: one callsign per identity, and one identity per
// callsign on each network. A pinned user may post a bulletin that this
// station relays under its own callsign with an attribution line the user
// cannot remove. The sysop can pin, unpin, and block by callsign or by
// identity. Every decision is written to the identity audit log.
//
// These users never put their own callsign on the air: a relayed post is
// a type B bulletin authored by station.callsign, it goes out with the
// next bulletin forward, and nothing here keys the radio, starts a
// forward, or creates private mail or NTS traffic.
package identity

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

// Network names, the same as the AI sender list.
const (
	NetMesh = "meshcore"
	NetRNS  = "reticulum"
)

// FCC tags on a pin. The lookup is advisory.
const (
	FCCActive    = "active"
	FCCUnknown   = "unknown"
	FCCUnchecked = "unchecked"
)

// Audit decisions.
const (
	DecPinned        = "pinned"
	DecRejected      = "rejected"
	DecBlocked       = "blocked"
	DecUnblocked     = "unblocked"
	DecUnpinned      = "unpinned"
	DecChallenged    = "challenged"
	DecVerified      = "verified"
	DecGraceReminded = "grace_reminded"
	DecGraceExpired  = "grace_expired"
	DecFCCUnknown    = "fcc_unknown"
	DecFCCUnchecked  = "fcc_unchecked"
	DecRelayed       = "relayed"
	DecRelayHeld     = "relay_held"
	DecRelayRejected = "relay_rejected"
	DecRelayApproved = "relay_approved"
	DecRelayKilled   = "relay_killed"
	DecImported      = "imported"
)

const (
	lookupWait   = 8 * time.Second
	challengeFor = 30 * time.Minute
	remindWithin = 5 * 24 * time.Hour
	remindPerDay = 2
)

// Lookup is the advisory FCC check, usually fcc.Client.Active.
type Lookup func(ctx context.Context, call string) (bool, error)

// Who is one MeshCore or Reticulum sender.
type Who struct {
	// Network is NetMesh or NetRNS.
	Network string
	// Address is the lower-case hex identity: the 6-byte MeshCore prefix
	// on a direct message, or the 16-byte LXMF source hash.
	Address string
	// FullKey is the 32-byte MeshCore public key in hex when an advert
	// for that prefix was heard. It is empty otherwise.
	FullKey string
}

// ID is network:address.
func (w Who) ID() string { return w.Network + ":" + w.Address }

// Short is the first four and last four hex digits of the address.
func (w Who) Short() string { return shortID(w.Address) }

func shortID(addr string) string {
	if len(addr) <= 8 {
		return addr
	}
	return addr[:4] + "..." + addr[len(addr)-4:]
}

func (w Who) valid() bool {
	switch w.Network {
	case NetMesh:
		return hexLen(w.Address, 12) && (w.FullKey == "" || hexLen(w.FullKey, 64))
	case NetRNS:
		return hexLen(w.Address, 32) && w.FullKey == ""
	}
	return false
}

func hexLen(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func netLabel(network string) string {
	if network == NetMesh {
		return "MeshCore"
	}
	return "Reticulum"
}

// Service applies the identity and relay rules to the store.
type Service struct {
	st     *store.Store
	lookup Lookup
	now    func() time.Time
	// mu keeps a claim or a post from racing another for the same
	// callsign, identity, or daily quota.
	mu sync.Mutex
	// Notify tells the sysop about a conflict or a held post. Nil logs.
	Notify func(string)
}

// New returns the service. lookup may be nil, which tags every callsign
// unchecked.
func New(st *store.Store, lookup Lookup) *Service {
	return &Service{st: st, lookup: lookup, now: time.Now}
}

// SetClock replaces the clock, for a test.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) notify(msg string) {
	if s.Notify != nil {
		s.Notify(msg)
		return
	}
	log.Printf("crossbeam: identity: %s", msg)
}

func (s *Service) audit(ctx context.Context, a store.Audit) {
	if a.At.IsZero() {
		a.At = s.now()
	}
	if err := s.st.AddAudit(ctx, a); err != nil {
		log.Printf("crossbeam: identity audit could not be written")
	}
}

// Access is what the store knows about one sender.
type Access struct {
	Blocked  bool
	Pin      *store.Pin
	Conflict bool
}

// Ready reports whether the sender holds a pin that allows posting and
// the AI shortcut.
func (a Access) Ready() bool {
	return !a.Blocked && !a.Conflict && a.Pin != nil && (a.Pin.State == store.PinPinned || a.Pin.State == store.PinVerified)
}

// Check reads the pin and the blocks for who. A MeshCore pin that holds
// a full key and a sender whose advert carried a different key with the
// same prefix is a conflict.
func (s *Service) Check(ctx context.Context, who Who) (Access, error) {
	var out Access
	if !who.valid() {
		return out, errors.New("not a MeshCore or Reticulum identity")
	}
	pin, ok, err := s.st.PinByAddress(ctx, who.Network, who.Address)
	if err != nil {
		return out, err
	}
	call := ""
	if ok {
		out.Pin = &pin
		call = pin.Callsign
		if who.Network == NetMesh && who.FullKey != "" {
			switch {
			case pin.FullKey == "":
				pin.FullKey = who.FullKey
				if err := s.st.UpdatePin(ctx, pin); err != nil {
					return out, err
				}
				out.Pin = &pin
			case pin.FullKey != who.FullKey:
				out.Conflict = true
			}
		}
	}
	blocked, err := s.st.IsBlocked(ctx, call, who.Network, who.Address)
	if err != nil {
		return out, err
	}
	out.Blocked = blocked
	return out, nil
}

// Blocked reports whether who may get no reply at all.
func (s *Service) Blocked(ctx context.Context, who Who) bool {
	acc, err := s.Check(ctx, who)
	return err != nil || acc.Blocked
}

// BaseCall reads a callsign for CALL or a sysop command: letters and
// digits, at most six, with an optional SSID that is dropped. It has to
// have a letter.
func BaseCall(text string) (string, bool) {
	addr, err := ax25.Parse(strings.ToUpper(strings.TrimSpace(text)))
	if err != nil || addr.Call == "" {
		return "", false
	}
	call := addr.Call
	letter := false
	for i := 0; i < len(call); i++ {
		c := call[i]
		if c >= 'A' && c <= 'Z' {
			letter = true
		} else if c < '0' || c > '9' {
			return "", false
		}
	}
	return call, letter
}

// Claim handles CALL. It pins a free callsign to who, or refuses with a
// notice to the sender and to the sysop.
func (s *Service) Claim(ctx context.Context, who Who, text string) string {
	call, ok := BaseCall(text)
	if !ok {
		return "Send CALL and your callsign, such as CALL N0CALL."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, err := s.Check(ctx, who)
	if err != nil {
		return "The station could not check that right now. Try again later."
	}
	if acc.Blocked {
		s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecBlocked, Via: who.Network, Detail: "CALL"})
		return ""
	}
	if blocked, err := s.st.IsBlocked(ctx, call, "", ""); err == nil && blocked {
		s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecBlocked, Via: who.Network, Detail: "CALL of a blocked callsign"})
		return ""
	}
	if acc.Conflict {
		s.conflict(ctx, who, call, "a different MeshCore key with the same prefix")
		return "This MeshCore key does not match the one pinned to that prefix. The sysop has been told."
	}
	if acc.Pin != nil {
		if acc.Pin.Callsign == call {
			return fmt.Sprintf("%s is already pinned to this identity.", call)
		}
		s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecRejected, Via: who.Network,
			Detail: "second callsign; pinned to " + acc.Pin.Callsign})
		return fmt.Sprintf("This identity is already pinned to %s. One identity has one callsign. A club call needs its own identity.", acc.Pin.Callsign)
	}
	if other, ok, err := s.st.PinByCall(ctx, who.Network, call); err != nil {
		return "The station could not check that right now. Try again later."
	} else if ok {
		s.conflict(ctx, who, call, "already pinned to "+other.Network+":"+shortID(other.Address))
		return fmt.Sprintf("%s is already pinned to another %s identity, so this claim was rejected. The sysop has been told.", call, netLabel(who.Network))
	}
	tag := s.fccTag(ctx, call)
	state := store.PinPinned
	if s.setting(ctx, settings.KeyIdentityRF) == "true" {
		state = store.PinPending
	}
	pin, err := s.st.AddPin(ctx, store.Pin{
		Callsign: call, Network: who.Network, Address: who.Address, FullKey: who.FullKey,
		State: state, FCC: tag, PinnedAt: s.now(),
	})
	if errors.Is(err, store.ErrPinTaken) {
		s.conflict(ctx, who, call, "taken while this claim was checked")
		return fmt.Sprintf("%s is already pinned on %s, so this claim was rejected. The sysop has been told.", call, netLabel(who.Network))
	}
	if err != nil {
		return "The station could not save that right now. Try again later."
	}
	_ = s.st.DeleteGrace(ctx, who.Network, who.Address)
	s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecPinned, Via: who.Network, Detail: "CALL, fcc " + tag})
	switch tag {
	case FCCUnknown:
		s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecFCCUnknown, Via: who.Network})
	case FCCUnchecked:
		s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecFCCUnchecked, Via: who.Network})
	}
	if pin.State == store.PinPending {
		return fmt.Sprintf("%s is claimed for this identity. To finish, connect to %s over packet radio as %s, send PIN to get a code, then send PIN and that code here.", call, s.stationCall(ctx), call)
	}
	return fmt.Sprintf("%s is now pinned to this identity. You can post with SEND. Send ? for commands.", call)
}

func (s *Service) conflict(ctx context.Context, who Who, call, detail string) {
	s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecRejected, Via: who.Network, Detail: "conflict: " + detail})
	s.notify(fmt.Sprintf("rejected a claim of %s from %s:%s (%s)", call, who.Network, who.Short(), detail))
}

func (s *Service) fccTag(ctx context.Context, call string) string {
	if s.lookup == nil {
		return FCCUnchecked
	}
	lctx, cancel := context.WithTimeout(ctx, lookupWait)
	defer cancel()
	ok, err := s.lookup(lctx, call)
	switch {
	case err != nil:
		return FCCUnchecked
	case ok:
		return FCCActive
	default:
		return FCCUnknown
	}
}

func (s *Service) setting(ctx context.Context, key string) string {
	current, err := s.st.Settings(ctx)
	if err != nil {
		return ""
	}
	return current[key]
}

func (s *Service) stationCall(ctx context.Context) string {
	addr, err := ax25.Parse(strings.TrimSpace(s.setting(ctx, settings.KeyCallsign)))
	if err != nil || addr.Call == "" {
		return "this station"
	}
	return addr.Call
}

// AIGate decides whether a MeshCore or Reticulum sender may reach the AI
// assistant. A pinned identity may. A sender the sysop approved before
// 0.11.0 may until its grace runs out, with a reminder in the last five
// days at most twice a day; note is then that reminder. When allow is
// false, note is the reply, and an empty note means stay silent.
func (s *Service) AIGate(ctx context.Context, who Who) (allow bool, note string) {
	acc, err := s.Check(ctx, who)
	if err != nil {
		return false, ""
	}
	if acc.Blocked {
		return false, ""
	}
	if acc.Conflict {
		return false, "This MeshCore key does not match the one pinned to that prefix."
	}
	if acc.Ready() {
		return true, ""
	}
	if acc.Pin != nil && acc.Pin.State == store.PinPending {
		return false, "Your callsign is not proven yet. Connect over packet radio and send PIN for a code first."
	}
	g, ok, err := s.st.GraceFor(ctx, who.Network, who.Address)
	if err != nil {
		return false, ""
	}
	now := s.now()
	if ok && now.Before(g.ExpiresAt) {
		left := g.ExpiresAt.Sub(now)
		if left > remindWithin {
			return true, ""
		}
		day := now.Local().Format("2006-01-02")
		if g.RemindsOn == day && g.Reminds >= remindPerDay {
			return true, ""
		}
		_ = s.st.NoteGraceReminder(ctx, who.Network, who.Address, day, now)
		s.audit(ctx, store.Audit{Network: who.Network, Address: who.Address, Decision: DecGraceReminded, Via: who.Network})
		days := int(left.Hours()/24) + 1
		return true, fmt.Sprintf("Reminder: send CALL and your callsign within %d day%s to keep using the assistant.", days, plural(days))
	}
	if ok {
		_ = s.st.DeleteGrace(ctx, who.Network, who.Address)
		s.audit(ctx, store.Audit{Network: who.Network, Address: who.Address, Decision: DecGraceExpired, Via: who.Network})
	}
	return false, "Send CALL and your callsign, such as CALL N0CALL, before using the AI assistant."
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// IssueChallenge answers PIN on the packet prompt from a station heard on
// the radio. It gives a code for the newest unproven claim of that
// callsign. It returns the reply line.
func (s *Service) IssueChallenge(ctx context.Context, call string) string {
	base, ok := BaseCall(call)
	if !ok {
		return "PIN needs a callsign."
	}
	if s.setting(ctx, settings.KeyIdentityRF) != "true" {
		return "The RF check is not turned on at this station."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *store.Pin
	for _, net := range []string{NetMesh, NetRNS} {
		p, ok, err := s.st.PinByCall(ctx, net, base)
		if err != nil {
			return "The station could not check that right now."
		}
		if ok && p.State == store.PinPending && (target == nil || p.PinnedAt.After(target.PinnedAt)) {
			pp := p
			target = &pp
		}
	}
	if target == nil {
		return fmt.Sprintf("No MeshCore or Reticulum claim of %s is waiting for a code.", base)
	}
	code, err := newCode()
	if err != nil {
		return "The station could not make a code right now."
	}
	now := s.now()
	if err := s.st.PutChallenge(ctx, store.Challenge{
		Callsign: base, Network: target.Network, Address: target.Address, Code: code,
		ExpiresAt: now.Add(challengeFor), CreatedAt: now,
	}); err != nil {
		return "The station could not save a code right now."
	}
	s.audit(ctx, store.Audit{Callsign: base, Network: target.Network, Address: target.Address, Decision: DecChallenged, Via: "radio"})
	return fmt.Sprintf("Code for %s on %s: %s. Send PIN %s from that identity within 30 minutes.", base, netLabel(target.Network), code, code)
}

// Prove handles PIN CODE from a MeshCore or Reticulum identity.
func (s *Service) Prove(ctx context.Context, who Who, code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, err := s.Check(ctx, who)
	if err != nil {
		return "The station could not check that right now."
	}
	if acc.Blocked {
		return ""
	}
	if acc.Pin == nil {
		return "Send CALL and your callsign first."
	}
	if acc.Pin.State != store.PinPending {
		return fmt.Sprintf("%s is already proven for this identity.", acc.Pin.Callsign)
	}
	if code == "" {
		return fmt.Sprintf("Connect to %s over packet radio as %s and send PIN to get a code. Then send PIN and the code here.", s.stationCall(ctx), acc.Pin.Callsign)
	}
	c, ok, err := s.st.Challenge(ctx, who.Network, who.Address)
	if err != nil {
		return "The station could not check that right now."
	}
	if !ok || c.Callsign != acc.Pin.Callsign || !s.now().Before(c.ExpiresAt) || !sameCode(c.Code, code) {
		s.audit(ctx, store.Audit{Callsign: acc.Pin.Callsign, Network: who.Network, Address: who.Address, Decision: DecRejected, Via: who.Network, Detail: "wrong or expired PIN"})
		return "That code is not right or has expired. Send PIN on the packet prompt for a new one."
	}
	pin := *acc.Pin
	pin.State = store.PinVerified
	pin.VerifiedAt = s.now()
	if err := s.st.UpdatePin(ctx, pin); err != nil {
		return "The station could not save that right now."
	}
	_ = s.st.DeleteChallenge(ctx, who.Network, who.Address)
	s.audit(ctx, store.Audit{Callsign: pin.Callsign, Network: who.Network, Address: who.Address, Decision: DecVerified, Via: who.Network})
	return fmt.Sprintf("%s is proven over RF and pinned to this identity. You can post with SEND.", pin.Callsign)
}
