// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

// Target is what a sysop command names: a callsign, an identity, or both.
type Target struct {
	Callsign string
	Network  string
	Address  string
}

func (t Target) String() string {
	var parts []string
	if t.Callsign != "" {
		parts = append(parts, t.Callsign)
	}
	if t.Network != "" {
		parts = append(parts, t.Network+":"+t.Address)
	}
	return strings.Join(parts, " ")
}

var errTarget = errors.New("name a callsign, meshcore:ADDRESS, or reticulum:ADDRESS")

// ParseTarget reads a callsign or a network:address id. A MeshCore id is
// the 12-hex prefix; a Reticulum id is the 32-hex LXMF address.
func ParseTarget(text string) (Target, error) {
	text = strings.TrimSpace(text)
	if strings.Contains(text, ":") {
		network, address, _ := strings.Cut(strings.ToLower(text), ":")
		w := Who{Network: network, Address: address}
		if network == NetMesh && hexLen(address, 64) {
			w.Address = address[:12]
		}
		if !w.valid() {
			return Target{}, errTarget
		}
		return Target{Network: w.Network, Address: w.Address}, nil
	}
	call, ok := BaseCall(text)
	if !ok {
		return Target{}, errTarget
	}
	return Target{Callsign: call}, nil
}

// SysopPin pins call to an identity without CALL. It skips the RF check.
// A callsign or identity already pinned on that network is refused; unpin
// it first.
func (s *Service) SysopPin(ctx context.Context, id, callText string) (store.Pin, error) {
	t, err := ParseTarget(id)
	if err != nil || t.Network == "" {
		return store.Pin{}, errors.New("name the identity as meshcore:ADDRESS or reticulum:ADDRESS")
	}
	call, ok := BaseCall(callText)
	if !ok {
		return store.Pin{}, errors.New("that is not a callsign")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pin, err := s.st.AddPin(ctx, store.Pin{
		Callsign: call, Network: t.Network, Address: t.Address,
		State: store.PinPinned, FCC: s.fccTag(ctx, call), PinnedAt: s.now(), Note: "sysop",
	})
	if err != nil {
		return store.Pin{}, err
	}
	_ = s.st.DeleteGrace(ctx, t.Network, t.Address)
	s.audit(ctx, store.Audit{Callsign: call, Network: t.Network, Address: t.Address, Decision: DecPinned, Via: "sysop", Detail: "fcc " + pin.FCC})
	return pin, nil
}

// Unpin removes the pins for a callsign on every network, or the pin of
// one identity.
func (s *Service) Unpin(ctx context.Context, text string) ([]store.Pin, error) {
	t, err := ParseTarget(text)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var gone []store.Pin
	if t.Callsign != "" {
		gone, err = s.st.DeletePinsByCall(ctx, t.Callsign)
	} else {
		gone, err = s.st.DeletePinByAddress(ctx, t.Network, t.Address)
	}
	if err != nil {
		return nil, err
	}
	for _, p := range gone {
		_ = s.st.DeleteChallenge(ctx, p.Network, p.Address)
		s.audit(ctx, store.Audit{Callsign: p.Callsign, Network: p.Network, Address: p.Address, Decision: DecUnpinned, Via: "sysop"})
	}
	return gone, nil
}

// Block refuses a callsign or an identity, and removes its relayed posts
// that have not been forwarded. It returns those posts.
func (s *Service) Block(ctx context.Context, text, reason string) ([]store.RelayPost, error) {
	t, err := ParseTarget(text)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.st.AddBlock(ctx, store.Block{Callsign: t.Callsign, Network: t.Network, Address: t.Address, Reason: clip(reason, 160), CreatedAt: s.now()}); err != nil {
		return nil, err
	}
	removed, err := s.st.RemoveUnforwarded(ctx, t.Callsign, t.Network, t.Address, "sender blocked")
	if err != nil {
		return nil, err
	}
	// A blocked identity also takes its pinned callsign's posts with it.
	if t.Network != "" {
		if pin, ok, err := s.st.PinByAddress(ctx, t.Network, t.Address); err == nil && ok {
			more, err := s.st.RemoveUnforwarded(ctx, "", pin.Network, pin.Address, "sender blocked")
			if err == nil {
				removed = append(removed, more...)
			}
		}
	}
	s.audit(ctx, store.Audit{Callsign: t.Callsign, Network: t.Network, Address: t.Address, Decision: DecBlocked, Via: "sysop",
		Detail: fmt.Sprintf("%d unforwarded posts removed", len(removed))})
	for _, r := range removed {
		s.audit(ctx, store.Audit{Callsign: r.Callsign, Network: r.Network, Address: r.Address, Decision: DecRelayKilled, Via: "sysop", RelayID: r.ID, Detail: "sender blocked"})
	}
	return removed, nil
}

// Unblock removes a block.
func (s *Service) Unblock(ctx context.Context, text string) (int64, error) {
	t, err := ParseTarget(text)
	if err != nil {
		return 0, err
	}
	n, err := s.st.RemoveBlock(ctx, t.Callsign, t.Network, t.Address)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		s.audit(ctx, store.Audit{Callsign: t.Callsign, Network: t.Network, Address: t.Address, Decision: DecUnblocked, Via: "sysop"})
	}
	return n, nil
}

