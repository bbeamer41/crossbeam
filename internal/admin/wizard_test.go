// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bbeamer41/crossbeam/internal/ax25"
	"github.com/bbeamer41/crossbeam/internal/devices"
	"github.com/bbeamer41/crossbeam/internal/link"
	"github.com/bbeamer41/crossbeam/internal/radio"
	"github.com/bbeamer41/crossbeam/internal/settings"
	"github.com/bbeamer41/crossbeam/internal/store"
	"github.com/bbeamer41/crossbeam/internal/wizard"
)

type gwAudio struct {
	ID        uint32
	Name      string
	Direction string
	Path      string
	Gain      float64
}

type gwChannel struct {
	ID      uint32
	Name    string
	Input   uint32
	Output  uint32
	BitRate uint32
}

type gwPTT struct {
	ChannelID uint32
	Method    string
	Path      string
	GPIO      uint32
}

type gwKiss struct {
	ID      uint32
	Type    string
	TCPPort int
	Channel uint32
}

type gwCapture struct {
	mu        sync.Mutex
	hits      []string
	body      map[string][]byte
	ptt       int
	setup     bool
	audios    []gwAudio
	channels  []gwChannel
	ptts      []gwPTT
	kisses    []gwKiss
	nextAudio uint32
}

func (g *gwCapture) record(method, path string, raw []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hits = append(g.hits, method+" "+path)
	if g.body == nil {
		g.body = map[string][]byte{}
	}
	g.body[method+" "+path] = append([]byte(nil), raw...)
	if method == http.MethodPost && path == "/api/ptt" {
		g.ptt++
	}
}

func (g *gwCapture) count(method, path string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	want := method + " " + path
	for _, hit := range g.hits {
		if hit == want {
			n++
		}
	}
	return n
}

func (g *gwCapture) pttCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ptt
}

func (g *gwCapture) hitList() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.hits...)
}

func (g *gwCapture) reqBody(key string) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]byte(nil), g.body[key]...)
}

func (g *gwCapture) audioEnds() (in, out int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, dev := range g.audios {
		switch dev.Direction {
		case "input":
			in++
		case "output":
			out++
		}
	}
	return in, out
}

