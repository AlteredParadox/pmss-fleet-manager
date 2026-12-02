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

package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The screen is laid out in runes, not display cells: an alert title in a
// script whose glyphs are two cells wide would still misalign the rows after
// it. Nothing here tries to be a full width calculator; the boxes' own names
// and numbers, which are ASCII, carry the columns.

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// isControl reports the characters a terminal obeys instead of drawing: C0,
// DEL and C1. A tab is C0 too, but it is treated as one space by sanitize.
func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}

// sanitize removes those characters from anything this screen shows. Every
// string here comes from the dashboard, which read it from a box or from an
// API: a box name carrying ESC can clear the screen, move the cursor or set
// the window title of the operator's terminal. Characters are dropped rather
// than escaped, so a cell's width is the width of what is drawn and the
// renderer's own escape codes stay the only ones on the wire.
//
// Invalid UTF-8 is replaced with U+FFFD rather than passed through: a status
// line from an HTTP server is raw bytes, and a reader that decodes them to
// control characters must not see bytes this function never inspected.
func sanitize(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, isControl) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case isControl(r):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Clean is sanitize for callers outside the package: a command that prints an
// error itself needs the same rule as the screen.
func Clean(s string) string { return sanitize(s) }

// truncate cuts a string to width runes. No ellipsis: a column that cannot
// hold the value should look obviously cut, not subtly wrong.
func truncate(s string, width int) string {
	s = sanitize(s)
	if width <= 0 {
		return ""
	}
	if runeLen(s) <= width {
		return s
	}
	runes := []rune(s)
	return string(runes[:width])
}

// pad left-aligns in width cells, truncating what does not fit.
func pad(s string, width int) string {
	s = truncate(s, width)
	return s + strings.Repeat(" ", width-runeLen(s))
}

// rpad right-aligns in width cells, for numbers that should line up on the
// right so a column of sizes is readable at a glance.
func rpad(s string, width int) string {
	s = truncate(s, width)
	return strings.Repeat(" ", width-runeLen(s)) + s
}

// humanBytes formats an IEC size with one decimal below 10 units, so 1.5T
// and 987G both read at a glance. Zero stays "0".
func humanBytes(n int64) string {
	if n <= 0 {
		return "0"
	}
	const unit = 1024
	units := []string{"B", "K", "M", "G", "T", "P"}
	value := float64(n)
	i := 0
	for value >= unit && i < len(units)-1 {
		value /= unit
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d%s", n, units[i])
	}
	if value < 10 {
		return fmt.Sprintf("%.1f%s", value, units[i])
	}
	return fmt.Sprintf("%.0f%s", value, units[i])
}

// humanRate is a transfer rate; the dashboard reports bytes per second.
func humanRate(bps float64) string {
	if bps <= 0 {
		return "0B/s"
	}
	return humanBytes(int64(bps)) + "/s"
}

// humanCount shortens a file count: the file limit is in the millions and a
// full figure would push the disk column out of the table.
func humanCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 10_000:
		return fmt.Sprintf("%.0fk", float64(n)/1_000)
	}
	return fmt.Sprint(n)
}

// shortAge is a poll age. Past a day it counts days, because the exact
// minutes of a box that stopped answering yesterday do not help.
func shortAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%.1fh", d.Hours())
	}
	return fmt.Sprintf("%.0fd", d.Hours()/24)
}
