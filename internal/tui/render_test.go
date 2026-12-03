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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"pmss-fleet-manager/internal/collect"
	"pmss-fleet-manager/internal/store"
)

func render(lines []Line) string { return PlainText(lines) }

func TestFleetFitsTheTerminal(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for _, width := range []int{80, 100, 120} {
		out := render(FleetScreen(fleetFixture(), nil, nil, width, now, 0))
		for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if len([]rune(line)) > width {
				t.Errorf("width %d: line is %d runes: %q", width, len([]rune(line)), line)
			}
		}
		if !strings.Contains(out, "luonto") || !strings.Contains(out, "homebase") {
			t.Errorf("width %d: a box name is missing:\n%s", width, out)
		}
	}
}

func TestFleetKeepsTheEssentialsWhenNarrow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	out := render(FleetScreen(fleetFixture(), nil, nil, 40, now, 0))
	for _, want := range []string{"BOX", "STATUS", "ALERTS", "luonto", "online"} {
		if !strings.Contains(out, want) {
			t.Errorf("narrow table lost %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "RATES") {
		t.Errorf("narrow table kept a column it should have dropped:\n%s", out)
	}
}

func TestFleetShowsTheNumbers(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	out := render(FleetScreen(fleetFixture(), nil, nil, 120, now, 0))
	for _, want := range []string{"20%", "25%", "rev 42"} {
		if !strings.Contains(out, want) {
			t.Errorf("fleet is missing %q:\n%s", want, out)
		}
	}
}

func TestAlertsComeBeforeNothingAndCarryTheirBox(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	alerts := []store.Alert{
		{ID: 1, BoxID: 2, Severity: "warn", Title: "qBittorrent is not running", Active: true, UpdatedAt: now.Add(-time.Minute)},
		{ID: 2, BoxID: 1, Severity: "bad", Title: "disk at 96%", Active: true, UpdatedAt: now},
		{ID: 3, BoxID: 1, Severity: "bad", Title: "resolved thing", Active: false, UpdatedAt: now},
		{ID: 4, BoxID: 1, Severity: "warn", Title: "acked thing", Active: true, Acked: true, UpdatedAt: now},
	}
	out := render(FleetScreen(fleetFixture(), alerts, nil, 120, now, 0))
	if strings.Contains(out, "resolved thing") {
		t.Errorf("a resolved alert is on the screen:\n%s", out)
	}
	disk := strings.Index(out, "disk at 96%")
	if disk < 0 {
		t.Fatalf("the bad alert is missing:\n%s", out)
	}
	acked := strings.Index(out, "acked thing")
	if acked >= 0 && acked < disk {
		t.Errorf("an acknowledged alert is listed before an open one:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "disk at 96%") && !strings.HasPrefix(strings.TrimSpace(line), "luonto") {
			t.Errorf("the alert does not name its box: %q", line)
		}
	}
}

func TestLongNamesAreCutNotWrapped(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	f := Fleet{Boxes: []collect.BoxState{{
		ID: 1, Name: "a-very-long-box-name-that-cannot-fit", Status: "online", Enabled: true,
	}}}
	out := render(FleetScreen(f, nil, nil, 100, now, 0))
	if strings.Contains(out, "that-cannot-fit") {
		t.Errorf("the name was not truncated:\n%s", out)
	}
	if !strings.Contains(out, "a-very-long-") {
		t.Errorf("the visible part of the name is missing:\n%s", out)
	}
}

func TestBoxScreenShowsTheDetails(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	box := fleetFixture().Boxes[0]
	box.Plan = "Dragon-R 4T"
	box.Renewal = "2027-01-14"
	box.HostSys = collect.HostState{Load1: 1.5, NCPU: 13, Distro: "Debian 12", UptimeSec: 86400 * 13}
	box.LastOK = now.Add(-time.Minute)
	box.Qbt.Version = "5.3.0"
	box.Qbt.Leeching = 2
	box.Qbt.Seeding = 733
	box.Qbt.Connection = "connected"
	box.Disk.FilesSoft = 4_900_000
	box.Disk.FilesUsed = 149_000

	out := render(BoxScreen(box, nil, 120, now))
	for _, want := range []string{"luonto", "Dragon-R 4T", "5.3.0", "735 torrents", "Debian 12", "149k"} {
		if !strings.Contains(out, want) {
			t.Errorf("box screen is missing %q:\n%s", want, out)
		}
	}
}

func TestBoxScreenSaysWhenSomethingIsBroken(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	box := fleetFixture().Boxes[1]
	box.LastError = "ssh: connection refused"
	out := render(BoxScreen(box, nil, 120, now))
	if !strings.Contains(out, "connection refused") {
		t.Errorf("the last error is not shown:\n%s", out)
	}
	if !strings.Contains(out, "offline") {
		t.Errorf("the status is not shown:\n%s", out)
	}
}

func TestSanitizeDropsWhatATerminalObeys(t *testing.T) {
	got := sanitize("a\x1b[2Jb\x07c\td\x7fe")
	if got != "a[2Jbc de" {
		t.Fatalf("sanitize = %q", got)
	}
}

func TestSanitizeReplacesInvalidUTF8(t *testing.T) {
	for _, in := range []string{
		"500 boom\x9b" + "2J", // lone C1 byte, invalid UTF-8, no control rune
		"panic: bad\xff",
		"\x80\x81",
	} {
		got := sanitize(in)
		if !utf8.ValidString(got) {
			t.Fatalf("sanitize(%q) = %q, still invalid UTF-8", in, got)
		}
		if !strings.ContainsRune(got, utf8.RuneError) {
			t.Fatalf("sanitize(%q) = %q, no replacement rune", in, got)
		}
	}
}

func TestRemoteTextCannotReachTheTerminal(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	f := Fleet{Boxes: []collect.BoxState{{
		ID: 1, Name: "box\x1b[2Jname", Status: "online", Enabled: true,
		LastError: "ssh: \x1b]0;pwned\x07refused",
		Qbt:       collect.QbtState{Total: 3},
	}}}
	alerts := []store.Alert{{
		ID: 1, BoxID: 1, Severity: "bad", Title: "alert\x1b[31mtitle", Active: true,
	}}

	out := render(FleetScreen(f, alerts, nil, 100, now, 0))
	for _, r := range out {
		if r == 0x1b || r == 0x07 {
			t.Fatalf("a control character reached the output: %q", out)
		}
	}
	if !strings.Contains(out, "box[2Jname") {
		t.Errorf("the visible part of the name is missing:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if len([]rune(line)) > 100 {
			t.Errorf("a control character changed the width: %q", line)
		}
	}
}

func TestScrollToKeepsTheSelectionVisible(t *testing.T) {
	cases := []struct{ offset, index, visible, want int }{
		{0, 0, 20, 0},
		{0, 19, 20, 0},
		{0, 20, 20, 1},
		{10, 5, 20, 5},
		{0, 45, 20, 26},
		{0, 3, 1, 3},
		{0, 0, 0, 0},
	}
	for _, c := range cases {
		if got := scrollTo(c.offset, c.index, c.visible); got != c.want {
			t.Errorf("scrollTo(%d, %d, %d) = %d, want %d", c.offset, c.index, c.visible, got, c.want)
		}
	}
}

func TestDetailUpdatesOnlyFollowTheOpenBox(t *testing.T) {
	page := snapshot{box: collect.BoxState{ID: 7, Name: "seven"}}
	applyDetail(&page, 7, snapshot{boxID: 9, box: collect.BoxState{ID: 9, Name: "nine"}})
	if page.box.ID != 7 {
		t.Fatalf("a stale answer replaced the open box: %+v", page.box)
	}
	applyDetail(&page, 7, snapshot{boxID: 7, boxErr: errors.New("404 Not Found")})
	if page.box.ID != 7 || page.boxErr == nil {
		t.Fatalf("a failed read lost the last numbers or hid the error: %+v", page)
	}
	applyDetail(&page, 7, snapshot{boxID: 7, box: collect.BoxState{ID: 7, Name: "seven v2"}})
	if page.box.Name != "seven v2" || page.boxErr != nil {
		t.Fatalf("a good answer did not replace the page: %+v", page)
	}
	// Back in the fleet, no detail is open: nothing may land.
	page = snapshot{box: collect.BoxState{ID: 7}}
	applyDetail(&page, 0, snapshot{boxID: 7, box: collect.BoxState{ID: 7, Name: "later"}})
	if page.box.Name == "later" {
		t.Fatal("a detail landed while no box was open")
	}
}

func columnByTitle(t *testing.T, title string) column {
	t.Helper()
	for _, c := range fleetColumns {
		if c.title == title {
			return c
		}
	}
	t.Fatalf("no %s column", title)
	return column{}
}

func TestUnknownIOWaitIsNotZero(t *testing.T) {
	io := columnByTitle(t, "IO")
	box := collect.BoxState{Status: "online", Enabled: true}
	box.HostSys.CPUOK = false
	if got, _ := fleetCell(io, box, 0); got != "-" {
		t.Fatalf("unframed iowait rendered as %q", got)
	}
	box.HostSys.CPUOK = true
	box.HostSys.CPUIOWaitPct = 3.5
	if got, _ := fleetCell(io, box, 0); got != "3.5%" {
		t.Fatalf("known iowait rendered as %q", got)
	}
}

func TestTorrentCountAddsBothClients(t *testing.T) {
	torr := columnByTitle(t, "TORR")
	both := collect.BoxState{Status: "online", Enabled: true}
	both.Qbt.Total, both.Rt.Total = 700, 35
	if got, _ := fleetCell(torr, both, 0); got != "735" {
		t.Fatalf("a box running both clients shows %q, want the sum the web page shows", got)
	}
	if got, _ := fleetCell(torr, collect.BoxState{}, 0); got != "-" {
		t.Fatalf("a box with no torrents shows %q", got)
	}
}

func TestHostCPUIsNotLabelledAsTheHostLoad(t *testing.T) {
	box := collect.BoxState{CPU: collect.CPUState{OK: true, Pct: 12, HostPct: 4, HostCPUs: 13}}
	// Below the framed /proc/stat poll: HostPct is the slice's share of the
	// host, and saying "host 4% busy" would call a loaded host idle.
	if got := cpuDetail(box); strings.Contains(got, "busy") || !strings.Contains(got, "slice 4% of 13 host cores") {
		t.Fatalf("cpuDetail = %q", got)
	}
	box.HostSys = collect.HostState{CPUOK: true, CPUBusyPct: 71, CPUIOWaitPct: 2}
	got := cpuDetail(box)
	if !strings.Contains(got, "host busy 71%") || strings.Contains(got, "slice") {
		t.Fatalf("a framed poll does not show the host's own load: %q", got)
	}
}

func TestRAMFallsBackToChargedUsage(t *testing.T) {
	box := collect.BoxState{RAM: collect.RAMState{OK: true, UsedBytes: 5 << 30, LimitBytes: 8 << 30, Pct: 63}}
	// memory.stat had no RSS, so the poller computed Pct from the charged
	// usage; the figure beside it must be the same one.
	if got := ramDetail(box); !strings.Contains(got, "5.0G of 8.0G (63%)") {
		t.Fatalf("ramDetail = %q", got)
	}
	box.RAM.RSSBytes = 2 << 30
	if got := ramDetail(box); !strings.Contains(got, "2.0G of 8.0G") {
		t.Fatalf("ramDetail with RSS = %q", got)
	}
}

func TestAnUnreadableProcessListDoesNotCallAnAppDown(t *testing.T) {
	box := collect.BoxState{Apps: collect.AppsState{
		OK: true, ArgsKnown: false, Watched: []string{"autobrr"},
	}}
	if got := appsDetail(box); strings.Contains(got, "down") || !strings.Contains(got, "unknown") {
		t.Fatalf("appsDetail = %q, want unknown rather than down", got)
	}
	// A list that was read but cut short is just as partial: the reason
	// must not claim the list went unread.
	truncated := collect.BoxState{Apps: collect.AppsState{
		OK: true, ArgsKnown: true, Truncated: true, Watched: []string{"autobrr"},
	}}
	if got := appsDetail(truncated); !strings.Contains(got, "unknown: the process list was incomplete") {
		t.Fatalf("appsDetail on a truncated list = %q", got)
	}
	box.Apps.ArgsKnown = true
	box.Apps.Apps = []collect.AppView{{Key: "autobrr", Name: "autobrr", Watched: true}}
	if got := appsDetail(box); !strings.Contains(got, "down: autobrr") {
		t.Fatalf("a readable list that misses the app is down: %q", got)
	}
}

func TestHostLineSaysWhenNothingWasPolled(t *testing.T) {
	box := collect.BoxState{ID: 1, Name: "new", Status: "pending", Enabled: true}
	if got := hostDetail(box); got != "not polled yet" {
		t.Fatalf("hostDetail = %q", got)
	}
}

func TestMissingRateSampleIsNotZero(t *testing.T) {
	box := collect.BoxState{ID: 1, Name: "luonto"}
	// A failed poll clears Rates and keeps the box: there is no figure to
	// show, and "0B/s" would read as an idle client.
	if got := ratesDetail(box); got != "unknown" {
		t.Fatalf("ratesDetail with no sample = %q, want unknown", got)
	}
	box.Rates = collect.RateState{Source: "qbt"}
	if got := ratesDetail(box); !strings.Contains(got, "up 0B/s, down 0B/s") {
		t.Fatalf("a measured idle client shows %q, want zeros", got)
	}
}

func TestStoppedOrUnreachableRtIsNotZeroTorrents(t *testing.T) {
	box := collect.BoxState{ID: 1, Name: "luonto", Qbt: collect.QbtState{Enabled: false}}
	box.Rt = collect.RtState{Enabled: true, Disabled: true}
	if got := clientDetail(box); strings.Contains(got, "0 torrents") || !strings.Contains(got, "stopped") {
		t.Fatalf("a client stopped on purpose shows %q", got)
	}
	box.Rt = collect.RtState{Enabled: true, Error: "dial unix: no such file"}
	if got := clientDetail(box); !strings.Contains(got, "not responding") || strings.Contains(got, "0 torrents") {
		t.Fatalf("an SCGI failure shows %q", got)
	}
	box.Rt = collect.RtState{Enabled: true, Reachable: true, Total: 12}
	if got := clientDetail(box); !strings.Contains(got, "12 torrents") {
		t.Fatalf("a reachable client shows %q", got)
	}
}

func TestBothClientsAreReported(t *testing.T) {
	box := collect.BoxState{ID: 1, Name: "luonto"}
	box.Qbt = collect.QbtState{Enabled: true, ProcessUp: true, Reachable: true, Total: 700}
	box.Rt = collect.RtState{Enabled: true, Reachable: true, Total: 12}
	got := clientDetail(box)
	if !strings.Contains(got, "700 torrents") || !strings.Contains(got, "12 torrents") {
		t.Fatalf("both enabled clients show %q, want both counts", got)
	}

	box.Rt = collect.RtState{Enabled: true, Error: "dial unix: no such file"}
	got = clientDetail(box)
	if !strings.Contains(got, "700 torrents") || !strings.Contains(got, "rtorrent not responding") {
		t.Fatalf("qBittorrent up and rTorrent down shows %q", got)
	}

	box.Qbt = collect.QbtState{Enabled: true}
	box.Rt = collect.RtState{Enabled: true, Disabled: true}
	if got := clientDetail(box); !strings.Contains(got, "qBittorrent not running") || !strings.Contains(got, "rtorrent stopped") {
		t.Fatalf("neither client answering shows %q, want both reasons", got)
	}
}

func TestUnreachableQbtShowsNoCount(t *testing.T) {
	// Process up, WebUI did not answer: the poller left the counts at zero,
	// which is not a measurement.
	box := collect.BoxState{ID: 1, Name: "luonto"}
	box.Qbt = collect.QbtState{Enabled: true, ProcessUp: true, Version: "v5.0.1", Error: "login failed"}
	got := clientDetail(box)
	if strings.Contains(got, "torrents") || !strings.Contains(got, "qBittorrent v5.0.1 not responding: login failed") {
		t.Fatalf("clientDetail = %q, want not responding without a count", got)
	}
}

func TestPlanRenewsOnTheEffectiveDate(t *testing.T) {
	box := collect.BoxState{Plan: "Dragon-R 4T"}
	box.Service = &collect.ServiceInfo{Status: "active", NextDue: "2027-02-01"}
	if got := planDetail(box); !strings.Contains(got, "renews 2027-02-01") {
		t.Fatalf("an active service's due date is the renewal, got %q", got)
	}
	box.Renewal = "2027-01-14"
	if got := planDetail(box); !strings.Contains(got, "renews 2027-01-14") {
		t.Fatalf("a manual date wins, got %q", got)
	}
	box.Renewal = ""
	box.Service.Status = "cancelled"
	if got := planDetail(box); strings.Contains(got, "renews") {
		t.Fatalf("a cancelled service has no renewal ahead, got %q", got)
	}
}

func TestNoColorKeepsTheSelectionVisible(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if got := sgr(Selected); got != sgrInvert {
		t.Fatalf("sgr(Selected) under NO_COLOR = %q, want reverse video", got)
	}
	if got := sgr(Bad); got != "" {
		t.Fatalf("sgr(Bad) under NO_COLOR = %q, want no colour", got)
	}
	frame := renderFrame(nil, FleetRows(fleetFixture(), nil, 120, 1), nil, 120, 10, 0)
	if !strings.Contains(frame, sgrInvert) {
		t.Fatal("the selected row is not distinguishable under NO_COLOR")
	}
}

func TestFailedRefreshKeepsTheLastGoodFleet(t *testing.T) {
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	last := snapshot{fleet: fleetFixture(), alerts: []store.Alert{{ID: 1}}, at: at}
	failed := snapshot{err: errors.New("dial tcp: timeout"), at: at.Add(time.Minute)}
	mergeSnapshot(&last, failed)
	if len(last.fleet.Boxes) != 2 {
		t.Fatalf("a failed refresh emptied the fleet: %d boxes", len(last.fleet.Boxes))
	}
	if !last.at.Equal(at) {
		t.Fatalf("a failed refresh moved the timestamp to %v", last.at)
	}
	if last.err == nil {
		t.Fatal("the failure is not shown")
	}
	if len(last.alerts) != 1 {
		t.Fatal("a failed refresh dropped the alerts")
	}

	// The alert read alone can fail; the table must stay, with its warning.
	mergeSnapshot(&last, snapshot{fleet: last.fleet, fleetOK: true, alertsErr: errors.New("alerts 500"), at: at.Add(2 * time.Minute)})
	if len(last.alerts) != 1 || last.alertsErr == nil {
		t.Fatalf("an alerts failure dropped the alerts or hid its error: %+v", last)
	}
	if last.err != nil {
		t.Fatalf("a successful fleet read kept the old error: %v", last.err)
	}
}

func TestDetailWithNoStateKeepsTheSummary(t *testing.T) {
	page := snapshot{box: collect.BoxState{ID: 7, Name: "seven", Status: "online"}}
	applyDetail(&page, 7, snapshot{boxID: 7, box: collect.BoxState{}})
	if page.box.ID != 7 || page.box.Name != "seven" {
		t.Fatalf("a zero state replaced the page: %+v", page.box)
	}
}

func TestFrameClearsBeforeWriting(t *testing.T) {
	now := time.Date(2026, 12, 2, 15, 4, 5, 0, time.UTC)
	lines := FleetScreen(fleetFixture(), nil, nil, 80, now, 0)
	frame := renderFrame(nil, lines, nil, 80, 12, 0)

	// The header right-aligns the clock in the last column. Clearing after
	// the text would run from that column, where the terminal holds a pending
	// wrap, and take the last digit back: the screen showed 15:04:0.
	for i := 0; ; {
		j := strings.Index(frame[i:], "\x1b[K")
		if j < 0 {
			break
		}
		pos := i + j
		if pos == 0 || frame[pos-1] != 'H' {
			t.Fatalf("an erase at byte %d follows text instead of a cursor move", pos)
		}
		i = pos + len("\x1b[K")
	}

	if !strings.Contains(frame, now.Format("15:04:05")) {
		t.Fatalf("the clock is not in the frame:\n%q", frame)
	}
}

func TestPublishNeverBlocks(t *testing.T) {
	ch := make(chan snapshot, 1)
	ch <- snapshot{} // full: the screen has not caught up

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 100000; i++ {
			publish(ch, snapshot{})
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("publish blocked; the poller would stop")
	}

	// With nobody reading, the newest answer is the one that stays.
	newest := snapshot{at: time.Unix(42, 0)}
	publish(ch, newest)
	if got := <-ch; !got.at.Equal(newest.at) {
		t.Fatalf("the queue kept an older snapshot: %v", got.at)
	}
}

func TestPinnedPanelCountsWhatItHides(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var alerts []store.Alert
	for i := 0; i < 5; i++ {
		alerts = append(alerts, store.Alert{
			ID: int64(i + 1), BoxID: 1, Severity: "warn", Title: fmt.Sprintf("alert %d", i),
			Active: true, UpdatedAt: now.Add(time.Duration(i) * time.Minute),
		})
	}
	panel := alertLines(alerts, fleetFixture(), 100, 2)
	if len(panel) != 4 {
		t.Fatalf("pinned panel has %d lines, want heading, two alerts and a count", len(panel))
	}
	if !strings.Contains(panel[3].String(), "and 3 more") {
		t.Fatalf("the panel hides three alerts without saying so: %q", panel[3].String())
	}

	// The pinned panel is what the long-fleet screen builds: a failed alert
	// read must reach it, not only the banner above the table.
	unavailable := alertPanel(alerts, fleetFixture(), 100, 2, errors.New("alerts 500"))
	if got := unavailable[0].String(); !strings.Contains(got, "alerts unavailable") {
		t.Fatalf("a failed alert read printed %q", got)
	}
}

func TestNeverReachedBoxDoesNotLookMeasured(t *testing.T) {
	// Polled, and every poll failed: LastPoll is set, no measurement exists.
	box := collect.BoxState{ID: 1, Name: "seven", Status: "offline", LastPoll: time.Now()}
	if got := hostDetail(box); got != "never reachable yet" {
		t.Fatalf("hostDetail = %q with no successful poll", got)
	}
	screen := render(BoxScreen(box, nil, 100, time.Now()))
	if strings.Contains(screen, "106751d") {
		t.Fatalf("the age of the zero time reached the page:\n%s", screen)
	}
}

func TestOnceFailsWhenOnlyTheAlertsAreMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(fleetFixture())
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	var out strings.Builder
	err := Run(context.Background(), Options{API: srv.URL, Once: true, Out: &out})
	if err == nil {
		t.Fatal("a failed alert read exited cleanly, so a cron job cannot tell")
	}
	if !strings.Contains(out.String(), "luonto") {
		t.Fatalf("the table was not printed:\n%s", out.String())
	}
}

func TestAnEmptyIOWaitWindowIsNotZero(t *testing.T) {
	// A reboot after a polling gap: the hour holds samples, the last 15
	// minutes none. The 15-minute mean is unknown, not a measured 0%.
	box := collect.BoxState{ID: 1, Name: "seven", Status: "online", LastPoll: time.Now(), LastOK: time.Now()}
	box.HostSys.IOWait = collect.IOWaitState{Avg60: 4.2, N60: 12}
	got := hostDetail(box)
	if !strings.Contains(got, "iowait 15m - 60m 4.2%") {
		t.Fatalf("hostDetail = %q, want an unknown 15-minute window", got)
	}
	box.HostSys.IOWait.N15, box.HostSys.IOWait.Avg15 = 3, 0
	if got := hostDetail(box); !strings.Contains(got, "iowait 15m 0.0% 60m 4.2%") {
		t.Fatalf("hostDetail = %q, want a measured zero once the window has samples", got)
	}
}
