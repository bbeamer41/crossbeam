// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package devices

import "path/filepath"

// List returns the /dev/serial/by-id names. Other systems have no sysfs,
// so there are no USB details or guesses.
func List() []Port {
	var out []Port
	for _, link := range byIDLinks(filepath.Join(System.Dev, "serial", "by-id")) {
		p := Port{Path: "/dev/serial/by-id/" + link.name, ByID: "/dev/serial/by-id/" + link.name}
		p.Label = label(p)
		out = append(out, p)
	}
	return out
}
