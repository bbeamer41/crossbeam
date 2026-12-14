// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package settings

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateTable(t *testing.T) {
	longName := strings.Repeat("n", 81)
	longCall := strings.Repeat("c", 65)
	cases := []struct {
		name    string
		values  map[string]string
		wantErr string
		want    map[string]string
	}{
		{
			name:   "defaults",
			values: map[string]string{},
			want: map[string]string{
				KeyCallsign:     "",
				KeyName:         "",
				KeyListen:       "",
				KeyPublic:       "false",
				KeyLinkListen:   "",
				KeyLinkPeers:    "",
				KeyKiss:         DefaultKiss,
				KeyTelnetListen: DefaultTelnetListen,
				KeyFBBListen:    DefaultFBBListen,
			},
		},
		{
			name: "private listen",
			values: map[string]string{
				KeyCallsign: " K5LEB ",
				KeyName:     "Home",
				KeyListen:   "192.168.1.20:8443",
				KeyPublic:   "false",
			},
			want: map[string]string{
				KeyCallsign: "K5LEB",
				KeyName:     "Home",
				KeyListen:   "192.168.1.20:8443",
				KeyPublic:   "false",
			},
		},
		{
			name:    "bool yes",
			values:  map[string]string{KeyPublic: "yes"},
			wantErr: "must be true or false",
		},
		{
			name:    "bool one",
			values:  map[string]string{KeyPublic: "1"},
			wantErr: "must be true or false",
		},
		{
			name:    "bool upper",
			values:  map[string]string{KeyPublic: "TRUE"},
			wantErr: "must be true or false",
		},
		{
			name:    "callsign length",
			values:  map[string]string{KeyCallsign: longCall},
			wantErr: "above the limit",
		},
		{
			name:    "name length",
			values:  map[string]string{KeyName: longName},
			wantErr: "above the limit",
		},
		{
			name:    "callsign newline",
			values:  map[string]string{KeyCallsign: "K5\nLEB"},
			wantErr: "single line",
		},
		{
			name:    "name control",
			values:  map[string]string{KeyName: "bad\x00"},
			wantErr: "control character",
		},
		{
			name:    "unknown",
			values:  map[string]string{"station.other": "x"},
			wantErr: "unknown setting",
		},
		{
			name:    "public ip",
			values:  map[string]string{KeyListen: "1.2.3.4:8443", KeyPublic: "false"},
			wantErr: "refuses public address",
		},
		{
			name: "public opt in",
			values: map[string]string{
				KeyListen: "1.2.3.4:8443",
				KeyPublic: "true",
			},
			want: map[string]string{
				KeyCallsign: "",
				KeyName:     "",
				KeyListen:   "1.2.3.4:8443",
				KeyPublic:   "true",
			},
		},
		{
			name:    "hostname saved without dns",
			values:  map[string]string{KeyListen: "panel.example:8443"},
			wantErr: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Validate(tc.values)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != nil {
				for key, value := range tc.want {
					if got[key] != value {
						t.Fatalf("%s = %q, want %q", key, got[key], value)
					}
				}
			}
		})
	}
}