func newGraywolfFake(t *testing.T) (*httptest.Server, *gwCapture) {
	t.Helper()
	cap := &gwCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		cap.record(r.Method, r.URL.Path, raw)
		if strings.Contains(r.URL.Path, "test-tx") || (strings.Contains(r.URL.Path, "/ptt/") && r.Method != http.MethodPut) {
			http.NotFound(w, r)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/auth/setup":
			cap.mu.Lock()
			needs := !cap.setup
			cap.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]bool{"needs_setup": needs})
		case "POST /api/auth/setup":
			cap.mu.Lock()
			cap.setup = true
			cap.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "POST /api/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "graywolf_session", Value: "ok", Path: "/"})
			w.WriteHeader(http.StatusOK)
		case "GET /api/audio-devices":
			cap.mu.Lock()
			list := make([]map[string]any, 0, len(cap.audios))
			for _, dev := range cap.audios {
				list = append(list, map[string]any{
					"id": dev.ID, "name": dev.Name, "direction": dev.Direction, "device_path": dev.Path, "source_type": "soundcard",
					"sample_rate": 48000, "channels": 1, "format": "s16", "gain_db": dev.Gain,
				})
			}
			cap.mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
		case "POST /api/audio-devices":
			var req struct {
				Name      string  `json:"name"`
				Direction string  `json:"direction"`
				Path      string  `json:"device_path"`
				Gain      float64 `json:"gain_db"`
			}
			_ = json.Unmarshal(raw, &req)
			cap.mu.Lock()
			cap.nextAudio++
			id := cap.nextAudio
			cap.audios = append(cap.audios, gwAudio{ID: id, Name: req.Name, Direction: req.Direction, Path: req.Path, Gain: req.Gain})
			cap.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]uint32{"id": id})
		case "GET /api/channels":
			cap.mu.Lock()
			list := make([]map[string]any, 0, len(cap.channels))
			for _, ch := range cap.channels {
				in := ch.Input
				list = append(list, map[string]any{
					"id": ch.ID, "name": ch.Name, "input_device_id": in, "output_device_id": ch.Output,
					"modem_type": "afsk", "bit_rate": ch.BitRate, "mode": "packet",
					"mark_freq": 1200, "space_freq": 2200, "profile": "A", "num_slicers": 1,
					"fix_bits": "none", "num_decoders": 1, "enabled": true,
				})
			}
			cap.mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
		case "POST /api/channels":
			var req struct {
				Name    string  `json:"name"`
				Input   *uint32 `json:"input_device_id"`
				Output  uint32  `json:"output_device_id"`
				BitRate uint32  `json:"bit_rate"`
			}
			_ = json.Unmarshal(raw, &req)
			var in uint32
			if req.Input != nil {
				in = *req.Input
			}
			cap.mu.Lock()
			id := uint32(7)
			if n := len(cap.channels); n > 0 {
				id = cap.channels[n-1].ID + 1
			}
			cap.channels = append(cap.channels, gwChannel{ID: id, Name: req.Name, Input: in, Output: req.Output, BitRate: req.BitRate})
			cap.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]uint32{"id": id})
		case "GET /api/ptt":
			cap.mu.Lock()
			list := make([]map[string]any, 0, len(cap.ptts))
			for i, row := range cap.ptts {
				list = append(list, map[string]any{"id": uint32(i + 1), "channel_id": row.ChannelID, "method": row.Method,
					"device_path": row.Path, "gpio_pin": row.GPIO, "slot_time_ms": 10, "persist": 63})
			}
			cap.mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
		case "POST /api/ptt":
			var req struct {
				ChannelID uint32 `json:"channel_id"`
				Method    string `json:"method"`
				Path      string `json:"device_path"`
				GPIO      uint32 `json:"gpio_pin"`
			}
			_ = json.Unmarshal(raw, &req)
			cap.mu.Lock()
			cap.ptts = append(cap.ptts, gwPTT{ChannelID: req.ChannelID, Method: req.Method, Path: req.Path, GPIO: req.GPIO})
			cap.mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":1}`))
		case "GET /api/kiss":
			cap.mu.Lock()
			list := make([]map[string]any, 0, len(cap.kisses))
			for _, row := range cap.kisses {
				list = append(list, map[string]any{
					"id": row.ID, "type": row.Type, "tcp_port": row.TCPPort, "channel": row.Channel,
					"mode": "modem", "local_only": true, "enabled": true, "allow_connected_mode": true,
				})
			}
			cap.mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
		case "POST /api/kiss":
			cap.mu.Lock()
			dup := len(cap.kisses) > 0
			cap.mu.Unlock()
			if dup {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"kiss already exists"}`))
				return
			}
			var req struct {
				Type    string `json:"type"`
				TCPPort int    `json:"tcp_port"`
				Channel uint32 `json:"channel"`
			}
			_ = json.Unmarshal(raw, &req)
			cap.mu.Lock()
			cap.kisses = append(cap.kisses, gwKiss{ID: 1, Type: req.Type, TCPPort: req.TCPPort, Channel: req.Channel})
			cap.mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":1}`))
		case "PUT /api/digipeater", "PUT /api/igate/config":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":1}`))
		default:
			if cap.put(w, r, raw) {
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, cap
}

