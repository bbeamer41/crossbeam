// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

// Package wizard chooses a radio path and the words for each confirmed step.
// Classify only reads the ports and sound devices it is given. It does not
// open a port, start Graywolf, or run hamlib.
package wizard

import (
	"strings"

	"github.com/bbeamer41/crossbeam/internal/devices"
)

const (
	PathUSB       = "usb-radio"
	PathInterface = "interface"
	PathTNC       = "tnc"
)

const (
	StepRadio    = "radio"
	StepAlready  = "already"
	StepCAT      = "cat"
	StepPassword = "password"
	StepAudio    = "audio"
	StepChannel  = "channel"
	StepPTT      = "ptt"
	StepKissGW   = "kissgw"
	StepModem    = "modem"
	StepTNC      = "tnckiss"
)

// Sound is one playback or capture device. Onboard is the computer's own
// codec. That device is not a packet radio.
type Sound struct {
	Path      string
	Label     string
	Product   string
	VendorID  string
	ProductID string
	Parent    string
	Control   string
	Onboard   bool
}

// Serial is one USB serial port plus the USB parent it shares with a sound device.
type Serial struct {
	Port   devices.Port
	Parent string
}

// Endpoint is a KISS TNC the operating system already presents.
type Endpoint struct {
	Address string
	Serial  bool
	Label   string
}

// Snapshot is the port list, the sound devices, and any KISS endpoint
// already known. Tests pass a fixture. The live panel fills it from the
// existing USB scan and the sound devices.
type Snapshot struct {
	Serials []Serial
	Sounds  []Sound
	KISS    []Endpoint
}

// Report is the path Classify selected. Path is empty when the operator
// must choose, or when nothing packet-shaped is plugged in.
type Report struct {
	Path    string
	Found   string
	Choices []string
	USB     USBMatch
	Iface   IfaceMatch
	TNC     TNCMatch
	CAT     CATMatch
	None    bool
}

// USBMatch is one radio cable that presents sound and CAT.
type USBMatch struct {
	OK     bool
	Name   string
	Device string
	Rig    string
	Sound  Sound
}

// IfaceMatch is one or more external sound devices. The dial is not moved.
type IfaceMatch struct {
	OK     bool
	Sounds []Sound
	Note   string
}

// TNCMatch is a hardware KISS endpoint. PTT stays inside the TNC.
type TNCMatch struct {
	OK      bool
	Address string
	Serial  bool
	Label   string
	Note    string
}

// CATMatch is an optional frequency step on the interface path.
type CATMatch struct {
	OK     bool
	Name   string
	Device string
	Rig    string
}

// PTT is one Graywolf keying method. Device is never the CAT serial port.
type PTT struct {
	Method string
	Device string
	GPIO   uint32
	Note   string
}

