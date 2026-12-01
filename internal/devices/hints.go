// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package devices

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Hint kinds. A guess decides which probe Detect may send.
const (
	// KindRadio is a transceiver's own USB port. Detect only asks Hamlib.
	KindRadio = "radio"
	// KindCable is a CAT or PTT cable or interface. Its RTS or DTR line
	// can key a transmitter, so Detect only asks Hamlib.
	KindCable = "cable"
	// KindMesh is a board MeshCore runs on.
	KindMesh = "meshcore"
	// KindBridge is a USB serial chip used by boards and radios alike.
	KindBridge = "bridge"
)

// Hint is a guess about what is on a port. Name is shown as a guess,
// never as a fact. Rig is the Hamlib name, such as "Icom IC-7300", when
// the radio model is clear from the USB names.
type Hint struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Rig  string `json:"rig,omitempty"`
}

type idHint struct {
	vendor  string
	product string // empty matches every product of the vendor
	hint    Hint
}

// knownIDs is matched after the names. Most radios and boards use the
// same few USB chips, so an ID alone is a weak guess.
var knownIDs = []idHint{
	{"10c4", "ea60", Hint{Kind: KindBridge, Name: "CP210x: Heltec or LilyGO board, Icom radio, or Digirig"}},
	{"10c4", "ea70", Hint{Kind: KindRadio, Name: "CP2105 dual port, as on many Yaesu radios"}},
	{"0403", "6001", Hint{Kind: KindCable, Name: "FTDI FT232R, common in CAT cables"}},
	{"0403", "6010", Hint{Kind: KindCable, Name: "FTDI FT2232, common in radio interfaces"}},
	{"0403", "6015", Hint{Kind: KindCable, Name: "FTDI FT231X, common in CAT cables"}},
	{"067b", "2303", Hint{Kind: KindCable, Name: "Prolific PL2303, common in CAT cables"}},
	{"067b", "23a3", Hint{Kind: KindCable, Name: "Prolific PL2303, common in CAT cables"}},
	{"1a86", "7523", Hint{Kind: KindBridge, Name: "CH340: ESP32 board or radio cable, such as Xiegu"}},
	{"1a86", "55d4", Hint{Kind: KindMesh, Name: "CH9102: LilyGO T-Beam or similar ESP32 board"}},
	{"1a86", "55d3", Hint{Kind: KindBridge, Name: "CH343: ESP32 board or radio cable"}},
	{"303a", "", Hint{Kind: KindMesh, Name: "ESP32-S3 or C3 board on its own USB"}},
	{"239a", "", Hint{Kind: KindMesh, Name: "nRF52840 board, such as a RAK4631"}},
	{"2886", "", Hint{Kind: KindMesh, Name: "Seeed board, such as a XIAO nRF52840 or T1000-E"}},
	{"1915", "", Hint{Kind: KindMesh, Name: "Nordic nRF52 board"}},
	{"2e8a", "", Hint{Kind: KindMesh, Name: "RP2040 board"}},
}

var (
	icomModel    = regexp.MustCompile(`(?:^|[^A-Z0-9])IC-(\d{3,4}[A-Z]{0,3})(?:[^A-Z0-9]|$)`)
	kenwoodModel = regexp.MustCompile(`(?:^|[^A-Z0-9])TS-(\d{3}[A-Z]{0,2})(?:[^A-Z0-9]|$)`)
	elecraftK    = regexp.MustCompile(`(?:^|[^A-Z0-9])(KX[23]|K[34])(?:[^A-Z0-9]|$)`)
)

type nameHint struct {
	word string
	hint Hint
}

// knownNames is matched against the manufacturer, product, serial, and
// by-id name, upper case.
var knownNames = []nameHint{
	{"DIGIRIG", Hint{Kind: KindCable, Name: "Digirig interface"}},
	{"KXUSB", Hint{Kind: KindCable, Name: "Elecraft KXUSB cable"}},
	{"SIGNALINK", Hint{Kind: KindCable, Name: "SignaLink interface"}},
	{"RAK4631", Hint{Kind: KindMesh, Name: "RAK4631"}},
	{"WISBLOCK", Hint{Kind: KindMesh, Name: "RAK WisBlock"}},
	{"RAKWIRELESS", Hint{Kind: KindMesh, Name: "RAK board"}},
	{"HELTEC", Hint{Kind: KindMesh, Name: "Heltec board"}},
	{"LILYGO", Hint{Kind: KindMesh, Name: "LilyGO board"}},
	{"T-BEAM", Hint{Kind: KindMesh, Name: "LilyGO T-Beam"}},
	{"T-ECHO", Hint{Kind: KindMesh, Name: "LilyGO T-Echo"}},
	{"T-DECK", Hint{Kind: KindMesh, Name: "LilyGO T-Deck"}},
	{"XIAO", Hint{Kind: KindMesh, Name: "Seeed XIAO"}},
	{"T1000", Hint{Kind: KindMesh, Name: "Seeed T1000-E"}},
	{"WIO TRACKER", Hint{Kind: KindMesh, Name: "Seeed Wio Tracker"}},
	{"MESHCORE", Hint{Kind: KindMesh, Name: "MeshCore board"}},
}