// put handles the Graywolf update calls the wizard uses on a re-run.
func (cap *gwCapture) put(w http.ResponseWriter, r *http.Request, raw []byte) bool {
	if r.Method != http.MethodPut {
		return false
	}
	var id uint32
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/audio-devices/"):
		if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/api/audio-devices/"), "%d", &id); err != nil {
			return false
		}
		var req struct {
			Path string  `json:"device_path"`
			Gain float64 `json:"gain_db"`
		}
		_ = json.Unmarshal(raw, &req)
		cap.mu.Lock()
		defer cap.mu.Unlock()
		for i := range cap.audios {
			if cap.audios[i].ID == id {
				cap.audios[i].Path, cap.audios[i].Gain = req.Path, req.Gain
				w.WriteHeader(http.StatusOK)
				return true
			}
		}
		http.NotFound(w, r)
		return true
	case strings.HasPrefix(r.URL.Path, "/api/channels/"):
		if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/api/channels/"), "%d", &id); err != nil {
			return false
		}
		var req struct {
			Input  *uint32 `json:"input_device_id"`
			Output uint32  `json:"output_device_id"`
		}
		_ = json.Unmarshal(raw, &req)
		cap.mu.Lock()
		defer cap.mu.Unlock()
		for i := range cap.channels {
			if cap.channels[i].ID == id {
				if req.Input != nil {
					cap.channels[i].Input = *req.Input
				}
				cap.channels[i].Output = req.Output
				w.WriteHeader(http.StatusOK)
				return true
			}
		}
		http.NotFound(w, r)
		return true
	case strings.HasPrefix(r.URL.Path, "/api/ptt/"):
		if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/api/ptt/"), "%d", &id); err != nil {
			return false
		}
		var req struct {
			Method string `json:"method"`
			Path   string `json:"device_path"`
			GPIO   uint32 `json:"gpio_pin"`
		}
		_ = json.Unmarshal(raw, &req)
		cap.mu.Lock()
		defer cap.mu.Unlock()
		for i := range cap.ptts {
			if cap.ptts[i].ChannelID == id {
				cap.ptts[i].Method, cap.ptts[i].Path, cap.ptts[i].GPIO = req.Method, req.Path, req.GPIO
				w.WriteHeader(http.StatusOK)
				return true
			}
		}
		http.NotFound(w, r)
		return true
	case strings.HasPrefix(r.URL.Path, "/api/kiss/"):
		if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/api/kiss/"), "%d", &id); err != nil {
			return false
		}
		var req struct {
			Channel uint32 `json:"channel"`
		}
		_ = json.Unmarshal(raw, &req)
		cap.mu.Lock()
		defer cap.mu.Unlock()
		for i := range cap.kisses {
			if cap.kisses[i].ID == id {
				cap.kisses[i].Channel = req.Channel
				w.WriteHeader(http.StatusOK)
				return true
			}
		}
		http.NotFound(w, r)
		return true
	}
	return false
}

type radioFake struct {
	mu    sync.Mutex
	calls int
	last  map[string]string
}

func (f *radioFake) Sync(_ context.Context, current map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.last = map[string]string{}
	for k, v := range current {
		f.last[k] = v
	}
	return nil
}

func (f *radioFake) Status() (string, bool) { return "", true }

func (f *radioFake) n() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type modemFake struct {
	ln      net.Listener
	mu      sync.Mutex
	accepts int
	kiss    bool
}

func newModemFake(t *testing.T) *modemFake {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := &modemFake{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go m.take(conn)
		}
	}()
	return m
}

func (m *modemFake) take(conn net.Conn) {
	defer conn.Close()
	buf := make([]byte, 128)
	n, _ := conn.Read(buf)
	m.mu.Lock()
	m.accepts++
	if bytes.Contains(buf[:n], []byte{0xC0}) {
		m.kiss = true
	}
	m.mu.Unlock()
	_, _ = io.Copy(io.Discard, conn)
}

