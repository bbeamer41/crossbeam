// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

// Package devices lists the USB serial ports on this computer and says
// what each one probably is. Listing only reads /dev and /sys. It never
// opens a port. Detect is the one part that talks to a device.
package devices

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/bbeamer41/crossbeam/internal/settings"
)

// Port is one USB serial port.
type Port struct {
	// Path is the name to save: the /dev/serial/by-id name when there is
	// one, otherwise /dev/ttyUSBn or /dev/ttyACMn.
	Path string `json:"path"`
	// ByID is the /dev/serial/by-id name, or empty.
	ByID string `json:"by_id,omitempty"`
	// TTY is the kernel name, such as ttyUSB0. It is empty when a by-id
	// link points somewhere this package does not recognize.
	TTY          string `json:"tty,omitempty"`
	VendorID     string `json:"vendor_id,omitempty"`
	ProductID    string `json:"product_id,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Product      string `json:"product,omitempty"`
	Serial       string `json:"serial,omitempty"`
	// Interface is the USB interface number, such as 00, when known.
	Interface string `json:"interface,omitempty"`
	// Driver is the kernel driver, such as cp210x, ftdi_sio, ch341, or
	// cdc_acm.
	Driver string `json:"driver,omitempty"`
	// Hint is a guess from the USB IDs and names. It can be wrong.
	Hint *Hint `json:"hint,omitempty"`
	// InUse names the setting that already points at this port, such as
	// radio.device or mesh.device.
	InUse []string `json:"in_use,omitempty"`
	// Label is the friendly name, such as
	// "Silicon Labs CP2102 USB to UART Bridge Controller (ttyUSB0)".
	Label string `json:"label"`
}

// Inventory reads one /dev and one /sys. Tests point both at a temporary
// directory.
type Inventory struct {
	Dev string
	Sys string
}

// System is the real /dev and /sys.
var System = Inventory{Dev: "/dev", Sys: "/sys"}

// Dev is the /dev path of the port, such as /dev/ttyUSB0.
func (p Port) Dev() string {
	if p.TTY == "" {
		return ""
	}
	return "/dev/" + p.TTY
}

// USBID is vendor:product, such as 10c4:ea60, or empty.
func (p Port) USBID() string {
	if p.VendorID == "" || p.ProductID == "" {
		return ""
	}
	return p.VendorID + ":" + p.ProductID
}

// Scan lists the ports. A by-id link and its ttyUSB or ttyACM target are
// one port. A ttyUSB or ttyACM with no by-id link is listed by its /dev
// name. Nothing is opened.
func (inv Inventory) Scan() []Port {
	byTTY := map[string]*Port{}
	var ports []*Port
	for _, link := range byIDLinks(filepath.Join(inv.Dev, "serial", "by-id")) {
		p := &Port{ByID: "/dev/serial/by-id/" + link.name, Path: "/dev/serial/by-id/" + link.name, TTY: link.tty}
		if link.tty != "" {
			if _, ok := byTTY[link.tty]; ok {
				// Two by-id names for one tty. Keep the first, sorted.
				continue
			}
			byTTY[link.tty] = p
		}
		ports = append(ports, p)
	}
	for _, tty := range ttyNames(inv) {
		if _, ok := byTTY[tty]; ok {
			continue
		}
		p := &Port{Path: "/dev/" + tty, TTY: tty}
		byTTY[tty] = p
		ports = append(ports, p)
	}
	out := make([]Port, 0, len(ports))
	for _, p := range ports {
		if p.TTY != "" {
			inv.readUSB(p)
		}
		p.Hint = Guess(*p)
		p.Label = label(*p)
		out = append(out, *p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

type byIDLink struct {
	name string
	tty  string
}

func byIDLinks(dir string) []byIDLink {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []byIDLink
	for _, entry := range entries {
		name := entry.Name()
		if !safeName(name) || entry.IsDir() {
			continue
		}
		link := byIDLink{name: name}
		if target, err := os.Readlink(filepath.Join(dir, name)); err == nil {
			if tty := filepath.Base(target); serialTTY(tty) {
				link.tty = tty
			}
		}
		out = append(out, link)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// ttyNames lists ttyUSB and ttyACM from /sys/class/tty, which has an
// entry for every one the kernel made. /dev is the fallback.
func ttyNames(inv Inventory) []string {
	var names []string
	seen := map[string]bool{}
	for _, dir := range []string{filepath.Join(inv.Sys, "class", "tty"), inv.Dev} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if serialTTY(name) && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			break
		}
	}
	sort.Strings(names)
	return names
}

func serialTTY(name string) bool {
	rest, ok := strings.CutPrefix(name, "tty")
	if !ok {
		return false
	}
	switch {
	case strings.HasPrefix(rest, "USB"):
		rest = rest[3:]
	case strings.HasPrefix(rest, "ACM"):
		rest = rest[3:]
	default:
		return false
	}
	if rest == "" || len(rest) > 4 {
		return false
	}
	for _, c := range rest {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.Contains(name, "/") && !strings.Contains(name, "..")
}

// readUSB fills the USB fields from /sys/class/tty/<tty>/device. For a
// ttyUSB that is the usb-serial port, whose parent is the interface. For
// a ttyACM it is the interface. The device with idVendor is above that.
func (inv Inventory) readUSB(p *Port) {
	devLink := filepath.Join(inv.Sys, "class", "tty", p.TTY, "device")
	dir, err := filepath.EvalSymlinks(devLink)
	if err != nil {
		return
	}
	if target, err := os.Readlink(filepath.Join(dir, "driver")); err == nil {
		p.Driver = clean(filepath.Base(target))
	}
	sysRoot, _ := filepath.EvalSymlinks(inv.Sys)
	for i := 0; i < 4 && dir != "" && dir != "/" && dir != "."; i++ {
		if sysRoot != "" && !strings.HasPrefix(dir, sysRoot) {
			return
		}
		if p.Interface == "" {
			if n := readAttr(dir, "bInterfaceNumber"); n != "" {
				p.Interface = n
			}
		}
		if vid := readAttr(dir, "idVendor"); vid != "" {
			p.VendorID = strings.ToLower(vid)
			p.ProductID = strings.ToLower(readAttr(dir, "idProduct"))
			p.Manufacturer = readAttr(dir, "manufacturer")
			p.Product = readAttr(dir, "product")
			p.Serial = readAttr(dir, "serial")
			return
		}
		dir = filepath.Dir(dir)
	}
}

// readAttr reads one short sysfs file. The text comes from the device, so
// control characters are dropped and it is cut to 64 characters.
func readAttr(dir, name string) string {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 256)
	n, _ := f.Read(buf)
	return clean(string(buf[:n]))
}

func clean(text string) string {
	text = strings.ToValidUTF8(text, "")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 64 {
		text = string(r[:64])
	}
	return text
}

// Mark records which saved settings point at each port. A setting can
// name the by-id link or the /dev name of the same port.
func Mark(ports []Port, current map[string]string) []Port {
	for i := range ports {
		ports[i].InUse = nil
		for _, key := range []string{settings.KeyRadioDevice, settings.KeyMesh} {
			if Matches(ports[i], current[key]) {
				ports[i].InUse = append(ports[i].InUse, key)
			}
		}
	}
	return ports
}

// Matches reports whether a saved path names this port.
func Matches(p Port, path string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	path = filepath.Clean(path)
	if path == p.Path || (p.ByID != "" && path == p.ByID) || (p.TTY != "" && path == "/dev/"+p.TTY) {
		return true
	}
	return false
}

// Find returns the port a saved path names.
func Find(ports []Port, path string) (Port, bool) {
	for _, p := range ports {
		if Matches(p, path) {
			return p, true
		}
	}
	return Port{}, false
}