func TestListenClassification(t *testing.T) {
	ok := []string{
		"",
		"10.1.2.3:8443",
		"172.16.0.1:8443",
		"192.168.1.20:8443",
		"127.0.0.1:8443",
		"[::1]:8443",
		"169.254.1.1:8443",
		"[fd00::1]:8443",
		"[fe80::1]:8443",
		"localhost:8443",
		"0.0.0.0:8443",
		"[::]:8443",
	}
	for _, listen := range ok {
		if err := ValidateListen(listen, false); err != nil {
			t.Fatalf("%s: %v", listen, err)
		}
	}
	bad := []string{
		"1.2.3.4:8443",
		"[::ffff:1.2.3.4]:8443",
		"8.8.8.8:53",
		"127.0.0.1:0",
		"192.168.1.20:8443%eth0",
		"[fe80::1%eth0]:8443",
		"not a listen",
		"192.168.1.20",
	}
	for _, listen := range bad {
		if err := ValidateListen(listen, false); err == nil {
			t.Fatalf("%s was accepted", listen)
		}
	}
	for _, listen := range []string{"0.0.0.0:8443", "[::]:8443", "8.8.8.8:53", "1.2.3.4:9"} {
		if err := ValidateListen(listen, true); err != nil {
			t.Fatalf("public %s: %v", listen, err)
		}
	}
	if err := BindAllowed("127.0.0.1:0", false); err != nil {
		t.Fatal(err)
	}
	if err := ValidateListen("127.0.0.1:0", false); err == nil {
		t.Fatal("saved port 0 was accepted")
	}
	if err := ValidateListen(strings.Repeat("a", 252)+":8443", false); err == nil {
		t.Fatal("long listen was accepted")
	}
}

func TestResolve(t *testing.T) {
	plan, err := Resolve("", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Name != "" || len(plan.Addrs) != 2 || plan.Addrs[0] != "0.0.0.0:8443" || plan.Addrs[1] != "[::]:8443" {
		t.Fatalf("auto plan %+v", plan)
	}

	_, err = Resolve("panel.example:8443", false, func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("8.8.8.8")}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "public address") {
		t.Fatalf("public name: %v", err)
	}
	_, err = Resolve("panel.example:8443", false, func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.168.1.20"), net.ParseIP("8.8.8.8")}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "public address") {
		t.Fatalf("mixed name: %v", err)
	}
	plan, err = Resolve("panel.example:8443", false, func(context.Context, string) ([]net.IP, error) {
		return []net.IP{
			net.ParseIP("192.168.1.20"),
			net.ParseIP("10.0.0.5"),
			net.ParseIP("::ffff:192.168.1.20"),
		}, nil
	})
	if err != nil || plan.Name != "panel.example" || len(plan.Addrs) != 2 || plan.Addrs[0] != "192.168.1.20:8443" || plan.Addrs[1] != "10.0.0.5:8443" {
		t.Fatalf("private name %+v %v", plan, err)
	}
	plan, err = ResolveBind("[::ffff:192.168.1.20]:0", false, nil)
	if err != nil || plan.Name != "" || len(plan.Addrs) != 1 || plan.Addrs[0] != "192.168.1.20:0" {
		t.Fatalf("mapped %+v %v", plan, err)
	}
	_, err = Resolve("[::ffff:1.2.3.4]:8443", false, nil)
	if err == nil || !strings.Contains(err.Error(), "public address") {
		t.Fatalf("mapped public: %v", err)
	}
	_, err = Resolve("missing.example:8443", false, func(context.Context, string) ([]net.IP, error) {
		return nil, &net.DNSError{Err: "no such host", Name: "missing.example", IsNotFound: true}
	})
	if err == nil || !strings.Contains(err.Error(), "cannot resolve") {
		t.Fatalf("dns failure: %v", err)
	}
}

func TestSettingsDocument(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "docs", "settings.md")
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(text)
	if len(Schema) != 40 {
		t.Fatalf("schema has %d keys", len(Schema))
	}
	for _, field := range Schema {
		if field.Label == "" {
			t.Errorf("missing label for %s", field.Key)
		}
		if !strings.Contains(doc, field.Key) {
			t.Errorf("docs/settings.md is missing %s", field.Key)
		}
		if !strings.Contains(doc, field.Help) {
			t.Errorf("docs/settings.md is missing the help for %s", field.Key)
		}
	}
}

