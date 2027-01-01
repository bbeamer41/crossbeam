// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bbeamer41/crossbeam/internal/ax25"
)

// Mail is one personal message. It is not an article, so the bulletin
// list, NomadNet, MeshCore, and bulletin send do not see it.
type Mail struct {
	ID      int64
	From    string
	To      string
	Body    string
	Created time.Time
	Read    bool
}

// Heard is one station heard on the radio. Only the callsign and the
// time are kept.
type Heard struct {
	Call string
	At   time.Time
}

const (
	// HeardKeep is the most stations the heard list holds.
	HeardKeep = 40
	// HeardFor is how long a heard station stays on the list.
	HeardFor    = 24 * time.Hour
	mailBodyMax = 200
)

func (s *Store) upgradeV3(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
CREATE TABLE mail (
  id INTEGER PRIMARY KEY,
  from_call TEXT NOT NULL,
  to_call TEXT NOT NULL,
  body TEXT NOT NULL,
  created TEXT NOT NULL,
  read_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE heard (
  callsign TEXT PRIMARY KEY,
  heard_at TEXT NOT NULL
);
UPDATE schema_meta SET version = 3;
`)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// AddMail stores one personal message. from and to must be callsigns.
// The body is one line.
func (s *Store) AddMail(ctx context.Context, from, to, body string, now time.Time) (Mail, error) {
	fromAddr, err := ax25.Parse(from)
	if err != nil {
		return Mail{}, err
	}
	toAddr, err := ax25.Parse(to)
	if err != nil {
		return Mail{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return Mail{}, errors.New("the message is empty")
	}
	if !utf8.ValidString(body) || utf8.RuneCountInString(body) > mailBodyMax || strings.ContainsAny(body, "\r\n\x00") {
		return Mail{}, errors.New("the message is not valid")
	}
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC().Truncate(time.Second)
	res, err := s.db.ExecContext(ctx, `
INSERT INTO mail (from_call, to_call, body, created, read_at)
VALUES (?, ?, ?, ?, '')`, fromAddr.String(), toAddr.String(), body, stamp(now))
	if err != nil {
		return Mail{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Mail{}, err
	}
	return Mail{ID: id, From: fromAddr.String(), To: toAddr.String(), Body: body, Created: now}, nil
}

// ListMail returns mail to or from call, newest id last. An empty call
// returns every message, for the sysop.
func (s *Store) ListMail(ctx context.Context, call string) ([]Mail, error) {
	q := `SELECT id, from_call, to_call, body, created, read_at FROM mail`
	var args []any
	if strings.TrimSpace(call) != "" {
		addr, err := ax25.Parse(call)
		if err != nil {
			return nil, err
		}
		q += ` WHERE from_call = ? OR to_call = ?`
		args = append(args, addr.String(), addr.String())
	}
	q += ` ORDER BY id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Mail
	for rows.Next() {
		item, err := scanMail(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ReadMail returns one message the callsign sent or received. When the
// callsign is the recipient, the message is marked read.
func (s *Store) ReadMail(ctx context.Context, id int64, call string) (Mail, error) {
	addr, err := ax25.Parse(call)
	if err != nil {
		return Mail{}, err
	}
	item, err := s.mailByID(ctx, id)
	if err != nil {
		return Mail{}, err
	}
	who := addr.String()
	if item.From != who && item.To != who {
		return Mail{}, ErrNotFound
	}
	if item.To == who && !item.Read {
		now := time.Now().UTC().Truncate(time.Second)
		if _, err := s.db.ExecContext(ctx, `UPDATE mail SET read_at = ? WHERE id = ? AND read_at = ''`, stamp(now), id); err != nil {
			return Mail{}, err
		}
		item.Read = true
	}
	return item, nil
}

// DeleteMail removes one message the callsign sent or received.
func (s *Store) DeleteMail(ctx context.Context, id int64, call string) error {
	addr, err := ax25.Parse(call)
	if err != nil {
		return err
	}
	item, err := s.mailByID(ctx, id)
	if err != nil {
		return err
	}
	who := addr.String()
	if item.From != who && item.To != who {
		return ErrNotFound
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM mail WHERE id = ?`, id)
	return err
}

// UnreadMail counts messages to call that have not been read.
func (s *Store) UnreadMail(ctx context.Context, call string) (int, error) {
	addr, err := ax25.Parse(call)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail WHERE to_call = ? AND read_at = ''`, addr.String()).Scan(&n)
	return n, err
}

func (s *Store) mailByID(ctx context.Context, id int64) (Mail, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, from_call, to_call, body, created, read_at FROM mail WHERE id = ?`, id)
	item, err := scanMail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Mail{}, ErrNotFound
	}
	return item, err
}

type mailRow interface {
	Scan(dest ...any) error
}

func scanMail(row mailRow) (Mail, error) {
	var item Mail
	var created, readAt string
	if err := row.Scan(&item.ID, &item.From, &item.To, &item.Body, &created, &readAt); err != nil {
		return Mail{}, err
	}
	item.Created = unstamp(created)
	item.Read = readAt != ""
	return item, nil
}

// NoteHeard records one callsign heard on the radio at at.
func (s *Store) NoteHeard(ctx context.Context, call string, at time.Time) error {
	addr, err := ax25.Parse(call)
	if err != nil {
		return err
	}
	if at.IsZero() {
		at = time.Now()
	}
	at = at.UTC().Truncate(time.Second)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO heard (callsign, heard_at) VALUES (?, ?)
ON CONFLICT(callsign) DO UPDATE SET heard_at = excluded.heard_at`, addr.String(), stamp(at))
	if err != nil {
		return err
	}
	return s.pruneHeard(ctx, at)
}

// ListHeard returns the stations still inside the one-day window, newest
// first, at most HeardKeep.
func (s *Store) ListHeard(ctx context.Context, now time.Time) ([]Heard, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT callsign, heard_at FROM heard`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Heard
	for rows.Next() {
		var item Heard
		var at string
		if err := rows.Scan(&item.Call, &at); err != nil {
			return nil, err
		}
		item.At = unstamp(at)
		all = append(all, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return KeepHeard(all, now), nil
}

func (s *Store) pruneHeard(ctx context.Context, now time.Time) error {
	rows, err := s.db.QueryContext(ctx, `SELECT callsign, heard_at FROM heard`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var all []Heard
	for rows.Next() {
		var item Heard
		var at string
		if err := rows.Scan(&item.Call, &at); err != nil {
			return err
		}
		item.At = unstamp(at)
		all = append(all, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	keep := KeepHeard(all, now)
	held := map[string]bool{}
	for _, item := range keep {
		held[item.Call] = true
	}
	for _, item := range all {
		if held[item.Call] {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `DELETE FROM heard WHERE callsign = ?`, item.Call); err != nil {
			return err
		}
	}
	return nil
}

// KeepHeard drops stations older than a day and keeps the newest HeardKeep.
func KeepHeard(items []Heard, now time.Time) []Heard {
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.Add(-HeardFor)
	fresh := make([]Heard, 0, len(items))
	for _, item := range items {
		if item.Call == "" || item.At.Before(cutoff) {
			continue
		}
		fresh = append(fresh, item)
	}
	for i := 1; i < len(fresh); i++ {
		item := fresh[i]
		j := i
		for j > 0 && heardBefore(fresh[j-1], item) {
			fresh[j] = fresh[j-1]
			j--
		}
		fresh[j] = item
	}
	if len(fresh) > HeardKeep {
		fresh = fresh[:HeardKeep]
	}
	return fresh
}

func heardBefore(a, b Heard) bool {
	if a.At.Equal(b.At) {
		return a.Call > b.Call
	}
	return a.At.Before(b.At)
}

// OlderThan returns bulletins whose Created time is more than days old.
// days below 1 returns nothing. Personal mail is not in this list.
func OlderThan(rows []SavedArticle, now time.Time, days int) []SavedArticle {
	if days < 1 {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	var out []SavedArticle
	for _, row := range rows {
		if row.Article.Created.Before(cutoff) {
			out = append(out, row)
		}
	}
	return out
}
