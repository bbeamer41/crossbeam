// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/devices"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

func fakePorts() []devices.Port {
	board := devices.Port{
		Path: "/dev/serial/by-id/usb-RAKwireless_WisCore_RAK4631_Board_F00D-if00", ByID: "/dev/serial/by-id/usb-RAKwireless_WisCore_RAK4631_Board_F00D-if00",
		TTY: "ttyACM0", VendorID: "239a", ProductID: "8029", Manufacturer: "RAKwireless", Product: "WisCore RAK4631 Board", Driver: "cdc_acm",
	}
	board.Hint = devices.Guess(board)
	board.Label = "RAKwireless WisCore RAK4631 Board (ttyACM0)"
	bare := devices.Port{Path: "/dev/ttyUSB1", TTY: "ttyUSB1", VendorID: "1a86", ProductID: "7523", Driver: "ch341"}
	bare.Hint = devices.Guess(bare)
	bare.Label = "USB serial 1a86:7523 (ttyUSB1)"
	return []devices.Port{board, bare}
}

type detectSpy struct {
	mu    sync.Mutex
	calls []devices.Options
}

func (s *detectSpy) detect(_ context.Context, ports []devices.Port, opts devices.Options) ([]devices.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, opts)
	return []devices.Result{{Path: ports[0].Path, Label: ports[0].Label, Status: devices.StatusMesh, Detail: "MeshCore companion answered. Name K5LEB <BBS>."}}, nil
}

func useFakeDevices(t *testing.T) *detectSpy {
	t.Helper()
	spy := &detectSpy{}
	oldPorts, oldDetect := systemPorts, systemDetect
	systemPorts, systemDetect = fakePorts, spy.detect
	t.Cleanup(func() { systemPorts, systemDetect = oldPorts, oldDetect })
	return spy
}

func TestMeshDeviceDropdown(t *testing.T) {
	a := &app{tmpl: pageTmpl, version: "test", ports: fakePorts}
	current := settings.Defaults()
	current[settings.KeyMesh] = "/dev/ttyACM0"
	var buf strings.Builder
	if err := a.tmpl.ExecuteTemplate(&buf, "page", page{Kind: "settings", Fields: a.fieldViews(context.Background(), current)}); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{
		`<select id="field-mesh.device" name="mesh.device">`,
		// The saved /dev name stays, and the by-id link for the same port
		// is not listed again.
		`<option value="/dev/ttyACM0" selected>RAKwireless WisCore RAK4631 Board (ttyACM0) - in use as mesh.device</option>`,
		`<option value="/dev/ttyUSB1">USB serial 1a86:7523 (ttyUSB1) - maybe CH340: ESP32 board or radio cable, such as Xiegu</option>`,
		// radio.device only offers by-id names.
		`<option value="/dev/serial/by-id/usb-RAKwireless_WisCore_RAK4631_Board_F00D-if00">RAKwireless WisCore RAK4631 Board (ttyACM0) - in use as mesh.device</option>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %s\n%s", want, html)
		}
	}
	if strings.Count(html, `value="/dev/ttyUSB1"`) != 1 {
		t.Fatal("a port without a by-id name was offered for radio.device")
	}
	if strings.Count(html, `<option value="/dev/serial/by-id/usb-RAKwireless_WisCore_RAK4631_Board_F00D-if00"`) != 1 {
		t.Fatal("by-id name listed for mesh.device next to the saved /dev name")
	}
	current[settings.KeyMesh] = "/dev/ttyACM7"
	buf.Reset()
	if err := a.tmpl.ExecuteTemplate(&buf, "page", page{Kind: "settings", Fields: a.fieldViews(context.Background(), current)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `<option value="/dev/ttyACM7" selected>ttyACM7</option>`) {
		t.Fatalf("unplugged saved port dropped\n%s", buf.String())
	}
}

func TestDevicesPanel(t *testing.T) {
	spy := useFakeDevices(t)
	running, st, client := startPanel(t)
	base := running.URL
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyMesh: "/dev/ttyACM0"}); err != nil {
		t.Fatal(err)
	}

	anon := trustClient(t, st.Dir()+"/tls/cert.pem")
	anon.Jar = nil
	res, err := anon.Get(base + "/api/devices")
	if err != nil {
		t.Fatal(err)
	}
	if readAll(t, res); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon list %d", res.StatusCode)
	}
	res, err = anon.Post(base+"/api/devices/detect", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if readAll(t, res); res.StatusCode != http.StatusUnauthorized || len(spy.calls) != 0 {
		t.Fatalf("anon detect %d", res.StatusCode)
	}

	res, err = client.PostForm(base+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	res, err = client.Get(base + "/api/devices")
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Devices []devices.Port `json:"devices"`
	}
	if err := json.Unmarshal([]byte(readAll(t, res)), &listed); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("list %d %v", res.StatusCode, err)
	}
	if len(listed.Devices) != 2 || len(listed.Devices[0].InUse) != 1 || listed.Devices[0].InUse[0] != settings.KeyMesh || listed.Devices[0].Hint == nil {
		t.Fatalf("list %+v", listed.Devices)
	}

	res, err = client.Get(base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	for _, want := range []string{`id="devices"`, "RAKwireless WisCore RAK4631 Board (ttyACM0)", "in use as mesh.device", "driver cdc_acm", "USB 239a:8029", "maybe RAK4631", `action="/devices/detect"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("settings missing %q", want)
		}
	}
	token := csrfFrom(t, page)

	// The JSON route needs the request header, like the other API writes.
	res, err = client.Post(base+"/api/devices/detect", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if readAll(t, res); res.StatusCode != http.StatusForbidden || len(spy.calls) != 0 {
		t.Fatalf("no header %d", res.StatusCode)
	}
	// The form needs the form token.
	res, err = client.PostForm(base+"/devices/detect", url.Values{"csrf": {"wrong"}})
	if err != nil {
		t.Fatal(err)
	}
	if readAll(t, res); res.StatusCode != http.StatusForbidden || len(spy.calls) != 0 {
		t.Fatalf("bad token %d", res.StatusCode)
	}

	res, err = client.PostForm(base+"/devices/detect", url.Values{"csrf": {token}})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "<h3>Detect</h3>") || !strings.Contains(page, "Name K5LEB &lt;BBS&gt;.") {
		t.Fatalf("detect %d\n%s", res.StatusCode, page)
	}
	if len(spy.calls) != 1 || spy.calls[0].Current[settings.KeyMesh] != "/dev/ttyACM0" {
		t.Fatalf("calls %+v", spy.calls)
	}

	// A second run right away is refused.
	req, _ := http.NewRequest(http.MethodPost, base+"/api/devices/detect", strings.NewReader(`{"port":"/dev/ttyUSB1","model":"3073"}`))
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusTooManyRequests || !strings.Contains(body, "Wait a few seconds") || len(spy.calls) != 1 {
		t.Fatalf("too soon %d %s", res.StatusCode, body)
	}
	res, err = client.PostForm(base+"/devices/detect", url.Values{"csrf": {token}})
	if err != nil {
		t.Fatal(err)
	}
	if page = readAll(t, res); !strings.Contains(page, "Detect just ran.") || len(spy.calls) != 1 {
		t.Fatal("form run too soon was not refused")
	}
}

