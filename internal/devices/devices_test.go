// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package devices

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/settings"
)

// fakeTree builds a /dev and /sys with one CP2102 radio on ttyUSB0 (with
// a by-id link), one RAK4631 on ttyACM0 (no by-id link), and a ttyS0 that
// is not a USB port.
func fakeTree(t *testing.T) Inventory {
	t.Helper()
	root := t.TempDir()
	dev := filepath.Join(root, "dev")
	sys := filepath.Join(root, "sys")
	mkdir(t, filepath.Join(dev, "serial", "by-id"))
	touch(t, filepath.Join(dev, "ttyUSB0"), "")
	touch(t, filepath.Join(dev, "ttyACM0"), "")
	touch(t, filepath.Join(dev, "ttyS0"), "")
	link(t, "../../ttyUSB0", filepath.Join(dev, "serial", "by-id", "usb-Silicon_Labs_CP2102_USB_to_UART_Bridge_Controller_IC-7300_03001234-if00-port0"))

	usb := filepath.Join(sys, "devices", "pci0000:00", "usb1")
	radio := filepath.Join(usb, "1-1")
	attrs(t, radio, map[string]string{
		"idVendor": "10c4\n", "idProduct": "ea60\n", "manufacturer": "Silicon Labs\n",
		"product": "CP2102 USB to UART Bridge Controller\n", "serial": "IC-7300 03001234\n",
	})
	attrs(t, filepath.Join(radio, "1-1:1.0"), map[string]string{"bInterfaceNumber": "00\n"})
	port := filepath.Join(radio, "1-1:1.0", "ttyUSB0")
	mkdir(t, port)
	mkdir(t, filepath.Join(sys, "bus", "usb-serial", "drivers", "cp210x"))
	link(t, filepath.Join(sys, "bus", "usb-serial", "drivers", "cp210x"), filepath.Join(port, "driver"))

	board := filepath.Join(usb, "1-2")
	attrs(t, board, map[string]string{
		"idVendor": "239a\n", "idProduct": "8029\n", "manufacturer": "RAKwireless\n",
		"product": "WisCore RAK4631 Board\x1b[31m\n", "serial": "F00D\n",
	})
	iface := filepath.Join(board, "1-2:1.0")
	attrs(t, iface, map[string]string{"bInterfaceNumber": "00\n"})
	mkdir(t, filepath.Join(sys, "bus", "usb", "drivers", "cdc_acm"))
	link(t, filepath.Join(sys, "bus", "usb", "drivers", "cdc_acm"), filepath.Join(iface, "driver"))

	class := filepath.Join(sys, "class", "tty")
	for name, target := range map[string]string{"ttyUSB0": port, "ttyACM0": iface} {
		mkdir(t, filepath.Join(class, name))
		link(t, target, filepath.Join(class, name, "device"))
	}
	mkdir(t, filepath.Join(class, "ttyS0"))
	return Inventory{Dev: dev, Sys: sys}
}

func TestScanReadsSysfs(t *testing.T) {
	ports := fakeTree(t).Scan()
	if len(ports) != 2 {
		t.Fatalf("ports %+v", ports)
	}
	usb, acm := ports[0], ports[1]
	if usb.Path != "/dev/serial/by-id/usb-Silicon_Labs_CP2102_USB_to_UART_Bridge_Controller_IC-7300_03001234-if00-port0" || usb.ByID != usb.Path || usb.TTY != "ttyUSB0" || usb.Dev() != "/dev/ttyUSB0" {
		t.Fatalf("usb %+v", usb)
	}
	if usb.USBID() != "10c4:ea60" || usb.Driver != "cp210x" || usb.Interface != "00" || usb.Serial != "IC-7300 03001234" || usb.Manufacturer != "Silicon Labs" {
		t.Fatalf("usb sysfs %+v", usb)
	}
	if usb.Label != "Silicon Labs CP2102 USB to UART Bridge Controller (ttyUSB0)" {
		t.Fatalf("usb label %q", usb.Label)
	}
	if usb.Hint == nil || usb.Hint.Kind != KindRadio || usb.Hint.Rig != "Icom IC-7300" {
		t.Fatalf("usb hint %+v", usb.Hint)
	}
	if acm.Path != "/dev/ttyACM0" || acm.ByID != "" || acm.Driver != "cdc_acm" || acm.USBID() != "239a:8029" {
		t.Fatalf("acm %+v", acm)
	}
	if strings.ContainsAny(acm.Product, "\x1b\n") {
		t.Fatalf("control characters kept %q", acm.Product)
	}
	if strings.ContainsAny(acm.Label, "\x1b\n") || !strings.HasPrefix(acm.Label, "RAKwireless WisCore RAK4631 Board") || !strings.HasSuffix(acm.Label, "(ttyACM0)") {
		t.Fatalf("acm label %q", acm.Label)
	}
	if acm.Hint == nil || acm.Hint.Kind != KindMesh || acm.Hint.Name != "RAK4631" {
		t.Fatalf("acm hint %+v", acm.Hint)
	}
}

