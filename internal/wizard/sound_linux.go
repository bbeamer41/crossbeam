// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package wizard

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bbeamer41/crossbeam/internal/devices"
)

// ListSounds reads the ALSA cards. It does not open a capture device.
// The onboard HDA codec, including an ALC3246, is marked onboard.
func ListSounds() ([]Sound, error) {
	f, err := os.Open("/proc/asound/cards")
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Sound
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.Contains(line, "[") {
			continue
		}
		n, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		id := strings.Trim(fields[1], "[]")
		driver := ""
		if i := strings.Index(line, "]:"); i >= 0 {
			rest := strings.TrimSpace(line[i+2:])
			driver, _, _ = strings.Cut(rest, " - ")
		}
		codec := readFirst(filepath.Join("/proc/asound", "card"+strconv.Itoa(n), "codec#0"))
		sys := filepath.Join("/sys/class/sound", "card"+strconv.Itoa(n), "device")
		resolved, err := filepath.EvalSymlinks(sys)
		if err != nil {
			resolved = ""
		}
		parent := devices.BusParent(sys)
		vendor := readFirst(filepath.Join(resolved, "idVendor"))
		product := readFirst(filepath.Join(resolved, "idProduct"))
		onboard := onboardCard(driver, codec, resolved)
		label := strings.TrimSpace(driver)
		if codec != "" {
			if i := strings.Index(codec, ":"); i >= 0 {
				label = strings.TrimSpace(codec[i+1:])
			}
		}
		control := ""
		cp := "/dev/snd/controlC" + strconv.Itoa(n)
		if st, err := os.Stat(cp); err == nil && !st.IsDir() {
			control = cp
		}
		out = append(out, Sound{
			Path: "plughw:CARD=" + id + ",DEV=0", Label: label, Product: codec,
			VendorID: vendor, ProductID: product, Parent: parent, Control: control,
			Onboard: onboard,
		})
	}
	return out, sc.Err()
}

func onboardCard(driver, codec, sysfs string) bool {
	blob := strings.ToUpper(driver + " " + codec + " " + sysfs)
	if strings.Contains(blob, "ALC3246") || strings.Contains(blob, "HDA-INTEL") || strings.Contains(blob, "HDA INTEL") {
		return true
	}
	low := strings.ToLower(sysfs)
	return strings.Contains(low, "/pci") && !strings.Contains(low, "/usb")
}

func readFirst(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line := b
	if i := strings.IndexByte(string(b), '\n'); i >= 0 {
		line = b[:i]
	}
	return strings.TrimSpace(string(line))
}

// Live is the port list from the existing scanner plus the sound devices.
func Live() Snapshot {
	ports := devices.List()
	var serials []Serial
	for _, port := range ports {
		serials = append(serials, Serial{Port: port, Parent: devices.USBParent(port)})
	}
	sounds, _ := ListSounds()
	return Snapshot{Serials: serials, Sounds: sounds}
}
