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

//go:build linux

package tui

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// terminal is the saved line discipline, put back on the way out. A terminal
// left in raw mode makes the operator's shell unusable, so every exit path
// restores it, including a panic via the deferred call in runInteractive.
type terminal struct {
	fd  int
	old *unix.Termios
}

func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}

func makeRaw(f *os.File) (*terminal, error) {
	fd := int(f.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	raw := *old
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP |
		unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cflag &^= unix.CSIZE | unix.PARENB
	raw.Cflag |= unix.CS8
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return nil, err
	}
	return &terminal{fd: fd, old: old}, nil
}

func (t *terminal) restore() {
	_ = unix.IoctlSetTermios(t.fd, unix.TCSETS, t.old)
}

func termSize(f *os.File) (width, height int) {
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return 80, 24
	}
	return int(ws.Col), int(ws.Row)
}

// readKey returns one byte, folding the arrow sequences into the letters the
// loop already handles. A lone Escape is ignored: it is also the first byte of
// every sequence, so treating it as "back" would make an arrow key go back.
func readKey(f *os.File) (byte, error) {
	buf := make([]byte, 1)
	if _, err := io.ReadFull(f, buf); err != nil {
		return 0, err
	}
	if buf[0] != 0x1b {
		return buf[0], nil
	}
	poll := []unix.PollFd{{Fd: int32(f.Fd()), Events: unix.POLLIN}}
	if n, err := unix.Poll(poll, 40); err != nil || n == 0 {
		return 0, nil
	}
	seq := make([]byte, 2)
	if _, err := io.ReadFull(f, seq); err != nil {
		return 0, nil
	}
	switch string(seq) {
	case "[A":
		return 'k', nil
	case "[B":
		return 'j', nil
	}
	return 0, nil
}
