// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package link

import (
	"fmt"
	"net"
)

func dialSerial(path string) (net.Conn, error) {
	return nil, fmt.Errorf("serial KISS is not supported on this system")
}
