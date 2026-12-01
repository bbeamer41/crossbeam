// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package devices

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// Holders names the processes that have dev open, such as
// "direwolf (pid 812)". It reads /proc and sees only the processes this
// user may inspect. Root sees all of them.
func Holders(dev string) []string {
	return holdersIn("/proc", dev, os.Getpid())
}

func holdersIn(proc, dev string, self int) []string {
	entries, err := os.ReadDir(proc)
	if err != nil || dev == "" {
		return nil
	}
	var out []string
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join(proc, entry.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || target != dev {
				continue
			}
			name := readAttr(filepath.Join(proc, entry.Name()), "comm")
			if name == "" {
				name = "a process"
			}
			if pid == self {
				name = "this Crossbeam"
			}
			out = append(out, name+" (pid "+strconv.Itoa(pid)+")")
			break
		}
	}
	sort.Strings(out)
	return out
}
