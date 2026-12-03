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

// Package tui renders the fleet in a terminal. It is a read-only client of the
// dashboard's own HTTP API: no SSH, no credentials of its own, no data of its
// own. Everything it shows was measured by the poller and stored by the
// server, so the screen and the web page cannot disagree.
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pmss-fleet-manager/internal/collect"
	"pmss-fleet-manager/internal/store"
)

// maxBody bounds every answer. A fleet of a few hundred boxes is well under
// this; anything larger is a wrong URL or a broken server, not a screen.
const maxBody = 16 << 20

// Client talks to one dashboard instance.
type Client struct {
	base  *url.URL
	login string
	http  *http.Client
}

// New validates the address once, so a typo fails at start instead of on the
// first redraw. The login is the same user:password the dashboard takes with
// -auth; it is only sent when set.
func New(base, login string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		// url.Parse quotes its input back, and an address can carry a
		// password in its userinfo: say what is wrong without echoing it.
		return nil, errors.New("api address is not a valid URL")
	}
	if u.User != nil {
		// Go's client turns userinfo into a Basic Auth header by itself, so
		// an address is another way to send a login. Keep it in the flags,
		// where the https-or-loopback rule applies.
		return nil, errors.New("the api address must not embed credentials; use -auth or -auth-file")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("api address must start with http:// or https://, not %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("api address has no host")
	}
	if login != "" && u.Scheme != "https" && !isLoopback(u.Hostname()) {
		// Basic auth is a header: over cleartext to another machine it is the
		// password on the wire. Loopback stays allowed, because the dashboard
		// binds 127.0.0.1 by default and that traffic never leaves the host.
		return nil, fmt.Errorf(
			"refusing to send the dashboard login to %s over http; use https://, or point at 127.0.0.1/localhost",
			u.Host)
	}
	return &Client{
		base:  u,
		login: login,
		http: &http.Client{
			Timeout: 15 * time.Second,
			// The dashboard answers no redirects. Following one would repeat
			// the login against whatever host it named, so a 3xx is an error
			// here instead of a hop.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// isLoopback reports the hosts whose traffic cannot leave the machine.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Fleet is the part of GET /api/state the screen reads. The boxes are decoded
// into the server's own type: a field that changes shape breaks the build
// here instead of printing a zero.
type Fleet struct {
	Boxes         []collect.BoxState `json:"boxes"`
	Rev           uint64             `json:"rev"`
	AlertsUnacked int                `json:"alerts_unacked"`
	AlertsRev     uint64             `json:"alerts_rev"`
	MonitorOnly   bool               `json:"monitor_only"`
	Version       string             `json:"version"`
}

// boxDetail is GET /api/boxes/{id}: the record and its last known state.
type boxDetail struct {
	State collect.BoxState `json:"state"`
}

func (c *Client) get(ctx context.Context, path string, dst any) error {
	u := *c.base
	u.Path = strings.TrimRight(c.base.Path, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if c.login != "" {
		req.SetBasicAuth(c.login, "")
		if user, pass, ok := strings.Cut(c.login, ":"); ok {
			req.SetBasicAuth(user, pass)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", u.Redacted(), err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return fmt.Errorf("%s: reading the answer: %w", u.Redacted(), err)
	}
	if len(body) > maxBody {
		return fmt.Errorf("%s: answer larger than %d bytes", u.Redacted(), maxBody)
	}
	if resp.StatusCode != http.StatusOK {
		// The dashboard answers errors as {"error": "..."}; never echo an
		// unbounded body into the screen.
		var e struct {
			Error string `json:"error"`
		}
		// Go keeps the reason phrase verbatim, and a server can put anything
		// there. The message goes to a terminal, so both halves are cleaned.
		status := sanitize(resp.Status)
		if json.Unmarshal(body, &e) == nil && e.Error != "" {
			return fmt.Errorf("%s: %s", status, sanitize(e.Error))
		}
		return errors.New(status)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("%s: %w", u.Redacted(), err)
	}
	return nil
}

// State reads the fleet.
func (c *Client) State(ctx context.Context) (Fleet, error) {
	var f Fleet
	err := c.get(ctx, "/api/state", &f)
	return f, err
}

// Alerts reads the alert list, newest first, as the server orders it.
func (c *Client) Alerts(ctx context.Context) ([]store.Alert, error) {
	var a []store.Alert
	err := c.get(ctx, "/api/alerts", &a)
	return a, err
}

// Box reads one box's full state, for the detail screen.
func (c *Client) Box(ctx context.Context, id int64) (collect.BoxState, error) {
	var d boxDetail
	err := c.get(ctx, fmt.Sprintf("/api/boxes/%d", id), &d)
	return d.State, err
}
