// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

var (
	meshA = Who{Network: NetMesh, Address: "a1b2c3d4e5f6"}
	meshB = Who{Network: NetMesh, Address: "0102030405ff"}
	rnsA  = Who{Network: NetRNS, Address: "00112233445566778899aabbccddeeff"}
)

type harness struct {
	st    *store.Store
	svc   *Service
	now   time.Time
	notes []string
}

func newHarness(t *testing.T, patch map[string]string) *harness {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	base := map[string]string{settings.KeyCallsign: "K5LEB-1"}
	for k, v := range patch {
		base[k] = v
	}
	if _, err := st.Apply(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	h := &harness{st: st, now: time.Date(2026, 12, 1, 15, 0, 0, 0, time.Local)}
	h.svc = New(st, func(ctx context.Context, call string) (bool, error) { return call == "K5ABC", nil })
	h.svc.SetClock(func() time.Time { return h.now })
	h.svc.Notify = func(msg string) { h.notes = append(h.notes, msg) }
	return h
}

func (h *harness) pin(t *testing.T, network, address string) (store.Pin, bool) {
	t.Helper()
	p, ok, err := h.st.PinByAddress(context.Background(), network, address)
	if err != nil {
		t.Fatal(err)
	}
	return p, ok
}

func (h *harness) decisions(t *testing.T) []string {
	t.Helper()
	log, err := h.st.AuditLog(context.Background(), 500)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range log {
		out = append(out, a.Decision)
	}
	return out
}

func has(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestFirstCallPins(t *testing.T) {
	h := newHarness(t, nil)
	reply := h.svc.Claim(context.Background(), meshA, "k5abc-7")
	if !strings.Contains(reply, "K5ABC is now pinned") {
		t.Fatalf("reply %q", reply)
	}
	p, ok := h.pin(t, NetMesh, meshA.Address)
	if !ok || p.Callsign != "K5ABC" || p.State != store.PinPinned || p.FCC != FCCActive {
		t.Fatalf("pin %+v %v", p, ok)
	}
}

func TestSecondIdentityForACallsignIsRejected(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	h.svc.Claim(ctx, meshA, "K5ABC")
	reply := h.svc.Claim(ctx, meshB, "K5ABC")
	if !strings.Contains(reply, "rejected") {
		t.Fatalf("reply %q", reply)
	}
	if _, ok := h.pin(t, NetMesh, meshB.Address); ok {
		t.Fatal("the second identity was pinned")
	}
	if p, _ := h.pin(t, NetMesh, meshA.Address); p.Callsign != "K5ABC" {
		t.Fatalf("the first pin changed: %+v", p)
	}
	if len(h.notes) != 1 || !strings.Contains(h.notes[0], "K5ABC") {
		t.Fatalf("sysop notes %q", h.notes)
	}
	if !has(h.decisions(t), DecRejected) {
		t.Fatal("no rejected audit row")
	}
}

func TestOneCallsignPerIdentity(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	h.svc.Claim(ctx, meshA, "K5ABC")
	reply := h.svc.Claim(ctx, meshA, "W5XYZ")
	if !strings.Contains(reply, "already pinned to K5ABC") {
		t.Fatalf("reply %q", reply)
	}
	if _, ok, _ := h.st.PinByCall(ctx, NetMesh, "W5XYZ"); ok {
		t.Fatal("a second callsign was pinned to one identity")
	}
	if reply := h.svc.Claim(ctx, meshA, "K5ABC"); !strings.Contains(reply, "already pinned to this identity") {
		t.Fatalf("repeat claim %q", reply)
	}
}

func TestSameCallsignOncePerNetwork(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	h.svc.Claim(ctx, meshA, "K5ABC")
	if reply := h.svc.Claim(ctx, rnsA, "K5ABC"); !strings.Contains(reply, "now pinned") {
		t.Fatalf("reticulum claim %q", reply)
	}
	if _, ok := h.pin(t, NetRNS, rnsA.Address); !ok {
		t.Fatal("the Reticulum pin is missing")
	}
}

func TestMeshKeyConflict(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	first := meshA
	first.FullKey = meshA.Address + strings.Repeat("1", 52)
	h.svc.Claim(ctx, first, "K5ABC")
	other := meshA
	other.FullKey = meshA.Address + strings.Repeat("2", 52)
	if allow, _ := h.svc.AIGate(ctx, other); allow {
		t.Fatal("a different key with the same prefix reached the assistant")
	}
	if reply, _ := h.svc.CanPost(ctx, other); !strings.Contains(reply, "does not match") {
		t.Fatalf("post reply %q", reply)
	}
	if allow, _ := h.svc.AIGate(ctx, first); !allow {
		t.Fatal("the pinned key was refused")
	}
}

func TestUnlicensedCallIsPinnedAndTagged(t *testing.T) {
	h := newHarness(t, nil)
	h.svc.Claim(context.Background(), meshA, "W5XYZ")
	p, _ := h.pin(t, NetMesh, meshA.Address)
	if p.FCC != FCCUnknown {
		t.Fatalf("fcc %q", p.FCC)
	}
	if !has(h.decisions(t), DecFCCUnknown) {
		t.Fatal("no fcc_unknown audit row")
	}
}

func TestBlockedIdentityIsSilent(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	if _, err := h.svc.Block(ctx, "meshcore:"+meshA.Address, "test"); err != nil {
		t.Fatal(err)
	}
	if reply := h.svc.Claim(ctx, meshA, "K5ABC"); reply != "" {
		t.Fatalf("claim reply %q", reply)
	}
	if allow, note := h.svc.AIGate(ctx, meshA); allow || note != "" {
		t.Fatalf("ai gate %v %q", allow, note)
	}
	if reply := h.svc.Relay(ctx, meshA, "SEND ALL @ TX Hi\nhello\n."); reply != "" {
		t.Fatalf("relay reply %q", reply)
	}
	if _, err := h.svc.Block(ctx, "W5XYZ", ""); err != nil {
		t.Fatal(err)
	}
	if reply := h.svc.Claim(ctx, meshB, "W5XYZ"); reply != "" {
		t.Fatalf("claim of a blocked call %q", reply)
	}
}

func TestAIGateNeedsAPin(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	allow, note := h.svc.AIGate(ctx, rnsA)
	if allow || !strings.Contains(note, "CALL") {
		t.Fatalf("unpinned %v %q", allow, note)
	}
	h.svc.Claim(ctx, rnsA, "K5ABC")
	if allow, note := h.svc.AIGate(ctx, rnsA); !allow || note != "" {
		t.Fatalf("pinned %v %q", allow, note)
	}
}

func TestGraceRemindsTwiceADayInTheLastFiveDays(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	if err := h.st.PutGrace(ctx, store.Grace{Network: rnsA.Network, Address: rnsA.Address, ExpiresAt: h.now.Add(10 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if allow, note := h.svc.AIGate(ctx, rnsA); !allow || note != "" {
		t.Fatalf("ten days left %v %q", allow, note)
	}
	h.now = h.now.Add(6 * 24 * time.Hour)
	var notes int
	for i := 0; i < 4; i++ {
		allow, note := h.svc.AIGate(ctx, rnsA)
		if !allow {
			t.Fatal("grace refused before it ran out")
		}
		if note != "" {
			notes++
		}
	}
	if notes != 2 {
		t.Fatalf("%d reminders in one day", notes)
	}
	h.now = h.now.Add(24 * time.Hour)
	if _, note := h.svc.AIGate(ctx, rnsA); !strings.Contains(note, "Reminder") {
		t.Fatalf("next day %q", note)
	}
	if reply, _ := h.svc.CanPost(ctx, rnsA); !strings.Contains(reply, "CALL") {
		t.Fatalf("grace allowed SEND: %q", reply)
	}
	h.now = h.now.Add(10 * 24 * time.Hour)
	if allow, _ := h.svc.AIGate(ctx, rnsA); allow {
		t.Fatal("grace did not run out")
	}
	if _, ok, _ := h.st.GraceFor(ctx, rnsA.Network, rnsA.Address); ok {
		t.Fatal("the expired grace row is still there")
	}
}

func TestLegacyImportRunsOnce(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	book := `{"pending":[{"network":"meshcore","address":"0102030405ff"}],
"approved":[{"network":"reticulum","address":"00112233445566778899AABBCCDDEEFF"}],
"denied":[{"network":"meshcore","address":"a1b2c3d4e5f6"}]}`
	if err := os.WriteFile(filepath.Join(h.st.Dir(), ai.SendersName), []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	approved, blocked, err := h.svc.ImportLegacy(ctx, h.st.Dir())
	if err != nil || approved != 1 || blocked != 1 {
		t.Fatalf("import %d %d %v", approved, blocked, err)
	}
	if !h.svc.Blocked(ctx, meshA) {
		t.Fatal("the denied sender is not blocked")
	}
	g, ok, _ := h.st.GraceFor(ctx, NetRNS, rnsA.Address)
	if !ok || !g.ExpiresAt.Equal(h.now.Add(30*24*time.Hour).Truncate(time.Second)) {
		t.Fatalf("grace %+v %v", g, ok)
	}
	if allow, _ := h.svc.AIGate(ctx, meshB); allow {
		t.Fatal("a pending sender got access")
	}
	approved, blocked, err = h.svc.ImportLegacy(ctx, h.st.Dir())
	if err != nil || approved != 0 || blocked != 0 {
		t.Fatalf("second import %d %d %v", approved, blocked, err)
	}
}

func TestRFChallenge(t *testing.T) {
	h := newHarness(t, map[string]string{settings.KeyIdentityRF: "true"})
	ctx := context.Background()
	reply := h.svc.Claim(ctx, meshA, "K5ABC")
	if !strings.Contains(reply, "PIN") {
		t.Fatalf("claim %q", reply)
	}
	if p, _ := h.pin(t, NetMesh, meshA.Address); p.State != store.PinPending {
		t.Fatalf("state %q", p.State)
	}
	if reply, _ := h.svc.CanPost(ctx, meshA); !strings.Contains(reply, "not proven") {
		t.Fatalf("post before proof %q", reply)
	}
	if allow, _ := h.svc.AIGate(ctx, meshA); allow {
		t.Fatal("the assistant answered before proof")
	}
	issued := h.svc.IssueChallenge(ctx, "K5ABC-3")
	code := ""
	for _, f := range strings.Fields(issued) {
		f = strings.TrimSuffix(f, ".")
		if len(f) == 9 && f[4] == '-' {
			code = f
		}
	}
	if code == "" {
		t.Fatalf("no code in %q", issued)
	}
	h.svc.Prove(ctx, meshA, "WRON-GCOD")
	if p, _ := h.pin(t, NetMesh, meshA.Address); p.State != store.PinPending {
		t.Fatal("a wrong code passed")
	}
	h.svc.Prove(ctx, meshB, code)
	if _, ok := h.pin(t, NetMesh, meshB.Address); ok {
		t.Fatal("another identity used the code")
	}
	h.now = h.now.Add(31 * time.Minute)
	h.svc.Prove(ctx, meshA, code)
	if p, _ := h.pin(t, NetMesh, meshA.Address); p.State != store.PinPending {
		t.Fatal("an expired code passed")
	}
	issued = h.svc.IssueChallenge(ctx, "K5ABC")
	for _, f := range strings.Fields(issued) {
		f = strings.TrimSuffix(f, ".")
		if len(f) == 9 && f[4] == '-' {
			code = f
		}
	}
	h.svc.Prove(ctx, meshA, strings.ToLower(code))
	if p, _ := h.pin(t, NetMesh, meshA.Address); p.State != store.PinVerified {
		t.Fatalf("state after proof %q", p.State)
	}
	if allow, _ := h.svc.AIGate(ctx, meshA); !allow {
		t.Fatal("the proven identity was refused")
	}
}

func TestChallengeIsOffByDefault(t *testing.T) {
	h := newHarness(t, nil)
	if reply := h.svc.IssueChallenge(context.Background(), "K5ABC"); !strings.Contains(reply, "not turned on") {
		t.Fatalf("reply %q", reply)
	}
}

func TestSysopCommands(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	if _, err := h.svc.SysopPin(ctx, "reticulum:"+rnsA.Address, "k5abc"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SysopPin(ctx, "reticulum:ffeeddccbbaa99887766554433221100", "K5ABC"); !errors.Is(err, store.ErrPinTaken) && err == nil {
		t.Fatal("a second identity was pinned to one call")
	}
	gone, err := h.svc.Unpin(ctx, "K5ABC")
	if err != nil || len(gone) != 1 {
		t.Fatalf("unpin %v %v", gone, err)
	}
	if _, err := ParseTarget("meshcore:" + strings.Repeat("ab", 32)); err != nil {
		t.Fatalf("full key target: %v", err)
	}
	for _, bad := range []string{"", "meshcore:xyz", "reticulum:abcd", "12345"} {
		if _, err := ParseTarget(bad); err == nil {
			t.Fatalf("%q parsed", bad)
		}
	}
}
