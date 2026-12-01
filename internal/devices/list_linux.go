// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package devices

// List reads /dev and /sys and returns the USB serial ports.
func List() []Port {
	return System.Scan()
}
