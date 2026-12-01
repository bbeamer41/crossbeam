// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package settings

import (
	"fmt"
	"strconv"
	"strings"
)

// Identity pinning and sysop-relayed posting keys. See docs/identity.md.
const (
	KeyRelayDaily       = "relay.daily"
	KeyRelayBody        = "relay.body"
	KeyRelayToAllow     = "relay.to_allow"
	KeyRelayAtAllow     = "relay.at_allow"
	KeyRelayBannedWords = "relay.banned_words"
	KeyRelayReview      = "relay.review"
	KeyIdentityRF       = "identity.rf_challenge"
	KeyIdentityGrace    = "identity.grace"
)

// RelayBodyMax is the largest relay.body. It is article.MaxBodyBytes.
const RelayBodyMax = 256 << 10

// identityFields is appended to Schema after the AI keys.
var identityFields = []Field{
	{
		Key:      KeyRelayDaily,
		Label:    "Relayed posts per day",
		Example:  "3",
		Help:     "How many bulletins one MeshCore or Reticulum identity may post through this station in a calendar day, counting posts held for review. The station relays them under its own callsign. Use a number from 0 to 50. 0 turns relayed posting off. An empty value is stored as 3.",
		Kind:     KindLine,
		Default:  "3",
		MaxRunes: 2,
	},
	{
		Key:      KeyRelayBody,
		Label:    "Longest relayed post",
		Example:  "4096",
		Help:     "The most bytes of text one relayed post may have, not counting the attribution line Crossbeam adds. Use a number from 256 to 262144. An empty value is stored as 4096.",
		Kind:     KindLine,
		Default:  "4096",
		MaxRunes: 6,
	},
	{
		Key:      KeyRelayToAllow,
		Label:    "Relayed post categories",
		Example:  "ALL",
		Help:     "The bulletin categories a relayed post may use, separated by spaces or commas, such as ALL or ALL ARES. Leave it empty to allow any category. The default is ALL.",
		Kind:     KindLine,
		Default:  "ALL",
		MaxRunes: 256,
	},
	{
		Key:      KeyRelayAtAllow,
		Label:    "Relayed post distributions",
		Example:  "TX NTX",
		Help:     "The distributions a relayed post may use, separated by spaces or commas, such as TX NTX. Leave it empty to allow any distribution except the wide areas WW and USA. A list here is the only set allowed, and may include WW or USA if you add them.",
		Kind:     KindLine,
		MaxRunes: 512,
	},
	{
		Key:      KeyRelayBannedWords,
		Label:    "Relay banned words",
		Example:  "scam crypto",
		Help:     "Optional words a relayed post may not contain, added to the built-in profanity list. Separate words with spaces or commas. A word matches on its own.",
		Kind:     KindLine,
		MaxRunes: 1024,
	},
	{
		Key:     KeyRelayReview,
		Label:   "Review relayed posts",
		Help:    "When this is on, every relayed post waits for you to approve it in the panel or with crossbeam relay approve before it becomes a bulletin. When it is off, a post that passes the checks is stored and goes out with the next bulletin forward.",
		Kind:    KindBool,
		Default: "false",
	},
	{
		Key:     KeyIdentityRF,
		Label:   "RF check for new callsigns",
		Help:    "When this is on, a callsign claimed with CALL over MeshCore or Reticulum stays unproven until that station connects to this BBS over the packet radio, sends PIN to get a code, and sends PIN and the code from the same MeshCore or Reticulum identity. Posting and the AI assistant wait until then. Reading bulletins does not.",
		Kind:    KindBool,
		Default: "false",
	},
	{
		Key:      KeyIdentityGrace,
		Label:    "Days for earlier AI approvals",
		Example:  "30",
		Help:     "MeshCore and Reticulum senders you approved for the AI assistant before 0.11.0 keep that access for this many days without sending CALL. Reminders start when 5 days are left, at most twice a day. Use a number from 0 to 365. An empty value is stored as 30.",
		Kind:     KindLine,
		Default:  "30",
		MaxRunes: 3,
	},
}

func validateIdentity(out map[string]string) error {
	for _, n := range []struct {
		key      string
		def      string
		min, max int
	}{
		{KeyRelayDaily, "3", 0, 50},
		{KeyRelayBody, "4096", 256, RelayBodyMax},
		{KeyIdentityGrace, "30", 0, 365},
	} {
		value := strings.TrimSpace(out[n.key])
		if value == "" {
			value = n.def
		}
		v, err := strconv.Atoi(value)
		if err != nil || v < n.min || v > n.max {
			return fmt.Errorf("%s must be a number from %d to %d", n.key, n.min, n.max)
		}
		out[n.key] = strconv.Itoa(v)
	}
	to, err := ParseRelayList(KeyRelayToAllow, out[KeyRelayToAllow], 12, lettersDigits)
	if err != nil {
		return err
	}
	out[KeyRelayToAllow] = strings.Join(to, " ")
	at, err := ParseRelayList(KeyRelayAtAllow, out[KeyRelayAtAllow], 40, distribution)
	if err != nil {
		return err
	}
	out[KeyRelayAtAllow] = strings.Join(at, " ")
	words, err := ParseAIBanned(out[KeyRelayBannedWords])
	if err != nil {
		return fmt.Errorf("relay.banned_words must be words separated by spaces or commas")
	}
	out[KeyRelayBannedWords] = strings.Join(words, " ")
	return nil
}

// ParseRelayList reads relay.to_allow or relay.at_allow. Entries are
// upper case, and duplicates are dropped.
func ParseRelayList(key, value string, max int, ok func(string) bool) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		part = strings.ToUpper(strings.TrimSpace(part))
		if part == "" {
			continue
		}
		if len(part) > max || !ok(part) {
			return nil, fmt.Errorf("%s has an entry that is not a bulletin address: %s", key, part)
		}
		if seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	if len(out) > 64 {
		return nil, fmt.Errorf("%s has more than 64 entries", key)
	}
	return out, nil
}
