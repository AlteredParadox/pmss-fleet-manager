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
	"sort"
	"strings"
	"time"

	"pmss-fleet-manager/internal/collect"
	"pmss-fleet-manager/internal/store"
)

// Style is the only thing a renderer says about colour; the terminal layer
// turns it into an escape sequence.
type Style int

const (
	Plain Style = iota
	Dim
	Bold
	Good
	Warn
	Bad
	Selected
)

// Cell is a run of text with one style. A line is a list of cells, so one row
// can colour its status without colouring the numbers next to it.
type Cell struct {
	Text  string
	Style Style
}

// Line is one row of the screen. Rendering never wraps: a terminal is a grid
// of fixed rows, and a wrapped line would hide the row below it.
type Line struct {
	Cells []Cell
}

// L is a line of one cell, for the many rows that have a single style.
func L(text string, style Style) Line {
	return Line{Cells: []Cell{{Text: sanitize(text), Style: style}}}
}

// String is the row without styling, for logs and tests.
func (l Line) String() string {
	var b strings.Builder
	for _, cell := range l.Cells {
		b.WriteString(sanitize(cell.Text))
	}
	return b.String()
}

// column is one field of the fleet table. Width is the space it reserves;
// Priority says which column goes first when the terminal is narrow. Only the
// box name, the status and the alert count are allowed a priority of 0.
type column struct {
	title    string
	width    int
	priority int
	value    func(collect.BoxState) string
}

var fleetColumns = []column{
	{"BOX", 16, 0, func(b collect.BoxState) string { return b.Name }},
	{"STATUS", 9, 0, func(b collect.BoxState) string { return statusText(b) }},
	{"DISK", 16, 1, diskCell},
	{"TRAFFIC", 14, 1, trafficCell},
	{"IO", 6, 3, func(b collect.BoxState) string {
		// The poller only fills this with two /proc/stat readings, so an
		// unframed poll is unknown, not a healthy zero.
		if !hasData(b) || !b.HostSys.CPUOK {
			return "-"
		}
		return fmt.Sprintf("%.1f%%", b.HostSys.CPUIOWaitPct)
	}},
	{"CPU", 4, 3, func(b collect.BoxState) string {
		if !b.CPU.OK || !hasData(b) {
			return "-"
		}
		return fmt.Sprintf("%.0f%%", b.CPU.Pct)
	}},
	{"RAM", 4, 3, func(b collect.BoxState) string {
		if !b.RAM.OK || !hasData(b) {
			return "-"
		}
		return fmt.Sprintf("%.0f%%", b.RAM.Pct)
	}},
	{"RATES", 16, 4, ratesCell},
	{"TORR", 5, 5, func(b collect.BoxState) string {
		// Both clients can run on one box, and the web page counts them
		// together; showing one of the two would disagree with it.
		if total := b.Qbt.Total + b.Rt.Total; total > 0 {
			return fmt.Sprint(total)
		}
		return "-"
	}},
	{"ALERTS", 6, 0, func(collect.BoxState) string { return "" }},
}

// FleetScreen renders the table and the alert panel under it, as one block.
// -once and the tests use this; the interactive screen composes the same
// pieces around a scrolling body, so its column headings stay on screen.
func FleetScreen(f Fleet, alerts []store.Alert, alertsErr error, width int, now time.Time, selected int) []Line {
	lines := []Line{L(fleetHeader(f, width, now), Bold), {}, fleetHead(width)}
	lines = append(lines, FleetRows(f, alerts, width, selected)...)
	lines = append(lines, Line{})
	return append(lines, alertPanel(alerts, f, width, 8, alertsErr)...)
}

// alertPanel is the alert list, or the reason there is none. A failed read
// must not print "no active alerts": that is a healthy state, not a missing
// answer.
func alertPanel(alerts []store.Alert, f Fleet, width, limit int, err error) []Line {
	if err != nil {
		return []Line{L("alerts unavailable: "+err.Error(), Bad)}
	}
	return alertLines(alerts, f, width, limit)
}

// fleetHead is the column heading row for the width.
func fleetHead(width int) Line {
	head := Line{}
	for i, c := range fitColumns(fleetColumns, width) {
		if i > 0 {
			head.Cells = append(head.Cells, Cell{Text: " ", Style: Plain})
		}
		head.Cells = append(head.Cells, Cell{Text: pad(c.title, c.width), Style: Bold})
	}
	return head
}