func TestScanWithoutSysfs(t *testing.T) {
	dir := t.TempDir()
	if got := (Inventory{Dev: filepath.Join(dir, "dev"), Sys: filepath.Join(dir, "sys")}).Scan(); len(got) != 0 {
		t.Fatalf("empty tree %+v", got)
	}
	dev := filepath.Join(dir, "dev")
	mkdir(t, filepath.Join(dev, "serial", "by-id"))
	touch(t, filepath.Join(dev, "ttyUSB3"), "")
	link(t, "../../ttyUSB3", filepath.Join(dev, "serial", "by-id", "usb-plain"))
	got := (Inventory{Dev: dev, Sys: filepath.Join(dir, "sys")}).Scan()
	if len(got) != 1 || got[0].Path != "/dev/serial/by-id/usb-plain" || got[0].TTY != "ttyUSB3" || got[0].Label != "usb-plain (ttyUSB3)" || got[0].Hint != nil {
		t.Fatalf("no sysfs %+v", got)
	}
}

func TestMarkAndMatch(t *testing.T) {
	ports := fakeTree(t).Scan()
	current := map[string]string{
		settings.KeyMesh:        "/dev/ttyUSB0",
		settings.KeyRadioDevice: "/dev/serial/by-id/usb-elsewhere",
	}
	ports = Mark(ports, current)
	if len(ports[0].InUse) != 1 || ports[0].InUse[0] != settings.KeyMesh || len(ports[1].InUse) != 0 {
		t.Fatalf("in use %+v", ports)
	}
	if p, ok := Find(ports, "/dev/ttyACM0"); !ok || p.TTY != "ttyACM0" {
		t.Fatalf("find %+v %v", p, ok)
	}
	if _, ok := Find(ports, ""); ok {
		t.Fatal("empty path matched")
	}
	if !strings.Contains(Describe(ports[0]), "in use as mesh.device") || !strings.Contains(Describe(ports[0]), "maybe Icom IC-7300") {
		t.Fatalf("describe %q", Describe(ports[0]))
	}
	if strings.Contains(Describe(ports[1]), "maybe RAK4631") {
		t.Fatalf("guess repeated %q", Describe(ports[1]))
	}
}

func TestGuess(t *testing.T) {
	cases := []struct {
		port Port
		kind string
		name string
		rig  string
	}{
		{Port{VendorID: "10c4", ProductID: "ea60", Product: "CP2102 USB to UART Bridge Controller"}, KindBridge, "CP210x: Heltec or LilyGO board, Icom radio, or Digirig", ""},
		{Port{VendorID: "10c4", ProductID: "ea60", Serial: "IC-9700 12345678"}, KindRadio, "Icom IC-9700", "Icom IC-9700"},
		{Port{ByID: "/dev/serial/by-id/usb-Icom_Inc._IC-705_12001234-if00"}, KindRadio, "Icom IC-705", "Icom IC-705"},
		{Port{VendorID: "10c4", ProductID: "ea70", Interface: "00"}, KindRadio, "CP2105 dual port, as on many Yaesu radios, CAT port", ""},
		{Port{VendorID: "10c4", ProductID: "ea70", Interface: "01"}, KindRadio, "CP2105 dual port, as on many Yaesu radios, PTT port", ""},
		{Port{Manufacturer: "JVC KENWOOD", Product: "TS-890"}, KindRadio, "Kenwood TS-890", "Kenwood TS-890"},
		{Port{Manufacturer: "Elecraft", Product: "KX3"}, KindRadio, "Elecraft KX3", "Elecraft KX3"},
		{Port{VendorID: "0403", ProductID: "6001", Product: "FT232R USB UART"}, KindCable, "FTDI FT232R, common in CAT cables", ""},
		{Port{VendorID: "10c4", ProductID: "ea60", Product: "Digirig Mobile"}, KindCable, "Digirig interface", ""},
		{Port{VendorID: "303a", ProductID: "1001"}, KindMesh, "ESP32-S3 or C3 board on its own USB", ""},
		{Port{VendorID: "1a86", ProductID: "55d4"}, KindMesh, "CH9102: LilyGO T-Beam or similar ESP32 board", ""},
		{Port{VendorID: "2886", ProductID: "8045"}, KindMesh, "Seeed board, such as a XIAO nRF52840 or T1000-E", ""},
		{Port{Manufacturer: "Heltec", Product: "HT-n5262"}, KindMesh, "Heltec board", ""},
	}
	for _, c := range cases {
		h := Guess(c.port)
		if h == nil || h.Kind != c.kind || h.Name != c.name || h.Rig != c.rig {
			t.Errorf("%+v: %+v", c.port, h)
		}
	}
	for _, p := range []Port{{}, {VendorID: "dead", ProductID: "beef"}, {Serial: "PIC-7300X"}, {Product: "TS-890"}} {
		if h := Guess(p); h != nil {
			t.Errorf("%+v guessed %+v", p, h)
		}
	}
}