func (m *modemFake) sawKISS() bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		ok := m.kiss
		m.mu.Unlock()
		if ok {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

type runningHold struct {
	r *Running
}

type wizEnv struct {
	running *Running
	slot    *runningHold
	cfg     Config
	st      *store.Store
	client  *http.Client
	base    string
	radio   *radioFake
	gw      *gwCapture
	gate    *sync.Mutex
	starts  *int
	dialed  *[]string
	modem   *modemFake
	node    *link.Node
}

func (e wizEnv) startCount() int {
	e.gate.Lock()
	defer e.gate.Unlock()
	return *e.starts
}

func (e wizEnv) dialedAddrs() []string {
	e.gate.Lock()
	defer e.gate.Unlock()
	out := append([]string(nil), (*e.dialed)...)
	return out
}

func startWiz(t *testing.T, snap wizard.Snapshot, dial func(context.Context, string) error) wizEnv {
	t.Helper()
	st := openState(t)
	if err := st.SetPassword(context.Background(), "test-password-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Apply(context.Background(), map[string]string{settings.KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveArticle(context.Background(), store.ArticleIn{Title: "Hello", Body: "One bulletin.", Now: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	gwSrv, gw := newGraywolfFake(t)
	radioHook := &radioFake{}
	var gate sync.Mutex
	starts := 0
	var dialed []string
	cfg := Config{
		Listen:      "127.0.0.1:0",
		Radio:       radioHook,
		Hardware:    func() wizard.Snapshot { return snap },
		GraywolfURL: gwSrv.URL,
		StartModem: func(context.Context) error {
			gate.Lock()
			starts++
			gate.Unlock()
			return nil
		},
		Models: func(context.Context) ([]radio.Model, error) {
			return []radio.Model{{ID: "3073", Label: "Icom IC-7300"}, {ID: "3085", Label: "Icom IC-705"}}, nil
		},
	}
	if dial != nil {
		cfg.DialModem = func(ctx context.Context, addr string) error {
			gate.Lock()
			dialed = append(dialed, addr)
			gate.Unlock()
			return dial(ctx, addr)
		}
	}
	running, err := Start(context.Background(), st, cfg)
	if err != nil {
		t.Fatal(err)
	}
	hold := &runningHold{r: running}
	t.Cleanup(func() {
		hold.r.Close()
		_ = hold.r.Wait()
	})
	client := trustClient(t, st.Dir()+"/tls/cert.pem")
	res, err := client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	return wizEnv{
		running: running, slot: hold, cfg: cfg, st: st, client: client, base: running.URL,
		radio: radioHook, gw: gw, gate: &gate, starts: &starts, dialed: &dialed,
	}
}

// restart stops the panel and starts it again on the same saved state
// and the same Graywolf. The wizard session does not survive.
func (e wizEnv) restart(t *testing.T) wizEnv {
	t.Helper()
	e.running.Close()
	if err := e.running.Wait(); err != nil {
		t.Fatal(err)
	}
	running, err := Start(context.Background(), e.st, e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.slot.r = running
	e.running = running
	e.base = running.URL
	e.client = trustClient(t, e.st.Dir()+"/tls/cert.pem")
	res, err := e.client.PostForm(running.URL+"/login", url.Values{"password": {"test-password-1"}})
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, res)
	return e
}

func (e wizEnv) post(t *testing.T, body string, form url.Values) (int, string) {
	t.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf", csrfFrom(t, body))
	res, err := e.client.PostForm(e.base+"/radio", form)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, readAll(t, res)
}

func (e wizEnv) openRadio(t *testing.T) string {
	t.Helper()
	res, err := e.client.Get(e.base + "/radio")
	if err != nil {
		t.Fatal(err)
	}
	page := readAll(t, res)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("radio page %d %s", res.StatusCode, page)
	}
	return page
}

func ic7300() wizard.Snapshot {
	byID := "/dev/serial/by-id/usb-Icom_Inc._IC-7300_02001234-if00"
	return wizard.Snapshot{
		Serials: []wizard.Serial{{
			Parent: "1-2",
			Port: devices.Port{
				Path: byID, ByID: byID, TTY: "ttyACM0", Product: "IC-7300",
				Hint: &devices.Hint{Kind: devices.KindRadio, Name: "Icom IC-7300", Rig: "Icom IC-7300"},
			},
		}},
		Sounds: []wizard.Sound{{Path: "plughw:CARD=IC7300,DEV=0", Label: "IC-7300", Parent: "1-2"}},
	}
}

func TestWizardNoWriteBeforeConfirm(t *testing.T) {
	env := startWiz(t, ic7300(), func(context.Context, string) error { return nil })
	before, err := env.st.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	page := env.openRadio(t)
	code, page := env.post(t, page, url.Values{"op": {"detect"}})
	if code != http.StatusOK || !strings.Contains(page, "Found a USB radio") || !strings.Contains(page, "IC-7300") {
		t.Fatalf("detect %d %s", code, page)
	}
	if strings.Contains(page, "Confirmed:") {
		t.Fatal("detect confirmed a step")
	}
	code, page = env.post(t, page, url.Values{"op": {"cancel"}})
	if code != http.StatusOK || !strings.Contains(page, "Canceled. Nothing was changed.") {
		t.Fatalf("cancel %d %s", code, page)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}, "frequency": {"99999"}})
	if code != http.StatusBadRequest || !strings.Contains(page, "Nothing was changed.") {
		t.Fatalf("rejected %d %s", code, page)
	}
	after, err := env.st.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if after[settings.KeyCallsign] != before[settings.KeyCallsign] || after[settings.KeyKiss] != before[settings.KeyKiss] || after[settings.KeyRadioModel] != "" || after[settings.KeyRadioFrequency] != "" {
		t.Fatalf("settings changed %#v", after)
	}
	if env.radio.n() != 0 || env.startCount() != 0 || len(env.gw.hitList()) != 0 || len(env.dialedAddrs()) != 0 {
		t.Fatalf("writes radio %d starts %d graywolf %v dialed %v", env.radio.n(), env.startCount(), env.gw.hitList(), env.dialedAddrs())
	}
}

