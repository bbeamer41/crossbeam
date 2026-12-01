// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bbeamer41/crossbeam/internal/ai"
	"github.com/bbeamer41/crossbeam/internal/article"
	"github.com/bbeamer41/crossbeam/internal/fbb"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
)

// SendHelp is the reply to a SEND that cannot be read.
const SendHelp = "Send SEND, an optional category, @ and an area, and a title on the first line, such as SEND ALL @ TX Net tonight. Put the text on the next lines and end with a line that is a single period."

// wideAreas are refused by default. A sysop may list them in relay.at_allow.
var wideAreas = map[string]bool{"WW": true, "USA": true}

// business phrases are refused as best-effort 97.113(a)(3) screening.
var business = []string{
	"for sale", "buy now", "order now", "free shipping", "limited time offer",
	"paypal", "venmo", "cash app", "cashapp", "zelle", "bitcoin",
	"visit our store", "lowest price", "best price",
}

// Draft is a parsed SEND before any check.
type Draft struct {
	To    string
	At    string
	Title string
	Body  string
}

// IsSend reports whether the first word of text is SEND or POST.
func IsSend(text string) bool {
	first := firstWord(text)
	return first == "SEND" || first == "POST"
}

func firstWord(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToUpper(fields[0])
}

// ParseSend reads SEND [CAT] [@ AREA] TITLE, then body lines up to a line
// that is a single period. The period line is optional when the whole
// post is one message. Text after the period line is ignored.
func ParseSend(text string) (Draft, bool) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	head, rest, _ := strings.Cut(text, "\n")
	fields := strings.Fields(head)
	if len(fields) < 2 {
		return Draft{}, false
	}
	switch strings.ToUpper(fields[0]) {
	case "SEND", "POST":
	default:
		return Draft{}, false
	}
	fields = fields[1:]
	var d Draft
	at := -1
	for i, f := range fields {
		if strings.HasPrefix(f, "@") {
			at = i
			break
		}
	}
	if at >= 0 {
		if at > 1 {
			return Draft{}, false
		}
		if at == 1 {
			d.To = strings.ToUpper(fields[0])
		}
		area := strings.TrimPrefix(fields[at], "@")
		next := at + 1
		if area == "" {
			if next >= len(fields) {
				return Draft{}, false
			}
			area = fields[next]
			next++
		}
		d.At = strings.ToUpper(area)
		fields = fields[next:]
	}
	d.Title = strings.TrimSpace(strings.Join(fields, " "))
	if d.Title == "" {
		return Draft{}, false
	}
	var body []string
	for _, line := range strings.Split(rest, "\n") {
		if strings.TrimSpace(line) == "." {
			break
		}
		body = append(body, strings.TrimRight(line, " \t"))
	}
	d.Body = strings.Trim(strings.Join(body, "\n"), "\n")
	return d, true
}

// Ended reports whether a compose buffer has its closing period line.
func Ended(text string) bool {
	text = strings.ReplaceAll(text, "\r", "\n")
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "." {
			return true
		}
	}
	return false
}

// Attribution is the line Crossbeam puts first in a relayed post.
func Attribution(network, call, address, station string, verified bool) string {
	un := ""
	if !verified {
		un = ", unverified"
	}
	return fmt.Sprintf("Posted via %s by %s (id %s)%s. Relayed by %s.", netLabel(network), call, shortID(address), un, station)
}

// CanPost is the pin check before a post is read. reply is the refusal,
// or empty when who may post; silent is true for a blocked sender.
func (s *Service) CanPost(ctx context.Context, who Who) (reply string, silent bool) {
	acc, err := s.Check(ctx, who)
	if err != nil {
		return "The station could not check that right now. Try again later.", false
	}
	if acc.Blocked {
		return "", true
	}
	if acc.Conflict {
		return "This MeshCore key does not match the one pinned to that prefix. Posting is refused.", false
	}
	if acc.Pin == nil {
		return "Send CALL and your callsign, such as CALL N0CALL, before posting.", false
	}
	if acc.Pin.State == store.PinPending {
		return fmt.Sprintf("%s is not proven yet. Connect to %s over packet radio and send PIN to get a code.", acc.Pin.Callsign, s.stationCall(ctx)), false
	}
	if n, err := strconv.Atoi(s.setting(ctx, settings.KeyRelayDaily)); err == nil && n == 0 {
		return "Posting through this station is turned off.", false
	}
	return "", false
}

