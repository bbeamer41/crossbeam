// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package devices

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/meshcore"
	"github.com/bbeamer41/crossbeam/internal/radio"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

type fakeProbes struct {
	mu     sync.Mutex
	mesh   map[string]meshAnswer
	rig    map[string]int64
	held   map[string][]string
	meshed []string
	rigged []string
}

type meshAnswer struct {
	info meshcore.Companion
	err  error
}

func (f *fakeProbes) probes() Probes {
	return Probes{
		Mesh: func(_ context.Context, path string) (meshcore.Companion, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.meshed = append(f.meshed, path)
			a, ok := f.mesh[path]
			if !ok {
				return meshcore.Companion{}, meshcore.ErrQuiet
			}
			return a.info, a.err
		},
		Rig: func(_ context.Context, model, path string) (int64, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.rigged = append(f.rigged, model+" "+path)
			if hz, ok := f.rig[model+" "+path]; ok {
				return hz, nil
			}
			return 0, radio.ErrRigQuiet
		},
		Models: func(context.Context) ([]radio.Model, error) {
			return []radio.Model{{ID: "3073", Label: "Icom IC-7300"}, {ID: "1035", Label: "Yaesu FT-991"}}, nil
		},
		Holders: func(dev string) []string { return f.held[dev] },
	}
}

func port(tty string, hint *Hint) Port {
	p := Port{Path: "/dev/" + tty, TTY: tty, Hint: hint}
	p.Label = label(p)
	return p
}

func TestDetect(t *testing.T) {
	ports := []Port{
		port("ttyACM0", &Hint{Kind: KindMesh, Name: "RAK4631"}),
		port("ttyACM1", nil),
		port("ttyACM2", nil),
		port("ttyUSB0", &Hint{Kind: KindRadio, Name: "Icom IC-7300", Rig: "Icom IC-7300"}),
		port("ttyUSB1", &Hint{Kind: KindCable, Name: "FTDI FT232R"}),
		port("ttyUSB2", nil),
		port("ttyUSB3", nil),
	}
	f := &fakeProbes{
		mesh: map[string]meshAnswer{
			"/dev/ttyACM0": {info: meshcore.Companion{Name: "K5LEB BBS", Model: "RAK 4631", Version: "v1.7.2", Build: "30 Jun 2025"}},
			"/dev/ttyACM2": {err: meshcore.ErrBusy},
		},
		rig:  map[string]int64{"3073 /dev/ttyUSB0": 14074000},
		held: map[string][]string{"/dev/ttyUSB2": {"direwolf (pid 812)"}},
	}
	current := map[string]string{settings.KeyMesh: "/dev/ttyUSB3"}
	got, err := DetectWith(context.Background(), ports, Options{Current: current}, f.probes())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"/dev/ttyACM0": StatusMesh,
		"/dev/ttyACM1": StatusQuiet,
		"/dev/ttyACM2": StatusBusy,
		"/dev/ttyUSB0": StatusRadio,
		"/dev/ttyUSB1": StatusSkipped,
		"/dev/ttyUSB2": StatusBusy,
		"/dev/ttyUSB3": StatusInUse,
	}
	if len(got) != len(want) {
		t.Fatalf("results %+v", got)
	}
	for _, r := range got {
		if r.Status != want[r.Path] {
			t.Errorf("%s: %s %s", r.Path, r.Status, r.Detail)
		}
	}
	if !strings.Contains(got[0].Detail, "K5LEB BBS") || !strings.Contains(got[0].Detail, "v1.7.2") || got[0].Companion == nil {
		t.Errorf("companion %+v", got[0])
	}
	if !strings.Contains(got[3].Detail, "Icom IC-7300") || !strings.Contains(got[3].Detail, "14.074000 MHz") || got[3].Model != "3073" {
		t.Errorf("radio %+v", got[3])
	}
	// No MeshCore bytes go to a radio, a radio cable, a held port, or a
	// port a setting uses.
	for _, path := range f.meshed {
		switch path {
		case "/dev/ttyUSB0", "/dev/ttyUSB1", "/dev/ttyUSB2", "/dev/ttyUSB3":
			t.Errorf("MeshCore probe sent to %s", path)
		}
	}
	if len(f.rigged) != 1 || f.rigged[0] != "3073 /dev/ttyUSB0" {
		t.Errorf("hamlib calls %v", f.rigged)
	}
}

func TestDetectSavedModelAndFlag(t *testing.T) {
	ports := []Port{
		port("ttyUSB1", &Hint{Kind: KindCable, Name: "FTDI FT232R"}),
		port("ttyACM1", nil),
	}
	f := &fakeProbes{rig: map[string]int64{"1035 /dev/ttyUSB1": 7074000}}
	got, err := DetectWith(context.Background(), ports, Options{Current: map[string]string{settings.KeyRadioModel: "1035"}}, f.probes())
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Status != StatusRadio || !strings.Contains(got[0].Detail, "Yaesu FT-991") {
		t.Fatalf("saved model %+v", got[0])
	}
	if got[1].Status != StatusQuiet || len(f.rigged) != 1 {
		t.Fatalf("saved model is only for radio-like ports %+v %v", got[1], f.rigged)
	}
	f = &fakeProbes{}
	got, err = DetectWith(context.Background(), ports, Options{Model: "3073", Port: "/dev/ttyACM1"}, f.probes())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "/dev/ttyACM1" || got[0].Status != StatusQuiet || !strings.HasPrefix(got[0].Detail, "No MeshCore answer. No answer from Hamlib model 3073") {
		t.Fatalf("flag %+v", got)
	}
	if len(f.meshed) != 1 || len(f.rigged) != 1 || f.rigged[0] != "3073 /dev/ttyACM1" {
		t.Fatalf("calls %v %v", f.meshed, f.rigged)
	}
}

func TestDetectRefusals(t *testing.T) {
	f := &fakeProbes{}
	if _, err := DetectWith(context.Background(), []Port{port("ttyACM0", nil)}, Options{Port: "/dev/ttyACM9"}, f.probes()); err == nil {
		t.Fatal("unknown port accepted")
	}
	for _, bad := range []string{"abc", "0", "1;rm", "1234567"} {
		if _, err := DetectWith(context.Background(), nil, Options{Model: bad}, f.probes()); err == nil {
			t.Fatalf("model %q accepted", bad)
		}
	}
	if len(f.meshed)+len(f.rigged) != 0 {
		t.Fatal("refused run probed")
	}
}

func TestDetectOneAtATime(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	probes := Probes{Mesh: func(context.Context, string) (meshcore.Companion, error) {
		close(entered)
		<-release
		return meshcore.Companion{}, meshcore.ErrQuiet
	}}
	done := make(chan error, 1)
	go func() {
		_, err := DetectWith(context.Background(), []Port{port("ttyACM0", nil)}, Options{}, probes)
		done <- err
	}()
	<-entered
	if _, err := DetectWith(context.Background(), []Port{port("ttyACM0", nil)}, Options{}, probes); !errors.Is(err, ErrRunning) {
		t.Fatalf("second run %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDetectStopsAtDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	probes := Probes{Mesh: func(context.Context, string) (meshcore.Companion, error) {
		cancel()
		return meshcore.Companion{}, context.Canceled
	}}
	got, err := DetectWith(ctx, []Port{port("ttyACM0", nil), port("ttyACM1", nil)}, Options{}, probes)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Status != StatusSkipped || got[1].Status != StatusSkipped || !strings.Contains(got[1].Detail, "out of time") {
		t.Fatalf("%+v", got)
	}
}
