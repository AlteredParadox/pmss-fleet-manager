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
		// NO_COLOR covers colour only. The selection has to stay visible, so
		// the row keeps its reverse video and a bold heading stays bold.
		switch style {
		case Bold:
			return sgrBold
		case Selected:
			return sgrInvert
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

// renderFrame builds the bytes for one screen. The order inside a row is
// deliberate: position the cursor, clear the row, then write. Clearing after
// the text would run the erase from the last column, where a terminal that
// just filled it holds a pending wrap, and the erase would take the character
// back, which cut the last digit of the clock in the header.
func renderFrame(top, body, bottom []Line, width, height, offset int) string {
	if height < len(top)+len(bottom)+1 {
		// Too small for both: keep the body and the footer, drop the header.
		top = nil
	}
	visible := height - len(top) - len(bottom)
	if visible < 1 {
		visible = 1
	}
	var b strings.Builder
	b.WriteString("\x1b[H")
	row := 0
	paint := func(line Line) {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[K", row+1)
		remaining := width
		for _, cell := range line.Cells {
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
		row++
	}
	for _, line := range top {
		paint(line)
	}
	for i := 0; i < visible && row < height-len(bottom); i++ {
		index := offset + i
		if index < len(body) {
			paint(body[index])
			continue
		}
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[K", row+1)
		row++
	}
	for _, line := range bottom {
		if row >= height {
			break
		}
		paint(line)
	}
	// No erase-below: every row up to height is painted above, and an erase
	// here would run from wherever the last row stopped.
	return b.String()
}

func drawFrame(top, body, bottom []Line, width, height, offset int) {
	_, _ = os.Stdout.WriteString(renderFrame(top, body, bottom, width, height, offset))
}
