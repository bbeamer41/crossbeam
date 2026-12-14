// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package wizard

import "github.com/bbeamer41/crossbeam/internal/devices"

// ListSounds is empty off Linux.
func ListSounds() ([]Sound, error) { return nil, nil }

// Live is the port list from the existing scanner.
func Live() Snapshot {
	ports := devices.List()
	var serials []Serial
	for _, port := range ports {
		serials = append(serials, Serial{Port: port, Parent: devices.USBParent(port)})
	}
	return Snapshot{Serials: serials}
}
