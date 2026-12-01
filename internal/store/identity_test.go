// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// writeV1 makes a 0.10 state database: the version 1 schema with one
// setting and one article.
func writeV1(t *testing.T, dir string) {
	t.Helper()
	text, err := dsn(filepath.Join(dir, "crossbeam.db"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", text)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Store{db: db, dir: dir}
	ctx := context.Background()
	if err := s.create(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('station.callsign', 'K5LEB')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO articles (bulletin_id, title, author, created, body) VALUES ('', 'Old', 'K5LEB', '2026-01-01T00:00:00Z', 'kept')`); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateV1ToV2(t *testing.T) {
	dir := t.TempDir()
	writeV1(t, dir)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var version int
	if err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_meta`).Scan(&version); err != nil || version != 2 {
		t.Fatalf("version %d %v", version, err)
	}
	all, err := s.AllArticles(ctx)
	if err != nil || len(all) != 1 || all[0].Article.Body != "kept" {
		t.Fatalf("articles %+v %v", all, err)
	}
	srcs, err := s.BulletinSources(ctx)
	if err != nil || len(srcs) != 1 || srcs[0].To != "" || srcs[0].At != "" {
		t.Fatalf("sources %+v %v", srcs, err)
	}
	if _, err := s.AddPin(ctx, Pin{Callsign: "K5ABC", Network: "meshcore", Address: "a1b2c3d4e5f6", State: PinPinned}); err != nil {
		t.Fatal(err)
	}
	if current, err := s.Settings(ctx); err != nil || current["station.callsign"] != "K5LEB" {
		t.Fatalf("settings %v %v", current["station.callsign"], err)
	}
	s.Close()
	// A second open leaves version 2 alone and keeps the new rows.
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pins, err := s.Pins(ctx)
	if err != nil || len(pins) != 1 {
		t.Fatalf("pins %+v %v", pins, err)
	}
}

func TestUnknownSchemaVersionIsRefused(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE schema_meta SET version = 9`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err := Open(dir); err == nil {
		s.Close()
		t.Fatal("version 9 opened")
	}
}

func TestPinsAreUniquePerNetwork(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	add := func(call, network, address string) error {
		_, err := s.AddPin(ctx, Pin{Callsign: call, Network: network, Address: address, State: PinPinned})
		return err
	}
	if err := add("K5ABC", "meshcore", "a1b2c3d4e5f6"); err != nil {
		t.Fatal(err)
	}
	if err := add("K5ABC", "meshcore", "0102030405ff"); !errors.Is(err, ErrPinTaken) {
		t.Fatalf("same call, same network: %v", err)
	}
	if err := add("W5XYZ", "meshcore", "a1b2c3d4e5f6"); !errors.Is(err, ErrPinTaken) {
		t.Fatalf("same identity, second call: %v", err)
	}
	if err := add("K5ABC", "reticulum", "00112233445566778899aabbccddeeff"); err != nil {
		t.Fatalf("same call on the other network: %v", err)
	}
}

func TestDeleteArticleKillsItsRelay(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err := s.Apply(ctx, map[string]string{"station.callsign": "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	r, err := s.AddRelay(ctx, RelayPost{Network: "meshcore", Address: "a1b2c3d4e5f6", Callsign: "K5ABC",
		Title: "t", To: "ALL", At: "TX", Body: "b", Attrib: "Posted via MeshCore by K5ABC."}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteArticle(ctx, r.ArticleRow); err != nil {
		t.Fatal(err)
	}
	got, err := s.RelayByID(ctx, r.ID)
	if err != nil || got.State != RelayKilled {
		t.Fatalf("relay %+v %v", got, err)
	}
}
