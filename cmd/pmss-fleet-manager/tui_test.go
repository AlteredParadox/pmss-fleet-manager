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
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"boxes": []collect.BoxState{{
					ID: 1, Name: "luonto", Status: "online", Enabled: true,
					Disk: collect.DiskState{OK: true, UsedBytes: 6 << 40, QuotaBytes: 30 << 40, Pct: 20},
				}},
				"rev": 7,
			})
		case "/api/alerts":
			_ = json.NewEncoder(w).Encode([]any{})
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
