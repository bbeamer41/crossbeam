// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package settings

// Essential reports whether the setting is shown first on the panel.
// Every other setting stays on the same page under Advanced.
func Essential(key string) bool {
	switch key {
	case KeyCallsign, KeyName, KeyKiss:
		return true
	}
	return false
}

// PacketKey reports whether startLink reads this key when it opens the
// packet link, the modem, telnet, and bulletin forwarding.
func PacketKey(key string) bool {
	switch key {
	case KeyCallsign, KeyLinkListen, KeyLinkPeers, KeyKiss,
		KeyTelnetListen, KeyTelnetPeers, KeyFBBListen, KeyFBBPeers:
		return true
	}
	return false
}

// RestartLabel describes when a saved change waits for the next start.
// An empty label means the running process uses the change immediately.
func RestartLabel(key string) string {
	switch key {
	case KeyListen, KeyPublic, KeyLinkListen, KeyLinkPeers, KeyKiss,
		KeyTelnetListen, KeyTelnetPeers, KeyFBBListen, KeyFBBPeers, KeyMesh:
		return "Needs restart"
	case KeyCallsign:
		return "Packet connections and MeshCore need a restart"
	case KeyName:
		return "MeshCore needs a restart"
	}
	return ""
}
