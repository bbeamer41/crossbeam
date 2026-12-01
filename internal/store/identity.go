// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bbeamer41/crossbeam/internal/article"
	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/fbb"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

// Identity and relay rows for MeshCore and Reticulum users. The rules
// live in internal/identity. This file only reads and writes rows.

// Pin states.
const (
	PinPinned   = "pinned"
	PinVerified = "verified"
	PinPending  = "pending_challenge"
)

// Relay post states.
const (
	RelayPendingReview = "pending_review"
	RelayQueued        = "queued"
	RelayForwarded     = "forwarded"
	RelayRejected      = "rejected"
	RelayKilled        = "killed"
)

// auditKeep is how many audit rows are kept. Older rows are dropped.
const auditKeep = 5000

// ErrPinTaken means the callsign or the identity is already pinned on
// that network.
var ErrPinTaken = errors.New("that callsign or identity is already pinned on this network")

// ErrRelayNotFound means the relayed post does not exist.
var ErrRelayNotFound = errors.New("relayed post not found")

// ErrRelayState means the relayed post is not in a state that allows the
// change.
var ErrRelayState = errors.New("relayed post cannot be changed in its current state")

// ErrRelayAuthor means a relayed article was not authored by the station.
var ErrRelayAuthor = errors.New("a relayed bulletin must use the station callsign as author")

// Pin ties one callsign to one identity on one network.
type Pin struct {
	ID         int64
	Callsign   string
	Network    string
	Address    string
	FullKey    string
	State      string
	FCC        string
	PinnedAt   time.Time
	VerifiedAt time.Time
	Note       string
}

// Block refuses a callsign, an identity, or both.
type Block struct {
	ID        int64
	Callsign  string
	Network   string
	Address   string
	CreatedAt time.Time
	Reason    string
}

// Grace is a legacy approved AI sender that has not sent CALL yet.
type Grace struct {
	Network      string
	Address      string
	ExpiresAt    time.Time
	LastReminded time.Time
	RemindsOn    string
	Reminds      int
}

