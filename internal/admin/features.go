// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bbeamer41/crossbeam/internal/store"
)

func (a *app) mailPage(w http.ResponseWriter, r *http.Request, local bool) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	rows, err := a.st.ListMail(r.Context(), "")
	if err != nil {
		http.Error(w, "The mail list is not available.", http.StatusInternalServerError)
		return
	}
	view := page{
		Title: "Mail", Station: stationName(current), Authed: true, CSRF: csrf,
		Kind: "mail", Version: a.version,
	}
	for _, row := range rows {
		view.Mail = append(view.Mail, mailView{
			ID: row.ID, From: row.From, To: row.To, Body: row.Body, When: boardTime(row.Created),
		})
	}
	a.render(w, http.StatusOK, view)
}

func (a *app) heardPage(w http.ResponseWriter, r *http.Request, local bool) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	rows, err := a.st.ListHeard(r.Context(), time.Now())
	if err != nil {
		http.Error(w, "The heard list is not available.", http.StatusInternalServerError)
		return
	}
	view := page{
		Title: "Heard", Station: stationName(current), Authed: true, CSRF: csrf,
		Kind: "heard", Version: a.version,
	}
	for _, row := range rows {
		view.Heard = append(view.Heard, heardView{Call: row.Call, When: row.At.UTC().Format("02-Jan 15:04")})
	}
	a.render(w, http.StatusOK, view)
}

func olderDays(r *http.Request) int {
	if r == nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("older")))
	if err != nil || n < 1 {
		return 0
	}
	return n
}

// agePost deletes only the checked bulletins that are older than the
// number of days on the form. A GET, an empty check list, and a personal
// message do not delete anything.
func (a *app) agePost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	days, _ := strconv.Atoi(strings.TrimSpace(lastValue(r, "older")))
	if lastValue(r, "op") == "delete" && days >= 1 {
		rows, err := a.st.ListArticles(r.Context())
		if err != nil {
			http.Error(w, "The bulletin list is not available.", http.StatusInternalServerError)
			return
		}
		allowed := map[int64]bool{}
		for _, row := range store.OlderThan(rows, time.Now(), days) {
			allowed[row.RowID] = true
		}
		for _, raw := range r.PostForm["id"] {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 || !allowed[id] {
				continue
			}
			if err := a.st.DeleteArticle(r.Context(), id); err != nil && !errors.Is(err, store.ErrNotFound) {
				http.Error(w, "The bulletin could not be deleted.", http.StatusInternalServerError)
				return
			}
		}
	}
	dest := "/bulletins"
	if days >= 1 {
		dest = "/bulletins?older=" + strconv.Itoa(days)
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}