// ApproveRelay turns a held post into a bulletin under the station call.
func (s *Service) ApproveRelay(ctx context.Context, id int64) (store.RelayPost, error) {
	r, err := s.st.ApproveRelay(ctx, id)
	if err != nil {
		return store.RelayPost{}, err
	}
	s.audit(ctx, store.Audit{Callsign: r.Callsign, Network: r.Network, Address: r.Address, Decision: DecRelayApproved, Via: "sysop", RelayID: r.ID,
		Detail: fmt.Sprintf("article %d", r.ArticleRow)})
	return r, nil
}

// RejectRelay drops a held post.
func (s *Service) RejectRelay(ctx context.Context, id int64) (store.RelayPost, error) {
	r, err := s.st.RelayByID(ctx, id)
	if err != nil {
		return store.RelayPost{}, err
	}
	if r.State != store.RelayPendingReview {
		return store.RelayPost{}, store.ErrRelayState
	}
	if err := s.st.SetRelayState(ctx, id, store.RelayRejected, "sysop rejected"); err != nil {
		return store.RelayPost{}, err
	}
	r.State = store.RelayRejected
	s.audit(ctx, store.Audit{Callsign: r.Callsign, Network: r.Network, Address: r.Address, Decision: DecRelayRejected, Via: "sysop", RelayID: r.ID})
	return r, nil
}

// KillRelay deletes a relayed post's bulletin from this station. A copy a
// peer already took stays there.
func (s *Service) KillRelay(ctx context.Context, id int64) (store.RelayPost, error) {
	r, err := s.st.KillRelay(ctx, id, "sysop killed")
	if err != nil {
		return store.RelayPost{}, err
	}
	s.audit(ctx, store.Audit{Callsign: r.Callsign, Network: r.Network, Address: r.Address, Decision: DecRelayKilled, Via: "sysop", RelayID: r.ID})
	return r, nil
}

// legacyImport is the identity_imports name for ai-senders.json.
const legacyImport = "ai-senders.json"

type legacyRecord struct {
	Network string `json:"network"`
	Address string `json:"address"`
}

type legacyBook struct {
	Approved []legacyRecord `json:"approved"`
	Denied   []legacyRecord `json:"denied"`
}

// ImportLegacy reads the AI sender file once. A blocked sender becomes an
// identity block. An approved sender gets identity.grace days of AI access.
// A pending sender is dropped. The file is left in place.
func (s *Service) ImportLegacy(ctx context.Context, dir string) (approved, blocked int, err error) {
	done, err := s.st.Imported(ctx, legacyImport)
	if err != nil || done {
		return 0, 0, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, ai.SendersName))
	if errors.Is(err, os.ErrNotExist) {
		return 0, 0, s.st.MarkImported(ctx, legacyImport)
	}
	if err != nil {
		return 0, 0, err
	}
	var b legacyBook
	if err := json.Unmarshal(raw, &b); err != nil {
		return 0, 0, fmt.Errorf("%s could not be read", ai.SendersName)
	}
	days := atoiOr(s.setting(ctx, settings.KeyIdentityGrace), 30)
	expires := s.now().Add(time.Duration(days) * 24 * time.Hour)
	for _, r := range b.Denied {
		w := Who{Network: r.Network, Address: strings.ToLower(r.Address)}
		if !w.valid() {
			continue
		}
		if err := s.st.AddBlock(ctx, store.Block{Network: w.Network, Address: w.Address, Reason: "blocked AI sender before 0.11.0", CreatedAt: s.now()}); err != nil {
			return approved, blocked, err
		}
		blocked++
	}
	for _, r := range b.Approved {
		w := Who{Network: r.Network, Address: strings.ToLower(r.Address)}
		if !w.valid() || days == 0 {
			continue
		}
		if err := s.st.PutGrace(ctx, store.Grace{Network: w.Network, Address: w.Address, ExpiresAt: expires}); err != nil {
			return approved, blocked, err
		}
		approved++
	}
	s.audit(ctx, store.Audit{Decision: DecImported, Via: "sysop", Detail: fmt.Sprintf("imported %s: %d grace, %d blocked", ai.SendersName, approved, blocked)})
	return approved, blocked, s.st.MarkImported(ctx, legacyImport)
}
