// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strings"

	"github.com/bbeamer41/crossbeam/internal/graywolf"
	"github.com/bbeamer41/crossbeam/internal/radio"
	"github.com/bbeamer41/crossbeam/internal/wizard"
)

// SetDial installs the function that points the running node at a KISS
// address after the operator confirms that step.
func (r *Running) SetDial(fn func(context.Context, string) error) {
	if r == nil || r.app == nil {
		return
	}
	r.app.dial = fn
}

func (a *app) wizardOffer(r *http.Request, current map[string]string) bool {
	show, _ := radioPending(current)
	if !show || needsCallsign(current) {
		return false
	}
	n, _, err := a.st.BulletinUsage(r.Context())
	return err == nil && n > 0
}

func (a *app) radioReady(r *http.Request) (bool, string) {
	current, err := a.st.Settings(r.Context())
	if err != nil {
		return false, "Settings could not be read."
	}
	if needsCallsign(current) {
		return false, "Save your callsign first. The radio wizard is next. Nothing was changed."
	}
	n, _, err := a.st.BulletinUsage(r.Context())
	if err != nil || n < 1 {
		return false, "Write one bulletin first. The radio wizard is next. Nothing was changed."
	}
	return true, ""
}

func (a *app) radioPage(w http.ResponseWriter, r *http.Request, local bool, view wizard.View, msg string) {
	csrf, ok := a.requireSession(w, r, local)
	if !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		http.Error(w, "Settings could not be read.", http.StatusInternalServerError)
		return
	}
	status := http.StatusOK
	if msg != "" {
		status = http.StatusBadRequest
		if view.Error == "" {
			view.Error = msg
		}
	}
	a.wizMu.Lock()
	if a.wiz != nil && view.StepID == "" && view.Found == "" && view.Error == "" && view.Result == "" && !view.Detected {
		view = a.wiz.View()
	}
	a.wizMu.Unlock()
	a.render(w, status, page{
		Title: "Radio", Station: stationName(current), Authed: true, CSRF: csrf,
		Kind: "radio", Version: a.version,
		WizardOffer: a.wizardOffer(r, current), Wizard: view,
	})
}

func (a *app) radioPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	ready, why := a.radioReady(r)
	op := r.PostFormValue("op")
	if !ready && op != "" {
		a.radioPage(w, r, local, wizard.View{}, why)
		return
	}
	form := wizard.Form{
		Frequency: r.PostFormValue("frequency"),
		Password:  r.PostFormValue("password"),
		Repeat:    r.PostFormValue("repeat"),
		Model:     r.PostFormValue("model"),
		Sound:     r.PostFormValue("sound"),
		Kiss:      r.PostFormValue("kiss"),
	}
	a.wizMu.Lock()
	defer a.wizMu.Unlock()
	switch op {
	case "detect":
		prev := a.wiz
		a.wiz = wizard.NewSession(wizard.Classify(a.radioSnapshot()))
		a.wiz.ResumeFrom(prev)
		a.wiz.Result = "Detect only reads the port list and the sound devices. Nothing was changed."
		a.radioPageLocked(w, r, local, a.wiz.View(), "")
	case "usb-radio", "interface", "tnc":
		if a.wiz == nil {
			a.wiz = wizard.NewSession(wizard.Classify(a.radioSnapshot()))
		}
		if err := a.wiz.Choose(op); err != nil {
			view := a.wiz.View()
			view.Error = err.Error()
			a.radioPageLocked(w, r, local, view, err.Error())
			return
		}
		a.radioPageLocked(w, r, local, a.wiz.View(), "")
	case "cancel":
		if a.wiz == nil {
			a.radioPageLocked(w, r, local, wizard.View{}, "Choose Detect first. Nothing was changed.")
			return
		}
		a.wiz.Result = "Canceled. Nothing was changed."
		a.radioPageLocked(w, r, local, a.wiz.View(), "")
	case "back":
		if a.wiz == nil {
			a.radioPageLocked(w, r, local, wizard.View{}, "Choose Detect first. Nothing was changed.")
			return
		}
		a.wiz.Back()
		a.radioPageLocked(w, r, local, a.wiz.View(), "")
	case "confirm":
		if a.wiz == nil {
			a.radioPageLocked(w, r, local, wizard.View{}, "Choose Detect first. Nothing was changed.")
			return
		}
		view, err := a.wiz.Confirm(r.Context(), form, a.wizardHooks())
		if err != nil {
			a.radioPageLocked(w, r, local, view, err.Error())
			return
		}
		a.radioPageLocked(w, r, local, view, "")
	default:
		a.radioPageLocked(w, r, local, wizard.View{}, "That radio action is not known. Nothing was changed.")
	}
}

// radioPageLocked renders without taking wizMu. The caller holds it.
func (a *app) radioPageLocked(w http.ResponseWriter, r *http.Request, local bool, view wizard.View, msg string) {
	a.wizMu.Unlock()
	a.radioPage(w, r, local, view, msg)
	a.wizMu.Lock()
}

func (a *app) radioSnapshot() wizard.Snapshot {
	if a.hardware != nil {
		return a.hardware()
	}
	return wizard.Live()
}

func (a *app) wizardHooks() wizard.Hooks {
	return wizard.Hooks{
		Start: func(ctx context.Context) error {
			if a.startModem != nil {
				return a.startModem(ctx)
			}
			return startGraywolfUnit(ctx)
		},
		Open: func(ctx context.Context, password string) (*graywolf.Client, error) {
			client := graywolf.Open(a.graywolfBase())
			if err := client.EnsureUser(ctx, "admin", password); err != nil {
				return nil, err
			}
			return client, nil
		},
		Save: func(ctx context.Context, patch map[string]string) (map[string]string, error) {
			return a.st.Apply(ctx, patch)
		},
		Sync: func(ctx context.Context, current map[string]string) error {
			if a.radio == nil {
				return nil
			}
			return a.radio.Sync(ctx, current)
		},
		Dial: func(ctx context.Context, addr string) error {
			if a.dial == nil {
				return fmt.Errorf("restart Crossbeam so it dials %s", addr)
			}
			return a.dial(ctx, addr)
		},
		Models: func(ctx context.Context) ([]radio.Model, error) {
			if a.models != nil {
				return a.models(ctx)
			}
			return radio.Models(ctx)
		},
		Listening: modemAnswers,
	}
}

func (a *app) graywolfBase() string {
	if strings.TrimSpace(a.graywolfURL) != "" {
		return a.graywolfURL
	}
	return "http://127.0.0.1:8080"
}

func startGraywolfUnit(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "systemctl", "start", "graywolf")
	out, err := cmd.CombinedOutput()
	if err != nil {
		note := strings.TrimSpace(string(out))
		if note == "" {
			note = err.Error()
		}
		return fmt.Errorf("run systemctl start graywolf (%s)", note)
	}
	return nil
}
