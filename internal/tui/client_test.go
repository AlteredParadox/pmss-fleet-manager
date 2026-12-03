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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
				Qbt:     collect.QbtState{Enabled: true, ProcessUp: true, Reachable: true, Total: 735},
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

func TestLoginIsRefusedOverCleartextToARemoteHost(t *testing.T) {
	for _, bad := range []string{"http://192.0.2.10:8080", "http://box.example:8080"} {
		if _, err := New(bad, "user:pass"); err == nil {
			t.Errorf("New(%q) would send the login in the clear", bad)
		}
	}
	for _, ok := range []string{
		"http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080",
		"https://box.example:8080",
	} {
		if _, err := New(ok, "user:pass"); err != nil {
			t.Errorf("New(%q) refused a login it should accept: %v", ok, err)
		}
	}
	// Without a login the dashboard is a read of public-by-loopback state, and
	// a remote cleartext instance stays usable.
	if _, err := New("http://192.0.2.10:8080", ""); err != nil {
		t.Errorf("New without a login: %v", err)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var hits int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(fleetFixture())
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()

	client, err := New(srv.URL, "me:pw")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.State(context.Background()); err == nil {
		t.Fatal("a redirect was accepted as an answer")
	}
	if n := atomic.LoadInt32(&hits); n != 0 {
		t.Fatalf("the client followed a redirect %d times", n)
	}
}

func TestServerErrorIsSanitized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("{\"error\":\"boom\\u001b[2J\"}"))
	}))
	defer srv.Close()

	client, err := New(srv.URL, "")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.State(context.Background())
	if err == nil {
		t.Fatal("no error")
	}
	for _, r := range err.Error() {
		if r < 0x20 || r == 0x7f {
			t.Fatalf("the error carries a control character: %q", err.Error())
		}
	}
}

func TestAPIAddressRejectsEmbeddedCredentials(t *testing.T) {
	// Go's http.Client turns URL userinfo into a Basic Auth header, so an
	// address is another way to send a login, outside the https-or-loopback
	// rule. It must be refused, and never echoed: the URL holds the password.
	for _, bad := range []string{
		"http://user:s3cret@127.0.0.1:8080",
		"https://user:s3cret@box.example:8080",
		"http://user:s3cret@[::1",
	} {
		_, err := New(bad, "")
		if err == nil {
			t.Fatalf("New(%q) accepted credentials in the address", bad)
		}
		if strings.Contains(err.Error(), "s3cret") {
			t.Fatalf("the error repeats the password: %v", err)
		}
	}
}

func TestStatusTextIsSanitized(t *testing.T) {
	// Go keeps the reason phrase verbatim, so it is remote text like any
	// other. A raw listener can put bytes there that httptest cannot.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// The transport drops an answer that arrives before it has sent the
		// request: it reads it as data on an idle connection. Reading the
		// request first keeps the reason phrase on the response.
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn,
			"HTTP/1.1 500 boom\x1b[2J\x07\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
	}()

	client, err := New("http://"+ln.Addr().String(), "")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.State(context.Background())
	if err == nil {
		t.Fatal("a 500 was accepted")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Fatalf("the status is missing from %q", err.Error())
	}
	for _, r := range err.Error() {
		if r < 0x20 || r == 0x7f {
			t.Fatalf("the error carries a control character: %q", err.Error())
		}
	}
}

func TestJSONOutputEscapesC0(t *testing.T) {
	// Only C0 is escaped; C1 inside a name reaches the document, which is
	// why the README points a terminal-bound caller at Clean.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/state":
			_ = json.NewEncoder(w).Encode(Fleet{Rev: 1, Boxes: []collect.BoxState{{
				ID: 1, Name: "box\x1b[2Jname", Status: "online", Enabled: true,
			}}})
		case "/api/alerts":
			_ = json.NewEncoder(w).Encode([]store.Alert{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := New(srv.URL, "")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var buf bytes.Buffer
	if err := runJSON(context.Background(), client, Options{JSON: true, Out: &buf}); err != nil {
		t.Fatalf("runJSON: %v", err)
	}
	if bytes.ContainsRune(buf.Bytes(), 0x1b) {
		t.Fatalf("the document carries a raw escape: %q", buf.String())
	}
	if !strings.Contains(buf.String(), `\u001b`) {
		t.Fatalf("the escape was dropped rather than encoded: %q", buf.String())
	}
}
