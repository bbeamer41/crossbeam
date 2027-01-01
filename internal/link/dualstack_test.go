// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package link

import (
	"net"
	"runtime"
	"testing"
	"time"
)

func TestWildcardTCPAcceptsIPv4AndIPv6(t *testing.T) {
	for _, bind := range []string{"0.0.0.0:0", "[::]:0"} {
		t.Run(bind, func(t *testing.T) {
			node := listenTerm(t, Config{Telnet: bind, FBB: bind})
			probe, err := net.Listen("tcp6", "[::1]:0")
			ipv6 := err == nil
			if ipv6 {
				probe.Close()
			}
			listeners := map[string]string{"telnet": node.Telnet(), "fbb": node.FBB()}
			for kind, addr := range listeners {
				if addr == "" {
					t.Fatalf("%s did not listen on %s", kind, bind)
				}
				_, port, err := net.SplitHostPort(addr)
				if err != nil {
					t.Fatal(err)
				}
				hosts := []string{}
				if !ipv6 && bind == "[::]:0" {
					continue
				}
				if ipv6 || bind == "0.0.0.0:0" {
					hosts = append(hosts, "127.0.0.1")
				}
				if ipv6 && runtime.GOOS == "linux" {
					hosts = append(hosts, "::1")
				}
				for _, host := range hosts {
					conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 2*time.Second)
					if err != nil {
						t.Errorf("%s on %s: dial %s: %v", kind, bind, host, err)
						continue
					}
					conn.Close()
				}
			}
		})
	}
}
