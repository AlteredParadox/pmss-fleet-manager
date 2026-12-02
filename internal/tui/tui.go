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
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"pmss-fleet-manager/internal/collect"
	"pmss-fleet-manager/internal/store"
)

// Options is what the tui subcommand passes in.
type Options struct {
	API     string        // dashboard base URL
	Login   string        // user:password, empty when the dashboard has no -auth
	Refresh time.Duration // how often to read the API
	Once    bool          // print one screen as plain text and exit
	Out     io.Writer     // where -once writes; nil means os.Stdout
}

// snapshot is everything one refresh produced. The last good values are kept
// when a refresh fails, with the error beside them: a dashboard that goes away
// must not make the boxes look empty.
type snapshot struct {
	fleet  Fleet
	alerts []store.Alert
	box    collect.BoxState
	boxID  int64
	err    error
	at     time.Time
}

// Run draws the fleet until the context ends or the user quits.
func Run(ctx context.Context, opts Options) error {
	if opts.Refresh <= 0 {
		opts.Refresh = 5 * time.Second
	}
	client, err := New(opts.API, opts.Login)
	if err != nil {
		return err
	}

	// -once, or any use without a terminal, prints one screen. Pipes and cron
	// jobs get the same numbers, which is what makes the flag testable.
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	if opts.Once || !isTerminal(os.Stdout) || !isTerminal(os.Stdin) {
		snap, err := fetch(ctx, client, 0)
		if err != nil {
			return err
		}
		width := 120
		if cols, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && cols >= 40 {
			width = cols
		}
		_, _ = io.WriteString(out, PlainText(FleetScreen(snap.fleet, snap.alerts, width, snap.at, 0)))
		return nil
	}
	return runInteractive(ctx, client, opts)
}

// fetch reads one snapshot. A boxID above zero also reads that box's detail.
func fetch(ctx context.Context, c *Client, boxID int64) (snapshot, error) {
	now := time.Now()
	f, err := c.State(ctx)
	if err != nil {
		return snapshot{err: err, at: now}, err
	}
	alerts, err := c.Alerts(ctx)
	if err != nil {
		// The table is still useful without the alert panel; say so.
		return snapshot{fleet: f, err: err, at: now}, err
	}
	snap := snapshot{fleet: f, alerts: alerts, at: now}
	if boxID > 0 {
		if box, err := c.Box(ctx, boxID); err == nil {
			snap.box, snap.boxID = box, boxID
		}
	}
	return snap, nil
}

// PlainText flattens styled lines, for -once and the tests.
func PlainText(lines []Line) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(strings.TrimRight(line.Text, " "))
		b.WriteString("\n")
	}
	return b.String()
}

// BoxScreenFor is the detail screen, exported for the tests.
func BoxScreenFor(b collect.BoxState, alerts []store.Alert, width int, now time.Time) []Line {
	return BoxScreen(b, alerts, width, now)
}

