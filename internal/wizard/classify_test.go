// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package wizard

import (
	"strings"
	"testing"

	"github.com/bbeamer41/crossbeam/internal/devices"
)

func radioPort(parent, byID, name string) Serial {
	return Serial{
		Parent: parent,
		Port: devices.Port{
			Path: byID, ByID: byID, TTY: "ttyACM0",
			Hint: &devices.Hint{Kind: devices.KindRadio, Name: name, Rig: name},
		},
	}
}

func digirigSound(parent string) Sound {
	return Sound{Path: "plughw:CARD=DIGIRIG,DEV=0", Label: "Digirig", Product: "USB PnP Sound", VendorID: "0d8c", Parent: parent}
}

func TestClassifyUSBRadio(t *testing.T) {
	rep := Classify(Snapshot{
		Serials: []Serial{radioPort("1-2", "/dev/serial/by-id/usb-Icom_Inc._IC-7300_x-if00", "Icom IC-7300")},
		Sounds:  []Sound{{Path: "plughw:CARD=IC7300,DEV=0", Label: "IC-7300", Parent: "1-2"}},
	})
	if rep.Path != PathUSB || len(rep.Choices) != 1 {
		t.Fatalf("path %q choices %v found %s", rep.Path, rep.Choices, rep.Found)
	}
	if !strings.Contains(rep.Found, "USB radio") || !strings.Contains(rep.Found, "IC-7300") {
		t.Fatal(rep.Found)
	}
}

func TestClassifyInterface(t *testing.T) {
	rep := Classify(Snapshot{Sounds: []Sound{digirigSound("1-4"), digirigSound("1-5")}})
	if rep.Path != PathInterface || len(rep.Choices) != 1 {
		t.Fatalf("path %q choices %v", rep.Path, rep.Choices)
	}
	if !strings.Contains(rep.Found, "external sound interface") || !strings.Contains(rep.Found, "dial will not be changed") {
		t.Fatal(rep.Found)
	}
	if len(rep.Iface.Sounds) != 2 {
		t.Fatalf("sounds %d", len(rep.Iface.Sounds))
	}
}

func TestClassifyInterfaceOptionalCAT(t *testing.T) {
	rep := Classify(Snapshot{
		Serials: []Serial{radioPort("1-9", "/dev/serial/by-id/usb-Icom_Inc._IC-705_x-if00", "Icom IC-705")},
		Sounds:  []Sound{digirigSound("1-4")},
	})
	if rep.Path != PathInterface || rep.USB.OK {
		t.Fatalf("path %q usb %v", rep.Path, rep.USB.OK)
	}
	if !rep.CAT.OK || rep.CAT.Device == "" {
		t.Fatalf("cat %+v", rep.CAT)
	}
}

func TestClassifyTNC(t *testing.T) {
	rep := Classify(Snapshot{Serials: []Serial{{
		Parent: "1-6",
		Port:   devices.Port{Path: "/dev/rfcomm0", Product: "Mobilinkd TNC3", TTY: "rfcomm0"},
	}}})
	if rep.Path != PathTNC || !rep.TNC.Serial {
		t.Fatalf("path %q %+v", rep.Path, rep.TNC)
	}
	if !strings.Contains(rep.Found, "hardware KISS TNC") || !strings.Contains(rep.TNC.Note, "serial") {
		t.Fatal(rep.Found)
	}
}

func TestClassifyTNCPrefersTCP(t *testing.T) {
	rep := Classify(Snapshot{
		KISS: []Endpoint{{Address: "127.0.0.1:9100", Label: "Mobilinkd"}},
		Serials: []Serial{{
			Port: devices.Port{Path: "/dev/rfcomm0", Product: "Mobilinkd TNC3"},
		}},
	})
	if rep.Path != PathTNC || rep.TNC.Serial || rep.TNC.Address != "127.0.0.1:9100" {
		t.Fatalf("%+v", rep.TNC)
	}
	if !strings.Contains(rep.TNC.Note, "TCP KISS can reach") {
		t.Fatal(rep.TNC.Note)
	}
}