func TestSoundPathConfirms(t *testing.T) {
	modem := newModemFake(t)
	call, err := ax25.Parse("K5LEB")
	if err != nil {
		t.Fatal(err)
	}
	node, err := link.Listen(link.Config{Local: call, Telnet: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	env := startWiz(t, ic7300(), func(_ context.Context, addr string) error {
		if addr != "127.0.0.1:8001" {
			return errDial(addr)
		}
		return node.SetKiss(modem.ln.Addr().String())
	})
	page := env.openRadio(t)
	_, page = env.post(t, page, url.Values{"op": {"detect"}})
	code, page := env.post(t, page, url.Values{"op": {"confirm"}, "frequency": {""}})
	if code != http.StatusOK || !strings.Contains(page, "dial was left alone") || !strings.Contains(page, "Confirmed:") {
		t.Fatalf("empty frequency %d %s", code, page)
	}
	if env.radio.n() != 0 {
		t.Fatal("empty frequency ran hamlib")
	}
	_, page = env.post(t, page, url.Values{"op": {"back"}})
	code, page = env.post(t, page, url.Values{"op": {"confirm"}, "frequency": {"145.070"}})
	if code != http.StatusOK || !strings.Contains(page, "Hamlib set") || !strings.Contains(page, "CAT PTT stays off") {
		t.Fatalf("radio confirm %d %s", code, page)
	}
	if strings.Contains(page, "Graywolf is running") {
		t.Fatal("radio confirm also started Graywolf")
	}
	if env.radio.n() != 1 {
		t.Fatalf("hamlib calls %d", env.radio.n())
	}
	got, err := env.st.Settings(context.Background())
	if err != nil || got[settings.KeyRadioModel] != "3073" || got[settings.KeyRadioMode] != "FM" || !strings.Contains(got[settings.KeyRadioFrequency], "145.07") {
		t.Fatalf("radio settings %#v %v", got, err)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}, "password": {"short"}, "repeat": {"short"}})
	if code != http.StatusBadRequest || env.startCount() != 0 || len(env.gw.hitList()) != 0 {
		t.Fatalf("short password %d starts %d %s", code, env.startCount(), page)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}, "password": {"test-password-1"}, "repeat": {"test-password-1"}})
	if code != http.StatusOK || !strings.Contains(page, "do not open port 8080") || env.startCount() != 1 {
		t.Fatalf("password %d starts %d %s", code, env.startCount(), page)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "audio input and output") {
		t.Fatalf("audio %d %s", code, page)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "AFSK") || !strings.Contains(page, "1200") || !strings.Contains(page, "2200") {
		t.Fatalf("channel %d %s", code, page)
	}
	if len(env.dialedAddrs()) != 0 {
		t.Fatal("dialed before the modem step")
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "not keyed") || env.gw.pttCount() != 1 {
		t.Fatalf("ptt %d count %d %s", code, env.gw.pttCount(), page)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "127.0.0.1:8001") || !strings.Contains(page, "connected mode") || !strings.Contains(page, "digipeater is off") || !strings.Contains(page, "iGate is off") {
		t.Fatalf("kiss %d %s", code, page)
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "Saved modem address 127.0.0.1:8001") || !strings.Contains(page, "Nothing is listening on 127.0.0.1:8001") {
		t.Fatalf("modem %d %s", code, page)
	}
	if gotDial := env.dialedAddrs(); len(gotDial) != 1 || gotDial[0] != "127.0.0.1:8001" {
		t.Fatalf("dialed %v", gotDial)
	}
	if !modem.sawKISS() {
		t.Fatal("fake modem did not accept KISS")
	}
	if env.gw.pttCount() != 1 || env.gw.count(http.MethodPost, "/api/channels") != 1 || env.gw.count(http.MethodPost, "/api/audio-devices") != 2 {
		t.Fatalf("graywolf hits %v ptt %d", env.gw.hitList(), env.gw.pttCount())
	}
	var channel struct {
		Mode      string `json:"mode"`
		ModemType string `json:"modem_type"`
		BitRate   uint32 `json:"bit_rate"`
		MarkFreq  uint32 `json:"mark_freq"`
		SpaceFreq uint32 `json:"space_freq"`
	}
	if err := json.Unmarshal(env.gw.reqBody("POST /api/channels"), &channel); err != nil {
		t.Fatal(err)
	}
	if channel.Mode != "packet" || channel.ModemType != "afsk" || channel.BitRate != 1200 || channel.MarkFreq != 1200 || channel.SpaceFreq != 2200 {
		t.Fatalf("channel %#v", channel)
	}
	var ptt struct {
		Method string `json:"method"`
		Device string `json:"device_path"`
	}
	if err := json.Unmarshal(env.gw.reqBody("POST /api/ptt"), &ptt); err != nil {
		t.Fatal(err)
	}
	if ptt.Method != "vox" || ptt.Device == got[settings.KeyRadioDevice] {
		t.Fatalf("ptt %#v cat %s", ptt, got[settings.KeyRadioDevice])
	}
	var kissReq struct {
		Type       string `json:"type"`
		TCPPort    int    `json:"tcp_port"`
		LocalOnly  bool   `json:"local_only"`
		Mode       string `json:"mode"`
		Connected  bool   `json:"allow_connected_mode"`
		GateTxToIs bool   `json:"gate_tx_to_is"`
	}
	if err := json.Unmarshal(env.gw.reqBody("POST /api/kiss"), &kissReq); err != nil {
		t.Fatal(err)
	}
	if kissReq.Type != "tcp" || kissReq.TCPPort != 8001 || !kissReq.LocalOnly || kissReq.Mode != "modem" || !kissReq.Connected || kissReq.GateTxToIs {
		t.Fatalf("kiss %#v", kissReq)
	}
	for _, hit := range env.gw.hitList() {
		if strings.Contains(hit, "test-tx") {
			t.Fatal(hit)
		}
	}
}