func TestLinkSettings(t *testing.T) {
	got, err := Validate(map[string]string{
		KeyCallsign:   "k5leb-0",
		KeyLinkListen: "192.168.1.20:10093",
		KeyLinkPeers:  "w1aw-1@192.168.1.21:10093, K5LEB-2@node.example:10094",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[KeyCallsign] != "k5leb-0" || got[KeyLinkListen] != "192.168.1.20:10093" {
		t.Fatalf("stored %v", got)
	}
	if got[KeyLinkPeers] != "W1AW-1@192.168.1.21:10093 K5LEB-2@node.example:10094" {
		t.Fatalf("peers %q", got[KeyLinkPeers])
	}
	if _, err := Validate(map[string]string{KeyLinkListen: "1.2.3.4:10093", KeyCallsign: "K5LEB", KeyPublic: "false"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(map[string]string{KeyLinkListen: "0.0.0.0:10093", KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	for _, listen := range []string{"127.0.0.1:0", "224.0.0.1:10093", "192.168.1.20:10093%eth0", "not a port"} {
		if _, err := Validate(map[string]string{KeyLinkListen: listen, KeyCallsign: "K5LEB"}); err == nil {
			t.Fatalf("%s was accepted", listen)
		}
	}
	if _, err := Validate(map[string]string{KeyLinkListen: "127.0.0.1:10093", KeyCallsign: "not a call"}); err == nil {
		t.Fatal("bad callsign was accepted")
	}
	if _, err := Validate(map[string]string{KeyCallsign: "not a call"}); err == nil {
		t.Fatal("bad callsign was accepted while telnet and forwarding are on")
	}
	if _, err := Validate(map[string]string{KeyCallsign: "not a call", KeyKiss: "", KeyTelnetListen: "", KeyFBBListen: ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(map[string]string{
		KeyCallsign:  "K5LEB",
		KeyLinkPeers: "K5LEB@192.168.1.20:10093",
	}); err == nil {
		t.Fatal("self peer was accepted")
	}
	if _, err := Validate(map[string]string{KeyLinkPeers: "W1AW-1@0.0.0.0:10093"}); err == nil {
		t.Fatal("unspecified peer was accepted")
	}
	bind, err := ResolveLink("[::ffff:192.168.1.20]:10093", nil, false)
	if err != nil || bind != "192.168.1.20:10093" {
		t.Fatalf("mapped %s %v", bind, err)
	}
	if _, err := ResolveLink("127.0.0.1:0", nil, false); err == nil {
		t.Fatal("saved port 0")
	}
	if bind, err := ResolveLink("127.0.0.1:0", nil, true); err != nil || bind != "127.0.0.1:0" {
		t.Fatalf("ephemeral %s %v", bind, err)
	}
	_, err = ResolveLink("node.example:10093", func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.168.1.20"), net.ParseIP("192.168.1.21")}, nil
	}, false)
	if err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Fatalf("multi %v", err)
	}
}

func TestKissSetting(t *testing.T) {
	got, err := Validate(map[string]string{KeyCallsign: "K5LEB", KeyKiss: " 127.0.0.1:6700 "})
	if err != nil || got[KeyKiss] != "127.0.0.1:6700" {
		t.Fatalf("%q %v", got[KeyKiss], err)
	}
	if got, err = Validate(map[string]string{KeyKiss: "   "}); err != nil || got[KeyKiss] != "" {
		t.Fatalf("empty %q %v", got[KeyKiss], err)
	}
	for _, good := range []string{"/dev/ttyUSB0", "/dev/ttyACM1", "/dev/rfcomm0", "/dev/serial/by-id/usb-Mobilinkd_TNC3_ABC"} {
		got, err = Validate(map[string]string{KeyKiss: good, KeyCallsign: "K5LEB"})
		if err != nil || got[KeyKiss] != good {
			t.Fatalf("serial %q %v", good, err)
		}
		dial, err := ResolveKiss(good, nil)
		if err != nil || dial != good {
			t.Fatalf("resolve serial %s %v", dial, err)
		}
	}
	for _, bad := range []string{"127.0.0.1:0", "0.0.0.0:6700", "224.0.0.1:6700", "127.0.0.1:6700%eth0", "not a port", "/dev/pts/1", "/dev/ttyUSB0/../ttyS0", "/dev/serial/by-id/../ttyUSB0"} {
		if _, err := Validate(map[string]string{KeyKiss: bad, KeyCallsign: "K5LEB"}); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
	}
	if _, err := Validate(map[string]string{KeyKiss: "127.0.0.1:6700", KeyCallsign: "not a call"}); err == nil {
		t.Fatal("bad callsign was accepted")
	}
	dial, err := ResolveKiss("tnc.example:6700", func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	})
	if err != nil || dial != "127.0.0.1:6700" {
		t.Fatalf("resolve %s %v", dial, err)
	}
}

func TestTCPSettings(t *testing.T) {
	got, err := Validate(map[string]string{
		KeyCallsign:     "K5LEB",
		KeyTelnetListen: " 192.168.1.20:8770 ",
		KeyTelnetPeers:  "w1aw-1@192.168.1.21:8770",
		KeyFBBListen:    "192.168.1.20:6300",
		KeyFBBPeers:     "W1AW-2@node.example:6300",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[KeyTelnetListen] != "192.168.1.20:8770" || got[KeyFBBListen] != "192.168.1.20:6300" {
		t.Fatalf("listen %q %q", got[KeyTelnetListen], got[KeyFBBListen])
	}
	if got[KeyTelnetPeers] != "W1AW-1@192.168.1.21:8770" || got[KeyFBBPeers] != "W1AW-2@node.example:6300" {
		t.Fatalf("peers %q %q", got[KeyTelnetPeers], got[KeyFBBPeers])
	}
	if got, err := Validate(map[string]string{KeyCallsign: "K5LEB", KeyTelnetListen: "", KeyFBBListen: ""}); err != nil || got[KeyTelnetListen] != "" || got[KeyFBBListen] != "" {
		t.Fatalf("cleared ports %q %q %v", got[KeyTelnetListen], got[KeyFBBListen], err)
	}
	if _, err := Validate(map[string]string{KeyTelnetListen: "0.0.0.0:8770", KeyCallsign: "K5LEB"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"127.0.0.1:0", "224.0.0.1:8770", "192.168.1.20:8770%eth0", "not a port"} {
		if _, err := Validate(map[string]string{KeyTelnetListen: bad, KeyCallsign: "K5LEB"}); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
		if _, err := Validate(map[string]string{KeyFBBListen: bad, KeyCallsign: "K5LEB"}); err == nil {
			t.Fatalf("fbb %s was accepted", bad)
		}
	}
	if _, err := Validate(map[string]string{KeyFBBListen: "127.0.0.1:6300", KeyCallsign: "not a call"}); err == nil {
		t.Fatal("bad callsign was accepted")
	}
	if _, err := Validate(map[string]string{KeyCallsign: "K5LEB", KeyFBBPeers: "K5LEB@192.168.1.20:6300"}); err == nil {
		t.Fatal("self peer was accepted")
	}
	if _, err := Validate(map[string]string{KeyTelnetPeers: "W1AW-1@0.0.0.0:8770"}); err == nil {
		t.Fatal("unspecified peer was accepted")
	}
	dial, err := ResolveListen(KeyTelnetListen, "telnet.example:8770", func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}, false)
	if err != nil || dial != "127.0.0.1:8770" {
		t.Fatalf("resolve %s %v", dial, err)
	}
	if _, err := ResolveListen(KeyTelnetListen, "224.0.0.1:0", nil, true); err == nil {
		t.Fatal("multicast port 0 was accepted")
	}
	if got, err := ResolveListen(KeyFBBListen, "127.0.0.1:0", nil, true); err != nil || got != "127.0.0.1:0" {
		t.Fatalf("ephemeral %s %v", got, err)
	}
}

func TestBulletinSettings(t *testing.T) {
	got, err := Validate(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if got[KeyBulletinTo] != "ALL" || got[KeyBulletinAt] != "WW" {
		t.Fatalf("defaults %q %q", got[KeyBulletinTo], got[KeyBulletinAt])
	}
	got, err = Validate(map[string]string{KeyBulletinTo: "  texas ", KeyBulletinAt: "k5leb.#dfw.tx"})
	if err != nil {
		t.Fatal(err)
	}
	if got[KeyBulletinTo] != "TEXAS" || got[KeyBulletinAt] != "K5LEB.#DFW.TX" {
		t.Fatalf("canonical %q %q", got[KeyBulletinTo], got[KeyBulletinAt])
	}
	got, err = Validate(map[string]string{KeyBulletinTo: "", KeyBulletinAt: ""})
	if err != nil || got[KeyBulletinTo] != "ALL" || got[KeyBulletinAt] != "WW" {
		t.Fatalf("empty %v %v", got, err)
	}
	if _, err := Validate(map[string]string{KeyBulletinTo: "ALL US"}); err == nil {
		t.Fatal("space in category was accepted")
	}
	if _, err := Validate(map[string]string{KeyBulletinAt: "WW/USA"}); err == nil {
		t.Fatal("slash in distribution was accepted")
	}
}

func TestPagesSetting(t *testing.T) {
	got, err := Validate(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if got[KeyPages] != "" {
		t.Fatalf("default %q", got[KeyPages])
	}
	got, err = Validate(map[string]string{KeyPages: "  /var/lib/nomadnetwork/storage/pages/  "})
	if err != nil {
		t.Fatal(err)
	}
	if got[KeyPages] != "/var/lib/nomadnetwork/storage/pages" {
		t.Fatalf("cleaned %q", got[KeyPages])
	}
	got, err = Validate(map[string]string{KeyPages: "/var/lib/foo..bar"})
	if err != nil || got[KeyPages] != "/var/lib/foo..bar" {
		t.Fatalf("dotted name %q %v", got[KeyPages], err)
	}
	got, err = Validate(map[string]string{KeyPages: "/tmp/./pages"})
	if err != nil || got[KeyPages] != "/tmp/pages" {
		t.Fatalf("dot segment %q %v", got[KeyPages], err)
	}
	if _, err := Validate(map[string]string{KeyPages: "var/pages"}); err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("relative: %v", err)
	}
	if _, err := Validate(map[string]string{KeyPages: "/var/lib/../etc"}); err == nil || !strings.Contains(err.Error(), "clean absolute path") {
		t.Fatalf("parent: %v", err)
	}
	if _, err := Validate(map[string]string{KeyPages: "   "}); err != nil {
		t.Fatal(err)
	}
}

func TestMeshSetting(t *testing.T) {
	got, err := Validate(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if got[KeyMesh] != "" {
		t.Fatalf("default %q", got[KeyMesh])
	}
	got, err = Validate(map[string]string{KeyMesh: "  /dev/ttyACM0  "})
	if err != nil || got[KeyMesh] != "/dev/ttyACM0" {
		t.Fatalf("acm %q %v", got[KeyMesh], err)
	}
	got, err = Validate(map[string]string{KeyMesh: "/dev/ttyUSB12"})
	if err != nil || got[KeyMesh] != "/dev/ttyUSB12" {
		t.Fatalf("usb %q %v", got[KeyMesh], err)
	}
	got, err = Validate(map[string]string{KeyMesh: "/dev/serial/by-id/usb-MeshCore-123"})
	if err != nil || got[KeyMesh] != "/dev/serial/by-id/usb-MeshCore-123" {
		t.Fatalf("by-id %q %v", got[KeyMesh], err)
	}
	for _, bad := range []string{"ttyACM0", "/dev/ttyS0", "/dev/ttyACM0/extra", "/dev/../dev/ttyACM0", "/etc/passwd", "/dev/serial/by-id/../ttyACM0"} {
		if _, err := Validate(map[string]string{KeyMesh: bad}); err == nil || !strings.Contains(err.Error(), "ttyACM, ttyUSB") {
			t.Fatalf("%s: %v", bad, err)
		}
	}
}
