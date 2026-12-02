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
	"encoding/json"
	"errors"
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
	JSON    bool          // print the decoded structures as JSON and exit
	Box     string        // with JSON: one box by name or id
	Out     io.Writer     // where the print modes write; nil means os.Stdout
}

// AlertsUnavailable says -once printed the table but not the alerts. The
// screen is still useful, but a caller that checks the exit code can tell.
var AlertsUnavailable = errors.New("the alerts could not be read")

// snapshot is everything one refresh produced. The last good values are kept
// when a refresh fails, with the error beside them: a dashboard that goes away
// must not make the boxes look empty.
type snapshot struct {
	fleet     Fleet
	fleetOK   bool // the fleet read succeeded; a failure keeps the last good one
	alerts    []store.Alert
	alertsOK  bool // the alert read succeeded and its result replaces the last
	alertsErr error
	box       collect.BoxState
	boxID     int64 // which box the detail is for, 0 when none was asked
	boxErr    error // the detail failed; the fleet half may still be fine
	err       error
	at        time.Time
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
	if opts.JSON {
		return runJSON(ctx, client, opts)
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
		_, _ = io.WriteString(out, PlainText(FleetScreen(snap.fleet, snap.alerts, snap.alertsErr, width, snap.at, 0)))
		if snap.alertsErr != nil {
			return AlertsUnavailable
		}
		return nil
	}
	return runInteractive(ctx, client, opts)
}

// jsonDoc is what -json prints: the structures the screen was built from,
// already decoded, with the alert read's failure beside them rather than a
// silent empty list. It is a copy of the API's own answer, so a script gets
// the same fields the web page does.
type jsonDoc struct {
	Fleet       *Fleet            `json:"fleet,omitempty"`
	Box         *collect.BoxState `json:"box,omitempty"`
	Alerts      []store.Alert     `json:"alerts"`
	AlertsError string            `json:"alerts_error,omitempty"`
}

// runJSON prints one document. It is the third face of the same collector,
// and the only one meant for another program: no terminal codes, no styling,
// no writes. encoding/json escapes C0; C1, DEL and bidi overrides reach the
// caller unescaped, as the API sent them, so printing the document to a
// terminal needs those removed first.
func runJSON(ctx context.Context, c *Client, opts Options) error {
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	snap, err := fetch(ctx, c, 0)
	if err != nil {
		return err
	}
	doc := jsonDoc{Alerts: snap.alerts}
	if snap.alertsErr != nil {
		doc.AlertsError = snap.alertsErr.Error()
	}
	if opts.Box != "" {
		id, err := resolveBox(snap.fleet, opts.Box)
		if err != nil {
			return err
		}
		box, err := c.Box(ctx, id)
		if err != nil {
			return err
		}
		// The dashboard answers 200 with an empty state for a box it has
		// not polled yet, and the interactive page ignores an answer for
		// another box. The fleet row keeps the identity either way, where
		// a document with id 0 and no name would be a worse answer than
		// the status "pending" the row already carries.
		if box.ID != id {
			for _, row := range snap.fleet.Boxes {
				if row.ID == id {
					box = row
					break
				}
			}
		}
		doc.Box = &box
		// A box document carries its own alerts: the fleet-wide list would
		// bury them under every other box's.
		doc.Alerts = alertsOf(snap.alerts, id)
	} else {
		fleet := snap.fleet
		doc.Fleet = &fleet
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// alertsOf keeps the alerts of one box, open and resolved alike: the caller
// can sort them out, but it should not have to filter the fleet first.
func alertsOf(alerts []store.Alert, id int64) []store.Alert {
	out := make([]store.Alert, 0, len(alerts))
	for _, a := range alerts {
		if a.BoxID == id {
			out = append(out, a)
		}
	}
	return out
}

// resolveBox takes a name from the fleet, or a numeric id.
func resolveBox(f Fleet, want string) (int64, error) {
	for _, b := range f.Boxes {
		if strings.EqualFold(b.Name, want) {
			return b.ID, nil
		}
	}
	if id, err := strconv.ParseInt(want, 10, 64); err == nil {
		for _, b := range f.Boxes {
			if b.ID == id {
				return id, nil
			}
		}
	}
	return 0, fmt.Errorf("no box named %q in this fleet", want)
}

// fetch reads one snapshot. A boxID above zero also reads that box's detail.
func fetch(ctx context.Context, c *Client, boxID int64) (snapshot, error) {
	now := time.Now()
	f, err := c.State(ctx)
	if err != nil {
		// Nothing was read: the caller keeps the previous screen and shows
		// this, rather than an empty fleet that looks healthy.
		return snapshot{err: err, at: now}, err
	}
	alerts, alertsErr := c.Alerts(ctx)
	snap := snapshot{fleet: f, fleetOK: true, alerts: alerts, alertsOK: alertsErr == nil, alertsErr: alertsErr, at: now}
	if boxID > 0 {
		box, err := c.Box(ctx, boxID)
		snap.boxID = boxID
		if err != nil {
			snap.boxErr = err
		} else {
			snap.box = box
		}
	}
	return snap, nil
}

// PlainText flattens styled lines, for -once and the tests.
func PlainText(lines []Line) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteString("\n")
	}
	return b.String()
}