func TestDetectAPIPassesOptions(t *testing.T) {
	spy := useFakeDevices(t)
	running, _, client := startPanel(t)
	res, err := client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	req, _ := http.NewRequest(http.MethodPost, running.URL+"/api/devices/detect", strings.NewReader(`{"port":"/dev/ttyUSB1","model":"3073"}`))
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"meshcore"`) {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	if len(spy.calls) != 1 || spy.calls[0].Port != "/dev/ttyUSB1" || spy.calls[0].Model != "3073" {
		t.Fatalf("%+v", spy.calls)
	}
	req, _ = http.NewRequest(http.MethodPost, running.URL+"/api/devices/detect", strings.NewReader(`{"port":`))
	req.Header.Set("X-Crossbeam-Request", "1")
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if readAll(t, res); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad body %d", res.StatusCode)
	}
}

func TestRunDetectOneAtATime(t *testing.T) {
	st := openState(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	a := &app{st: st, ports: fakePorts, detect: func(context.Context, []devices.Port, devices.Options) ([]devices.Result, error) {
		close(entered)
		<-release
		return nil, nil
	}}
	done := make(chan error, 1)
	go func() {
		_, err := a.runDetect(context.Background(), devices.Options{})
		done <- err
	}()
	<-entered
	if _, err := a.runDetect(context.Background(), devices.Options{}); err != devices.ErrRunning {
		t.Fatalf("second %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDetectOnePortFromPanel(t *testing.T) {
	spy := useFakeDevices(t)
	running, st, client := startPanel(t)
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyMesh: "/dev/ttyACM0"}); err != nil {
		t.Fatal(err)
	}
	res, err := client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	res, err = client.Get(running.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if strings.Count(page, "Detect this port") != 1 || !strings.Contains(page, `name="port" value="/dev/ttyUSB1"`) {
		t.Fatalf("expected one per-port button, on the free port only\n%s", page)
	}
	token := csrfFrom(t, page)
	res, err = client.PostForm(running.URL+"/devices/detect", url.Values{"csrf": {token}, "port": {"/dev/ttyUSB1"}})
	if err != nil {
		t.Fatal(err)
	}
	page = readAll(t, res)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, "<h3>Detect</h3>") {
		t.Fatalf("per-port detect %d", res.StatusCode)
	}
	if len(spy.calls) != 1 || spy.calls[0].Port != "/dev/ttyUSB1" {
		t.Fatalf("calls %+v", spy.calls)
	}
}
