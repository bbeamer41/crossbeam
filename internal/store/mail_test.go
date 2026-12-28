// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/article"
)

func TestKeepHeardCapsAndDropsADay(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	items := []Heard{{Call: "", At: now}, {Call: "OLD", At: now.Add(-25 * time.Hour)}}
	for i := 0; i < 45; i++ {
		items = append(items, Heard{
			Call: fmt.Sprintf("N%02d", i),
			At:   now.Add(-time.Duration(i) * time.Minute),
		})
	}
	got := KeepHeard(items, now)
	if len(got) != HeardKeep {
		t.Fatalf("kept %d", len(got))
	}
	if got[0].Call != "N00" {
		t.Fatalf("newest %s", got[0].Call)
	}
	for _, item := range got {
		if item.Call == "OLD" || item.Call == "" || item.Call == "N44" {
			t.Fatalf("kept %s", item.Call)
		}
	}
}

func TestOlderThanUsesCreated(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	rows := []SavedArticle{
		{RowID: 1, Article: article.Article{Title: "old", Created: now.Add(-48 * time.Hour)}},
		{RowID: 2, Article: article.Article{Title: "edge", Created: now.Add(-24 * time.Hour)}},
		{RowID: 3, Article: article.Article{Title: "new", Created: now.Add(-time.Hour)}},
	}
	if OlderThan(rows, now, 0) != nil || OlderThan(rows, now, -3) != nil {
		t.Fatal("days below 1 returned rows")
	}
	got := OlderThan(rows, now, 1)
	if len(got) != 1 || got[0].RowID != 1 || got[0].Article.Title != "old" {
		t.Fatalf("older %+v", got)
	}
}

func TestMailStaysOutOfArticles(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err := s.AddMail(ctx, "K5LEB", "W1AW", "secret packet note", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveArticle(ctx, ArticleIn{
		Title: "Hello", Author: "K5LEB", Created: "2026-10-18T15:04:05Z", Body: "The net meets.",
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListArticles(ctx)
	if err != nil || len(rows) != 1 || strings.Contains(rows[0].Article.Body, "secret packet note") {
		t.Fatalf("articles %+v %v", rows, err)
	}
	srcs, err := s.BulletinSources(ctx)
	if err != nil || len(srcs) != 1 {
		t.Fatalf("sources %+v %v", srcs, err)
	}
	mail, err := s.ListMail(ctx, "N0CALL")
	if err != nil || len(mail) != 0 {
		t.Fatalf("other caller %+v %v", mail, err)
	}
	mine, err := s.ListMail(ctx, "W1AW")
	if err != nil || len(mine) != 1 || mine[0].Body != "secret packet note" {
		t.Fatalf("recipient %+v %v", mine, err)
	}
	n, err := s.UnreadMail(ctx, "W1AW")
	if err != nil || n != 1 {
		t.Fatalf("unread %d %v", n, err)
	}
}
