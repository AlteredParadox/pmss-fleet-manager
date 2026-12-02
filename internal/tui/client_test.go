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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pmss-fleet-manager/internal/collect"
	"pmss-fleet-manager/internal/store"
)

// The client tests speak the dashboard's own JSON, so a field that changes
// shape in internal/collect breaks them the same way it breaks the screen.

func fleetFixture() Fleet {
	return Fleet{
		Rev: 42,
		Boxes: []collect.BoxState{
			{
				ID: 1, Name: "luonto", Host: "le4.example", Port: 22, User: "vasilves",
				Enabled: true, Status: "online",
				Disk:    collect.DiskState{OK: true, UsedBytes: 6 << 40, QuotaBytes: 30 << 40, Pct: 20},
				Traffic: collect.TrafficState{OK: true, OutMonthBytes: 1 << 40, LimitBytes: 4 << 40, Pct: 25},
				CPU:     collect.CPUState{OK: true, Pct: 8, HostCPUs: 13},
				RAM:     collect.RAMState{OK: true, RSSBytes: 5 << 30, LimitBytes: 8 << 30, Pct: 63},
				Qbt:     collect.QbtState{Enabled: true, ProcessUp: true, Total: 735},
				Docker:  collect.DockerState{Enabled: true, Reachable: true, Running: 9},
			},
			{
				ID: 2, Name: "homebase", Host: "le2.example", Port: 22, User: "vasilves",
				Enabled: true, Status: "offline",
			},
		},
	}
}

func TestStateReadsTheFleetAndTheAlerts(t *testing.T) {
	var gotAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); ok && user == "me" && pass == "pw" {
			gotAuth = true
		} else {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(fleetFixture())
		case "/api/alerts":
			_ = json.NewEncoder(w).Encode([]store.Alert{
				{ID: 1, BoxID: 2, Severity: "bad", Title: "disk 96%", Active: true},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := New(srv.URL, "me:pw")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fleet, err := client.State(context.Background())
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if len(fleet.Boxes) != 2 || fleet.Rev != 42 {
		t.Fatalf("fleet = %d boxes, rev %d", len(fleet.Boxes), fleet.Rev)
	}
	if fleet.Boxes[0].Name != "luonto" || fleet.Boxes[0].Disk.Pct != 20 {
		t.Fatalf("first box = %+v", fleet.Boxes[0])
	}
	if !gotAuth {
		t.Fatal("the login was not sent as basic auth")
	}

	alerts, err := client.Alerts(context.Background())
	if err != nil {
		t.Fatalf("Alerts: %v", err)
	}
	if len(alerts) != 1 || alerts[0].Title != "disk 96%" {
		t.Fatalf("alerts = %+v", alerts)
	}
}

func TestBoxReadsTheDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/boxes/7" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"box":   map[string]any{"id": 7},
			"state": collect.BoxState{ID: 7, Name: "virmire", Status: "online"},
		})
	}))
	defer srv.Close()

	client, err := New(srv.URL, "")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	box, err := client.Box(context.Background(), 7)
	if err != nil {
		t.Fatalf("Box: %v", err)
	}
	if box.Name != "virmire" || box.ID != 7 {
		t.Fatalf("box = %+v", box)
	}
}

func TestErrorAnswerIsReadable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"monitor-only mode"}`))
	}))
	defer srv.Close()

	client, err := New(srv.URL, "")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.State(context.Background()); err == nil || !strings.Contains(err.Error(), "monitor-only") {
		t.Fatalf("error = %v, want the server's message", err)
	}
}

func TestBasePathIsKept(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewEncoder(w).Encode(fleetFixture())
	}))
	defer srv.Close()

	client, err := New(srv.URL+"/fleet", "")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.State(context.Background()); err != nil {
		t.Fatalf("State: %v", err)
	}
	if path != "/fleet/api/state" {
		t.Fatalf("path = %q, want /fleet/api/state", path)
	}
}

func TestAddressIsValidated(t *testing.T) {
	for _, bad := range []string{"", "127.0.0.1:8080", "ftp://host", "http://"} {
		if _, err := New(bad, ""); err == nil {
			t.Fatalf("New(%q) accepted an address it should refuse", bad)
		}
	}
}
