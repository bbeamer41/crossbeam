// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

// Package graywolf talks to Graywolf 0.14.14 over HTTP.
// It does not open the SQLite database.
package graywolf

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

// Client is one signed-in Graywolf HTTP session.
type Client struct {
	base string
	http *http.Client
}

// Open returns a client for a base URL such as http://127.0.0.1:8080.
func Open(base string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		base: strings.TrimRight(strings.TrimSpace(base), "/"),
		http: &http.Client{Jar: jar, Timeout: 15 * time.Second},
	}
}

// EnsureUser creates the first account when Graywolf asks for one, then
// signs in. The password is not written anywhere except this request.
func (c *Client) EnsureUser(ctx context.Context, username, password string) error {
	var status struct {
		NeedsSetup bool `json:"needs_setup"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/auth/setup", nil, &status); err != nil {
		return err
	}
	body := map[string]string{"username": username, "password": password}
	if status.NeedsSetup {
		if err := c.call(ctx, http.MethodPost, "/api/auth/setup", body, nil); err != nil {
			return err
		}
	}
	return c.call(ctx, http.MethodPost, "/api/auth/login", body, nil)
}

// AudioRequest is one sound device row.
type AudioRequest struct {
	Name       string  `json:"name"`
	Direction  string  `json:"direction"`
	SourceType string  `json:"source_type"`
	DevicePath string  `json:"device_path"`
	SampleRate uint32  `json:"sample_rate"`
	Channels   uint32  `json:"channels"`
	Format     string  `json:"format"`
	GainDB     float32 `json:"gain_db"`
}

// AudioDevice is one row from GET /api/audio-devices.
type AudioDevice struct {
	ID         uint32 `json:"id"`
	Direction  string `json:"direction"`
	DevicePath string `json:"device_path"`
}

// ListAudio returns the sound devices Graywolf already has.
func (c *Client) ListAudio(ctx context.Context) ([]AudioDevice, error) {
	var out []AudioDevice
	if err := c.call(ctx, http.MethodGet, "/api/audio-devices", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// AddAudio posts one input or output device and returns its id.
func (c *Client) AddAudio(ctx context.Context, req AudioRequest) (uint32, error) {
	return c.postID(ctx, "/api/audio-devices", req)
}

// ChannelRequest is the 1200 baud AFSK packet channel.
type ChannelRequest struct {
	Name           string  `json:"name"`
	Mode           string  `json:"mode"`
	InputDeviceID  *uint32 `json:"input_device_id"`
	InputChannel   uint32  `json:"input_channel"`
	OutputDeviceID uint32  `json:"output_device_id"`
	OutputChannel  uint32  `json:"output_channel"`
	ModemType      string  `json:"modem_type"`
	BitRate        uint32  `json:"bit_rate"`
	MarkFreq       uint32  `json:"mark_freq"`
	SpaceFreq      uint32  `json:"space_freq"`
	Enabled        *bool   `json:"enabled,omitempty"`
}

// Channel is one row from GET /api/channels.
type Channel struct {
	ID             uint32  `json:"id"`
	InputDeviceID  *uint32 `json:"input_device_id"`
	OutputDeviceID uint32  `json:"output_device_id"`
	BitRate        uint32  `json:"bit_rate"`
}

// ListChannels returns the modem channels Graywolf already has.
func (c *Client) ListChannels(ctx context.Context) ([]Channel, error) {
	var out []Channel
	if err := c.call(ctx, http.MethodGet, "/api/channels", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// AddChannel posts the modem channel and returns its id.
func (c *Client) AddChannel(ctx context.Context, req ChannelRequest) (uint32, error) {
	return c.postID(ctx, "/api/channels", req)
}

// PTTRequest keys one channel. Method none is not sent. This is not a transmit.
type PTTRequest struct {
	ChannelID  uint32 `json:"channel_id"`
	Method     string `json:"method"`
	DevicePath string `json:"device_path,omitempty"`
	GPIOPin    uint32 `json:"gpio_pin,omitempty"`
}

// PTTConfig is one row from GET /api/ptt.
type PTTConfig struct {
	ChannelID uint32 `json:"channel_id"`
	Method    string `json:"method"`
}

// ListPTT returns the PTT rows Graywolf already has.
func (c *Client) ListPTT(ctx context.Context) ([]PTTConfig, error) {
	var out []PTTConfig
	if err := c.call(ctx, http.MethodGet, "/api/ptt", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetPTT posts the PTT row once. Graywolf drops outgoing frames when this row is missing.
func (c *Client) SetPTT(ctx context.Context, req PTTRequest) error {
	return c.call(ctx, http.MethodPost, "/api/ptt", req, nil)
}

// KISSRequest is the loopback KISS server in modem mode.
type KISSRequest struct {
	Type               string `json:"type"`
	TCPPort            int    `json:"tcp_port"`
	LocalOnly          bool   `json:"local_only"`
	Mode               string `json:"mode"`
	Channel            uint32 `json:"channel"`
	AllowConnectedMode bool   `json:"allow_connected_mode"`
	GateTxToIs         bool   `json:"gate_tx_to_is"`
	Enabled            *bool  `json:"enabled,omitempty"`
}

// KISSConfig is one row from GET /api/kiss.
type KISSConfig struct {
	ID      uint32 `json:"id"`
	Type    string `json:"type"`
	TCPPort int    `json:"tcp_port"`
	Channel uint32 `json:"channel"`
	Mode    string `json:"mode"`
}

// ListKISS returns the KISS listeners Graywolf already has.
func (c *Client) ListKISS(ctx context.Context) ([]KISSConfig, error) {
	var out []KISSConfig
	if err := c.call(ctx, http.MethodGet, "/api/kiss", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetKISS posts the KISS listener.
func (c *Client) SetKISS(ctx context.Context, req KISSRequest) error {
	return c.call(ctx, http.MethodPost, "/api/kiss", req, nil)
}

// SetDigipeater turns the digipeater off. my_call is omitted so Graywolf leaves it.
func (c *Client) SetDigipeater(ctx context.Context, enabled bool) error {
	body := struct {
		Enabled             bool    `json:"enabled"`
		DedupeWindowSeconds uint32  `json:"dedupe_window_seconds"`
		MyCall              *string `json:"my_call,omitempty"`
	}{Enabled: enabled, DedupeWindowSeconds: 30}
	return c.call(ctx, http.MethodPut, "/api/digipeater", body, nil)
}

// SetIGate turns the iGate off.
func (c *Client) SetIGate(ctx context.Context, enabled bool) error {
	body := struct {
		Enabled bool `json:"enabled"`
	}{Enabled: enabled}
	return c.call(ctx, http.MethodPut, "/api/igate/config", body, nil)
}

func (c *Client) postID(ctx context.Context, path string, body any) (uint32, error) {
	var out struct {
		ID uint32 `json:"id"`
	}
	if err := c.call(ctx, http.MethodPost, path, body, &out); err != nil {
		return 0, err
	}
	if out.ID == 0 {
		return 0, fmt.Errorf("Graywolf %s %s did not return an id", http.MethodPost, path)
	}
	return out.ID, nil
}

func (c *Client) call(ctx context.Context, method, path string, body, dest any) error {
	if c == nil || c.base == "" {
		return fmt.Errorf("Graywolf has no %s %s", method, path)
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Graywolf %s %s: %s. Confirm this step again when Graywolf answers.", method, path, err.Error())
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode == http.StatusNotFound {
		return fmt.Errorf("Graywolf has no %s %s", method, path)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("Graywolf %s %s returned %d", method, path, res.StatusCode)
	}
	if dest != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, dest); err != nil {
			return fmt.Errorf("Graywolf %s %s returned a response that could not be read", method, path)
		}
	}
	return nil
}
