// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package link

import (
	"context"
	"log"
	"strings"
	"time"
)

const (
	// radioKnownFor is how long a completed FCC answer is reused before
	// the same callsign is looked up again.
	radioKnownFor = time.Hour
	// radioRetryFor is how long a failed lookup waits before the next try.
	radioRetryFor = 10 * time.Minute
	radioBusyMax  = 4
	radioMapMax   = 64
)

// The FCC lookup is advisory. A failed download, an inactive record, or a
// tactical call the FCC does not list never keeps the radio off the air.
// The control operator sees the result in the log. A confirmed license is
// still what lets an unlisted radio caller use the AI assistant.

// radioJob is one advisory lookup shared by every frame for that callsign.
type radioJob struct {
	done chan struct{}
}

// radioResult is a remembered advisory answer for one base callsign.
type radioResult struct {
	active bool
	until  time.Time
}

func (n *Node) kissLife() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-n.quit:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// beginRadio starts a new TNC connection.
func (n *Node) beginRadio() int {
	n.radioMu.Lock()
	defer n.radioMu.Unlock()
	n.radioGen++
	n.radioReady = false
	n.radioDecided = false
	n.wakeRadioLocked()
	return n.radioGen
}

func (n *Node) wakeRadioLocked() {
	if n.radioWait != nil {
		close(n.radioWait)
		n.radioWait = nil
	}
}

// approveSelf opens this TNC connection for connected frames right away
// and asks the FCC about this station in the background, for the log.
func (n *Node) approveSelf(gen int) {
	n.finishSelf(gen, true)
	n.adviseLicense(n.local.Call, true)
}

func (n *Node) finishSelf(gen int, ok bool) {
	n.radioMu.Lock()
	defer n.radioMu.Unlock()
	if gen != n.radioGen {
		return
	}
	n.radioDecided = true
	n.radioReady = ok
	n.wakeRadioLocked()
}

func (n *Node) radioUp() bool {
	n.radioMu.Lock()
	ok := n.radioReady
	n.radioMu.Unlock()
	return ok
}

// radioGranted reports whether a connected frame may be addressed to call.
// Any AX.25 callsign may be. The FCC answer is advisory.
func (n *Node) radioGranted(call string) bool {
	_, ok := baseCall(call)
	return ok
}

// waitRadio blocks until this TNC connection is ready for connected frames.
func (n *Node) waitRadio(ctx context.Context) bool {
	for {
		n.radioMu.Lock()
		if n.radioDecided {
			ok := n.radioReady
			n.radioMu.Unlock()
			return ok
		}
		ch := n.radioWait
		if ch == nil {
			ch = make(chan struct{})
			n.radioWait = ch
		}
		n.radioMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return false
		case <-n.quit:
			return false
		}
	}
}

// radioAdmit reports whether an inbound connected frame may be delivered.
// It does not wait on the FCC. The caller is looked up in the background.
func (n *Node) radioAdmit(call string) bool {
	base, ok := baseCall(call)
	if !ok {
		return false
	}
	n.adviseLicense(base, false)
	return true
}

// approveRadio allows one outbound radio call and looks the callsign up
// in the background.
func (n *Node) approveRadio(_ context.Context, call string) bool {
	base, ok := baseCall(call)
	if !ok {
		return false
	}
	n.adviseLicense(base, false)
	return true
}

// radioLicensed reports whether the last advisory lookup for call found an
// active FCC amateur license. It does not wait and does not start a lookup.
func (n *Node) radioLicensed(call string) bool {
	base, ok := baseCall(call)
	if !ok {
		return false
	}
	n.radioMu.Lock()
	defer n.radioMu.Unlock()
	got, ok := n.radioKnown[base]
	return ok && got.active
}

// adviseLicense starts one background lookup for base unless an answer is
// still fresh, a lookup is running, or too many are running. It returns the
// running job, or nil when no lookup was started.
func (n *Node) adviseLicense(base string, self bool) *radioJob {
	if n.license == nil {
		return nil
	}
	base, ok := baseCall(base)
	if !ok {
		return nil
	}
	n.radioMu.Lock()
	defer n.radioMu.Unlock()
	if job := n.radioJobs[base]; job != nil {
		return job
	}
	if got, ok := n.radioKnown[base]; ok && time.Now().Before(got.until) {
		return nil
	}
	if !self && n.radioBusy >= radioBusyMax {
		return nil
	}
	job := &radioJob{done: make(chan struct{})}
	if n.radioJobs == nil {
		n.radioJobs = map[string]*radioJob{}
	}
	n.radioJobs[base] = job
	if !self {
		n.radioBusy++
	}
	go n.finishRadio(base, self, job)
	return job
}

func (n *Node) finishRadio(base string, self bool, job *radioJob) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-n.quit:
			cancel()
		case <-ctx.Done():
		}
	}()
	ok, err := n.license(ctx, base)
	cancelled := ctx.Err() != nil
	failed := err != nil
	n.radioMu.Lock()
	if !cancelled {
		now := time.Now()
		until := now.Add(radioKnownFor)
		if failed {
			until = now.Add(radioRetryFor)
		}
		n.rememberLocked(base, radioResult{active: ok && !failed, until: until})
		if failed || !ok {
			noteRadio(base, failed)
		}
	}
	delete(n.radioJobs, base)
	if !self && n.radioBusy > 0 {
		n.radioBusy--
	}
	n.radioMu.Unlock()
	close(job.done)
}

func (n *Node) rememberLocked(key string, got radioResult) {
	if n.radioKnown == nil {
		n.radioKnown = map[string]radioResult{}
	}
	if _, ok := n.radioKnown[key]; !ok && len(n.radioKnown) >= radioMapMax {
		for old := range n.radioKnown {
			delete(n.radioKnown, old)
			break
		}
	}
	n.radioKnown[key] = got
}

// noteRadio logs an advisory answer. A failed lookup and a completed
// "not active" answer read differently so the operator can tell them apart.
func noteRadio(call string, failed bool) {
	text := "is not listed by the FCC as an active amateur license (advisory; the radio stays on)"
	if failed {
		text = "was not checked because the FCC could not be read (advisory; the radio stays on)"
	}
	// The callsign is the on-air address. The licensee name stays out.
	log.Printf("crossbeam: %s %s", call, text)
}

func baseCall(call string) (string, bool) {
	call = strings.ToUpper(strings.TrimSpace(call))
	if i := strings.IndexByte(call, '-'); i >= 0 {
		call = call[:i]
	}
	if len(call) < 1 || len(call) > 6 {
		return "", false
	}
	for i := 0; i < len(call); i++ {
		c := call[i]
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return "", false
		}
	}
	return call, true
}
