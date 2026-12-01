// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/bbeamer41/crossbeam/internal/devices"
)

// The command line reads ports through these, so tests can fake them.
var (
	listPorts   = devices.List
	detectPorts = devices.Detect
)

// cmdDevices lists the USB serial ports. With --detect it asks the ports
// no setting uses what they are. A running service does the asking, so
// it skips the ports it has open and uses its own serial permission.
func cmdDevices(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("devices", flag.ContinueOnError)
	fs.SetOutput(stderr)
	state := fs.String("state", defaultState, "state directory")
	socket := fs.String("socket", "", "unix socket path")
	detect := fs.Bool("detect", false, "ask each unused port what it is")
	port := fs.String("port", "", "with --detect, ask only this port")
	model := fs.String("model", "", "with --detect, also try this hamlib model number")
	if err := parseArgs(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "crossbeam: usage: crossbeam devices [--detect [--port PATH] [--model N]] [--state DIR | --socket PATH]")
		return 2
	}
	if !*detect && (*port != "" || *model != "") {
		fmt.Fprintln(stderr, "crossbeam: --port and --model go with --detect")
		return 2
	}
	back, code := openBackend(fs, *state, *socket, stderr, false)
	if code != 0 {
		return code
	}
	defer back.close()
	if *detect {
		fmt.Fprintln(stderr, "crossbeam: asking the ports. This can take up to 20 seconds.")
		results, err := back.detect(ctx, devices.Options{Port: *port, Model: *model})
		if err != nil {
			fmt.Fprintf(stderr, "crossbeam: %s\n", err)
			return 1
		}
		printDetect(stdout, results)
		return 0
	}
	ports, err := back.devices(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "crossbeam: %s\n", err)
		return 1
	}
	printDevices(stdout, ports)
	return 0
}

func (b *backend) devices(ctx context.Context) ([]devices.Port, error) {
	if b.st != nil {
		current, err := b.st.Settings(ctx)
		if err != nil {
			return nil, err
		}
		return devices.Mark(listPorts(), current), nil
	}
	res, err := b.do(ctx, http.MethodGet, "/api/devices", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, httpErr(res)
	}
	var body struct {
		Devices []devices.Port `json:"devices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Devices, nil
}

func (b *backend) detect(ctx context.Context, opts devices.Options) ([]devices.Result, error) {
	if b.st != nil {
		current, err := b.st.Settings(ctx)
		if err != nil {
			return nil, err
		}
		opts.Current = current
		return detectPorts(ctx, listPorts(), opts)
	}
	// Detect takes longer than the usual socket request.
	b.client.Timeout = devices.DetectTime + 10*time.Second
	res, err := b.do(ctx, http.MethodPost, "/api/devices/detect", map[string]string{"port": opts.Port, "model": opts.Model})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, httpErr(res)
	}
	var body struct {
		Results []devices.Result `json:"results"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Results, nil
}

func printDevices(stdout io.Writer, ports []devices.Port) {
	if len(ports) == 0 {
		fmt.Fprintln(stdout, "No USB serial ports are plugged in.")
		return
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PORT\tDEVICE\tDRIVER\tUSB ID\tIN USE\tGUESS")
	for _, p := range ports {
		guess := ""
		if p.Hint != nil {
			guess = "maybe " + p.Hint.Name
		}
		label := p.Label
		if label == "" {
			label = p.Path
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", p.Path, label, dash(p.Driver), dash(p.USBID()), dash(strings.Join(p.InUse, ",")), dash(guess))
	}
	tw.Flush()
}

func printDetect(stdout io.Writer, results []devices.Result) {
	if len(results) == 0 {
		fmt.Fprintln(stdout, "No USB serial ports are plugged in.")
		return
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PORT\tRESULT\tDETAIL")
	for _, r := range results {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", r.Path, r.Status, r.Detail)
	}
	tw.Flush()
}

func dash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}