func TestInterfaceCancelLeavesSettings(t *testing.T) {
	env := startWiz(t, wizard.Snapshot{Sounds: []wizard.Sound{{
		Path: "plughw:CARD=DIGIRIG,DEV=0", Label: "Digirig", Product: "USB PnP Sound", VendorID: "0d8c", Parent: "1-4",
	}}}, func(context.Context, string) error { return nil })
	before, _ := env.st.Settings(context.Background())
	page := env.openRadio(t)
	_, page = env.post(t, page, url.Values{"op": {"detect"}})
	if !strings.Contains(page, "external sound interface") || !strings.Contains(page, "Hamlib will not be run") {
		t.Fatal(page)
	}
	code, page := env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "Confirmed:") || !strings.Contains(page, "will not be changed") || !strings.Contains(page, "Next, not applied yet:") {
		t.Fatalf("confirm %d %s", code, page)
	}
	if strings.Contains(page, "Graywolf is running") || strings.Contains(page, "password is set") {
		t.Fatal(page)
	}
	code, page = env.post(t, page, url.Values{"op": {"cancel"}})
	if code != http.StatusOK || !strings.Contains(page, "Canceled. Nothing was changed.") {
		t.Fatalf("cancel %d %s", code, page)
	}
	after, _ := env.st.Settings(context.Background())
	if after[settings.KeyKiss] != before[settings.KeyKiss] || after[settings.KeyRadioModel] != "" {
		t.Fatalf("%#v", after)
	}
	if env.startCount() != 0 || len(env.gw.hitList()) != 0 || env.radio.n() != 0 {
		t.Fatalf("writes starts %d hits %v radio %d", env.startCount(), env.gw.hitList(), env.radio.n())
	}
}

