// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package devices

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bbeamer41/crossbeam/internal/meshcore"
	"github.com/bbeamer41/crossbeam/internal/radio"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

// Detect results.
const (
	StatusMesh    = "meshcore"
	StatusRadio   = "radio"
	StatusQuiet   = "no answer"
	StatusBusy    = "busy"
	StatusInUse   = "in use"
	StatusSkipped = "skipped"
	StatusDenied  = "permission denied"
	StatusError   = "error"
)

// DetectTime bounds one Detect run. It stays under the panel's write
// timeout.
const DetectTime = 20 * time.Second

const detectMax = 16

// ErrRunning means another Detect is still running.
var ErrRunning = errors.New("Detect is already running. Try again when it finishes.")

// Result is what one port said.
type Result struct {
	Path      string              `json:"path"`
	Label     string              `json:"label"`
	Status    string              `json:"status"`
	Detail    string              `json:"detail"`
	Companion *meshcore.Companion `json:"companion,omitempty"`
	Hz        int64               `json:"hz,omitempty"`
	Model     string              `json:"model,omitempty"`
}

// Options chooses what Detect asks. Current is the saved settings: ports
// named by radio.device or mesh.device are not touched, and radio.model
// is the Hamlib model for a port that looks like a radio. Model, when
// set, is tried with Hamlib on every port that gives no MeshCore answer.
// Port limits Detect to one port.
type Options struct {
	Current map[string]string
	Model   string
	Port    string
}

// Probes are the calls Detect makes. Tests replace them.
type Probes struct {
	Mesh    func(ctx context.Context, path string) (meshcore.Companion, error)
	Rig     func(ctx context.Context, model, path string) (int64, error)
	Models  func(ctx context.Context) ([]radio.Model, error)
	Holders func(dev string) []string
}

// SystemProbes talk to the real ports.
func SystemProbes() Probes {
	return Probes{
		Mesh:    meshcore.ProbePort,
		Rig:     radio.Probe,
		Models:  radio.Models,
		Holders: Holders,
	}
}

var detecting sync.Mutex

// Detect asks each port that no saved setting uses what it is. One run
// at a time: a second call while one runs gets ErrRunning.
func Detect(ctx context.Context, ports []Port, opts Options) ([]Result, error) {
	return DetectWith(ctx, ports, opts, SystemProbes())
}

// DetectWith is Detect with chosen probes.
func DetectWith(ctx context.Context, ports []Port, opts Options, probes Probes) ([]Result, error) {
	if !detecting.TryLock() {
		return nil, ErrRunning
	}
	defer detecting.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, DetectTime)
	defer cancel()
	opts.Model = strings.TrimSpace(opts.Model)
	if opts.Model != "" {
		if n, err := strconv.Atoi(opts.Model); err != nil || n < 1 || n > 999999 || strconv.Itoa(n) != opts.Model {
			return nil, errors.New("the model must be a hamlib model number")
		}
	}
	ports = Mark(append([]Port(nil), ports...), opts.Current)
	d := &detector{opts: opts, probes: probes}
	var out []Result
	found := opts.Port == ""
	probed := 0
	for _, p := range ports {
		if opts.Port != "" {
			if !Matches(p, opts.Port) {
				continue
			}
			found = true
		}
		r := Result{Path: p.Path, Label: Describe(p)}
		switch {
		case len(p.InUse) > 0:
			r.Status = StatusInUse
			r.Detail = "Saved as " + strings.Join(p.InUse, " and ") + ". Not probed."
		case ctx.Err() != nil:
			r.Status = StatusSkipped
			r.Detail = "Detect ran out of time before this port."
		case probed >= detectMax:
			r.Status = StatusSkipped
			r.Detail = fmt.Sprintf("Detect asks at most %d ports.", detectMax)
		default:
			probed++
			d.port(ctx, p, &r)
		}
		out = append(out, r)
	}
	if !found {
		return nil, errors.New("that port is not plugged in")
	}
	return out, nil
}

type detector struct {
	opts   Options
	probes Probes
	models []radio.Model
	loaded bool
}