// FleetRows is one row per box, the selected one inverted.
func FleetRows(f Fleet, alerts []store.Alert, width int, selected int) []Line {
	cols := fitColumns(fleetColumns, width)
	perBox := map[int64]int{}
	for _, a := range alerts {
		if a.Active {
			perBox[a.BoxID]++
		}
	}
	rows := make([]Line, 0, len(f.Boxes))
	for i, box := range f.Boxes {
		row := Line{}
		for j, c := range cols {
			if j > 0 {
				row.Cells = append(row.Cells, Cell{Text: " ", Style: Plain})
			}
			value, style := fleetCell(c, box, perBox[box.ID])
			text := pad(value, c.width)
			switch c.title {
			case "DISK", "TRAFFIC", "ALERTS", "CPU", "RAM", "TORR":
				text = rpad(value, c.width)
			}
			row.Cells = append(row.Cells, Cell{Text: text, Style: style})
		}
		if i == selected {
			// The cursor paints the whole row, separators included, or the
			// highlight reads as a row of disconnected blocks.
			for k := range row.Cells {
				row.Cells[k].Style = Selected
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// scrollTo returns the offset that keeps index visible in a window of visible
// rows, moving as little as possible.
func scrollTo(offset, index, visible int) int {
	if visible < 1 {
		visible = 1
	}
	if index < offset {
		offset = index
	}
	if index >= offset+visible {
		offset = index - visible + 1
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

// fleetCell returns one column's text and its style. The style is per value:
// a box that is online does not paint its disk use green, and a disk at 89%
// says so on its own.
func fleetCell(c column, box collect.BoxState, alertCount int) (string, Style) {
	switch c.title {
	case "STATUS":
		return statusText(box), boxStyle(box)
	case "DISK":
		return diskCell(box), diskStyle(box.Disk)
	case "TRAFFIC":
		return trafficCell(box), trafficStyle(box.Traffic)
	case "IO":
		style := Plain
		if box.HostSys.CPUIOWaitPct >= 20 {
			style = Warn
		}
		return c.value(box), style
	case "CPU":
		style := Plain
		if box.CPU.Pct >= 90 {
			style = Warn
		}
		return c.value(box), style
	case "RAM":
		style := Plain
		if box.RAM.Pct >= 90 {
			style = Warn
		}
		return c.value(box), style
	case "ALERTS":
		if alertCount > 0 {
			return fmt.Sprint(alertCount), Warn
		}
		return "-", Dim
	}
	return c.value(box), Plain
}

func fleetHeader(f Fleet, width int, now time.Time) string {
	noun := "boxes"
	if len(f.Boxes) == 1 {
		noun = "box"
	}
	head := fmt.Sprintf("pmss fleet  %d %s  rev %d", len(f.Boxes), noun, f.Rev)
	if f.AlertsUnacked > 0 {
		head += fmt.Sprintf("  %d unacknowledged alerts", f.AlertsUnacked)
	}
	if f.MonitorOnly {
		head += "  monitor-only"
	}
	left := head
	right := now.Format("15:04:05")
	if len(left)+len(right)+2 <= width {
		return left + strings.Repeat(" ", width-len(left)-len(right)) + right
	}
	return left
}

// BoxScreen renders one box's full state. The fleet table answers "which";
// this answers "what" without leaving the terminal.
func BoxScreen(b collect.BoxState, alerts []store.Alert, width int, now time.Time) []Line {
	lines := []Line{
		{Cells: []Cell{
			{Text: b.Name + "  ", Style: Bold},
			{Text: fmt.Sprintf("%s@%s:%d  ", b.User, b.Host, b.Port), Style: Dim},
			{Text: statusText(b), Style: boxStyle(b)},
		}},
		{},
	}
	add := func(label, value string, style Style) {
		if value == "" {
			return
		}
		lines = append(lines, Line{Cells: []Cell{
			{Text: pad(label, 10), Style: Dim},
			{Text: value, Style: style},
		}})
	}

	var last string
	switch {
	case b.LastPoll.IsZero():
		last = "never polled"
	case b.LastOK.IsZero():
		last = fmt.Sprintf("poll %s ago (%d ms), never reachable yet",
			shortAge(now.Sub(b.LastPoll)), b.PollMs)
	default:
		last = fmt.Sprintf("poll %s ago (%d ms), last ok %s ago",
			shortAge(now.Sub(b.LastPoll)), b.PollMs, shortAge(now.Sub(b.LastOK)))
	}
	add("last", last, Dim)
	if b.LastError != "" {
		add("error", b.LastError, Bad)
	}
	add("disk", diskDetail(b), diskStyle(b.Disk))
	add("traffic", trafficDetail(b), trafficStyle(b.Traffic))
	add("rates", strings.TrimSpace(ratesDetail(b)), Plain)
	add("cpu", cpuDetail(b), Plain)
	add("ram", ramDetail(b), ramStyle(b.RAM))
	add("host", hostDetail(b), Plain)
	add("client", clientDetail(b), Plain)
	add("docker", dockerDetail(b), dockerStyle(b.Docker))
	add("apps", appsDetail(b), Plain)
	add("plan", planDetail(b), Dim)

	mine := make([]store.Alert, 0, len(alerts))
	for _, a := range alerts {
		if a.BoxID == b.ID && a.Active {
			mine = append(mine, a)
		}
	}
	if len(mine) > 0 {
		lines = append(lines, Line{}, L("alerts", Bold))
		for _, a := range mine {
			lines = append(lines, L("  "+alertTitle(a, b.Name), alertStyle(a)))
		}
	}
	return lines
}

// alertTitle drops the box prefix the dashboard puts on a title ("luonto — "),
// because every screen that shows an alert already has a box column or a box
// heading next to it.
func alertTitle(a store.Alert, box string) string {
	if box == "" {
		return a.Title
	}
	for _, sep := range []string{" — ", " - ", ": "} {
		if strings.HasPrefix(a.Title, box+sep) {
			return strings.TrimPrefix(a.Title, box+sep)
		}
	}
	return a.Title
}

// alertLines prints the active alerts, newest first as the server ordered
// them, with the box name the table already resolved.
func alertLines(alerts []store.Alert, f Fleet, width int, limit int) []Line {
	names := make(map[int64]string, len(f.Boxes))
	for _, b := range f.Boxes {
		names[b.ID] = b.Name
	}
	active := make([]store.Alert, 0, len(alerts))
	for _, a := range alerts {
		if a.Active {
			active = append(active, a)
		}
	}
	// Worst first, then unacknowledged, then newest: a panel that shows two
	// lines must not spend them on two warnings while a bad alert waits.
	rank := func(a store.Alert) int {
		switch {
		case a.Severity == "bad" && !a.Acked:
			return 0
		case !a.Acked:
			return 1
		case a.Severity == "bad":
			return 2
		}
		return 3
	}
	sort.SliceStable(active, func(i, j int) bool {
		if rank(active[i]) != rank(active[j]) {
			return rank(active[i]) < rank(active[j])
		}
		return active[i].UpdatedAt.After(active[j].UpdatedAt)
	})
	if len(active) == 0 {
		return []Line{L("no active alerts", Dim)}
	}
	out := []Line{L("alerts", Bold)}
	for i, a := range active {
		if i == limit {
			out = append(out, L(fmt.Sprintf("  and %d more", len(active)-limit), Dim))
			break
		}
		name := names[a.BoxID]
		if name == "" {
			name = "?" // the box was removed while the alert is still open
		}
		title := alertTitle(a, name)
		out = append(out, Line{Cells: []Cell{
			{Text: "  " + pad(name, 16) + "  ", Style: Dim},
			{Text: severityLabel(a.Severity) + "  ", Style: alertStyle(a)},
			{Text: truncate(title, width-22), Style: alertStyle(a)},
		}})
	}
	return out
}

// fitColumns drops whole columns until the table fits, never the name or the
// status: without them the screen says nothing about which box is broken.
func fitColumns(cols []column, width int) []column {
	out := append([]column{}, cols...)
	for len(out) > 3 {
		total := len(out) - 1
		for _, c := range out {
			total += c.width
		}
		if total <= width {
			return out
		}
		drop := -1
		for i, c := range out {
			if c.priority == 0 {
				continue
			}
			if drop == -1 || c.priority > out[drop].priority {
				drop = i
			}
		}
		if drop == -1 {
			return out
		}
		out = append(out[:drop], out[drop+1:]...)
	}
	return out
}

func isOnline(b collect.BoxState) bool { return b.Status == "online" }

// hasData is true while the last poll still describes the box. A degraded box
// has an alert, not a missing measurement; an offline one has neither.
func hasData(b collect.BoxState) bool {
	return b.Status == "online" || b.Status == "degraded"
}

func statusText(b collect.BoxState) string {
	if !b.Enabled {
		return "disabled"
	}
	if b.Status == "" {
		return "pending"
	}
	return b.Status
}

func boxStyle(b collect.BoxState) Style {
	switch b.Status {
	case "online":
		if b.StatusReason != "" {
			return Warn
		}
		return Good
	case "degraded":
		return Warn
	case "offline":
		return Bad
	}
	return Dim
}

func alertStyle(a store.Alert) Style {
	if a.Acked {
		return Dim
	}
	switch a.Severity {
	case "bad":
		return Bad
	case "warn":
		return Warn
	}
	return Plain
}

func severityLabel(s string) string {
	switch s {
	case "bad":
		return "BAD "
	case "warn":
		return "WARN"
	}
	return "OK  "
}

func diskCell(b collect.BoxState) string {
	if !b.Disk.OK {
		return "-"
	}
	return fmt.Sprintf("%s/%s %.0f%%", humanBytes(b.Disk.UsedBytes), humanBytes(b.Disk.QuotaBytes), b.Disk.Pct)
}

func diskStyle(d collect.DiskState) Style {
	switch {
	case !d.OK:
		return Dim
	case d.Pct >= 95:
		return Bad
	case d.Pct >= 85:
		return Warn
	}
	return Plain
}

func diskDetail(b collect.BoxState) string {
	if !b.Disk.OK {
		return "unknown"
	}
	out := fmt.Sprintf("%s of %s used (%.0f%%)", humanBytes(b.Disk.UsedBytes), humanBytes(b.Disk.QuotaBytes), b.Disk.Pct)
	if b.Disk.FilesSoft > 0 {
		out += fmt.Sprintf(", %s of %s files", humanCount(b.Disk.FilesUsed), humanCount(b.Disk.FilesSoft))
	}
	if b.Disk.BonusPct > 0 {
		out += fmt.Sprintf(", bonus +%.0f%%", b.Disk.BonusPct)
	}
	if b.Disk.Source != "" {
		out += " (" + b.Disk.Source + ")"
	}
	return out
}

func trafficCell(b collect.BoxState) string {
	if !b.Traffic.OK {
		return "-"
	}
	if b.Traffic.LimitBytes == 0 {
		return fmt.Sprintf("%s out, no limit", humanBytes(b.Traffic.OutMonthBytes))
	}
	return fmt.Sprintf("%s/%s %.0f%%", humanBytes(b.Traffic.OutMonthBytes), humanBytes(b.Traffic.LimitBytes), b.Traffic.Pct)
}

func trafficStyle(t collect.TrafficState) Style {
	switch {
	case t.Throttled:
		return Bad
	case t.Pct >= 90:
		return Warn
	case !t.OK:
		return Dim
	}
	return Plain
}

func trafficDetail(b collect.BoxState) string {
	t := b.Traffic
	if !t.OK {
		return "unknown"
	}
	out := fmt.Sprintf("%s out, %s in", humanBytes(t.OutMonthBytes), humanBytes(t.InMonthBytes))
	if t.LimitBytes > 0 {
		out += fmt.Sprintf(" of %s (%.0f%%)", humanBytes(t.LimitBytes), t.Pct)
	} else {
		out += ", no limit"
	}
	if t.Throttled {
		out += ", THROTTLED"
	}
	if t.CapMbit > 0 {
		out += fmt.Sprintf(", cap %.0f Mbit/s", t.CapMbit)
	}
	return out + " (rolling 30 days)"
}

func ratesCell(b collect.BoxState) string {
	if b.Rates.UpBps == 0 && b.Rates.DownBps == 0 {
		return "-"
	}
	// No "/s" here: the column is 16 cells and the unit is the same for
	// both figures, so the row would lose the direction word instead.
	return fmt.Sprintf("%s up %s dn",
		humanBytes(int64(b.Rates.UpBps)), humanBytes(int64(b.Rates.DownBps)))
}

func ratesDetail(b collect.BoxState) string {
	// A failed poll clears Rates but keeps the rest of the box, so an empty
	// source is an unknown rate, not an idle client.
	if b.Rates.Source == "" {
		return "unknown"
	}
	return fmt.Sprintf("up %s, down %s (%s)",
		humanRate(b.Rates.UpBps), humanRate(b.Rates.DownBps), b.Rates.Source)
}

func cpuDetail(b collect.BoxState) string {
	if !b.CPU.OK {
		return "unknown"
	}
	out := fmt.Sprintf("%.0f%%", b.CPU.Pct)
	if b.CPU.QuotaCPUs > 0 {
		out += fmt.Sprintf(" of %.1f cores", b.CPU.QuotaCPUs)
	}
	if b.HostSys.CPUOK {
		out += fmt.Sprintf(", iowait %.1f%%", b.HostSys.CPUIOWaitPct)
		out += fmt.Sprintf(", host busy %.0f%%", b.HostSys.CPUBusyPct)
	} else if b.CPU.HostCPUs > 0 {
		// HostPct is this account's usage as a share of every host core, not
		// how busy the host is: label it as the slice's share, so a quiet
		// slice on a loaded host does not read as an idle host.
		out += fmt.Sprintf(", slice %.0f%% of %d host cores", b.CPU.HostPct, b.CPU.HostCPUs)
	}
	return out
}

func ramDetail(b collect.BoxState) string {
	r := b.RAM
	if !r.OK {
		return "unknown"
	}
	// The poller measures pressure on RSS and falls back to the charged usage
	// when memory.stat has no RSS; the same figure has to be shown here.
	mem := r.RSSBytes
	if mem == 0 {
		mem = r.UsedBytes
	}
	out := fmt.Sprintf("%s of %s (%.0f%%)", humanBytes(mem), humanBytes(r.LimitBytes), r.Pct)
	if r.CacheBytes > 0 {
		out += ", " + humanBytes(r.CacheBytes) + " cache"
	}
	if r.Pids > 0 {
		out += fmt.Sprintf(", %d pids", r.Pids)
	}
	if r.OOMKnown && r.OOMKills > 0 {
		out += fmt.Sprintf(", %d OOM kills", r.OOMKills)
	}
	return out
}

func ramStyle(r collect.RAMState) Style {
	switch {
	case !r.OK:
		return Dim
	case r.OOMKnown && r.OOMKills > 0:
		return Bad
	case r.Pct >= 90:
		return Warn
	}
	return Plain
}

func hostDetail(b collect.BoxState) string {
	h := b.HostSys
	// A poll that failed sets LastPoll and leaves HostSys empty: gate on
	// LastOK, not on whether a poll was ever attempted, and use the same
	// words as the "last" line for each case.
	if b.LastOK.IsZero() {
		if b.LastPoll.IsZero() {
			return "not polled yet"
		}
		return "never reachable yet"
	}
	out := fmt.Sprintf("load %.1f %.1f %.1f", h.Load1, h.Load5, h.Load15)
	if h.NCPU > 0 {
		out += fmt.Sprintf(" on %d cores", h.NCPU)
	}
	if h.UptimeSec > 0 {
		out += ", up " + shortAge(time.Duration(h.UptimeSec)*time.Second)
	}
	if h.IOWait.N60 > 0 {
		// Each window has its own sample count: after a reboot that follows a
		// polling gap the 15-minute window can be empty while the hour is not,
		// and an empty window is unknown, not 0%.
		out += ", iowait 15m " + windowAvg(h.IOWait.Avg15, h.IOWait.N15) +
			" 60m " + windowAvg(h.IOWait.Avg60, h.IOWait.N60)
	}
	if h.Distro != "" {
		out += ", " + h.Distro
	}
	return out
}

func clientDetail(b collect.BoxState) string {
	if !b.Qbt.Enabled && !b.Rt.Enabled {
		return "none enabled"
	}
	if b.Qbt.Enabled && b.Rt.Enabled {
		// A box can run both clients; reporting only one hides its torrents,
		// and a broken qBittorrent must not hide a working rTorrent. Each
		// enabled client gets its own half of the line.
		q, r := qbtLine(b), rtLine(b)
		if q != "" && r != "" {
			return q + "; " + r
		}
		return q + r
	}
	if !b.Qbt.Enabled {
		return rtLine(b)
	}
	return qbtLine(b)
}

// rtLine is rTorrent's half of the client line, empty when it is not enabled. An
// unreachable or stopped client has no torrent count to show, and its Total
// is zero: say why instead of "0 torrents".
func rtLine(b collect.BoxState) string {
	if !b.Rt.Enabled {
		return ""
	}
	switch {
	case b.Rt.Disabled:
		return "rtorrent stopped (~/.rtorrentDisable)"
	case !b.Rt.Reachable:
		if b.Rt.Error != "" {
			return "rtorrent not responding: " + b.Rt.Error
		}
		return "rtorrent not responding"
	}
	return fmt.Sprintf("rtorrent, %d torrents", b.Rt.Total)
}

// qbtLine is qBittorrent's half of the client line, empty when it is not enabled.
func qbtLine(b collect.BoxState) string {
	q := b.Qbt
	if !q.Enabled {
		return ""
	}
	if !q.ProcessUp {
		return "qBittorrent not running"
	}
	out := "qBittorrent"
	if q.Version != "" {
		out += " " + q.Version
	}
	if !q.Reachable {
		// The poller fills the counts only after the WebUI answered: a process
		// that is up behind a WebUI that did not answer has no count to show,
		// the same rule as rtLine.
		out += " not responding"
		if q.Error != "" {
			out += ": " + q.Error
		}
		return out
	}
	out += fmt.Sprintf(", %d torrents (%d leech, %d seed)", q.Total, q.Leeching, q.Seeding)
	if q.Errored > 0 {
		out += fmt.Sprintf(", %d errored", q.Errored)
	}
	if q.Connection != "" {
		out += ", " + q.Connection
	}
	if q.UpdateAvail {
		out += ", update available"
	}
	if q.RestartNeeded {
		out += ", restart to apply"
	}
	if q.Error != "" {
		out += ": " + q.Error
	}
	return out
}

func dockerDetail(b collect.BoxState) string {
	d := b.Docker
	if !d.Enabled {
		return ""
	}
	if !d.Reachable {
		if d.Error != "" {
			return "unreachable: " + d.Error
		}
		return "unreachable"
	}
	out := fmt.Sprintf("%d running, %d stopped", d.Running, d.Stopped)
	if d.Driver != "" {
		out += ", " + d.Driver
	}
	if d.Version != "" {
		out += ", " + d.Version
	}
	return out
}

func dockerStyle(d collect.DockerState) Style {
	switch {
	case !d.Enabled:
		return Dim
	case !d.Reachable:
		return Bad
	case d.Stopped > 0:
		return Warn
	}
	return Plain
}

// windowAvg prints a mean over a window, or "-" when the window holds no
// sample, the same rule as the web page's iowait cell.
func windowAvg(avg float64, n int) string {
	if n <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", avg)
}

func appsDetail(b collect.BoxState) string {
	if len(b.Apps.Watched) == 0 {
		return ""
	}
	out := strings.Join(b.Apps.Watched, ", ")
	if !b.Apps.Reliable() {
		// A watched app missing from a partial process list is not proof it
		// stopped, and the alert engine does not treat it as one either.
		return out + " (unknown: the process list was incomplete)"
	}
	var down []string
	for _, app := range b.Apps.Apps {
		if app.Watched && !app.Running {
			down = append(down, app.Name)
		}
	}
	if len(down) > 0 {
		out += " (down: " + strings.Join(down, ", ") + ")"
	}
	return out
}

func planDetail(b collect.BoxState) string {
	var parts []string
	if b.Plan != "" {
		parts = append(parts, b.Plan)
	}
	// A manual date, else the next due date of an active service, the same
	// rule the dashboard's own renewal cell uses (collect.EffectiveRenewal).
	if r := b.EffectiveRenewal(); r != "" {
		parts = append(parts, "renews "+r)
	}
	if b.Service != nil && b.Service.Monthly > 0 {
		parts = append(parts, fmt.Sprintf("%.2f %s/month", b.Service.Monthly, b.Service.Currency))
	}
	return strings.Join(parts, ", ")
}
