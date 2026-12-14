// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package devices

import (
	"path/filepath"
	"regexp"
	"strings"
)

// usbBus is a USB device path component, such as 1-2 or 1-2.3.
// The interface suffix 1-2:1.0 is not a parent.
var usbBus = regexp.MustCompile(`^[0-9]+-[0-9]+(\.[0-9]+)*$`)

// USBParent is the USB device that owns this serial port, such as "1-2".
// An empty string means the port is not on USB or the sysfs link is missing.
// The port is not opened.
func USBParent(p Port) string {
	if p.TTY == "" {
		return ""
	}
	return BusParent(filepath.Join("/sys/class/tty", p.TTY, "device"))
}

// BusParent reads a sysfs device link and returns the USB parent component.
// The path is not opened as a serial port.
func BusParent(link string) string {
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		resolved = link
	}
	parts := strings.Split(resolved, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if usbBus.MatchString(parts[i]) {
			return parts[i]
		}
	}
	return ""
}