// Classify tells a USB radio, an external sound interface, and a hardware
// KISS TNC apart. More than one kind is not auto-selected.
func Classify(in Snapshot) Report {
	sounds := externalSounds(in.Sounds)
	used := map[int]bool{}
	var usb USBMatch
	for _, serial := range in.Serials {
		if !radioSerial(serial) || serial.Parent == "" {
			continue
		}
		for i, sound := range sounds {
			if used[i] || sound.Parent == "" || sound.Parent != serial.Parent {
				continue
			}
			if !usb.OK {
				usb = USBMatch{
					OK: true, Name: radioName(serial), Device: catDevice(serial),
					Rig: radioRig(serial), Sound: sound,
				}
			}
			used[i] = true
			break
		}
	}
	var iface []Sound
	for i, sound := range sounds {
		if used[i] {
			continue
		}
		iface = append(iface, sound)
	}
	consumed := map[string]bool{}
	if usb.OK && usb.Device != "" {
		consumed[usb.Device] = true
	}
	var tcp []Endpoint
	var serialTNC []Endpoint
	for _, ep := range in.KISS {
		if strings.TrimSpace(ep.Address) == "" {
			continue
		}
		if ep.Serial || strings.HasPrefix(ep.Address, "/") {
			serialTNC = append(serialTNC, ep)
			continue
		}
		tcp = append(tcp, ep)
	}
	for _, serial := range in.Serials {
		dev := catDevice(serial)
		if dev == "" || consumed[dev] || !tncSerial(serial) {
			continue
		}
		serialTNC = append(serialTNC, Endpoint{Address: dev, Serial: true, Label: tncLabel(serial)})
	}
	var tnc TNCMatch
	switch {
	case len(tcp) > 0:
		tnc = TNCMatch{
			OK: true, Address: tcp[0].Address, Label: labelOr(tcp[0].Label, tcp[0].Address),
			Note: "TCP KISS can reach this TNC, so the serial port is not used.",
		}
	case len(serialTNC) > 0:
		tnc = TNCMatch{
			OK: true, Address: serialTNC[0].Address, Serial: true,
			Label: labelOr(serialTNC[0].Label, serialTNC[0].Address),
			Note:  "TCP KISS cannot reach this TNC, so Crossbeam will open the serial KISS device.",
		}
	}
	var cat CATMatch
	for _, serial := range in.Serials {
		dev := catDevice(serial)
		if dev == "" || consumed[dev] || !radioSerial(serial) {
			continue
		}
		cat = CATMatch{OK: true, Name: radioName(serial), Device: dev, Rig: radioRig(serial)}
		break
	}
	var choices []string
	if usb.OK {
		choices = append(choices, PathUSB)
	}
	if len(iface) > 0 {
		choices = append(choices, PathInterface)
	}
	if tnc.OK {
		choices = append(choices, PathTNC)
	}
	rep := Report{Choices: choices, USB: usb, TNC: tnc, CAT: cat}
	if len(iface) > 0 {
		rep.Iface = IfaceMatch{
			OK: true, Sounds: iface,
			Note: "The radio dial will not be changed. The radio should already be on your local packet frequency. Hamlib will not be run.",
		}
	}
	switch len(choices) {
	case 0:
		rep.None = true
		rep.Found = "No packet radio was found. Plug in a USB radio, a USB sound interface, or a KISS TNC, then choose Detect. The onboard sound device is not a packet radio."
	case 1:
		rep.Path = choices[0]
		rep.Found = foundOne(rep)
	default:
		rep.Found = "Found more than one kind of hardware. Choose a USB radio, an external sound interface, or a hardware KISS TNC."
	}
	return rep
}

func foundOne(rep Report) string {
	switch rep.Path {
	case PathUSB:
		return "Found a USB radio with built-in sound and CAT: " + rep.USB.Name + "."
	case PathInterface:
		return "Found an external sound interface: " + soundLabel(rep.Iface.Sounds[0]) + ". The radio should already be on your local packet frequency. The dial will not be changed."
	case PathTNC:
		return "Found a hardware KISS TNC: " + rep.TNC.Label + ". " + rep.TNC.Note
	default:
		return ""
	}
}

func externalSounds(in []Sound) []Sound {
	var out []Sound
	for _, sound := range in {
		if onboardSound(sound) {
			continue
		}
		if sound.Parent == "" && !knownInterface(sound) {
			continue
		}
		out = append(out, sound)
	}
	return out
}

func onboardSound(sound Sound) bool {
	if sound.Onboard {
		return true
	}
	blob := strings.ToUpper(sound.Label + " " + sound.Product + " " + sound.Path)
	return strings.Contains(blob, "ALC3246") || strings.Contains(blob, "HDA-INTEL") || strings.Contains(blob, "HDA INTEL")
}

func knownInterface(sound Sound) bool {
	blob := strings.ToUpper(sound.Label + " " + sound.Product + " " + sound.Path)
	for _, word := range []string{"DIGIRIG", "SIGNALINK", "CM108", "CM119", "C-MEDIA", "USB PNP", "USB AUDIO", "USB SOUND"} {
		if strings.Contains(blob, word) {
			return true
		}
	}
	return strings.EqualFold(sound.VendorID, "0d8c")
}

func radioSerial(serial Serial) bool {
	hint := serial.Port.Hint
	if hint == nil {
		return false
	}
	if hint.Kind == devices.KindRadio {
		return true
	}
	return hint.Rig != "" && hint.Kind != devices.KindCable
}

func radioName(serial Serial) string {
	if serial.Port.Hint != nil && serial.Port.Hint.Name != "" {
		return serial.Port.Hint.Name
	}
	if serial.Port.Product != "" {
		return serial.Port.Product
	}
	return serial.Port.Label
}

func radioRig(serial Serial) string {
	if serial.Port.Hint == nil {
		return ""
	}
	if serial.Port.Hint.Rig != "" {
		return serial.Port.Hint.Rig
	}
	return serial.Port.Hint.Name
}

