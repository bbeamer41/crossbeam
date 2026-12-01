// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/identity"
	"github.com/bbeamer41/crossbeam/internal/store"
)

const identityUsage = "crossbeam: usage: crossbeam identity list | pin ID CALL | unpin CALL|ID | block CALL|ID [REASON] | unblock CALL|ID | log [-n COUNT]  [--state DIR]"

const relayUsage = "crossbeam: usage: crossbeam relay list [-n COUNT] | approve N | reject N | kill N  [--state DIR]"

// wireIdentity connects identity pinning to the assistant: the MeshCore
// and Reticulum AI gate and the Reticulum station prompt.
func wireIdentity(assistant *ai.Service, ids *identity.Service, st *store.Store, name func(context.Context) string) {
	assistant.SetGate(func(ctx context.Context, who ai.Caller) (bool, string) {
		return ids.AIGate(ctx, whoOf(who))
	})
	assistant.SetBoard(func(ctx context.Context, from, text string) (string, bool) {
		return ids.Board(ctx, st, name(ctx), identity.Who{Network: identity.NetRNS, Address: from}, text, assistant.On(ctx))
	})
}

func whoOf(c ai.Caller) identity.Who {
	if c.Reticulum {
		return identity.Who{Network: identity.NetRNS, Address: c.Call}
	}
	return identity.Who{Network: identity.NetMesh, Address: c.Call, FullKey: c.Key}
}

func openIdentity(fs *flag.FlagSet, args []string, usage string, stderr io.Writer, extra func(*flag.FlagSet)) (*store.Store, []string, int) {
	state := fs.String("state", defaultState, "state directory")
	if extra != nil {
		extra(fs)
	}
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, nil, 0
		}
		return nil, nil, 2
	}
	if info, err := os.Stat(*state); err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "crossbeam: the state directory %s is not there\n", *state)
		return nil, nil, 1
	}
	st, err := store.OpenExisting(*state)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return nil, nil, 1
	}
	return st, fs.Args(), -1
}

