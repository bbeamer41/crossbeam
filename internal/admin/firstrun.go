// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"maps"
	"strings"

	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

// RecordLink remembers the saved settings that started the packet link.
func (r *Running) RecordLink(current map[string]string) {
	r.app.appliedMu.Lock()
	defer r.app.appliedMu.Unlock()
	r.app.linkApplied = maps.Clone(current)
}

// RecordMesh remembers the MeshCore port and the name it announces.
func (r *Running) RecordMesh(current map[string]string) {
	r.app.appliedMu.Lock()
	defer r.app.appliedMu.Unlock()
	r.app.meshApplied = maps.Clone(current)
}

func (a *app) recordInitial(current map[string]string) {
	a.applied = maps.Clone(current)
	a.linkApplied = maps.Clone(current)
	a.meshApplied = maps.Clone(current)
}

func packetRuns(m map[string]string) bool {
	if _, err := ax25.Parse(m[settings.KeyCallsign]); err != nil {
		return false
	}
	for _, key := range []string{settings.KeyLinkListen, settings.KeyKiss, settings.KeyTelnetListen, settings.KeyTelnetPeers, settings.KeyFBBListen, settings.KeyFBBPeers} {
		if strings.TrimSpace(m[key]) != "" {
			return true
		}
	}
	return false
}

// pendingRestart compares saved settings with what this process opened.
// The notice remains until Crossbeam restarts or the saved values are
// put back.
func (a *app) pendingRestart(current map[string]string) []string {
	a.appliedMu.Lock()
	defer a.appliedMu.Unlock()
	if a.applied == nil {
		return nil
	}
	before := packetRuns(a.linkApplied)
	after := packetRuns(current)
	mesh := strings.TrimSpace(a.meshApplied[settings.KeyMesh]) != ""
	meshNameChanged := mesh && meshStationName(a.meshApplied) != meshStationName(current)
	var out []string
	for _, f := range settings.Schema {
		key := f.Key
		pending := false
		switch key {
		case settings.KeyListen, settings.KeyPublic:
			pending = a.applied[key] != current[key]
		case settings.KeyMesh:
			pending = a.meshApplied[key] != current[key]
		case settings.KeyCallsign, settings.KeyName:
			if key == settings.KeyCallsign && (before || after) {
				oldCall, oldErr := ax25.Parse(a.linkApplied[key])
				newCall, newErr := ax25.Parse(current[key])
				if before && after {
					pending = oldCall.String() != newCall.String()
				} else {
					pending = before != after && (oldErr != newErr || a.linkApplied[key] != current[key])
				}
			}
			if meshNameChanged && a.meshApplied[key] != current[key] {
				pending = true
			}
		default:
			if settings.PacketKey(key) {
				pending = (before || after) && a.linkApplied[key] != current[key]
			}
		}
		if pending {
			out = append(out, f.Label+" ("+f.Key+")")
		}
	}
	return out
}

type startView struct {
	Show         bool
	Password     bool
	Callsign     bool
	Bulletin     bool
	Radio        bool
	RadioOff     bool
	RadioSerial  bool
	Restart      []string
	PanelChanged bool
}

func (a *app) startGuide(ctx context.Context, current map[string]string, radioPending bool) startView {
	has, err := a.st.HasPassword(ctx)
	n, _, articleErr := a.st.BulletinUsage(ctx)
	addr := strings.TrimSpace(current[settings.KeyKiss])
	g := startView{
		Password:    err == nil && has,
		Callsign:    !needsCallsign(current),
		Bulletin:    articleErr == nil && n > 0,
		RadioOff:    addr == "",
		RadioSerial: strings.HasPrefix(addr, "/"),
		Restart:     a.pendingRestart(current),
	}
	g.Radio = g.Callsign && (g.RadioOff || g.RadioSerial || !radioPending)
	g.Show = !g.Password || !g.Callsign || !g.Bulletin || !g.Radio
	g.PanelChanged = a.panelAddressChanged(current)
	return g
}

func (a *app) panelAddressChanged(current map[string]string) bool {
	a.appliedMu.Lock()
	defer a.appliedMu.Unlock()
	return a.applied != nil && a.applied[settings.KeyListen] != current[settings.KeyListen]
}

func (p page) EssentialFields() []fieldView {
	var out []fieldView
	for _, f := range p.Fields {
		if settings.Essential(f.Key) {
			out = append(out, f)
		}
	}
	return out
}

func (p page) AdvancedFields() []fieldView {
	var out []fieldView
	for _, f := range p.Fields {
		if !settings.Essential(f.Key) {
			out = append(out, f)
		}
	}
	return out
}

func restartNote(key string, current map[string]string) string {
	if key == settings.KeyName && strings.TrimSpace(current[settings.KeyMesh]) == "" {
		return ""
	}
	return settings.RestartLabel(key)
}

func fieldWarning(key string, current map[string]string) string {
	if key == settings.KeyAIURL {
		return ai.URLWarning(current[key], nil)
	}
	return ""
}

// RecordKiss remembers the modem address the radio wizard applied to the
// running node without a restart.
func (r *Running) RecordKiss(addr string) {
	r.app.appliedMu.Lock()
	defer r.app.appliedMu.Unlock()
	r.app.linkApplied[settings.KeyKiss] = addr
}

// meshStationName is the name MeshCore takes when Crossbeam starts.
func meshStationName(current map[string]string) string {
	if name := strings.TrimSpace(current[settings.KeyCallsign]); name != "" {
		return name
	}
	if name := strings.TrimSpace(current[settings.KeyName]); name != "" {
		return name
	}
	return "BBS"
}