// Guess returns what the port probably is, or nil.
func Guess(p Port) *Hint {
	text := strings.ToUpper(strings.Join([]string{p.Manufacturer, p.Product, p.Serial, filepath.Base(p.ByID)}, " "))
	if m := icomModel.FindStringSubmatch(text); m != nil {
		return &Hint{Kind: KindRadio, Name: "Icom IC-" + m[1], Rig: "Icom IC-" + m[1]}
	}
	if strings.Contains(text, "ICOM") {
		return &Hint{Kind: KindRadio, Name: "Icom radio"}
	}
	if m := kenwoodModel.FindStringSubmatch(text); m != nil && (strings.Contains(text, "KENWOOD") || strings.Contains(text, "JVC")) {
		return &Hint{Kind: KindRadio, Name: "Kenwood TS-" + m[1], Rig: "Kenwood TS-" + m[1]}
	}
	if strings.Contains(text, "KENWOOD") {
		return &Hint{Kind: KindRadio, Name: "Kenwood radio"}
	}
	for _, n := range knownNames {
		if strings.Contains(text, n.word) {
			h := n.hint
			return &h
		}
	}
	if strings.Contains(text, "ELECRAFT") {
		if m := elecraftK.FindStringSubmatch(text); m != nil {
			return &Hint{Kind: KindRadio, Name: "Elecraft " + m[1], Rig: "Elecraft " + m[1]}
		}
		return &Hint{Kind: KindRadio, Name: "Elecraft radio"}
	}
	if strings.Contains(text, "YAESU") {
		return &Hint{Kind: KindRadio, Name: "Yaesu radio"}
	}
	if strings.Contains(text, "XIEGU") {
		return &Hint{Kind: KindRadio, Name: "Xiegu radio"}
	}
	for _, k := range knownIDs {
		if k.vendor == p.VendorID && (k.product == "" || k.product == p.ProductID) {
			h := k.hint
			if p.VendorID == "10c4" && p.ProductID == "ea70" {
				// The Enhanced port (interface 00) is CAT on Yaesu radios.
				// The Standard port often keys the transmitter on RTS.
				switch p.Interface {
				case "00":
					h.Name += ", CAT port"
				case "01":
					h.Name += ", PTT port"
				}
			}
			return &h
		}
	}
	return nil
}

// label is the friendly name: the maker and product from USB, then the
// kernel name in parentheses.
func label(p Port) string {
	name := ""
	switch {
	case p.Product != "":
		name = p.Product
		if maker := firstWord(p.Manufacturer); maker != "" && !strings.Contains(strings.ToLower(p.Product), strings.ToLower(maker)) {
			name = p.Manufacturer + " " + p.Product
		}
	case p.Manufacturer != "" && p.USBID() != "":
		name = p.Manufacturer + " " + p.USBID()
	case p.USBID() != "":
		name = "USB serial " + p.USBID()
	case p.ByID != "":
		name = filepath.Base(p.ByID)
	}
	switch {
	case name == "" && p.TTY != "":
		return p.TTY
	case name == "":
		return p.Path
	case p.TTY != "":
		return name + " (" + p.TTY + ")"
	default:
		return name
	}
}

func firstWord(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	return strings.Trim(fields[0], ".,")
}

// Describe is the label with the guess and the settings that use the
// port, for a dropdown or a table.
func Describe(p Port) string {
	out := p.Label
	if out == "" {
		out = label(p)
	}
	if p.Hint != nil && !strings.Contains(strings.ToLower(out), strings.ToLower(p.Hint.Name)) {
		out += " - maybe " + p.Hint.Name
	}
	if len(p.InUse) > 0 {
		out += " - in use as " + strings.Join(p.InUse, ", ")
	}
	return out
}
