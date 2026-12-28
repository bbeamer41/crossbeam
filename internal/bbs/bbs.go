// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

// Package bbs is the station prompt shared by the packet session and a
// MeshCore direct message. LIST and READ use the article store. The
// reply uses CR line endings, the same as the packet prompt.
package bbs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/store"
)

const helpText = "Commands:\r" +
	"?        This list\r" +
	"LIST     List bulletins\r" +
	"READ n   Read one bulletin\r" +
	"SP c m   Send a personal message\r" +
	"LM       List your mail\r" +
	"RM n     Read one message\r" +
	"KM n     Delete one message\r" +
	"HEARD    List stations heard\r" +
	"BYE      Disconnect\r"

const aiHelp = "AI       Chat with the AI assistant\r"

// relayHelp is listed for MeshCore and Reticulum users. Those commands
// are run by internal/identity, not here.
const relayHelp = "CALL c   Pin your callsign to this identity\r" +
	"SEND     Post a bulletin, relayed by this station\r" +
	"PIN code Finish the RF check, when it is on\r"

// Options are the station prompt features that change per session.
type Options struct {
	// AI lists the AI command in the help.
	AI bool
	// Relay lists CALL, SEND, and PIN, for a MeshCore or Reticulum user.
	// The packet prompt leaves it off.
	Relay bool
	// Caller is the station that typed the line. Personal mail is sent,
	// listed, read, and deleted as that callsign.
	Caller string
}

// Greeting is the line a connecting station sees before the prompt.
// Unread personal mail adds "You have N messages."
func Greeting(station string, unread int) string {
	text := "Crossbeam " + station + "\r"
	if unread > 0 {
		text += fmt.Sprintf("You have %d messages.\r", unread)
	}
	return text
}

// Command runs one prompt line. bye is true after BYE, QUIT, or EXIT.
// The reply, including the next prompt, is written to w. A write error
// is returned. A missing store or a database failure is a short sentence
// with no path and no database text.
func Command(ctx context.Context, st *store.Store, name, line string, w io.Writer) (bool, error) {
	return CommandWith(ctx, st, name, line, w, Options{})
}

// CommandWith is Command with session options. The AI command itself is
// run by the session, because chat mode reads more lines.
func CommandWith(ctx context.Context, st *store.Store, name, line string, w io.Writer, opt Options) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if name == "" {
		name = "BBS"
	}
	prompt := name + ">\r"
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false, writeAll(w, prompt)
	}
	switch strings.ToUpper(fields[0]) {
	case "?", "HELP":
		if len(fields) != 1 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		help := strings.TrimSuffix(helpText, "BYE      Disconnect\r")
		if opt.Relay {
			help += relayHelp
		}
		if opt.AI {
			help += aiHelp
		}
		help += "BYE      Disconnect\r"
		return false, writeAll(w, help+prompt)
	case "BYE", "QUIT", "EXIT":
		if len(fields) != 1 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		return true, writeAll(w, "Bye\r")
	case "LIST", "L":
		if len(fields) != 1 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		return false, writeAll(w, list(ctx, st)+prompt)
	case "READ", "R":
		if len(fields) != 2 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		return false, writeAll(w, read(ctx, st, fields[1])+prompt)
	case "SP":
		return false, writeAll(w, sendMail(ctx, st, opt.Caller, line)+prompt)
	case "LM":
		if len(fields) != 1 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		return false, writeAll(w, listMail(ctx, st, opt.Caller)+prompt)
	case "RM":
		if len(fields) != 2 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		return false, writeAll(w, readMail(ctx, st, opt.Caller, fields[1])+prompt)
	case "KM":
		if len(fields) != 2 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		return false, writeAll(w, killMail(ctx, st, opt.Caller, fields[1])+prompt)
	case "HEARD":
		if len(fields) != 1 {
			return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
		}
		return false, writeAll(w, heard(ctx, st)+prompt)
	default:
		return false, writeAll(w, "Unknown command. Send ? for help.\r"+prompt)
	}
}

func list(ctx context.Context, st *store.Store) string {
	if st == nil {
		return "The bulletin list is not available.\r"
	}
	rows, err := st.ListArticles(ctx)
	if err != nil {
		return "The bulletin list is not available.\r"
	}
	if len(rows) == 0 {
		return "No bulletins.\r"
	}
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "%d  %s  %s  %s", row.RowID, row.Article.Created.UTC().Format("02-Jan"), row.Article.Author, row.Article.Title)
		if row.Article.ID != "" {
			fmt.Fprintf(&b, "  %s", row.Article.ID)
		}
		b.WriteString("\r")
	}
	return b.String()
}