// Challenge is one inbound RF challenge code.
type Challenge struct {
	Callsign  string
	Network   string
	Address   string
	Code      string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// RelayPost is one bulletin a pinned MeshCore or Reticulum user sent.
type RelayPost struct {
	ID          int64
	Network     string
	Address     string
	Callsign    string
	Title       string
	To          string
	At          string
	Body        string
	Attrib      string
	State       string
	ArticleRow  int64
	CreatedAt   time.Time
	ForwardedAt time.Time
	Detail      string
}

// Audit is one identity or relay decision.
type Audit struct {
	ID       int64
	At       time.Time
	Callsign string
	Network  string
	Address  string
	Decision string
	Via      string
	RelayID  int64
	Detail   string
}

func (s *Store) upgradeV2(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
CREATE TABLE identity_pins (
  id INTEGER PRIMARY KEY,
  callsign TEXT NOT NULL,
  network TEXT NOT NULL,
  address TEXT NOT NULL,
  full_key TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  fcc TEXT NOT NULL DEFAULT '',
  pinned_at TEXT NOT NULL,
  verified_at TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX identity_pins_address ON identity_pins (network, address);
CREATE UNIQUE INDEX identity_pins_callsign ON identity_pins (network, callsign);
CREATE TABLE identity_blocks (
  id INTEGER PRIMARY KEY,
  callsign TEXT NOT NULL DEFAULT '',
  network TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT ''
);
CREATE TABLE identity_challenges (
  id INTEGER PRIMARY KEY,
  callsign TEXT NOT NULL,
  network TEXT NOT NULL,
  address TEXT NOT NULL,
  code TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE identity_grace (
  network TEXT NOT NULL,
  address TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  last_reminded TEXT NOT NULL DEFAULT '',
  reminds_on TEXT NOT NULL DEFAULT '',
  reminds INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (network, address)
);
CREATE TABLE relay_posts (
  id INTEGER PRIMARY KEY,
  network TEXT NOT NULL,
  address TEXT NOT NULL,
  callsign TEXT NOT NULL,
  title TEXT NOT NULL,
  to_addr TEXT NOT NULL,
  at_addr TEXT NOT NULL,
  body TEXT NOT NULL,
  attrib TEXT NOT NULL,
  state TEXT NOT NULL,
  article_row_id INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  forwarded_at TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX relay_posts_sender ON relay_posts (network, address, created_at);
CREATE TABLE identity_audit (
  id INTEGER PRIMARY KEY,
  at TEXT NOT NULL,
  callsign TEXT NOT NULL DEFAULT '',
  network TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  decision TEXT NOT NULL,
  via TEXT NOT NULL DEFAULT '',
  relay_id INTEGER NOT NULL DEFAULT 0,
  detail TEXT NOT NULL DEFAULT ''
);
CREATE TABLE identity_imports (
  name TEXT PRIMARY KEY,
  at TEXT NOT NULL
);
ALTER TABLE articles ADD COLUMN bulletin_to TEXT NOT NULL DEFAULT '';
ALTER TABLE articles ADD COLUMN bulletin_at TEXT NOT NULL DEFAULT '';
ALTER TABLE articles ADD COLUMN forwarded_at TEXT NOT NULL DEFAULT '';
UPDATE schema_meta SET version = 2;
`)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func unstamp(text string) time.Time {
	if text == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}
	}
	return t
}

func routeOf(to, at string) (string, string, error) {
	to = strings.ToUpper(strings.TrimSpace(to))
	at = strings.ToUpper(strings.TrimSpace(at))
	if to != "" && !fbb.ValidTo(to) {
		return "", "", fmt.Errorf("bulletin category is not valid")
	}
	if at != "" && !fbb.ValidAt(at) {
		return "", "", fmt.Errorf("bulletin distribution is not valid")
	}
	return to, at, nil
}

// --- pins ---

const pinCols = `id, callsign, network, address, full_key, state, fcc, pinned_at, verified_at, note`

func scanPin(row interface{ Scan(...any) error }) (Pin, error) {
	var p Pin
	var pinned, verified string
	err := row.Scan(&p.ID, &p.Callsign, &p.Network, &p.Address, &p.FullKey, &p.State, &p.FCC, &pinned, &verified, &p.Note)
	p.PinnedAt = unstamp(pinned)
	p.VerifiedAt = unstamp(verified)
	return p, err
}

// PinByAddress returns the pin for one identity on one network.
func (s *Store) PinByAddress(ctx context.Context, network, address string) (Pin, bool, error) {
	p, err := scanPin(s.db.QueryRowContext(ctx, `SELECT `+pinCols+` FROM identity_pins WHERE network = ? AND address = ?`, network, address))
	if errors.Is(err, sql.ErrNoRows) {
		return Pin{}, false, nil
	}
	return p, err == nil, err
}

// PinByCall returns the pin for one callsign on one network.
func (s *Store) PinByCall(ctx context.Context, network, callsign string) (Pin, bool, error) {
	p, err := scanPin(s.db.QueryRowContext(ctx, `SELECT `+pinCols+` FROM identity_pins WHERE network = ? AND callsign = ?`, network, callsign))
	if errors.Is(err, sql.ErrNoRows) {
		return Pin{}, false, nil
	}
	return p, err == nil, err
}

// Pins lists every pin, newest first.
func (s *Store) Pins(ctx context.Context) ([]Pin, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+pinCols+` FROM identity_pins ORDER BY pinned_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pin
	for rows.Next() {
		p, err := scanPin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddPin writes a new pin. A callsign or identity already pinned on that
// network is ErrPinTaken.
func (s *Store) AddPin(ctx context.Context, p Pin) (Pin, error) {
	if p.PinnedAt.IsZero() {
		p.PinnedAt = time.Now()
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO identity_pins (callsign, network, address, full_key, state, fcc, pinned_at, verified_at, note)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
`, p.Callsign, p.Network, p.Address, p.FullKey, p.State, p.FCC, stamp(p.PinnedAt), stamp(p.VerifiedAt), p.Note)
	if err != nil {
		if isUnique(err) {
			return Pin{}, ErrPinTaken
		}
		return Pin{}, err
	}
	p.ID, err = res.LastInsertId()
	s.tighten()
	return p, err
}

// UpdatePin rewrites the state, full key, FCC tag, and verified time.
func (s *Store) UpdatePin(ctx context.Context, p Pin) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE identity_pins SET full_key = ?, state = ?, fcc = ?, verified_at = ?, note = ? WHERE id = ?
`, p.FullKey, p.State, p.FCC, stamp(p.VerifiedAt), p.Note, p.ID)
	return err
}

// DeletePinsByCall removes every pin for callsign. It returns the removed
// pins.
func (s *Store) DeletePinsByCall(ctx context.Context, callsign string) ([]Pin, error) {
	return s.deletePins(ctx, `callsign = ?`, callsign)
}

// DeletePinByAddress removes the pin for one identity.
func (s *Store) DeletePinByAddress(ctx context.Context, network, address string) ([]Pin, error) {
	return s.deletePins(ctx, `network = ? AND address = ?`, network, address)
}

func (s *Store) deletePins(ctx context.Context, where string, args ...any) ([]Pin, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT `+pinCols+` FROM identity_pins WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []Pin
	for rows.Next() {
		p, err := scanPin(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	if _, err := tx.ExecContext(ctx, `DELETE FROM identity_pins WHERE `+where, args...); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.tighten()
	return out, nil
}

// --- blocks ---

// AddBlock stores a block. An identical block is not stored twice.
func (s *Store) AddBlock(ctx context.Context, b Block) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now()
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM identity_blocks WHERE callsign = ? AND network = ? AND address = ?`, b.Callsign, b.Network, b.Address).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO identity_blocks (callsign, network, address, created_at, reason) VALUES (?, ?, ?, ?, ?)`,
		b.Callsign, b.Network, b.Address, stamp(b.CreatedAt), b.Reason)
	s.tighten()
	return err
}

// RemoveBlock removes blocks that match a callsign, or an identity. It
// returns how many were removed.
func (s *Store) RemoveBlock(ctx context.Context, callsign, network, address string) (int64, error) {
	var res sql.Result
	var err error
	if callsign != "" {
		res, err = s.db.ExecContext(ctx, `DELETE FROM identity_blocks WHERE callsign = ? AND network = '' AND address = ''`, callsign)
	} else {
		res, err = s.db.ExecContext(ctx, `DELETE FROM identity_blocks WHERE callsign = '' AND network = ? AND address = ?`, network, address)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Blocks lists every block, newest first.
func (s *Store) Blocks(ctx context.Context) ([]Block, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, callsign, network, address, created_at, reason FROM identity_blocks ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Block
	for rows.Next() {
		var b Block
		var at string
		if err := rows.Scan(&b.ID, &b.Callsign, &b.Network, &b.Address, &at, &b.Reason); err != nil {
			return nil, err
		}
		b.CreatedAt = unstamp(at)
		out = append(out, b)
	}
	return out, rows.Err()
}

// IsBlocked reports whether the callsign or the identity is blocked. An
// empty callsign or an empty identity is not matched.
func (s *Store) IsBlocked(ctx context.Context, callsign, network, address string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM identity_blocks
WHERE (callsign != '' AND callsign = ?)
   OR (network != '' AND network = ? AND address = ?)
`, callsign, network, address).Scan(&n)
	return n > 0, err
}

// --- challenges ---

// PutChallenge replaces any open challenge for that identity.
func (s *Store) PutChallenge(ctx context.Context, c Challenge) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM identity_challenges WHERE network = ? AND address = ?`, c.Network, c.Address); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO identity_challenges (callsign, network, address, code, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		c.Callsign, c.Network, c.Address, c.Code, stamp(c.ExpiresAt), stamp(c.CreatedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

// Challenge returns the open challenge for that identity.
func (s *Store) Challenge(ctx context.Context, network, address string) (Challenge, bool, error) {
	var c Challenge
	var exp, created string
	err := s.db.QueryRowContext(ctx, `SELECT callsign, network, address, code, expires_at, created_at FROM identity_challenges WHERE network = ? AND address = ?`, network, address).
		Scan(&c.Callsign, &c.Network, &c.Address, &c.Code, &exp, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Challenge{}, false, nil
	}
	if err != nil {
		return Challenge{}, false, err
	}
	c.ExpiresAt = unstamp(exp)
	c.CreatedAt = unstamp(created)
	return c, true, nil
}

// Challenges lists the open challenges.
func (s *Store) Challenges(ctx context.Context) ([]Challenge, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT callsign, network, address, code, expires_at, created_at FROM identity_challenges ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Challenge
	for rows.Next() {
		var c Challenge
		var exp, created string
		if err := rows.Scan(&c.Callsign, &c.Network, &c.Address, &c.Code, &exp, &created); err != nil {
			return nil, err
		}
		c.ExpiresAt = unstamp(exp)
		c.CreatedAt = unstamp(created)
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteChallenge removes the challenge for that identity.
func (s *Store) DeleteChallenge(ctx context.Context, network, address string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM identity_challenges WHERE network = ? AND address = ?`, network, address)
	return err
}

// --- grace ---

// PutGrace stores a grace row unless one is already there.
func (s *Store) PutGrace(ctx context.Context, g Grace) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO identity_grace (network, address, expires_at) VALUES (?, ?, ?)`,
		g.Network, g.Address, stamp(g.ExpiresAt))
	return err
}

// GraceFor returns the grace row for that identity.
func (s *Store) GraceFor(ctx context.Context, network, address string) (Grace, bool, error) {
	var g Grace
	var exp, last string
	err := s.db.QueryRowContext(ctx, `SELECT network, address, expires_at, last_reminded, reminds_on, reminds FROM identity_grace WHERE network = ? AND address = ?`, network, address).
		Scan(&g.Network, &g.Address, &exp, &last, &g.RemindsOn, &g.Reminds)
	if errors.Is(err, sql.ErrNoRows) {
		return Grace{}, false, nil
	}
	if err != nil {
		return Grace{}, false, err
	}
	g.ExpiresAt = unstamp(exp)
	g.LastReminded = unstamp(last)
	return g, true, nil
}

// GraceRows lists every grace row, soonest expiry first.
func (s *Store) GraceRows(ctx context.Context) ([]Grace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT network, address, expires_at, last_reminded, reminds_on, reminds FROM identity_grace ORDER BY expires_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Grace
	for rows.Next() {
		var g Grace
		var exp, last string
		if err := rows.Scan(&g.Network, &g.Address, &exp, &last, &g.RemindsOn, &g.Reminds); err != nil {
			return nil, err
		}
		g.ExpiresAt = unstamp(exp)
		g.LastReminded = unstamp(last)
		out = append(out, g)
	}
	return out, rows.Err()
}

// NoteGraceReminder records one reminder on day.
func (s *Store) NoteGraceReminder(ctx context.Context, network, address, day string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE identity_grace
SET reminds = CASE WHEN reminds_on = ? THEN reminds + 1 ELSE 1 END,
    reminds_on = ?, last_reminded = ?
WHERE network = ? AND address = ?
`, day, day, stamp(at), network, address)
	return err
}

// DeleteGrace removes the grace row for that identity.
func (s *Store) DeleteGrace(ctx context.Context, network, address string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM identity_grace WHERE network = ? AND address = ?`, network, address)
	return err
}

// --- imports ---

// Imported reports whether a one-time import has run.
func (s *Store) Imported(ctx context.Context, name string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM identity_imports WHERE name = ?`, name).Scan(&n)
	return n > 0, err
}

// MarkImported records that a one-time import has run.
func (s *Store) MarkImported(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO identity_imports (name, at) VALUES (?, ?)`, name, stamp(time.Now()))
	return err
}

// --- audit ---

// AddAudit appends one decision and drops the oldest rows past the cap.
func (s *Store) AddAudit(ctx context.Context, a Audit) error {
	if a.At.IsZero() {
		a.At = time.Now()
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO identity_audit (at, callsign, network, address, decision, via, relay_id, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
`, stamp(a.At), a.Callsign, a.Network, a.Address, a.Decision, a.Via, a.RelayID, a.Detail)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil && id%100 == 0 {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM identity_audit WHERE id <= ?`, id-auditKeep)
	}
	return nil
}

// AuditLog returns up to n rows, newest first.
func (s *Store) AuditLog(ctx context.Context, n int) ([]Audit, error) {
	if n <= 0 {
		n = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, at, callsign, network, address, decision, via, relay_id, detail
FROM identity_audit ORDER BY id DESC LIMIT ?
`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Audit
	for rows.Next() {
		var a Audit
		var at string
		if err := rows.Scan(&a.ID, &at, &a.Callsign, &a.Network, &a.Address, &a.Decision, &a.Via, &a.RelayID, &a.Detail); err != nil {
			return nil, err
		}
		a.At = unstamp(at)
		out = append(out, a)
	}
	return out, rows.Err()
}

// CountAudit counts rows with one of the decisions since a time.
func (s *Store) CountAudit(ctx context.Context, since time.Time, decisions ...string) (int, error) {
	if len(decisions) == 0 {
		return 0, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(decisions)), ",")
	args := []any{stamp(since)}
	for _, d := range decisions {
		args = append(args, d)
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM identity_audit WHERE at >= ? AND decision IN (`+marks+`)`, args...).Scan(&n)
	return n, err
}

// --- relay posts ---

const relayCols = `id, network, address, callsign, title, to_addr, at_addr, body, attrib, state, article_row_id, created_at, forwarded_at, detail`

func scanRelay(row interface{ Scan(...any) error }) (RelayPost, error) {
	var r RelayPost
	var created, forwarded string
	err := row.Scan(&r.ID, &r.Network, &r.Address, &r.Callsign, &r.Title, &r.To, &r.At, &r.Body, &r.Attrib, &r.State, &r.ArticleRow, &created, &forwarded, &r.Detail)
	r.CreatedAt = unstamp(created)
	r.ForwardedAt = unstamp(forwarded)
	return r, err
}

// RelayByID returns one relayed post.
func (s *Store) RelayByID(ctx context.Context, id int64) (RelayPost, error) {
	r, err := scanRelay(s.db.QueryRowContext(ctx, `SELECT `+relayCols+` FROM relay_posts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return RelayPost{}, ErrRelayNotFound
	}
	return r, err
}

// RelayPosts returns up to n posts, newest first.
func (s *Store) RelayPosts(ctx context.Context, n int) ([]RelayPost, error) {
	if n <= 0 {
		n = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+relayCols+` FROM relay_posts ORDER BY id DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RelayPost
	for rows.Next() {
		r, err := scanRelay(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountRelaysSince counts the posts from that identity, held, queued, or
// forwarded, created at or after since and before until.
func (s *Store) CountRelaysSince(ctx context.Context, network, address string, since, until time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM relay_posts
WHERE network = ? AND address = ? AND created_at >= ? AND created_at < ?
  AND state IN (?, ?, ?)
`, network, address, stamp(since), stamp(until), RelayPendingReview, RelayQueued, RelayForwarded).Scan(&n)
	return n, err
}

// stationAuthor reads the station's base callsign. A relayed article is
// written only with this author.
func stationAuthor(current map[string]string) (string, bool) {
	addr, err := ax25.Parse(strings.TrimSpace(current[settings.KeyCallsign]))
	if err != nil || addr.Call == "" {
		return "", false
	}
	return addr.Call, true
}

// AddRelay stores a relayed post. When queue is true it also writes the
// article, in the same transaction. That is the only way a relayed post
// becomes an article, and the author has to be this station's callsign.
func (s *Store) AddRelay(ctx context.Context, r RelayPost, queue bool) (RelayPost, error) {
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RelayPost{}, err
	}
	defer tx.Rollback()
	r.State = RelayPendingReview
	if queue {
		row, err := s.relayArticle(ctx, tx, r)
		if err != nil {
			return RelayPost{}, err
		}
		r.ArticleRow = row
		r.State = RelayQueued
	}
	res, err := tx.ExecContext(ctx, `
INSERT INTO relay_posts (network, address, callsign, title, to_addr, at_addr, body, attrib, state, article_row_id, created_at, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`, r.Network, r.Address, r.Callsign, r.Title, r.To, r.At, r.Body, r.Attrib, r.State, r.ArticleRow, stamp(r.CreatedAt), r.Detail)
	if err != nil {
		return RelayPost{}, err
	}
	r.ID, err = res.LastInsertId()
	if err != nil {
		return RelayPost{}, err
	}
	if err := tx.Commit(); err != nil {
		return RelayPost{}, err
	}
	s.tighten()
	return r, nil
}

// ApproveRelay writes the article for a held post.
func (s *Store) ApproveRelay(ctx context.Context, id int64) (RelayPost, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RelayPost{}, err
	}
	defer tx.Rollback()
	r, err := scanRelay(tx.QueryRowContext(ctx, `SELECT `+relayCols+` FROM relay_posts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return RelayPost{}, ErrRelayNotFound
	}
	if err != nil {
		return RelayPost{}, err
	}
	if r.State != RelayPendingReview {
		return RelayPost{}, ErrRelayState
	}
	row, err := s.relayArticle(ctx, tx, r)
	if err != nil {
		return RelayPost{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE relay_posts SET state = ?, article_row_id = ? WHERE id = ?`, RelayQueued, row, id); err != nil {
		return RelayPost{}, err
	}
	if err := tx.Commit(); err != nil {
		return RelayPost{}, err
	}
	r.State = RelayQueued
	r.ArticleRow = row
	s.tighten()
	return r, nil
}

func (s *Store) relayArticle(ctx context.Context, tx *sql.Tx, r RelayPost) (int64, error) {
	current, err := s.settingsTx(ctx, tx)
	if err != nil {
		return 0, err
	}
	author, ok := stationAuthor(current)
	if !ok {
		return 0, ErrRelayAuthor
	}
	if r.Attrib == "" || strings.ContainsAny(r.Attrib, "\r\n") {
		return 0, errors.New("a relayed bulletin needs its attribution line")
	}
	to, at, err := routeOf(r.To, r.At)
	if err != nil {
		return 0, err
	}
	canonical, err := (article.Article{
		Title:   r.Title,
		Author:  author,
		Created: r.CreatedAt,
		Body:    r.Attrib + "\n\n" + r.Body,
	}).Canonical()
	if err != nil {
		return 0, err
	}
	if canonical.Author != author {
		return 0, ErrRelayAuthor
	}
	res, err := tx.ExecContext(ctx, `
INSERT INTO articles (bulletin_id, title, author, created, body, bulletin_to, bulletin_at)
VALUES ('', ?, ?, ?, ?, ?, ?)
`, canonical.Title, canonical.Author, canonical.Created.Format(time.RFC3339), canonical.Body, to, at)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SetRelayState changes a post's state and detail.
func (s *Store) SetRelayState(ctx context.Context, id int64, state, detail string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE relay_posts SET state = ?, detail = ? WHERE id = ?`, state, detail, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRelayNotFound
	}
	return nil
}

// KillRelay deletes the post's article from this station, if there is
// one, and marks the post killed. A forwarded copy at a peer stays there.
func (s *Store) KillRelay(ctx context.Context, id int64, detail string) (RelayPost, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RelayPost{}, err
	}
	defer tx.Rollback()
	r, err := scanRelay(tx.QueryRowContext(ctx, `SELECT `+relayCols+` FROM relay_posts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return RelayPost{}, ErrRelayNotFound
	}
	if err != nil {
		return RelayPost{}, err
	}
	if r.ArticleRow > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM articles WHERE row_id = ?`, r.ArticleRow); err != nil {
			return RelayPost{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE relay_posts SET state = ?, detail = ? WHERE id = ?`, RelayKilled, detail, id); err != nil {
		return RelayPost{}, err
	}
	if err := tx.Commit(); err != nil {
		return RelayPost{}, err
	}
	r.State = RelayKilled
	s.tighten()
	return r, nil
}

// RemoveUnforwarded drops every held or queued post that matches the
// callsign or the identity, and deletes the queued posts' articles. A
// forwarded post is left alone. It returns the removed posts.
func (s *Store) RemoveUnforwarded(ctx context.Context, callsign, network, address, detail string) ([]RelayPost, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
SELECT `+relayCols+` FROM relay_posts
WHERE state IN (?, ?)
  AND ((? != '' AND callsign = ?) OR (? != '' AND network = ? AND address = ?))
`, RelayPendingReview, RelayQueued, callsign, callsign, network, network, address)
	if err != nil {
		return nil, err
	}
	var out []RelayPost
	for rows.Next() {
		r, err := scanRelay(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	for i, r := range out {
		state := RelayRejected
		if r.State == RelayQueued {
			state = RelayKilled
			if r.ArticleRow > 0 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM articles WHERE row_id = ?`, r.ArticleRow); err != nil {
					return nil, err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE relay_posts SET state = ?, detail = ? WHERE id = ?`, state, detail, r.ID); err != nil {
			return nil, err
		}
		out[i].State = state
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.tighten()
	return out, nil
}

// MarkForwarded records that a peer accepted the article. A queued relayed
// post for that article becomes forwarded.
func (s *Store) MarkForwarded(ctx context.Context, rowID int64) error {
	now := stamp(time.Now())
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE articles SET forwarded_at = ? WHERE row_id = ? AND forwarded_at = ''`, now, rowID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE relay_posts SET state = ?, forwarded_at = ? WHERE article_row_id = ? AND state = ?`, RelayForwarded, now, rowID, RelayQueued); err != nil {
		return err
	}
	return tx.Commit()
}