// mergeSnapshot replaces only the parts that were actually read. A failed
// refresh keeps the last good fleet and its age, so the error is visible
// instead of an empty table with a fresh clock.
func mergeSnapshot(last *snapshot, snap snapshot) {
	if snap.fleetOK {
		last.fleet, last.at, last.err = snap.fleet, snap.at, nil
	} else {
		last.err = snap.err
	}
	switch {
	case snap.alertsOK:
		last.alerts, last.alertsErr = snap.alerts, nil
	case snap.alertsErr != nil:
		last.alertsErr = snap.alertsErr
	}
}

// applyDetail folds a fetch result into the page of openID. An answer for any
// other box is a leftover from a previous selection and is dropped, and a
// failed read keeps the last numbers while recording the error, so a box that
// stopped answering cannot look freshly measured.
func applyDetail(page *snapshot, openID int64, snap snapshot) {
	if snap.boxID == 0 || snap.boxID != openID {
		return
	}
	if snap.boxErr != nil {
		page.boxErr = snap.boxErr
		return
	}
	if snap.box.ID != openID {
		// The dashboard answers a zero state for a box it has no poll for;
		// keep the row's summary rather than dropping the page to nothing.
		return
	}
	page.box, page.boxErr = snap.box, nil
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
			publish(updates, snap)
		}
	}()
	select {
	case wake <- struct{}{}:
	default:
	}

	view := "fleet"
	selected := 0
	openID := int64(0)
	offset := 0
	var last snapshot
	help := false

	draw := func() {
		width, height := termSize(os.Stdout)
		if width < 40 {
			width = 40
		}
		helpText := "j/k move  enter open  b back  r refresh  ? help  q quit"
		if help {
			helpText = "keys  j/k or arrows move  enter open  b back  g/G top/bottom  r refresh  q quit" +
				"  (-once prints the same without a terminal)"
		}
		footer := []Line{L(helpText, Dim)}

		if view == "fleet" {
			// Title, headings and the error banner stay put; only the rows
			// and the alerts scroll, so a long fleet never hides the columns.
			top := []Line{
				L(fleetHeader(last.fleet, width, last.at), Bold),
				{},
			}
			if last.err != nil {
				banner := "! " + last.err.Error()
				if !last.at.IsZero() {
					banner += "  (showing the fleet from " + shortAge(time.Since(last.at)) + " ago)"
				}
				top = append(top, L(banner, Bad))
			} else if last.alertsErr != nil {
				top = append(top, L("! alerts: "+last.alertsErr.Error(), Bad))
			}
			top = append(top, fleetHead(width))

			rows := FleetRows(last.fleet, last.alerts, width, selected)
			panel := alertPanel(last.alerts, last.fleet, width, 8, last.alertsErr)
			// The pinned panel is four lines: a heading, two alerts and the
			// count of the rest. Ask for two, and keep the failed read visible.
			short := alertPanel(last.alerts, last.fleet, width, 2, last.alertsErr)

			// Short fleet: the alerts sit right under the rows, where the eye
			// looks for them. Long fleet: the panel is pinned to the bottom,
			// because reaching it by scrolling past twenty boxes would be the
			// only way to read the reason the screen exists.
			if len(rows)+1+len(panel) <= height-len(top)-len(footer) {
				body := make([]Line, 0, len(rows)+1+len(panel))
				body = append(body, rows...)
				body = append(body, Line{})
				body = append(body, panel...)
				drawFrame(top, body, footer, width, height, 0)
				return
			}
			bottom := []Line{{}}
			bottom = append(bottom, short...)
			bottom = append(bottom, footer...)
			visible := height - len(top) - len(bottom)
			offset = scrollTo(offset, selected, visible)
			if maxOffset := len(rows) - visible; offset > maxOffset {
				offset = maxOffset
			}
			if offset < 0 {
				offset = 0
			}
			drawFrame(top, rows, bottom, width, height, offset)
			return
		}

		var body []Line
		if last.err != nil {
			body = append(body, L("! "+last.err.Error(), Bad))
			if last.fleet.Boxes == nil {
				body = append(body, L("  retrying every "+opts.Refresh.String(), Dim))
			}
		}
		// A failed detail read keeps the last numbers and says so: a box that
		// stopped answering must not look freshly measured.
		if last.alertsErr != nil {
			body = append(body, L("! alerts: "+last.alertsErr.Error(), Bad))
		}
		if last.boxErr != nil {
			body = append(body, L("! "+last.boxErr.Error(), Bad))
		}
		if last.box.ID != 0 && last.box.ID == openID {
			body = append(body, BoxScreen(last.box, last.alerts, width, last.at)...)
		} else if last.boxErr == nil {
			body = append(body, L("reading the box...", Dim))
		}
		visible := height - len(footer)
		if visible < 1 {
			visible = 1
		}
		if offset > len(body)-visible {
			offset = max(0, len(body)-visible)
		}
		drawFrame(nil, body, footer, width, height, offset)
	}

	clampSelection := func() {
		if selected >= len(last.fleet.Boxes) {
			selected = len(last.fleet.Boxes) - 1
		}
		if selected < 0 {
			selected = 0
		}
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case snap, ok := <-updates:
			if !ok {
				return nil
			}
			mergeSnapshot(&last, snap)
			applyDetail(&last, openID, snap)
			// A poll can shrink the fleet below the cursor; clamp here, not
			// only on the next key press, or the screen shows blank rows.
			clampSelection()
			draw()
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
					clampSelection()
					if selected < len(last.fleet.Boxes)-1 {
						selected++
					}
				} else {
					offset++
				}
			case 'k', 'p':
				if view == "fleet" {
					clampSelection()
					if selected > 0 {
						selected--
					}
				} else {
					offset = max(0, offset-1)
				}
			case 'g':
				if view == "fleet" {
					selected = 0
				} else {
					offset = 0
				}
			case 'G':
				if view == "fleet" {
					selected = max(0, len(last.fleet.Boxes)-1)
				} else {
					offset = 1 << 20
				}
			case '\r', '\n':
				if view == "fleet" && len(last.fleet.Boxes) > 0 {
					clampSelection()
					box := last.fleet.Boxes[selected]
					view, offset = "box", 0
					openID, last.box, last.boxErr = box.ID, box, nil
					want.Store(box.ID)
					poke(wake)
				}
			case 'b':
				if view == "box" {
					view, offset = "fleet", 0
					openID = 0
					want.Store(0)
				}
			case ' ':
				if view != "fleet" {
					offset += 10
				}
			}
			draw()
		}
	}
}

// publish hands a snapshot to the screen without ever blocking. This is the
// only sender, so after a non-blocking drain the buffer is empty and the send
// cannot wait; a plain receive on a full-then-emptied channel could, if the
// screen took the queued item between the two steps.
func publish(ch chan snapshot, snap snapshot) {
	select {
	case <-ch: // discard the older answer, if one is queued
	default:
	}
	select {
	case ch <- snap:
	default:
		// The screen was faster than the drain; the next tick is seconds
		// away, and this answer is already superseded.
	}
}

func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