type relayPolicy struct {
	daily   int
	body    int
	toAllow []string
	atAllow []string
	banned  []string
	review  bool
	defTo   string
	defAt   string
	station string
}

func (s *Service) policy(ctx context.Context) (relayPolicy, error) {
	current, err := s.st.Settings(ctx)
	if err != nil {
		return relayPolicy{}, err
	}
	var p relayPolicy
	p.daily = atoiOr(current[settings.KeyRelayDaily], 3)
	p.body = atoiOr(current[settings.KeyRelayBody], 4096)
	p.toAllow = strings.Fields(current[settings.KeyRelayToAllow])
	p.atAllow = strings.Fields(current[settings.KeyRelayAtAllow])
	p.banned = strings.Fields(current[settings.KeyRelayBannedWords])
	p.review = current[settings.KeyRelayReview] == "true"
	p.defTo = strings.ToUpper(strings.TrimSpace(current[settings.KeyBulletinTo]))
	p.defAt = strings.ToUpper(strings.TrimSpace(current[settings.KeyBulletinAt]))
	if p.defTo == "" {
		p.defTo = "ALL"
	}
	if p.defAt == "" {
		p.defAt = "WW"
	}
	p.station = s.stationCall(ctx)
	return p, nil
}

func atoiOr(text string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return def
	}
	return n
}

func (p relayPolicy) toOK(to string) bool {
	if !fbb.ValidTo(to) {
		return false
	}
	if len(p.toAllow) == 0 {
		return true
	}
	return contains(p.toAllow, to)
}

func (p relayPolicy) atOK(at string) bool {
	if !fbb.ValidAt(at) {
		return false
	}
	if len(p.atAllow) == 0 {
		return !wideAreas[at]
	}
	return contains(p.atAllow, at)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// screen is the best-effort content filter. It returns the refusal.
func screen(title, body string, banned []string) string {
	text := title + "\n" + body
	if _, err := (article.Article{Title: title, Author: "N0CALL", Created: time.Unix(0, 0), Body: body}).Canonical(); err != nil {
		return "The post has to be plain text with no control characters."
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "begin pgp") || strings.Contains(lower, "-----begin") || ai.Encoded(text) {
		return "The post looks encoded or encrypted, which is not allowed on amateur radio."
	}
	if ai.Obscene(text, banned) {
		return "The post has a word this station does not relay."
	}
	for _, phrase := range business {
		if containsWords(lower, phrase) {
			return "The post looks like business or advertising, which is not allowed on amateur radio."
		}
	}
	if priceLike(text) {
		return "The post looks like business or advertising, which is not allowed on amateur radio."
	}
	return ""
}

// containsWords matches phrase at word boundaries in lower-case text.
func containsWords(lower, phrase string) bool {
	for i := 0; ; {
		j := strings.Index(lower[i:], phrase)
		if j < 0 {
			return false
		}
		start := i + j
		end := start + len(phrase)
		if (start == 0 || !wordByte(lower[start-1])) && (end == len(lower) || !wordByte(lower[end])) {
			return true
		}
		i = start + 1
	}
}

func wordByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

// priceLike finds a dollar sign followed by a digit.
func priceLike(text string) bool {
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '$' && text[i+1] >= '0' && text[i+1] <= '9' {
			return true
		}
	}
	return false
}