func cmdIdentity(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	sub, rest := splitSub(args)
	if sub == "" || isHelp(sub) {
		fmt.Fprintln(stderr, identityUsage)
		if isHelp(sub) {
			return 0
		}
		return 2
	}
	want := map[string][2]int{"list": {0, 0}, "pin": {2, 2}, "unpin": {1, 1}, "block": {1, 1 << 10}, "unblock": {1, 1}, "log": {0, 0}}
	bounds, ok := want[sub]
	if !ok {
		fmt.Fprintln(stderr, identityUsage)
		return 2
	}
	count := 50
	fs := flag.NewFlagSet("identity "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	st, rest, code := openIdentity(fs, rest, identityUsage, stderr, func(fs *flag.FlagSet) {
		if sub == "log" {
			fs.IntVar(&count, "n", 50, "how many entries to show")
		}
	})
	if code >= 0 {
		return code
	}
	defer st.Close()
	if len(rest) < bounds[0] || len(rest) > bounds[1] || count < 1 {
		fmt.Fprintln(stderr, identityUsage)
		return 2
	}
	ids := identity.New(st, nil)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	switch sub {
	case "list":
		pins, err := st.Pins(ctx)
		if err != nil {
			return fail(err)
		}
		blocks, err := st.Blocks(ctx)
		if err != nil {
			return fail(err)
		}
		grace, err := st.GraceRows(ctx)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Pinned (%d)\n", len(pins))
		for _, p := range pins {
			fmt.Fprintf(stdout, "  %-10s %s:%s  %s  fcc %s  since %s\n", p.Callsign, p.Network, p.Address, p.State, p.FCC, p.PinnedAt.Local().Format("2006-01-02 15:04 MST"))
		}
		fmt.Fprintf(stdout, "Blocked (%d)\n", len(blocks))
		for _, b := range blocks {
			fmt.Fprintf(stdout, "  %s  %s\n", identity.Target{Callsign: b.Callsign, Network: b.Network, Address: b.Address}, b.Reason)
		}
		fmt.Fprintf(stdout, "Grace (%d)\n", len(grace))
		for _, g := range grace {
			fmt.Fprintf(stdout, "  %s:%s  until %s\n", g.Network, g.Address, g.ExpiresAt.Local().Format("2006-01-02"))
		}
		return 0
	case "pin":
		p, err := ids.SysopPin(ctx, rest[0], rest[1])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Pinned %s to %s:%s.\n", p.Callsign, p.Network, p.Address)
		return 0
	case "unpin":
		gone, err := ids.Unpin(ctx, rest[0])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Removed %d pin(s).\n", len(gone))
		return 0
	case "block":
		dropped, err := ids.Block(ctx, rest[0], strings.Join(rest[1:], " "))
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Blocked %s. Removed %d relayed post(s) not yet forwarded.\n", rest[0], len(dropped))
		return 0
	case "unblock":
		n, err := ids.Unblock(ctx, rest[0])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Removed %d block(s).\n", n)
		return 0
	default:
		log, err := st.AuditLog(ctx, count)
		if err != nil {
			return fail(err)
		}
		if len(log) == 0 {
			fmt.Fprintln(stdout, "The identity log is empty.")
			return 0
		}
		for _, a := range log {
			id := ""
			if a.Network != "" {
				id = a.Network + ":" + a.Address
			}
			line := fmt.Sprintf("%s  %-14s %-10s %s via %s", a.At.Local().Format("2006-01-02 15:04:05 MST"), a.Decision, a.Callsign, id, a.Via)
			if a.RelayID != 0 {
				line += fmt.Sprintf(" post %d", a.RelayID)
			}
			if a.Detail != "" {
				line += "  " + a.Detail
			}
			fmt.Fprintln(stdout, line)
		}
		return 0
	}
}

func cmdRelay(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	sub, rest := splitSub(args)
	if sub == "" || isHelp(sub) {
		fmt.Fprintln(stderr, relayUsage)
		if isHelp(sub) {
			return 0
		}
		return 2
	}
	switch sub {
	case "list", "approve", "reject", "kill":
	default:
		fmt.Fprintln(stderr, relayUsage)
		return 2
	}
	count := 50
	fs := flag.NewFlagSet("relay "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	st, rest, code := openIdentity(fs, rest, relayUsage, stderr, func(fs *flag.FlagSet) {
		if sub == "list" {
			fs.IntVar(&count, "n", 50, "how many posts to show")
		}
	})
	if code >= 0 {
		return code
	}
	defer st.Close()
	if sub == "list" {
		if len(rest) != 0 || count < 1 {
			fmt.Fprintln(stderr, relayUsage)
			return 2
		}
		posts, err := st.RelayPosts(ctx, count)
		if err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		if len(posts) == 0 {
			fmt.Fprintln(stdout, "No relayed posts.")
			return 0
		}
		for _, p := range posts {
			fmt.Fprintf(stdout, "%5d  %-14s %-10s %s:%s  %s@%s  %s\n", p.ID, p.State, p.Callsign, p.Network, p.Address, p.To, p.At, p.Title)
		}
		return 0
	}
	if len(rest) != 1 {
		fmt.Fprintln(stderr, relayUsage)
		return 2
	}
	id, err := strconv.ParseInt(rest[0], 10, 64)
	if err != nil || id < 1 {
		fmt.Fprintln(stderr, relayUsage)
		return 2
	}
	ids := identity.New(st, nil)
	var p store.RelayPost
	switch sub {
	case "approve":
		p, err = ids.ApproveRelay(ctx, id)
	case "reject":
		p, err = ids.RejectRelay(ctx, id)
	default:
		p, err = ids.KillRelay(ctx, id)
	}
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Post %d is %s.\n", p.ID, p.State)
	return 0
}
