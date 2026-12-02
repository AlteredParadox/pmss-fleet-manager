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
	"os"
	"strings"
)

// The screen is plain ANSI: cursor addressing per row, one SGR code per
// style, no cursor motion inside a row and no wrapping. That is deliberately
// small: the project ships one binary and no terminal library, and none of the
// boxes this talks to has to run anything.

const (
	sgrReset  = "\x1b[0m"
	sgrBold   = "\x1b[1m"
	sgrDim    = "\x1b[2m"
	sgrRed    = "\x1b[31m"
	sgrGreen  = "\x1b[32m"
	sgrYellow = "\x1b[33m"
	sgrInvert = "\x1b[7m"
)

// noColor lets a dumb terminal, a screen reader or a screenshot be readable.
func noColor() bool { return os.Getenv("NO_COLOR") != "" }

func sgr(style Style) string {
	if noColor() {
		if style == Bold {
			return sgrBold
		}
		return ""
	}
	switch style {
	case Bold:
		return sgrBold
	case Dim:
		return sgrDim
	case Good:
		return sgrGreen
	case Warn:
		return sgrYellow
	case Bad:
		return sgrRed
	case Selected:
		return sgrInvert
	}
	return ""
}

// drawScreen paints the visible rows. Every row is addressed by position, so a
// change in the number of lines can never leave a stale row behind and the
// last row can never scroll the screen.
func drawScreen(lines []Line, width, height, offset int) {
	var b strings.Builder
	b.WriteString("\x1b[H")
	for row := 0; row < height; row++ {
		fmt.Fprintf(&b, "\x1b[%d;1H", row+1)
		index := offset + row
		if index < len(lines) {
			remaining := width
			for _, cell := range lines[index].Cells {
				if remaining <= 0 {
					break
				}
				if code := sgr(cell.Style); code != "" {
					b.WriteString(code)
				}
				text := truncate(cell.Text, remaining)
				b.WriteString(text)
				b.WriteString(sgrReset)
				remaining -= runeLen(text)
			}
		}
		b.WriteString(sgrReset)
		b.WriteString("\x1b[K")
	}
	b.WriteString("\x1b[J")
	_, _ = os.Stdout.WriteString(b.String())
}