// Relay handles a complete SEND or POST. It runs every check, then stores
// the post under the station callsign, or holds it for review. The reply
// goes back only on the sender's own connection.
func (s *Service) Relay(ctx context.Context, who Who, text string) string {
	if reply, silent := s.CanPost(ctx, who); silent {
		return ""
	} else if reply != "" {
		s.refuse(ctx, who, "", reply)
		return reply
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, err := s.Check(ctx, who)
	if err != nil || !acc.Ready() {
		return "The station could not check that right now. Try again later."
	}
	call := acc.Pin.Callsign
	d, ok := ParseSend(text)
	if !ok || strings.TrimSpace(d.Body) == "" {
		s.refuse(ctx, who, call, "no title or no text")
		return SendHelp
	}
	p, err := s.policy(ctx)
	if err != nil {
		return "The station could not read its settings right now."
	}
	if p.station == "this station" {
		return "This station has no callsign saved, so it cannot relay posts."
	}
	if n := utf8.RuneCountInString(d.Title); n > fbb.MaxSubjectRunes {
		s.refuse(ctx, who, call, "title too long")
		return fmt.Sprintf("The title is %d characters. Keep it to %d.", n, fbb.MaxSubjectRunes)
	}
	if d.To == "" {
		d.To = p.defTo
		if !p.toOK(d.To) {
			s.refuse(ctx, who, call, "default category not allowed")
			return "Put an allowed category before @, such as SEND " + firstOr(p.toAllow, "ALL") + " @ AREA Title."
		}
	} else if !p.toOK(d.To) {
		s.refuse(ctx, who, call, "category "+d.To+" not allowed")
		return fmt.Sprintf("The category %s is not allowed here.%s", d.To, allowedList(p.toAllow))
	}
	if d.At == "" {
		d.At = p.defAt
		if !p.atOK(d.At) {
			s.refuse(ctx, who, call, "default distribution not allowed")
			return "Choose an area with @, such as SEND ALL @ " + firstOr(p.atAllow, "TX") + " Title. WW and USA are not allowed here unless the sysop allows them."
		}
	} else if !p.atOK(d.At) {
		s.refuse(ctx, who, call, "distribution "+d.At+" not allowed")
		return fmt.Sprintf("The area %s is not allowed here.%s", d.At, allowedList(p.atAllow))
	}
	if len(d.Body) > p.body {
		s.refuse(ctx, who, call, "body too long")
		return fmt.Sprintf("The text is %d bytes. Keep it to %d.", len(d.Body), p.body)
	}
	if why := screen(d.Title, d.Body, p.banned); why != "" {
		s.refuse(ctx, who, call, "filter: "+why)
		return why
	}
	now := s.now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	n, err := s.st.CountRelaysSince(ctx, who.Network, who.Address, day, day.AddDate(0, 0, 1))
	if err != nil {
		return "The station could not check that right now. Try again later."
	}
	if n >= p.daily {
		s.refuse(ctx, who, call, "daily limit")
		return fmt.Sprintf("You have posted %d today, the limit at this station. Try again tomorrow.", n)
	}
	attrib := Attribution(who.Network, call, who.Address, p.station, acc.Pin.FCC == FCCActive)
	post, err := s.st.AddRelay(ctx, store.RelayPost{
		Network: who.Network, Address: who.Address, Callsign: call,
		Title: d.Title, To: d.To, At: d.At, Body: d.Body, Attrib: attrib, CreatedAt: now,
	}, !p.review)
	if err != nil {
		s.refuse(ctx, who, call, "store: "+err.Error())
		return "The station could not store that post. It may be too long."
	}
	if post.State == store.RelayPendingReview {
		s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecRelayHeld, Via: who.Network, RelayID: post.ID})
		s.notify(fmt.Sprintf("relayed post %d from %s on %s is waiting for review", post.ID, call, netLabel(who.Network)))
		return fmt.Sprintf("Thanks. Post %d is waiting for the sysop. If approved it goes out as %s with your callsign in the first line.", post.ID, p.station)
	}
	s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecRelayed, Via: who.Network, RelayID: post.ID,
		Detail: fmt.Sprintf("article %d %s @ %s", post.ArticleRow, d.To, d.At)})
	return fmt.Sprintf("Thanks. Bulletin %d is stored and goes out as %s with the next forward, %s @ %s.", post.ArticleRow, p.station, d.To, d.At)
}

func (s *Service) refuse(ctx context.Context, who Who, call, detail string) {
	s.audit(ctx, store.Audit{Callsign: call, Network: who.Network, Address: who.Address, Decision: DecRelayRejected, Via: who.Network, Detail: clip(detail, 160)})
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func firstOr(list []string, def string) string {
	if len(list) > 0 {
		return list[0]
	}
	return def
}

func allowedList(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return " Allowed: " + strings.Join(list, " ") + "."
}