func runInteractive(ctx context.Context, client *Client, opts Options) error {
	state, err := makeRaw(os.Stdin)
	if err != nil {
		return fmt.Errorf("terminal setup: %w", err)
	}
	defer state.restore()

	// Alternate screen, hidden cursor. Restored in the deferred call above and
	// again on the way out, so a panic leaves a usable shell.
	_, _ = io.WriteString(os.Stdout, "\x1b[?1049h\x1b[?25l")
	defer func() { _, _ = io.WriteString(os.Stdout, "\x1b[0m\x1b[?25h\x1b[?1049l") }()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	keys := make(chan byte, 16)
	go func() {
		defer close(keys)
		for {
			k, err := readKey(os.Stdin)
			if err != nil {
				return
			}
			select {
			case keys <- k:
			case <-ctx.Done():
				return
			}
		}
	}()

	resizes := notifyResize()
	defer stopResize(resizes)

	updates := make(chan snapshot, 1)
	var want atomic.Int64
	wake := make(chan struct{}, 1)

	go func() {
		tick := time.NewTicker(opts.Refresh)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			case <-wake:
			}
			snap, _ := fetch(ctx, client, want.Load())
			select {
			case updates <- snap:
			default: // a newer one is on its way; the oldest is the one to drop
			}
		}
	}()
	select {
	case wake <- struct{}{}:
	default:
	}

	view := "fleet"
	selected := 0
	offset := 0
	var last snapshot
	help := false

	draw := func() {
		width, height := termSize(os.Stdout)
		if width < 40 {
			width = 40
		}
		var lines []Line
		if last.err != nil {
			lines = append(lines, Line{Text: "! " + last.err.Error(), Style: Bad})
			if last.at.IsZero() || last.fleet.Boxes == nil {
				lines = append(lines, Line{Text: "  retrying every " + opts.Refresh.String(), Style: Dim})
			}
		}
		if view == "box" && last.box.ID != 0 {
			lines = append(lines, BoxScreen(last.box, last.alerts, width, last.at)...)
		} else {
			lines = append(lines, FleetScreen(last.fleet, last.alerts, width, last.at, selected)...)
		}
		lines = append(lines, Line{Text: ""})
		if help {
			lines = append(lines, []Line{
				{Text: "keys  j/k or arrows move  enter open  b back  g/G top/bottom  r refresh  q quit", Style: Dim},
				{Text: "       -once prints the same screen without a terminal", Style: Dim},
			}...)
		} else {
			lines = append(lines, Line{Text: "j/k move  enter open  b back  r refresh  ? help  q quit", Style: Dim})
		}
		if offset > 0 && offset >= len(lines) {
			offset = len(lines) - 1
		}
		drawScreen(lines, width, height, offset)
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case snap, ok := <-updates:
			if ok {
				last.fleet, last.alerts, last.at = snap.fleet, snap.alerts, snap.at
				if snap.err != nil {
					last.err = snap.err
				} else {
					last.err = nil
				}
				if snap.boxID != 0 {
					last.box, last.boxID = snap.box, snap.boxID
				}
				draw()
			}
		case <-resizes:
			draw()
		case key, ok := <-keys:
			if !ok {
				return nil
			}
			switch key {
			case 'q', 3: // q or Ctrl-C
				return nil
			case '?':
				help = !help
			case 'r':
				poke(wake)
			case 'j', 'n':
				if view == "fleet" {
					// A box can be removed from another client while this one
					// is open; clamp before indexing the new list.
					if selected >= len(last.fleet.Boxes) {
						selected = len(last.fleet.Boxes) - 1
					}
					if selected < 0 {
						selected = 0
					}
					if selected < len(last.fleet.Boxes)-1 {
						selected++
						want.Store(last.fleet.Boxes[selected].ID)
						poke(wake)
					}
				} else {
					offset++
				}
			case 'k', 'p':
				if view == "fleet" {
					if selected >= len(last.fleet.Boxes) {
						selected = len(last.fleet.Boxes) - 1
					}
					if selected < 0 {
						selected = 0
					}
					if selected > 0 {
						selected--
						want.Store(last.fleet.Boxes[selected].ID)
						poke(wake)
					}
				} else {
					offset = max(0, offset-1)
				}
			case 'g':
				offset = 0
			case 'G':
				offset = 1 << 20
			case '\r', '\n':
				if view == "fleet" && len(last.fleet.Boxes) > 0 {
					if selected >= len(last.fleet.Boxes) {
						selected = len(last.fleet.Boxes) - 1
					}
					box := last.fleet.Boxes[selected]
					view, offset = "box", 0
					want.Store(box.ID)
					last.box = box
					poke(wake)
				}
			case 'b':
				if view == "box" {
					view, offset = "fleet", 0
					want.Store(0)
				}
			case ' ':
				offset += 10
			}
			draw()
		}
	}
}

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