func (d *detector) port(ctx context.Context, p Port, r *Result) {
	dev := p.Dev()
	if dev == "" {
		dev = p.Path
	}
	if d.probes.Holders != nil {
		if holders := d.probes.Holders(dev); len(holders) > 0 {
			r.Status = StatusBusy
			r.Detail = "Open in " + strings.Join(holders, ", ") + ". Not probed."
			return
		}
	}
	kind := ""
	if p.Hint != nil {
		kind = p.Hint.Kind
	}
	if kind == KindRadio || kind == KindCable {
		model, name := d.model(ctx, p, true)
		if model == "" {
			r.Status = StatusSkipped
			r.Detail = "Looks like a radio or a radio cable, so no MeshCore query was sent. Save radio.model, or pass --model, to ask it with Hamlib."
			return
		}
		d.rig(ctx, dev, model, name, r)
		return
	}
	if d.probes.Mesh == nil {
		r.Status = StatusSkipped
		r.Detail = "MeshCore probe is not available."
		return
	}
	info, err := d.probes.Mesh(ctx, dev)
	switch {
	case err == nil:
		r.Status = StatusMesh
		r.Companion = &info
		r.Detail = companionText(info)
		return
	case errors.Is(err, meshcore.ErrBusy):
		r.Status = StatusBusy
		r.Detail = "Another program holds this port. Not probed."
		return
	case errors.Is(err, meshcore.ErrDenied):
		r.Status = StatusDenied
		r.Detail = "This user may not open the port. The service user is in the dialout group."
		return
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		r.Status = StatusSkipped
		r.Detail = "Detect ran out of time on this port."
		return
	}
	if d.opts.Model != "" {
		model, name := d.model(ctx, p, false)
		d.rig(ctx, dev, model, name, r)
		if r.Status == StatusRadio {
			return
		}
		r.Detail = "No MeshCore answer. " + r.Detail
		return
	}
	r.Status = StatusQuiet
	r.Detail = "No MeshCore answer."
	if errors.Is(err, meshcore.ErrDown) {
		r.Detail = "The port did not open."
	}
}

// model picks the Hamlib model: --model, then the guessed radio, then the
// saved radio.model when the port looks like a radio.
func (d *detector) model(ctx context.Context, p Port, radioLike bool) (string, string) {
	if d.opts.Model != "" {
		return d.opts.Model, d.modelName(ctx, d.opts.Model)
	}
	if p.Hint != nil && p.Hint.Rig != "" {
		if m, ok := radio.FindModel(d.list(ctx), p.Hint.Rig); ok {
			return m.ID, m.Label
		}
	}
	if radioLike {
		if saved := strings.TrimSpace(d.opts.Current[settings.KeyRadioModel]); saved != "" {
			return saved, d.modelName(ctx, saved)
		}
	}
	return "", ""
}

func (d *detector) list(ctx context.Context) []radio.Model {
	if !d.loaded && d.probes.Models != nil {
		d.loaded = true
		d.models, _ = d.probes.Models(ctx)
	}
	return d.models
}

func (d *detector) modelName(ctx context.Context, id string) string {
	for _, m := range d.list(ctx) {
		if m.ID == id {
			return m.Label
		}
	}
	return ""
}

func (d *detector) rig(ctx context.Context, dev, model, name string, r *Result) {
	if d.probes.Rig == nil {
		r.Status = StatusSkipped
		r.Detail = "Hamlib probe is not available."
		return
	}
	who := "Hamlib model " + model
	if name != "" {
		who += " (" + name + ")"
	}
	r.Model = model
	hz, err := d.probes.Rig(ctx, model, dev)
	switch {
	case err == nil:
		r.Status = StatusRadio
		r.Hz = hz
		r.Detail = fmt.Sprintf("%s answered. The dial reads %s MHz.", who, mhz(hz))
	case errors.Is(err, radio.ErrNoRigctl):
		r.Status = StatusError
		r.Detail = "rigctl is not installed."
	default:
		r.Status = StatusQuiet
		r.Detail = "No answer from " + who + "."
	}
}

func mhz(hz int64) string {
	return fmt.Sprintf("%d.%06d", hz/1000000, hz%1000000)
}

func companionText(c meshcore.Companion) string {
	parts := []string{"MeshCore companion answered."}
	if c.Name != "" {
		parts = append(parts, "Name "+c.Name+".")
	}
	if c.Model != "" {
		parts = append(parts, "Board "+c.Model+".")
	}
	switch {
	case c.Version != "" && c.Build != "":
		parts = append(parts, "Firmware "+c.Version+", built "+c.Build+".")
	case c.Version != "":
		parts = append(parts, "Firmware "+c.Version+".")
	case c.Firmware > 0:
		parts = append(parts, fmt.Sprintf("Firmware code %d.", c.Firmware))
	}
	return strings.Join(parts, " ")
}
