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

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pmss-fleet-manager/internal/collect"
)

func dashboardStub(t *testing.T) *httptest.Server {
	t.Helper()
	luonto := collect.BoxState{
		ID: 1, Name: "luonto", Status: "online", Enabled: true,
		Disk: collect.DiskState{OK: true, UsedBytes: 6 << 40, QuotaBytes: 30 << 40, Pct: 20},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"boxes": []collect.BoxState{luonto},
				"rev":   7,
			})
		case "/api/alerts":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"id": 1, "box_id": 1, "severity": "warn", "title": "luonto — qbt down", "active": true},
			})
		case "/api/boxes/1":
			detail := luonto
			detail.Plan = "Dragon-R 4T" // only the detail carries it
			_ = json.NewEncoder(w).Encode(map[string]any{"box": map[string]any{"id": 1}, "state": detail})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestTUICmdPrintsTheFleet(t *testing.T) {
	srv := dashboardStub(t)
	defer srv.Close()

	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-api", srv.URL, "-once"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut.String())
	}
	for _, want := range []string{"luonto", "20%", "rev 7"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output is missing %q:\n%s", want, out.String())
		}
	}
}

func TestTUICmdFailsWhenTheDashboardDoesNotAnswer(t *testing.T) {
	var out, errOut bytes.Buffer
	code := tuiCmd([]string{"-api", "http://127.0.0.1:1", "-once"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.HasPrefix(strings.TrimSpace(errOut.String()), "tui:") {
		t.Errorf("stderr = %q, want a tui: error", errOut.String())
	}
}

func TestTUICmdRejectsBadFlags(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-nope"}, &out, &errOut); code != 2 {
		t.Fatalf("unknown flag: exit %d, want 2", code)
	}
	if code := tuiCmd([]string{"extra"}, &out, &errOut); code != 2 {
		t.Fatalf("positional argument: exit %d, want 2", code)
	}
	if code := tuiCmd([]string{"-auth", "me:pw", "-auth-file", "/tmp/x"}, &out, &errOut); code != 2 {
		t.Fatalf("both logins: exit %d, want 2", code)
	}
}

type jsonOutput struct {
	Fleet *struct {
		Rev   uint64             `json:"rev"`
		Boxes []collect.BoxState `json:"boxes"`
	} `json:"fleet"`
	Box    *collect.BoxState `json:"box"`
	Alerts []struct {
		Title string `json:"title"`
	} `json:"alerts"`
	AlertsError string `json:"alerts_error"`
}

func TestTUICmdPrintsJSON(t *testing.T) {
	srv := dashboardStub(t)
	defer srv.Close()

	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-api", srv.URL, "-json"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut.String())
	}
	var doc jsonOutput
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if doc.Fleet == nil || len(doc.Fleet.Boxes) != 1 || doc.Fleet.Rev != 7 {
		t.Fatalf("fleet = %+v", doc.Fleet)
	}
	if doc.Box != nil {
		t.Errorf("the fleet document carries a box: %+v", doc.Box)
	}
	if len(doc.Alerts) != 1 {
		t.Fatalf("alerts = %+v", doc.Alerts)
	}
}

func TestTUICmdPrintsOneBoxAsJSON(t *testing.T) {
	srv := dashboardStub(t)
	defer srv.Close()

	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-api", srv.URL, "-json", "-box", "Luonto"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut.String())
	}
	var doc jsonOutput
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if doc.Fleet != nil {
		t.Errorf("the box document carries the fleet")
	}
	if doc.Box == nil || doc.Box.Name != "luonto" || doc.Box.ID != 1 {
		t.Fatalf("box = %+v", doc.Box)
	}
	if doc.Box.Plan != "Dragon-R 4T" {
		t.Fatalf("the detail was not used: %+v", doc.Box)
	}
	// The box document carries its own alerts, not the fleet's.
	if len(doc.Alerts) != 1 {
		t.Fatalf("box alerts = %+v", doc.Alerts)
	}
}

func TestTUICmdJSONRejectsAnUnknownBox(t *testing.T) {
	srv := dashboardStub(t)
	defer srv.Close()

	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-api", srv.URL, "-json", "-box", "nope"}, &out, &errOut); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "no box named") {
		t.Errorf("stderr = %q", errOut.String())
	}
	if out.Len() != 0 {
		t.Errorf("it printed a document anyway: %q", out.String())
	}
}

func TestTUICmdJSONFlagsMustAgree(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{
		{"-box", "luonto"}, // needs -json
		{"-json", "-once"}, // two print modes
	} {
		if code := tuiCmd(args, &out, &errOut); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestTUICmdJSONReportsAFailedAlertRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"boxes": []collect.BoxState{{ID: 1, Name: "luonto", Status: "online", Enabled: true}},
				"rev":   3,
			})
		case "/api/alerts":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"alerts table locked"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-api", srv.URL, "-json"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut.String())
	}
	var doc jsonOutput
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if doc.Fleet == nil || len(doc.Fleet.Boxes) != 1 {
		t.Fatalf("the fleet was lost: %+v", doc.Fleet)
	}
	if !strings.Contains(doc.AlertsError, "alerts table locked") {
		t.Fatalf("alerts_error = %q", doc.AlertsError)
	}
	if len(doc.Alerts) != 0 {
		t.Fatalf("alerts = %+v, want empty", doc.Alerts)
	}
}

func TestTUICmdJSONKeepsAnUnpolledBoxIdentifiable(t *testing.T) {
	// The dashboard answers 200 with an empty state until the first poll;
	// the document must still say which box was asked for.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"boxes": []collect.BoxState{{
					ID: 4, Name: "homebase", Host: "le2.example", User: "vasilves",
					Status: "pending", Enabled: true, Rev: 12,
				}},
				"rev": 12,
			})
		case "/api/alerts":
			_ = json.NewEncoder(w).Encode([]any{})
		case "/api/boxes/4":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"box":   map[string]any{"id": 4},
				"state": collect.BoxState{},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-api", srv.URL, "-json", "-box", "homebase"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut.String())
	}
	var doc jsonOutput
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if doc.Box == nil {
		t.Fatal("no box in the document")
	}
	if doc.Box.ID != 4 || doc.Box.Name != "homebase" || doc.Box.Status != "pending" {
		t.Fatalf("the box lost its identity: %+v", doc.Box)
	}
}

func TestTUICmdJSONDoesNotNameAnotherBox(t *testing.T) {
	// A detail answer for a different box must not stand in for the one the
	// caller asked for, the same rule the interactive page follows.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"boxes": []collect.BoxState{{
					ID: 4, Name: "homebase", Host: "le2.example", User: "vasilves",
					Status: "online", Enabled: true, Rev: 12,
				}},
				"rev": 12,
			})
		case "/api/alerts":
			_ = json.NewEncoder(w).Encode([]any{})
		case "/api/boxes/4":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"box":   map[string]any{"id": 9},
				"state": collect.BoxState{ID: 9, Name: "somewhere-else", Status: "online"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	if code := tuiCmd([]string{"-api", srv.URL, "-json", "-box", "homebase"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut.String())
	}
	var doc jsonOutput
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if doc.Box == nil || doc.Box.ID != 4 || doc.Box.Name != "homebase" {
		t.Fatalf("the document named the wrong box: %+v", doc.Box)
	}
}
