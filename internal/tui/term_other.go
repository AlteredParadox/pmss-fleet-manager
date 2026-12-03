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

//go:build !linux && !darwin

package tui

import (
	"errors"
	"os"
)

// The server and its one release target are Linux; darwin is covered because
// an operator's laptop is a plausible place to run the TUI. Everywhere else
// the tool builds and -once still prints, and the interactive screen refuses
// instead of pretending to set a line discipline it does not know.
var errNoTerminalSupport = errors.New("the interactive screen needs a unix terminal; -once prints the same data")

type terminal struct{}

func isTerminal(*os.File) bool { return false }

func makeRaw(*os.File) (*terminal, error) { return nil, errNoTerminalSupport }

func (t *terminal) restore() {}

func termSize(*os.File) (int, int) { return 80, 24 }

func readKey(*os.File) (byte, error) { return 0, errNoTerminalSupport }