func catDevice(serial Serial) string {
	if serial.Port.ByID != "" {
		return serial.Port.ByID
	}
	return serial.Port.Path
}

func tncSerial(serial Serial) bool {
	if radioSerial(serial) {
		return false
	}
	parts := []string{serial.Port.Path, serial.Port.ByID, serial.Port.Label, serial.Port.Product, serial.Port.Manufacturer}
	if serial.Port.Hint != nil {
		parts = append(parts, serial.Port.Hint.Name)
	}
	blob := strings.ToUpper(strings.Join(parts, " "))
	return strings.Contains(blob, "MOBILINKD") || strings.Contains(blob, "KISS") || strings.Contains(blob, "TNC")
}

func tncLabel(serial Serial) string {
	if serial.Port.Product != "" {
		return serial.Port.Product
	}
	if serial.Port.Label != "" {
		return serial.Port.Label
	}
	return catDevice(serial)
}

func soundLabel(sound Sound) string {
	if sound.Label != "" {
		return sound.Label
	}
	if sound.Product != "" {
		return sound.Product
	}
	return sound.Path
}

func labelOr(label, fallback string) string {
	if strings.TrimSpace(label) != "" {
		return label
	}
	return fallback
}

// PlanPTT picks a Graywolf PTT method that is already supported.
// An unconfigured PTT line drops outgoing frames. CAT PTT stays off,
// and the device is never the hamlib serial port.
func PlanPTT(sound Sound, cat string, serials []Serial) PTT {
	blob := strings.ToUpper(sound.Label + " " + sound.Product + " " + sound.Path)
	if strings.Contains(blob, "SIGNALINK") {
		return PTT{Method: "vox", Note: "PTT uses VOX on the SignaLink. Turn VOX on at the interface. CAT PTT stays off."}
	}
	if cm108Sound(sound) {
		dev := sound.Control
		if dev == "" {
			dev = sound.Path
		}
		if dev != "" && dev == cat {
			return PTT{}
		}
		return PTT{
			Method: "cm108", Device: dev, GPIO: 3,
			Note: "PTT uses CM108 GPIO pin 3 on the sound device. CAT PTT stays off. Hamlib is not pointed at this device.",
		}
	}
	for _, serial := range serials {
		dev := catDevice(serial)
		if dev == "" || dev == cat {
			continue
		}
		hint := serial.Port.Hint
		name := strings.ToUpper(serial.Port.Label + " " + serial.Port.Product)
		if (hint != nil && hint.Kind == devices.KindCable) || strings.Contains(name, "PTT") {
			return PTT{
				Method: "serial_rts", Device: dev,
				Note: "PTT uses RTS on " + dev + ". That port is not the CAT port. CAT PTT stays off.",
			}
		}
	}
	return PTT{Method: "vox", Note: "PTT uses VOX. Turn VOX on at the radio. CAT PTT stays off. Hamlib keeps the CAT port and does not key."}
}

func cm108Sound(sound Sound) bool {
	if strings.EqualFold(sound.VendorID, "0d8c") {
		return true
	}
	blob := strings.ToUpper(sound.Label + " " + sound.Product + " " + sound.Path)
	for _, word := range []string{"CM108", "CM119", "DIGIRIG", "C-MEDIA", "USB PNP"} {
		if strings.Contains(blob, word) {
			return true
		}
	}
	return false
}

// Steps is the confirm order for a path. The password step is the first
// one that starts Graywolf. The interface path says the dial stays put
// before that.
func Steps(path string, optionalCAT bool) []string {
	switch path {
	case PathUSB:
		return []string{StepRadio, StepPassword, StepAudio, StepChannel, StepPTT, StepKissGW, StepModem}
	case PathInterface:
		steps := []string{StepAlready}
		if optionalCAT {
			steps = append(steps, StepCAT)
		}
		return append(steps, StepPassword, StepAudio, StepChannel, StepPTT, StepKissGW, StepModem)
	case PathTNC:
		return []string{StepTNC}
	default:
		return nil
	}
}

// PathLabel is the button text for a path id.
func PathLabel(path string) string {
	switch path {
	case PathUSB:
		return "USB radio with built-in sound and CAT"
	case PathInterface:
		return "External sound interface"
	case PathTNC:
		return "Hardware KISS TNC"
	default:
		return path
	}
}