func TestLabels(t *testing.T) {
	cases := map[string]Port{
		"Silicon Labs CP2102 USB to UART Bridge Controller (ttyUSB0)": {TTY: "ttyUSB0", Manufacturer: "Silicon Labs", Product: "CP2102 USB to UART Bridge Controller"},
		"FTDI FT232R USB UART (ttyUSB1)":                              {TTY: "ttyUSB1", Manufacturer: "FTDI", Product: "FTDI FT232R USB UART"},
		"WCH 1a86:7523 (ttyUSB2)":                                     {TTY: "ttyUSB2", Manufacturer: "WCH", VendorID: "1a86", ProductID: "7523"},
		"USB serial 1a86:7523 (ttyUSB2)":                              {TTY: "ttyUSB2", VendorID: "1a86", ProductID: "7523"},
		"ttyACM4":                                                     {TTY: "ttyACM4"},
		"usb-thing":                                                   {ByID: "/dev/serial/by-id/usb-thing", Path: "/dev/serial/by-id/usb-thing"},
	}
	for want, p := range cases {
		if got := label(p); got != want {
			t.Errorf("label %q, want %q", got, want)
		}
	}
}

func TestClean(t *testing.T) {
	if got := clean("  A\tB\x00C\x1b[0m\n"); got != "A B C [0m" {
		t.Fatalf("%q", got)
	}
	if got := clean(strings.Repeat("x", 100)); len(got) != 64 {
		t.Fatalf("length %d", len(got))
	}
	if got := clean("ok\xff"); got != "ok" {
		t.Fatalf("%q", got)
	}
}

func TestSerialTTY(t *testing.T) {
	for _, ok := range []string{"ttyUSB0", "ttyACM12"} {
		if !serialTTY(ok) {
			t.Errorf("%s", ok)
		}
	}
	for _, bad := range []string{"ttyS0", "ttyUSB", "ttyUSBx", "ttyAMA0", "tty", "ttyUSB12345"} {
		if serialTTY(bad) {
			t.Errorf("%s", bad)
		}
	}
}

func TestHolders(t *testing.T) {
	proc := t.TempDir()
	mkdir(t, filepath.Join(proc, "123", "fd"))
	touch(t, filepath.Join(proc, "123", "comm"), "direwolf\n")
	link(t, "/dev/ttyUSB0", filepath.Join(proc, "123", "fd", "5"))
	mkdir(t, filepath.Join(proc, "456", "fd"))
	link(t, "/dev/ttyUSB1", filepath.Join(proc, "456", "fd", "3"))
	mkdir(t, filepath.Join(proc, "self"))
	got := holdersIn(proc, "/dev/ttyUSB0", 999)
	if len(got) != 1 || got[0] != "direwolf (pid 123)" {
		t.Fatalf("%v", got)
	}
	if got := holdersIn(proc, "/dev/ttyUSB0", 123); len(got) != 1 || got[0] != "this Crossbeam (pid 123)" {
		t.Fatalf("self %v", got)
	}
	if got := holdersIn(proc, "/dev/ttyACM0", 999); len(got) != 0 {
		t.Fatalf("free %v", got)
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func touch(t *testing.T, path, text string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func attrs(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		touch(t, filepath.Join(dir, name), text)
	}
}
