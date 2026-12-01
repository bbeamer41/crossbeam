// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package radio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrNoRigctl means rigctl is not installed.
var ErrNoRigctl = errors.New("rigctl is not installed")

// ErrRigQuiet means rigctl ran and the radio did not answer.
var ErrRigQuiet = errors.New("the radio did not answer")

// probeWait bounds one rigctl run.
var probeWait = 6 * time.Second

// Probe asks the radio on device for its dial frequency with
// `rigctl f`, using one Hamlib model. It sends no set command and no
// PTT. RTS and DTR are held off, and PTT is set to none, so a cable that
// keys on those lines stays unkeyed. Hamlib can still send its own
// housekeeping when it opens a radio. The answer is in Hz.
func Probe(ctx context.Context, model, device string) (int64, error) {
	return probeWith(ctx, "rigctl", model, device)
}

func probeWith(ctx context.Context, command, model, device string) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := strconv.Atoi(model); err != nil || model == "" {
		return 0, fmt.Errorf("radio.model must be a hamlib model number")
	}
	path, err := exec.LookPath(command)
	if err != nil {
		return 0, ErrNoRigctl
	}
	ctx, cancel := context.WithTimeout(ctx, probeWait)
	defer cancel()
	cmd := exec.Command(path, ProbeArgs(model, device)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("rigctl did not start: %s", oneLine(err.Error()))
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-ctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		return 0, ErrRigQuiet
	}
	hz, ok := ParseFrequency(out.String())
	if !ok {
		return 0, ErrRigQuiet
	}
	return hz, nil
}

// ProbeArgs is the rigctl command line for Probe.
func ProbeArgs(model, device string) []string {
	return []string{"-m", model, "-r", device, "-C", "rts_state=OFF,dtr_state=OFF,ptt_type=None", "f"}
}

// ParseFrequency reads the first line of `rigctl f`, a frequency in Hz.
// Zero and anything that is not a number is no answer.
func ParseFrequency(text string) (int64, bool) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "Frequency:")
		line = strings.TrimSpace(line)
		hz, err := strconv.ParseInt(line, 10, 64)
		if err != nil || hz <= 0 {
			return 0, false
		}
		return hz, true
	}
	return 0, false
}

// FindModel returns the Hamlib model whose label is name, such as
// "Icom IC-7300". The match ignores case and spaces.
func FindModel(models []Model, name string) (Model, bool) {
	want := modelKey(name)
	if want == "" {
		return Model{}, false
	}
	for _, m := range models {
		if modelKey(m.Label) == want {
			return m, true
		}
	}
	return Model{}, false
}

func modelKey(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), ""))
}