func TestTNCConfirm(t *testing.T) {
	modem := newModemFake(t)
	call, err := ax25.Parse("K5LEB")
	if err != nil {
		t.Fatal(err)
	}
	node, err := link.Listen(link.Config{Local: call, Telnet: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { node.Close() })
	addr := modem.ln.Addr().String()
	env := startWiz(t, wizard.Snapshot{KISS: []wizard.Endpoint{{Address: addr, Label: "Mobilinkd"}}}, func(_ context.Context, got string) error {
		return node.SetKiss(got)
	})
	page := env.openRadio(t)
	_, page = env.post(t, page, url.Values{"op": {"detect"}})
	if !strings.Contains(page, "hardware KISS TNC") || !strings.Contains(page, "Mobilinkd") {
		t.Fatal(page)
	}
	code, page := env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusOK || !strings.Contains(page, "Graywolf was not configured") || !strings.Contains(page, addr) {
		t.Fatalf("tnc %d %s", code, page)
	}
	got, err := env.st.Settings(context.Background())
	if err != nil || got[settings.KeyKiss] != addr {
		t.Fatalf("kiss %q %v", got[settings.KeyKiss], err)
	}
	if !modem.sawKISS() {
		t.Fatal("fake TNC did not accept KISS")
	}
	if env.startCount() != 0 || env.gw.count(http.MethodPost, "/api/channels") != 0 || env.gw.pttCount() != 0 || len(env.gw.hitList()) != 0 {
		t.Fatalf("graywolf was configured starts %d hits %v", env.startCount(), env.gw.hitList())
	}
}

func TestAmbiguousMustBeChosen(t *testing.T) {
	snap := ic7300()
	snap.Sounds = append(snap.Sounds, wizard.Sound{Path: "plughw:CARD=DIGIRIG,DEV=0", Label: "Digirig", VendorID: "0d8c", Parent: "1-4"})
	snap.KISS = []wizard.Endpoint{{Address: "127.0.0.1:9100", Label: "TNC"}}
	env := startWiz(t, snap, nil)
	page := env.openRadio(t)
	code, page := env.post(t, page, url.Values{"op": {"detect"}})
	if code != http.StatusOK || !strings.Contains(page, "Choose a USB radio") || strings.Contains(page, "Confirmed:") {
		t.Fatalf("ambiguous %d %s", code, page)
	}
	if strings.Contains(page, "Found a USB radio with built-in sound and CAT:") {
		t.Fatal("ambiguous case was auto-selected")
	}
	code, page = env.post(t, page, url.Values{"op": {"confirm"}})
	if code != http.StatusBadRequest || !strings.Contains(page, "Nothing was changed.") {
		t.Fatalf("confirm without a choice %d %s", code, page)
	}
	if env.radio.n() != 0 || env.startCount() != 0 || len(env.dialedAddrs()) != 0 {
		t.Fatal("ambiguous confirm wrote")
	}
}

func TestOnboardIsNotARadio(t *testing.T) {
	env := startWiz(t, wizard.Snapshot{Sounds: []wizard.Sound{{
		Path: "plughw:CARD=PCH,DEV=0", Label: "ALC3246 Analog", Product: "Realtek ALC3246", Onboard: true,
	}}}, nil)
	page := env.openRadio(t)
	_, page = env.post(t, page, url.Values{"op": {"detect"}})
	if strings.Contains(page, "ALC3246") || strings.Contains(page, "Found a USB radio") || strings.Contains(page, "Found an external") {
		t.Fatal(page)
	}
	if !strings.Contains(page, "not a packet radio") || !strings.Contains(page, "Plug in") {
		t.Fatal(page)
	}
}

func TestFirstHourWithoutRadio(t *testing.T) {
	env := startWiz(t, wizard.Snapshot{}, nil)
	res, err := env.client.Get(env.base + "/bulletins")
	if err != nil {
		t.Fatal(err)
	}
	board := readAll(t, res)
	if !strings.Contains(board, "Turn on the radio") || !strings.Contains(board, "Open the radio wizard") || !strings.Contains(board, "127.0.0.1:8001") || !strings.Contains(board, "0.0.0.0:8000") || !strings.Contains(board, "connected mode") {
		t.Fatal(board)
	}
	res, err = env.client.Get(env.base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	settingsPage := readAll(t, res)
	if !strings.Contains(settingsPage, "Every setting is on this page.") || !strings.Contains(settingsPage, "Open the radio wizard") {
		t.Fatal(settingsPage)
	}
	got, err := env.st.Settings(context.Background())
	if err != nil || got[settings.KeyCallsign] != "K5LEB" {
		t.Fatal(got)
	}
	list, err := env.st.ListArticles(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("bulletins %d %v", len(list), err)
	}
}

func errDial(addr string) error {
	return &dialError{addr}
}

type dialError struct{ addr string }

func (e *dialError) Error() string { return "dialed " + e.addr }
