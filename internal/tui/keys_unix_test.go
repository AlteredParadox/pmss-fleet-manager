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
	"os"
	"testing"
)

func TestEscapeSequencesAreConsumed(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	// PageUp is ESC [ 5 ~ : a reader that stops after two bytes leaves the
	// '~' and then the following 'q' in the buffer, and the q quits.
	if _, err := w.WriteString("\x1b[5~q"); err != nil {
		t.Fatal(err)
	}
	if k, err := readKey(r); err != nil || k != 0 {
		t.Fatalf("PageUp read as %q, %v", k, err)
	}
	if k, err := readKey(r); err != nil || k != 'q' {
		t.Fatalf("the sequence leaked %q as a key", k)
	}

	// The arrows the loop does use still arrive as j and k.
	if _, err := w.WriteString("\x1b[Bj\x1b[A"); err != nil {
		t.Fatal(err)
	}
	if k, _ := readKey(r); k != 'j' {
		t.Fatalf("down arrow read as %q", k)
	}
	if k, _ := readKey(r); k != 'j' {
		t.Fatalf("the arrow leaked %q", k)
	}
	if k, _ := readKey(r); k != 'k' {
		t.Fatalf("up arrow read as %q", k)
	}
}