func TestClassifyAmbiguous(t *testing.T) {
	rep := Classify(Snapshot{
		Serials: []Serial{radioPort("1-2", "/dev/serial/by-id/usb-Icom_Inc._IC-7300_x-if00", "Icom IC-7300")},
		Sounds: []Sound{
			{Path: "plughw:CARD=IC7300,DEV=0", Label: "IC-7300", Parent: "1-2"},
			digirigSound("1-4"),
		},
		KISS: []Endpoint{{Address: "127.0.0.1:9100", Label: "TNC"}},
	})
	if rep.Path != "" || len(rep.Choices) < 2 {
		t.Fatalf("auto-selected %q choices %v", rep.Path, rep.Choices)
	}
	if !strings.Contains(rep.Found, "Choose") {
		t.Fatal(rep.Found)
	}
}

func TestClassifyOnboardIsNotARadio(t *testing.T) {
	rep := Classify(Snapshot{Sounds: []Sound{
		{Path: "plughw:CARD=PCH,DEV=0", Label: "ALC3246 Analog", Product: "Realtek ALC3246", Onboard: true},
		{Path: "plughw:CARD=PCH,DEV=0", Label: "HDA-Intel", Product: "HDA Intel PCH"},
	}})
	if rep.Path != "" || len(rep.Choices) != 0 || !rep.None {
		t.Fatalf("path %q choices %v", rep.Path, rep.Choices)
	}
	if strings.Contains(rep.Found, "ALC3246") || strings.Contains(rep.Found, "Found a") {
		t.Fatal(rep.Found)
	}
	if !strings.Contains(rep.Found, "not a packet radio") || !strings.Contains(rep.Found, "Plug in") {
		t.Fatal(rep.Found)
	}
}

func TestPlanPTTDoesNotUseCATPort(t *testing.T) {
	cat := "/dev/serial/by-id/usb-Icom_Inc._IC-7300_x-if00"
	ptt := PlanPTT(Sound{Path: "plughw:CARD=IC7300,DEV=0", Label: "IC-7300"}, cat, nil)
	if ptt.Method != "vox" || ptt.Device == cat {
		t.Fatalf("%+v", ptt)
	}
	digi := PlanPTT(digirigSound("1-4"), cat, nil)
	if digi.Method != "cm108" || digi.GPIO != 3 || digi.Device == cat || digi.Device == "" {
		t.Fatalf("%+v", digi)
	}
	signa := PlanPTT(Sound{Label: "SignaLink", Product: "CM119", VendorID: "0d8c", Path: "plughw:CARD=SL,DEV=0"}, cat, nil)
	if signa.Method != "vox" {
		t.Fatalf("signalink %+v", signa)
	}
}

func TestLiveOnboardSoundIsNotARadio(t *testing.T) {
	sounds, err := ListSounds()
	if err != nil {
		t.Fatal(err)
	}
	var saw bool
	for _, sound := range sounds {
		blob := strings.ToUpper(sound.Label + " " + sound.Product)
		if strings.Contains(blob, "ALC3246") || strings.Contains(blob, "HDA") {
			saw = true
			if !sound.Onboard {
				t.Fatalf("onboard codec was not marked onboard: %+v", sound)
			}
		}
	}
	if !saw {
		t.Skip("this computer has no onboard HDA codec")
	}
	rep := Classify(Snapshot{Sounds: sounds})
	if rep.Path != "" || !rep.None {
		t.Fatalf("path %q found %s", rep.Path, rep.Found)
	}
	if strings.Contains(rep.Found, "ALC3246") || strings.Contains(rep.Found, "Found a") {
		t.Fatal(rep.Found)
	}
}

func TestProposalWritesNothing(t *testing.T) {
	rep := Classify(Snapshot{Sounds: []Sound{digirigSound("1-4")}})
	s := NewSession(rep)
	before := s.View()
	if before.StepID != StepAlready || !strings.Contains(before.Proposal, "Hamlib will not be run") {
		t.Fatalf("%+v", before)
	}
	if s.Client != nil || s.Index != 0 {
		t.Fatal("view changed the session")
	}
}
