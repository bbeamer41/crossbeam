// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bbeamer41/crossbeam/internal/devices"
)

var errDetectSoon = errors.New("Detect just ran. Wait a few seconds and try again.")

// systemPorts and systemDetect are the real ports. Tests replace them.
var (
	systemPorts  = devices.List
	systemDetect = devices.Detect
)

func (a *app) listPorts() []devices.Port {
	if a.ports != nil {
		return a.ports()
	}
	return systemPorts()
}

func deviceViews(ports []devices.Port) []deviceView {
	out := make([]deviceView, 0, len(ports))
	for _, p := range ports {
		v := deviceView{
			Path:   p.Path,
			Label:  p.Label,
			Driver: p.Driver,
			USBID:  p.USBID(),
			InUse:  strings.Join(p.InUse, ", "),
		}
		if p.Hint != nil {
			v.Guess = p.Hint.Name
		}
		out = append(out, v)
	}
	return out
}

// devicesGet lists the USB serial ports. It opens nothing.
func (a *app) devicesGet(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireSession(w, r, local); !ok {
		return
	}
	current, err := a.st.Settings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Settings could not be read."})
		return
	}
	ports := devices.Mark(a.listPorts(), current)
	if ports == nil {
		ports = []devices.Port{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": ports})
}

// detectAPI runs Detect for the command line. The body may name one
// port and a Hamlib model.
func (a *app) detectAPI(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, true); !ok {
		return
	}
	var body struct {
		Port  string `json:"port"`
		Model string `json:"model"`
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		writeJSON(w, statusOf(err), map[string]string{"error": "The request could not be read."})
		return
	}
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The request could not be read."})
			return
		}
	}
	results, err := a.runDetect(r.Context(), devices.Options{Port: body.Port, Model: body.Model})
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, devices.ErrRunning) || errors.Is(err, errDetectSoon) {
			status = http.StatusTooManyRequests
		}
		writeJSON(w, status, map[string]string{"error": cleanErr(err)})
		return
	}
	if results == nil {
		results = []devices.Result{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

// detectPost is the Detect button on the settings page.
func (a *app) detectPost(w http.ResponseWriter, r *http.Request, local bool) {
	if _, ok := a.requireChange(w, r, local, false); !ok {
		return
	}
	// A Detect button beside one port names that port. An empty port
	// asks every port, as the Detect button under the list does.
	opts := devices.Options{Port: strings.TrimSpace(r.PostFormValue("port"))}
	if len(opts.Port) > 256 {
		opts.Port = ""
	}
	results, err := a.runDetect(r.Context(), opts)
	view := &detectView{results: results}
	if err != nil {
		view.note = cleanErr(err)
	}
	a.settingsPageWith(w, r, local, "", view, nil)
}

// runDetect runs one Detect with the saved settings. A second request
// while one runs, or within detectGap of the last, is refused.
func (a *app) runDetect(ctx context.Context, opts devices.Options) ([]devices.Result, error) {
	a.detectMu.Lock()
	if a.detectBusy {
		a.detectMu.Unlock()
		return nil, devices.ErrRunning
	}
	if !a.detectLast.IsZero() && time.Since(a.detectLast) < detectGap {
		a.detectMu.Unlock()
		return nil, errDetectSoon
	}
	a.detectBusy = true
	a.detectMu.Unlock()
	defer func() {
		a.detectMu.Lock()
		a.detectBusy = false
		a.detectLast = time.Now()
		a.detectMu.Unlock()
	}()
	current, err := a.st.Settings(ctx)
	if err != nil {
		return nil, errors.New("Settings could not be read.")
	}
	opts.Current = current
	detect := a.detect
	if detect == nil {
		detect = systemDetect
	}
	return detect(ctx, a.listPorts(), opts)
}