func read(ctx context.Context, st *store.Store, number string) string {
	rowID, err := strconv.ParseInt(number, 10, 64)
	if err != nil || rowID <= 0 || st == nil {
		return "The bulletin is not there.\r"
	}
	saved, err := st.Article(ctx, rowID)
	if errors.Is(err, store.ErrNotFound) {
		return "The bulletin is not there.\r"
	}
	if err != nil {
		return "The bulletin list is not available.\r"
	}
	text, err := saved.Article.RenderPacket()
	if err != nil {
		return "The bulletin could not be read.\r"
	}
	return strings.ReplaceAll(text, "\n", "\r")
}

func writeAll(w io.Writer, text string) error {
	_, err := io.WriteString(w, text)
	return err
}

func canonicalCall(call string) string {
	addr, err := ax25.Parse(call)
	if err != nil {
		return strings.ToUpper(strings.TrimSpace(call))
	}
	return addr.String()
}

func caller(call string) (string, string) {
	if strings.TrimSpace(call) == "" {
		return "", "This session has no callsign.\r"
	}
	return call, ""
}

func sendMail(ctx context.Context, st *store.Store, from, line string) string {
	who, msg := caller(from)
	if msg != "" {
		return msg
	}
	if st == nil {
		return "The message could not be stored.\r"
	}
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return "Unknown command. Send ? for help.\r"
	}
	body := mailBody(line)
	if _, err := st.AddMail(ctx, who, fields[1], body, time.Now()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "The message is not there.\r"
		}
		text := err.Error()
		if strings.Contains(text, "callsign") || text == "the message is empty" || text == "the message is not valid" {
			return text + "\r"
		}
		return "The message could not be stored.\r"
	}
	return "Message stored.\r"
}

func mailBody(line string) string {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return ""
	}
	rest := strings.TrimSpace(line)
	rest = rest[len(fields[0]):]
	rest = strings.TrimSpace(rest)
	if len(rest) < len(fields[1]) {
		return ""
	}
	rest = rest[len(fields[1]):]
	return strings.TrimSpace(rest)
}

func listMail(ctx context.Context, st *store.Store, call string) string {
	who, msg := caller(call)
	if msg != "" {
		return msg
	}
	if st == nil {
		return "The mail list is not available.\r"
	}
	who = canonicalCall(who)
	rows, err := st.ListMail(ctx, who)
	if err != nil {
		return "The mail list is not available.\r"
	}
	if len(rows) == 0 {
		return "No mail.\r"
	}
	var b strings.Builder
	for _, row := range rows {
		other := row.To
		way := "to"
		if row.To == who {
			other = row.From
			way = "from"
		}
		fmt.Fprintf(&b, "%d  %s  %s %s  %s\r", row.ID, row.Created.UTC().Format("02-Jan"), way, other, row.Body)
	}
	return b.String()
}

func readMail(ctx context.Context, st *store.Store, call, number string) string {
	who, msg := caller(call)
	if msg != "" {
		return msg
	}
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil || id <= 0 || st == nil {
		return "The message is not there.\r"
	}
	item, err := st.ReadMail(ctx, id, who)
	if errors.Is(err, store.ErrNotFound) {
		return "The message is not there.\r"
	}
	if err != nil {
		return "The mail list is not available.\r"
	}
	return fmt.Sprintf("From: %s\rTo: %s\r\r%s\r", item.From, item.To, item.Body)
}

func killMail(ctx context.Context, st *store.Store, call, number string) string {
	who, msg := caller(call)
	if msg != "" {
		return msg
	}
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil || id <= 0 || st == nil {
		return "The message is not there.\r"
	}
	if err := st.DeleteMail(ctx, id, who); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "The message is not there.\r"
		}
		return "The message could not be deleted.\r"
	}
	return "Message deleted.\r"
}

func heard(ctx context.Context, st *store.Store) string {
	if st == nil {
		return "No stations heard.\r"
	}
	rows, err := st.ListHeard(ctx, time.Now())
	if err != nil {
		return "No stations heard.\r"
	}
	if len(rows) == 0 {
		return "No stations heard.\r"
	}
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "%s  %s\r", row.Call, row.At.UTC().Format("02-Jan 15:04"))
	}
	return b.String()
}
