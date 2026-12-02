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
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pmss-fleet-manager/internal/tui"
)

// tuiCmd draws the fleet in the terminal. It is a client of the running
// dashboard, not a second poller: one source of truth, and nothing new holds
// the boxes' credentials.
//
// Exit codes: 0 the screen printed, 1 nothing could be fetched, 2 bad usage,
// 3 -once printed the table but not the alerts.
func tuiCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	api := fs.String("api", envOr("PMSS_API", "http://127.0.0.1:8080"), "dashboard address (or set PMSS_API)")
	auth := fs.String("auth", "", "dashboard login as user:password, when it runs with -auth; only sent over https or to loopback")
	authFile := fs.String("auth-file", "", "file holding that login as user:password, e.g. a container secret; same https-or-loopback rule")
	refresh := fs.Duration("refresh", 5*time.Second, "how often to read the dashboard")
	once := fs.Bool("once", false, "print one screen as plain text and exit; implied when stdout is not a terminal")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "tui: unexpected argument %q\n", fs.Arg(0))
		return 2
	}

	// The same rule as the server's: a login file that is configured must
	// yield a usable login, and it warns when others can read it.
	login, warning, err := loginFrom(*auth, *authFile)
	if err != nil {
		fmt.Fprintln(stderr, "tui:", err)
		return 2
	}
	if warning != "" {
		fmt.Fprintln(stderr, "tui:", warning)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = tui.Run(ctx, tui.Options{
		API:     *api,
		Login:   login,
		Refresh: *refresh,
		Once:    *once,
		Out:     stdout,
	})
	switch {
	case err == nil:
		return 0
	case errors.Is(err, tui.AlertsUnavailable):
		// -once printed the table but not the alerts, and says so on stdout:
		// a caller that checks the exit code must see the gap too.
		return 3
	}
	// The error text can carry a status line or a JSON body from the
	// dashboard; strip what a terminal would obey before printing it.
	fmt.Fprintln(stderr, "tui:", tui.Clean(err.Error()))
	return 1
}
