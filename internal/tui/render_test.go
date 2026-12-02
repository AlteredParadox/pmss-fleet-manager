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
	"strings"
	"testing"
	"time"

	"pmss-fleet-manager/internal/collect"
	"pmss-fleet-manager/internal/store"
)

func render(lines []Line) string { return PlainText(lines) }

func TestFleetFitsTheTerminal(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for _, width := range []int{80, 100, 120} {
		out := render(FleetScreen(fleetFixture(), nil, width, now, 0))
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
	out := render(FleetScreen(fleetFixture(), nil, 40, now, 0))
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
	out := render(FleetScreen(fleetFixture(), nil, 120, now, 0))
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
	out := render(FleetScreen(fleetFixture(), alerts, 120, now, 0))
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
	out := render(FleetScreen(f, nil, 100, now, 0))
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
