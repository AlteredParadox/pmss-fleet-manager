// pmss-fleet-manager — a single-pane dashboard for Pulsed Media seedboxes.
// Copyright (C) 2026 AlteredParadox
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or (at your
// option) any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU Affero General Public License
// for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

//go:build linux || darwin

package tui

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// readKey returns one byte, folding the arrow sequences into the letters the
// loop already handles. An escape sequence is consumed to its final byte: a
// key press that leaves its tail in the buffer would otherwise be read as
// several keys, and one of those bytes could be 'q'.
func readKey(f *os.File) (byte, error) {
	b := make([]byte, 1)
	if _, err := io.ReadFull(f, b); err != nil {
		return 0, err
	}
	if b[0] != 0x1b {
		return b[0], nil
	}
	// A lone Escape (or one this reader does not know) is dropped rather than
	// treated as "back": it is also the first byte of every arrow key.
	intro, ok := readByte(f)
	if !ok {
		return 0, nil
	}
	if intro != '[' && intro != 'O' {
		return 0, nil
	}
	for i := 0; i < 16; i++ {
		c, ok := readByte(f)
		if !ok {
			return 0, nil
		}
		if c >= 0x40 && c <= 0x7e { // the final byte of a CSI or SS3 sequence
			switch c {
			case 'A':
				return 'k', nil
			case 'B':
				return 'j', nil
			}
			return 0, nil
		}
	}
	return 0, nil
}

// readByte waits briefly for one byte, so a sequence cut short cannot block
// the loop (a terminal that sent ESC alone, or a pipe that closed).
func readByte(f *os.File) (byte, bool) {
	poll := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLIN}}
	if n, err := unix.Poll(poll, 40); err != nil || n == 0 {
		return 0, false
	}
	b := make([]byte, 1)
	if _, err := io.ReadFull(f, b); err != nil {
		return 0, false
	}
	return b[0], true
}
