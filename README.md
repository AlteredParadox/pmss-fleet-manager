# pmss-fleet-manager

A single-pane-of-glass dashboard for [Pulsed Media](https://pulsedmedia.com)
seedboxes and storage boxes running the
[PMSS](https://github.com/MagnaCapax/PMSS) stack. One Go binary, no agents on
the boxes: it logs into each one over SSH as your own tenant user and reads
what PMSS already exposes, plus your self-installed `qbittorrent-nox` Web API
and rootless Docker socket through the same connection. Optionally it also
pulls plan names, prices and renewal dates from the Pulsed Media customer API.

Built for the common case of a customer with several boxes on shared hosts:
no root, nothing to install server-side, and nothing exposed to the internet
beyond the dashboard itself.

![Fleet overview: five boxes as cards with disk, upload, rates and CPU/RAM, and headline tiles for storage, upload, torrents, containers, renewal and monthly cost](docs/screenshot.png)

## Features

**Fleet view.** Every box as a card or table row with status, disk against
quota, upload for the rolling 30-day window PMSS enforces, live up/down rates,
torrent count and share ratio, CPU/RAM of your systemd slice, the host's
iowait now and averaged over the last 15 / 30 / 60 minutes of polls (on the
card's title line and in its own table column), host CPU model
(and hardware encoder, e.g. Intel QSV on N100 hosts), qBittorrent version with
an update flag, and plan tags. Headline tiles for total storage, upload,
aggregate bandwidth, torrents, containers, next renewal and monthly cost.
A search box above the boxes narrows both views by name, host, type, plan or
CPU (every word must match), and a status choice shows only the online,
degraded or offline ones; the tiles stay fleet-wide.

**Torrents.** Every seedbox's torrents in one table, busiest first, with
the same columns as the per-box tab (name, size, progress, rates, lifetime
uploaded / downloaded, ratio, connected seeds and peers with the swarm
size) followed by the client and the box name (with whichever of DHT / PeX /
LSD is enabled on it in parentheses) linking to that box's torrents tab;
filter and per-torrent stop / start / remove controls. Every column
sorts on a click of its heading (again to reverse, a third time for the
default order); the choice is remembered per table in the browser.

**Compare.** Every enabled box in one table, to help decide where to put
something: free space (and the share of the quota), files left under the
file limit, upload left in the rolling 30 days, the host's iowait over the
last hour and over the last 7 or 30 days of history (with its worst hour
and the slow hours, those that averaged over the threshold in Settings,
20 % by default), the plan's I/O and CPU priority,
the monthly price and the price per TB of quota. Click a heading to sort;
unknown values always go last. Each row shows the box's status; a box
that is offline, or whose last successful poll is more than ten minutes
old, keeps its last free space, traffic and iowait on show, greyed and
with their age, but they sort as unknown, so an unreachable box never
looks like the roomiest destination. Nothing is ranked, scored or chosen
for you, and nothing is moved.

**Per box.**

- Overview: disk with PMSS's two bonus figures (`~/.bonus`, the applied Free
  Bonus Disk percent, and `~/.bonusQuota`, additional disk GiB already in the
  quota), upload with limit/bonus/throttle state, bandwidth, CPU/RAM
  (your slice against its quota and as a share of the whole host), client,
  incoming connectivity and listen port, autostart status, plan and billing.
- Traffic: daily upload/download bars for the rolling 30 days PMSS tracks.
- History: the last 7 or 30 days, hour by hour, to tell a box that is
  always slow from one having a bad hour: disk used against the quota,
  the host's iowait (each hour's mean and its worst poll) and cpu busy,
  with the window's disk growth, average iowait, worst hour and the number
  of slow hours (hours whose mean iowait was over the threshold set under
  Settings → polling & alerts, 20 % by default; 10 to 50 % can be picked,
  and the counts follow a change at once since they are worked out from
  the stored hours), next to PMSS's daily traffic for the same
  days. The hours come from the dashboard's own polls (summed per UTC
  hour, written every five minutes, kept 31 days in the database), so an
  hour the dashboard was not running stays empty rather than being drawn
  across, and a restart loses at most the last five minutes. Hours
  measured under another endpoint or host key (a record edited to point
  elsewhere) are not shown. Traffic needs no store of its own: PMSS keeps
  the daily series for 30 days.
- Host: the shared machine's cpu (busy, iowait, steal), memory and `/home`,
  and PMSS's own 24-hour "node vs. you" statistics (15 min / 1 h / 24 h
  averages and a trend, computed as its panel computes them).
- Torrents: one table per client (qBittorrent, rTorrent), each sortable by
  any column. DHT / PeX / local peer discovery state in the header, each a
  toggle (and a card tag when any is on, for deciding where private-tracker
  torrents may go; rTorrent has DHT and PeX only);
  the full list from each client with filter; add torrents by
  magnet, URL or `.torrent` file (optionally into a category, or stopped);
  stop / start / remove (with or without the files) per torrent; stop all /
  start all; and start / stop / restart of the client.
- Containers: rootless Docker containers with CPU and memory, start / stop /
  restart, and the daemon's storage driver, read again on every poll. The two
  slow fallbacks, `fuse-overlayfs` (a supported rootless backend, where
  `overlay2` is unavailable) and `vfs`, get a note in the tab saying what they
  cost; every other driver, the containerd image store's `overlayfs` included,
  says nothing. Neither is broken, and the note links Docker's storage driver
  documentation instead of telling anyone to switch: a change makes the
  existing containers, their writable layers and the old driver's images
  inaccessible.
- Transfers: copy or move a directory to another of your boxes, into a new
  directory or an existing one (keeping the files already there, or
  replacing those that differ), straight from box to box with rsync over
  SSH (see *Copying between boxes*), with bytes, rate, rsync's estimate of
  progress, and the result; a move removes the source only after rsync
  reports every file delivered and checked.
- Password: set a new password for the account, in the places Pulsed
  Media's setup put the first one (the Linux login, the web panel's password
  file, qBittorrent's WebUI), so that it is no longer the one their client
  panel can show (see *Changing an account's password*).
- Services: every process the account runs on the shared host (PMSS hides
  the other tenants'), grouped into the applications the PMSS stack ships or
  that customers commonly install: qBittorrent, rTorrent, Deluge, Radarr /
  Sonarr / Prowlarr and friends, Jellyfin, Plex, SABnzbd, pyLoad, FlexGet,
  Cloudplow, rclone, Syncthing, Resilio, lighttpd, Docker, FFmpeg, shell
  sessions. Per application: process count, resident memory, CPU share since
  the previous poll, uptime, listening ports and a link to where PMSS serves
  it. "Watch" an application to get an alert when it is not running. The
  processes using the most memory (up to 300) sit below, filterable.
- Logs: the log files found in the usual places under the home (PMSS's
  `~/.logs` and tracker cleaner, qBittorrent, Radarr / Sonarr / Prowlarr and
  friends, Jellyfin, SABnzbd, Deluge, rclone, FlexGet, pyLoad, Cloudplow,
  lighttpd) and every container's output. Pick one and the last 300 lines
  are read from the box on demand, with a line filter; nothing is streamed
  or stored.
- Storage: usage by top-level directory from a low-priority `du`, every few
  hours or on demand.
- Host: uptime, load, memory and CPU of the shared host, GPU/render node
  access, PMSS account settings.

![Box overview: disk, upload, bandwidth and CPU/RAM tiles, box status and client details, plan and billing with per-box links](docs/screenshot-box.png)

![Torrents tab: client version and counts with DHT / PeX / LSD toggles, filter, pause all / resume all / add, and stop / remove / remove with files per torrent](docs/screenshot-torrents.png)

**qBittorrent lifecycle.** Install or update `~/bin/qbittorrent-nox` from the
[userdocs static build](https://github.com/userdocs/qbittorrent-nox-static)
(URL configurable). The download's sha256 is checked against the digest
GitHub publishes for the release asset (any GitHub release URL), or against
one you add to the URL as `#sha256=<64 hex digits>` (a mirror, a private
build). A URL other than the default with neither is refused; the default
installs unverified, and says so, only when GitHub's API cannot be
reached (a timeout, no connection, a server error, a confirmed rate
limit), not when it answers without a digest for the build or fails its
certificate check. Then an ELF and `--version` check
runs before the binary is swapped in atomically. The dashboard checks the latest GitHub release every
six hours and flags boxes that are behind or that need a restart to pick up a
new binary. "Set up autostart" writes a `~/bin/qbt-start` screen launcher and
the `@reboot` and `*/5 * * * *` crontab entries without touching other
crontab lines (a line that runs the helper along with something else is
kept), after saving the previous crontab to
`~/.config/pmss-fleet-manager/crontab.bak`. An existing helper is left alone
unless its running check keys on `$USER`, which is empty under cron (so
`pgrep -u ""` fails and the helper starts another copy every five minutes):
the dashboard flags such a helper next to the autostart row, and "reapply"
rewrites it after saving the old one to
`~/.config/pmss-fleet-manager/qbt-start.bak`. Where qBittorrent is enabled in
the Pulsed Media panel, PMSS runs and configures it itself: the dashboard
still monitors it, but refuses to install, autostart or start a build of its
own, and its restart only stops the client and leaves starting it to the
panel's watchdog.

**Alerts.** Unreachable box, suspended account, disk at threshold or over
quota, traffic at threshold, throttled, qBittorrent or Docker down,
qBittorrent without incoming connectivity (firewalled or disconnected) for
more than ten minutes (a client with no torrents is not timed: nothing can
reach its port), container
exited non-zero (one alert per container up to twenty per box, then one
alert counting the rest: the names are the box's to invent), a watched
application not running, process memory near the
slice limit, a kernel OOM kill in
the slice, renewal within N days or overdue (counted in calendar days of the
dashboard host's time zone; keep it the same as yours). Alerts
auto-resolve, can be acknowledged or dismissed, and the count shows in the
sidebar. Live updates arrive over server-sent events.

**Pulsed Media customer API.** Paste a read-only API key from the client area
(`https://pulsedmedia.com/clients/index.php?m=pmapi`) into settings. Services
are matched to boxes by hostname and username, which fills in plan name, price
per cycle and per month, next due date, web UI and permanent-address links, and
Pulsed Media's own usage accounting. Services you have not added yet get an
"add box" shortcut; it prefills the host and username and leaves plan and
renewal date blank on purpose, so the box keeps showing the live API values
(the wizard says so and previews them). The feed is synced every six hours and
on demand. Manual plan and renewal values on a box take precedence, and a
typed renewal date does not follow the next billing cycle. Only Active and Suspended
services count towards costs and renewal alerts; any other status (Cancelled,
Terminated, Pending, Fraud, Completed) stays listed but counts towards
neither. The services are listed on their own **Services** page (in the
sidebar once a key is set), with a search box (product, login, status, box
and so on; every word must match), a status choice (all, or one status, each
with its count) and a box choice (all, with a box in this dashboard, or not
added here). The two choices are remembered by the browser, the search is
not; costs, alerts and box matching are unaffected.

**Plan I/O and CPU priority.** Every Pulsed Media plan has an I/O priority
and a CPU priority, weights on systemd's scale (Archive below 100, Standard
from 100, Performance from 500, High from 1000) that decide the box's share of
the disk or the processor when the host is busy. The customer API does not
report them, but the public plan page
(`https://pulsedmedia.com/eternal-vainamoinen.php`) prints them for every plan
on sale, so the dashboard reads that page and matches its listings to each
box's plan name (the plan typed on the box, else the product the API matched;
the API dresses the names up, "Eternal Väinämöinen - Seedbox 1TB R5 10G" or
"Dragon-R Trophy 100 Years GiveAway", so a listing matches when its words
open the name and the longest one wins).
The result is a card tag (`IO 100 · CPU 500`) and two rows on the box's
overview, each marked with where it came from. The page is read when you press
the button (settings, or the box's overview when a value is missing) and on
its own only while an API key is set, when a box's product is missing from
the last read (once per product, and automatic reads at least an hour apart);
the request carries nothing about your account. Plans no longer sold are not on the page, and one name sold twice
with different priorities is left blank: type the weights into the box's edit
form in either case, which also overrides the page's values.

**pmdb.fyi hardware catalogue (opt-in).** [pmdb.fyi](https://pmdb.fyi) is a
community-run public table of Pulsed Media host hardware
([source](https://github.com/schmintendo/pmdb)). Tick the box in settings and
choose a submission identifier (a nickname the catalogue uses to link your
submissions; not a login, and left out of its current public API and pages;
use the one you upload YABS results under, if you do), and the dashboard
submits the host each of your boxes runs on, from facts the probe already
reads: hostname, CPU model, core count, clock, RAM, swap, storage, whether
the host is a KVM guest, its distribution, kernel and architecture, the
plan name of your box on it (when it matches a plan the catalogue knows)
and the number of user accounts on the host. The clock and the storage are
measured the way [yabs.sh](https://github.com/masonr/yet-another-bench-script)
measures them (the live clock from `/proc/cpuinfo`; every local filesystem,
counted once), so the figures agree with YABS uploads of the same host,
and are read only while the integration is on. Nothing
about your usage, torrents, client or SSH setup leaves the dashboard (as
with any web request, the service sees your IP address and the client
name). The catalogue keeps one row per host that every contributor's
submission replaces, so the dashboard sends the fullest row it can and,
where it lacks a value, reads the catalogue's current row first and repeats
that value, or skips the host when it cannot, so a known value is not
erased (best effort: another contributor can post between its read and its
write). A host is submitted once, then again when these facts change, after
30 days, or when you change the identifier, at most 25 submissions every
ten minutes; the receipts are kept in the database, so a restart posts
nothing. The check runs after a box's quarter-hourly inventory (asking the
catalogue only while a host is due), every six hours, and on demand. The
settings dialog's pmdb.fyi section lists each host's standing (submitted and when, due, skipped,
or the error) with a link to its catalogue page. Off by default; untick
the box to stop it. What is submitted is what each box reports about
itself: turning this on trusts your boxes' probe output under your
identifier, so a compromised account on one box could get a made-up host
row submitted in your name (a box that keeps reporting new hostnames gets
each one tried, within the rate budget). Leave it off if that matters to
you.

## Run

Requires Go 1.27 or later to build (go.mod names the exact toolchain and the go command fetches it). No other runtime dependencies.

**Run it on a machine you control**, such as a home server, a NAS, a VPS or
your workstation, and **not on a Pulsed Media seedbox, storage box or any
other shared host.** The dashboard holds the SSH and WebUI credentials for
every box in your fleet. File modes and the optional encryption keep
other user accounts out of the database, `-auth` protects the dashboard
itself, and the loopback bind limits access to the local machine, which
on a shared host is exactly where the other tenants are: every one of
them can open a loopback port. None of it protects against privileged
access, and on a shared host the provider's staff and anyone who gets
root are on the same kernel as the database and the process memory. That
is outside the threat model; see *Security and hardening*.

```sh
make build                                 # or: go build -o pmss-fleet-manager ./cmd/pmss-fleet-manager
./pmss-fleet-manager                       # http://127.0.0.1:8080, data in ./data
mkdir -p -m 700 ~/.config/pmss-fleet-manager
(umask 077; printf '%s' 'me:secret' > ~/.config/pmss-fleet-manager/auth)
./pmss-fleet-manager -listen 127.0.0.1:8080,10.11.0.13:8080 -auth-file ~/.config/pmss-fleet-manager/auth -data /var/lib/pmss-fleet-manager
```

`-auth me:secret` works too, but it puts the password in the process list,
where every user on the machine can read it.

Flags, or the matching environment variables `PMSS_LISTEN`, `PMSS_DATA`,
`PMSS_AUTH`, `PMSS_AUTH_FILE`, `PMSS_SSH_KEY`, `PMSS_SSH_TIMEOUT`,
`PMSS_MONITOR_ONLY`, `PMSS_LOG`,
`PMSS_ALLOWED_HOSTS`, `PMSS_BASE_PATH`, `PMSS_FRAME_ANCESTORS`, `PMSS_SECRET_FILE`,
`PMSS_SECRET_PREVIOUS_FILE`,
`PMSS_FORGET_ENCRYPTED_CREDENTIALS`; `PMSS_SECRET` and
`PMSS_SECRET_PREVIOUS` exist only as environment variables:

| flag | default | meaning |
|---|---|---|
| `-listen` | `127.0.0.1:8080` | bind address, or several comma-separated |
| `-data` | `./data` | directory for the SQLite database (created 0700) |
| `-auth` | none | HTTP basic auth as `user:password`; set it if you bind to a non-loopback address |
| `-auth-file` | none | file holding that login as `user:password` (a container secret, say); one trailing line ending is ignored and nothing else, so a password may end in a space. A configured file that is missing, empty or not `user:password` stops the start. Set this or `-auth` / `PMSS_AUTH`, not both |
| `-ssh-key` | none | private key file tried for every box without a key path of its own, before `~/.ssh/id_*`; a box's own key path always wins |
| `-ssh-timeout` | `45s` | how long an SSH connection may take to come up, and how long the detection probe and the poll's probe may run, e.g. `90s` or `2m`. Raise it for a box too busy to answer in time: the covered steps then fail with `context deadline exceeded` and the dashboard shows the box as degraded. Other SSH steps keep their own deadlines: the liveness check on an already open connection stays at 10 s, and rTorrent's detached transport at 20 s. Capped at `24h`. Applies to every box, not one. Detection in the add wizard gets a budget of twice this plus 45 s, so a box set to `2m` can actually be added |
| `-monitor-only` | off | refuse the web UI's actions on the boxes (`PMSS_MONITOR_ONLY=1`): torrent, client, discovery, container, transfer and password actions answer 403 and their controls are hidden; monitoring runs as usual. Adding, editing and removing boxes, alerts, settings, refresh, du and log reads still work. It limits this interface, not the SSH keys it holds: see *Security and hardening* |
| `-log` | `info` | `debug`, `info`, `warn`, `error` |
| `-allowed-hosts` | none | extra Host header names to serve, comma-separated, e.g. the name a reverse proxy uses; the listen addresses and localhost are always allowed, and on a wildcard bind (`0.0.0.0`, `::`) so is any IP address |
| `-base-path` | none | URL prefix when a reverse proxy serves the dashboard under a sub-path and forwards it unchanged, e.g. `/fleet` (then open `https://proxy/fleet/`); leave unset if the proxy strips the prefix before forwarding |
| `-frame-ancestors` | none | origins allowed to embed the dashboard in a frame, comma-separated, e.g. `https://homeassistant.local:8123` (an origin only: scheme, host and optional port; prefer a DNS name, because browsers are not required to match an IP literal). Unset keeps the default refusal `frame-ancestors 'none'` and `X-Frame-Options: DENY`; once set, the CSP names those origins and keeps `'self'`, so the dashboard can also be framed by its own origin, and `X-Frame-Options` is dropped, because it cannot carry more than one ancestor. Home Assistant shows apps in an iframe, so its app wrapper needs this. A listed origin can frame the dashboard and so present its controls to its users: list only a parent you trust not to mislead them into acting on the boxes |
| `-secret-file` | none | file holding the secret that encrypts the stored credentials, or set `PMSS_SECRET` to the secret itself; see *Encrypting stored credentials* below. Unset keeps them in plain text |
| `-previous-secret-file` | none | when changing or removing the secret: file holding the one the credentials are encrypted with now, or set `PMSS_SECRET_PREVIOUS`; for one start |
| `-forget-encrypted-credentials` | off | after losing the secret: remove every stored credential that does not decrypt, then start |

### TUI

![Terminal fleet view: five boxes with status, disk, traffic, iowait, CPU/RAM, rates and alerts](/AlteredParadox/pmss-fleet-manager/raw/main/docs/screenshot-tui.png)

`pmss-fleet-manager tui` draws the fleet in the terminal. It is a **read-only
client of the running dashboard's own API**: the same numbers as the web page,
no second poller, and nothing new that holds the boxes' credentials.

```
./pmss-fleet-manager -data ~/.config/pmss-fleet-manager &   # the dashboard
./pmss-fleet-manager tui                                   # 127.0.0.1:8080
./pmss-fleet-manager tui -api https://nas:8080 -auth-file ~/.config/pmss-fleet-manager/api-auth
./pmss-fleet-manager tui -once                             # one screen, no terminal
./pmss-fleet-manager tui -json                             # the fleet, for a script
./pmss-fleet-manager tui -json -box luonto                 # one box's detail
```

`j`/`k` or the arrows move, `enter` opens a box, `b` goes back, `r` refreshes,
`?` shows the keys, `q` quits. `-once` prints the same table as plain text and
exits, which is what a cron job, a `| grep` or a test wants; it is implied when
stdout is not a terminal. `-refresh` sets the poll interval (5s by default),
`-api` and `-auth`/`-auth-file` point it at another instance.

The table never drops the box name, its status or its alert count: those are
what the screen is for, and a narrow terminal loses the rates and the torrent
count first. The detail page reads `GET /api/boxes/{id}` for the same box, so
it shows what the dashboard has, including the plan, the traffic window and the
last error.

`-json` prints the structures the screen is built from (`fleet` and `alerts`,
or `box` when `-box` names one by name or id) and exits. It is the third face
of the same read-only client: no terminal codes, no writes, and
`encoding/json` escapes C0 (ESC, tab, CR). C1, DEL and the bidi overrides come
through as the API sent them, so a program that prints the document to a
terminal should strip or escape those first. An agent gets the fields the web
page has without a `curl` next to the binary. A box document carries that
box's alerts, not the fleet's, and a failed alert read is reported as
`alerts_error` rather than an empty list, which is also how a caller should
check `alerts`, since `null` and `[]` both appear. A box the dashboard has not
polled yet has no state of its own; the document then carries the fleet row, so
`id`, `name` and `status` (`pending`) still say which box was asked for. A
document that printed exits 0 even then, so a caller can read the field
instead of treating the answer as lost; `-once` has no such field and exits 3
for the same condition.

Two limits of `-box` are worth knowing. The fleet-wide alert list stops at 200
rows, so a box document can miss alerts past that cap, and `alerts_error` is
the only sign of a failed read. A name that matches more than one box resolves
to the first one listed, and a name that is all digits shadows the box with that
id, since `-box` tries names before ids and no value forces the id lookup.

A login is only sent over `https://`, or to `127.0.0.1` / `localhost`: over
cleartext to another machine the password is on the wire, so the client refuses
that combination rather than warn. The dashboard binds loopback by default, so
the usual setup needs no login at all. Redirects are refused: a proxy that
answers 3xx is an error, not a hop that would repeat the login elsewhere.

It is not a way to run the dashboard without it: the poller, the store and the
SSH credentials stay on the server side, in one place.

### Encrypting stored credentials

Box SSH passwords, qBittorrent WebUI passwords and the Pulsed Media API key
live in the SQLite file, as do two settings that may carry a token: each box's qBittorrent start command and the qBittorrent
download URL. By default they are in plain text, protected by the file's
mode (0600 in a 0700 directory). To encrypt them, give the dashboard a
secret from outside the data directory:

```sh
openssl rand -base64 32 > /etc/pmss-fleet-manager.secret && chmod 600 /etc/pmss-fleet-manager.secret
./pmss-fleet-manager -secret-file /etc/pmss-fleet-manager.secret
# or, for a container:  -e PMSS_SECRET="$(openssl rand -base64 32)"
```

- **What it protects.** A copy of the database on its own: a backup, an
  appdata share on the LAN, a file attached to a bug report, a file-read
  bug. It does not protect against whoever can read the process's
  environment or the secret file on the same host, which is the same
  person who could read a 0600 database. So the secret must not travel
  with copies of the database: not in the data directory, not in a
  backup set that includes it, and not in a container template or compose
  file that sits on a share exported next to the data (on Unraid the
  template XML is on the flash drive; see *Running in a container*). A
  secret file on an unexported path, mounted read-only, is the safe
  default; the environment variable is for setups where nothing writes
  the environment to disk.
- **The secret must be random**, at least 24 characters and ideally the 44
  that `openssl rand -base64 32` prints. The key is derived with HKDF
  (no stretching), so a memorable passphrase could be brute-forced offline
  against the very file this guards. Keep a copy in a password manager:
  a lost secret means re-entering every password and key.
- **First start with the secret** encrypts the credentials already in the
  database, then vacuums the file and truncates the write-ahead log so the
  plain text is not left in free pages; if that cleanup is interrupted it
  is finished at the next start before anything is served. The same scrub
  runs once more when a release adds columns to what is encrypted (1.12
  added the qBittorrent start command and download URL), so plain text a
  column held before it was encrypted, even one already cleared, does not
  stay behind either. The database
  records whether its credentials are encrypted and keeps a small key
  check (a fixed string sealed under the secret), so that marker, not what
  a value looks like, decides: a password that happens to start with
  `pmss1:` is a password in a store marked plain text, and the secret is
  verified at every start even when no credential is stored yet. The one
  time a value's shape is consulted is a database that has no marker yet
  (never opened by a release with encryption support, or metadata lost):
  a credential there that is exactly shaped like this dashboard's
  ciphertext is refused rather than sent to a box as a password. Nothing
  changes in the dashboard.
- **A box's credentials are tied to that box.** From 1.24 its SSH
  password, WebUI password and start command are encrypted together with
  the box's ID, host, port and user. A copy of the database edited by
  someone without the secret (a box pointed at their own server, or one
  box's password moved onto another) then does not decrypt: the dashboard
  refuses to start on it, and a restore refuses the file, rather than
  sending the password to that server. Editing a box in the dashboard
  re-encrypts what it keeps for the new endpoint. The pinned host key is
  not part of it. The first start of 1.24 converts the existing
  credentials in place. Someone who cannot forge a ciphertext could still
  write plain text in its place (their own start command or download
  link), which the dashboard reads as left by a build without the secret;
  a restore refuses that too (below). It covers the credentials only: the
  rest of a backup, such as a box's name or a key-based box's host, is
  restored as the file has it, so keep backups where only you can write
  them, as well as read them.
- **Starting without the secret, or with a different one, is refused** with
  a log line saying so, or naming the first credential it could not read.
  The pollers would otherwise present ciphertext to your boxes as the
  password. Fix the environment and start again; nothing is lost. The same
  refusal covers a database whose encryption markers were damaged or only
  partly restored: the dashboard fails closed rather than guess, and the
  log line says what to do.
- **Changing or removing the secret:** for a single start, give the old
  one as `PMSS_SECRET_PREVIOUS` or in a file named by
  `-previous-secret-file` / `PMSS_SECRET_PREVIOUS_FILE`. Credentials are
  rewritten under the new secret, or back to plain text when no current
  secret is configured at all: neither `PMSS_SECRET`, nor
  `PMSS_SECRET_FILE`, nor `-secret-file`. Remove the previous one once
  that start has succeeded. In a container, run the rotation as a one-off
  `docker run --rm` with both files mounted rather than editing the
  template, so the old secret is never recorded there.
- **Lost the secret:** start once with `-forget-encrypted-credentials`
  (or `PMSS_FORGET_ENCRYPTED_CREDENTIALS=1`). Credentials that do not
  decrypt are removed, the rest of each record stays, and the edit forms
  ask for the passwords again (a forgotten start command means the default
  start, a forgotten download URL the default build). It is also the way
  through a damaged marker: whatever still decrypts with the configured
  secret is kept. Unset it afterwards.
- **Do not roll back to a release before 1.24 with an encrypted
  database once 1.24 has run with the secret.** Older releases do not
  know the new format and refuse to start ("written by a newer version").
  Restore a backup taken before the upgrade instead, or switch encryption
  off first as described next.
- **Do not roll back to a release before 1.9 with an encrypted
  database.** An older build knows nothing about the encryption and would
  present the ciphertext to your boxes as the password. Switch encryption
  off first: start once with the current secret given as the previous one
  (`PMSS_SECRET_PREVIOUS`, `-previous-secret-file` or
  `PMSS_SECRET_PREVIOUS_FILE`) and every current-secret input removed
  (`PMSS_SECRET`, `PMSS_SECRET_FILE` and `-secret-file`). That start's
  log no longer says `stored credentials are encrypted` and, if anything
  was stored, says `rewrote stored credentials ... encrypted=false`; then
  downgrade.
  The same goes for a release before 1.12 once 1.12 has run with the
  secret: those read the start command and download URL as plain text, so
  starting qBittorrent would run the ciphertext as a command on the box
  and installs would refuse the URL.
- The format is AES-256-GCM with the column name as additional data, the
  key derived with HKDF-SHA256 from the secret; stored values start with
  `pmss1:`. The SSH key files a box points at are not touched: they are
  yours to protect, and the agent keeps them out of reach altogether.

### Backing up the dashboard

The dashboard's own state is one SQLite file, `pmss-fleet-manager.db` in
the data directory: the boxes and their credentials, pinned host keys,
settings, alerts and the transfer history. A backup of it is a backup of
the dashboard's configuration, **not of anything on your boxes**.

```sh
./pmss-fleet-manager backup -data /var/lib/pmss-fleet-manager -out ~/fleet-$(date +%F).db
```

- **Take it while the dashboard runs**, no stop needed. The command copies
  one consistent moment of the database and its write-ahead log into a
  single file, owner-only (0600), with no free pages, so nothing deleted
  earlier comes along. It refuses a target that already exists, then
  checks the copy and prints what it holds: the number of boxes and
  whether the credentials in it are encrypted. `-out -` writes it to
  standard output, for a container where the command cannot see your
  paths. Your shell then creates the file, with its umask, so set an
  owner-only one for it:
  `(umask 077; docker exec pmss-fleet-manager /pmss-fleet-manager backup -out - > fleet.db)`.
- **The secret is not in the backup.** With credential encryption on
  (*Encrypting stored credentials*), the passwords, WebUI passwords and API
  key in the file are ciphertext, and restoring needs the same secret. Keep
  the secret apart from the backups (a password manager, not the same
  folder, archive or share), and keep a copy of it: a backup without its
  secret restores everything except the credentials. Without encryption
  the file holds every credential in plain text, so treat it as you would
  the passwords themselves.
- **SSH key files are not in it either.** A box set to a key path, or the
  `-ssh-key` default, refers to a file outside the database: back those up
  your own way.

To restore, stop the dashboard and run:

```sh
./pmss-fleet-manager restore -data /var/lib/pmss-fleet-manager -secret-file ~/.config/pmss-fleet-manager/secret -in ~/fleet-2026-11-16.db
```

- **It refuses while a dashboard runs on that data directory.** From 1.22
  the server holds a lock on the directory (`pmss-fleet-manager.lock`) and
  restore takes the same lock; an older server holds none, so stop it
  first. The lock also stops a second server from starting on the same
  directory.
- **It checks before it replaces anything:** that the file is an intact
  database of this dashboard (not one still in use, with a write-ahead log
  beside it), and that the dashboard would start with it and the
  configured secret (`-secret-file`, or `PMSS_SECRET` / `PMSS_SECRET_FILE`
  as for the server). A wrong or missing secret is refused with the
  database untouched. If the secret is truly lost, `-skip-secret-check`
  restores anyway, and the first start then needs
  `-forget-encrypted-credentials` (the forms ask for the passwords again).
  A plain-text backup restored with a secret configured (and
  `-accept-plain-credentials`, below) is encrypted on the spot.
- **It refuses a file whose box credentials were changed outside the
  dashboard**, such as a box's host edited in the backup by someone
  without the secret, so the password never reaches their server
  (*Encrypting stored credentials*).
- **It refuses plain text where a credential should be encrypted**: in a
  backup that is encrypted (even with its encryption markers removed),
  and in any backup restored with a secret configured. A backup of an
  encrypted dashboard never holds it, so the file was altered: someone
  without the secret could have written their own start command or
  download link, which would run on your box. A plain-text backup you
  made yourself, restored with a secret to encrypt it, needs
  `-accept-plain-credentials`. Without a secret, a plain-text backup
  restores as before.
- **It refuses a file with triggers, views or virtual tables**, which
  this dashboard never creates, and **it never installs the file's
  schema**: the rows are copied into a fresh database with this
  version's tables, so a foreign key, default or constraint someone added
  to the backup cannot rewrite a row during the restore or afterwards.
- **These checks run in `restore`, with the server's secret.** Give it
  the same secret the server starts with: without one, an encrypted
  backup stripped down to plain text looks like a plain-text backup. A
  database copied into the data directory by hand is not checked at all.
- **A backup holding box credentials encrypted before 1.24 needs
  `-old-credentials keep` or `drop`** (any encrypted backup made by an
  older release that has saved box passwords). Those credentials are not
  yet tied to their box, so nothing
  can tell whether someone who could write the file pointed a box
  elsewhere. `keep` restores them as the file has them (only for a file
  that has been where nobody else could change it); `drop` restores
  everything except those box credentials, and the edit forms ask for
  them again. The check needs no secret, so `-skip-secret-check` does
  not skip it. Backups taken with 1.24 or later need neither, and never
  hold such credentials: refused on one of those, the file was altered.
  Changing the secret retires every older backup's ciphertext for good.
- **The database it replaces is kept** beside it as
  `pmss-fleet-manager.db.before-restore-<UTC time>`, so a restore is
  undone by restoring that file. Delete it when you no longer need it: it
  holds the credentials too.
- In a container, stop the dashboard's container and run the restore as a
  one-off on the same data volume (`pmss-data` in the example below; use
  yours) with the same secret and, if you set one, the same `--user`, so
  the files keep their owner. `-in -` reads the backup from standard
  input, so the container needs neither a mount of the file nor
  permission to read it:
  `docker run --rm -i -v pmss-data:/data -e PMSS_SECRET_FILE=/run/secrets/credkey -v /path/to/secret:/run/secrets/credkey:ro ghcr.io/alteredparadox/pmss-fleet-manager:latest restore -in - < fleet.db`,
  then start the dashboard's container again.

### Running in a container

Each release also publishes a multi-arch image (linux amd64 and arm64) built
from the `Dockerfile`: a distroless base with nothing but the binary, CA
roots and time-zone data, running as an unprivileged user.

```sh
docker run -d --name pmss-fleet-manager \
  -p 127.0.0.1:8080:8080 \
  -v pmss-data:/data \
  -e TZ=America/Chicago \
  ghcr.io/alteredparadox/pmss-fleet-manager:latest
```

- The image listens on `0.0.0.0:8080` and keeps its database in `/data`.
  Every flag is available as the matching environment variable, so `-e
  PMSS_AUTH=me:secret` or `-e PMSS_BASE_PATH=/fleet` configure it.
- To encrypt the stored credentials, mount a secret file read-only and
  point `PMSS_SECRET_FILE` at it, for example `-v
  /path/to/secret:/run/pmss-secret:ro -e PMSS_SECRET_FILE=/run/pmss-secret`.
  The file must live somewhere a copy of the data directory does not
  travel with it: on Unraid that means a share whose SMB/NFS export is
  off, not `appdata`, and not the flash drive. **Do not put the secret in
  an Unraid template variable:** the template is saved in plain text on
  the flash drive, which is often exported as the `flash` share next to
  `appdata`, so the secret and the database would leak together.
  `-e PMSS_SECRET=...` is fine where the environment is not written to a
  shared place, but `docker inspect` and the compose file show it. Keep
  a copy of the secret outside the container either way: see *Encrypting
  stored credentials* for what happens when it is missing, changed or lost.
- The process runs as uid 65532. A named volume as above works out of the
  box; a bind-mounted directory has to be writable by that uid (`chown
  65532:65532 ./data`), or run the container with `--user "$(id -u)"`. If
  it is not, the container exits at once with a log line naming the
  directory, the uid it ran as and both fixes. Rootless Podman maps uids
  differently: see *Rootless Podman and Quadlet* below.
- **Unraid:** appdata folders belong to `nobody:users`, so either put
  `--user 99:100` in the template's *Extra Parameters* or `chown -R
  65532:65532 /mnt/user/appdata/pmss-fleet-manager`. The image does not read
  `PUID`/`PGID`; `--user` is the equivalent. SSH keys are looked up in
  `/home/nonroot/.ssh` whatever `--user` says, since the image sets `HOME`.
- Set `TZ` to the zone you want renewal days counted in; without it the
  container is UTC.
- Boxes that authenticate with an SSH key need the key inside the container:
  mount it read-only, for example `-v ~/.ssh/id_ed25519:/home/nonroot/.ssh/id_ed25519:ro`,
  or point the box's key path at wherever you mount it. The mounted key must
  be readable by the uid the container runs as: copy it, `chown 65532` and
  `chmod 600` the copy, or run with `--user` matching the file's owner. An
  unreadable default key is named in the connection error. For an agent,
  mount the socket and pass `SSH_AUTH_SOCK`. Password auth needs nothing extra.
- Because it listens on all interfaces, the Host-header check serves
  `localhost` and any IP address; any other name, such as the one a reverse
  proxy uses, has to be listed in `PMSS_ALLOWED_HOSTS`. Publishing the port on
  `127.0.0.1` as above and fronting it with a TLS reverse proxy is the
  intended setup.
- **Secrets as files.** The login, the credential secret and the SSH key can
  all come from mounted files, which keeps them out of `docker inspect`
  and the compose file: `-e PMSS_AUTH_FILE=/run/secrets/pmss-auth` (the file
  holds `user:password`), `-e PMSS_SECRET_FILE=/run/secrets/pmss-credkey`,
  and `-e PMSS_SSH_KEY=/run/secrets/pmss-key` for boxes without a key path
  of their own. Each must be readable by the container's uid.
- **Healthcheck.** The image has no shell or curl; the binary checks itself.
  `pmss-fleet-manager healthcheck` GETs `/healthz` on the address in
  `PMSS_LISTEN` (a wildcard bind is reached on loopback) and exits 0 or 1;
  `/healthz` is served at the root whatever the base path, needs no login
  and does not count against the failed-login throttle. The check runs as
  its own process and cannot see the server's flags: if you change the
  listen address, do it with `PMSS_LISTEN` rather than `-listen` (or set
  `PMSS_HEALTHCHECK_URL`), or the container reads as unhealthy. The
  Dockerfile declares it, which Docker uses; Podman ignores a Dockerfile
  healthcheck in OCI images, so with Podman or Quadlet set it yourself:
  `HealthCmd=CMD /pmss-fleet-manager healthcheck` (the leading `CMD` selects
  exec form; the image has no `/bin/sh`).
- **Hardening.** Only `/data` has to be writable: the image runs with a
  read-only root filesystem (`--read-only`, Quadlet `ReadOnly=true`, no
  `/tmp` tmpfs needed), `--cap-drop ALL` and `--security-opt
  no-new-privileges`. CI starts every image that way.

### Rootless Podman and Quadlet

The image runs unchanged under rootless Podman, as a systemd service through
a Quadlet unit. The notes below come from a user running it that way and
were checked on Podman 5.4.2 with crun on Debian 13: the unit at the end
started healthy on a read-only root with every capability dropped, the
login, credential secret and SSH key came from Podman secrets, and the
ownership recipes behaved as described. Restarting on a failed healthcheck
and starting at boot were not exercised. CI tests the image with Docker.

- **Ownership of `/data`.** Rootless Podman maps the container's uid 65532
  to a subordinate uid on the host (the start of your `/etc/subuid` range
  plus 65531, e.g. 231067 for a range starting at 165536), not to you, so
  `chown 65532:65532` on the host gives the wrong owner. A fresh named
  volume works as it is: Podman copies the image's `nonroot`-owned `/data`
  into it on first use (a volume that already exists keeps its ownership).
  For a bind mount, either `podman unshare chown 65532:65532 ./data`, or
  run with `--userns=keep-id:uid=65532,gid=65532` (Quadlet
  `UserNS=keep-id:uid=65532,gid=65532`) so the files belong to your own
  user.
- **Secrets.** The login, the credential secret and the SSH key can all be
  Podman secrets, mounted as files under `/run/secrets` with the owner and
  mode set in the container, so nothing has to be copied or chowned and
  nothing sits in the unit file or `podman inspect`:

  ```sh
  IFS= read -rsp 'Dashboard login (user:password): ' a; echo   # IFS= keeps leading/trailing spaces
  printf '%s' "$a" | podman secret create pmss-fleet-auth -; unset a
  openssl rand -base64 32 | podman secret create pmss-fleet-credkey -
  podman secret create pmss-fleet-key ~/.ssh/pmss_fleet_ed25519
  ```

  **Use crun with a read-only root.** With `ReadOnly=true`, secrets mounted
  under `/run/secrets` need the crun runtime, Podman's default when it is
  installed: under runc the container fails to start with "make mountpoint
  /run/secrets/...: read-only file system". Check with
  `podman info --format '{{.Host.OCIRuntime.Name}}'`; Podman picks runc
  when crun is missing, for example when Docker's runc is already there,
  so `apt install crun` (or drop `ReadOnly=true`).

  **Back them up separately.** Podman's default secret driver keeps
  secrets unencrypted (base64 in one JSON file) under
  `~/.local/share/containers/storage/secrets/`, next to `storage/volumes/`.
  A backup of that whole tree carries the credential secret together with
  the database it protects, which *Encrypting stored credentials* says to
  avoid: back up the volume on its own and keep the secret in a password
  manager.
- **Backup and restore.** `(umask 077; podman exec pmss-fleet-manager /pmss-fleet-manager backup -out - > fleet.db)`
  takes a consistent copy while it runs, owner-only (see *Backing up the
  dashboard*).
  To archive the whole volume instead, stop the service first: the
  database runs in SQLite's WAL mode, and an archive taken while it writes
  can catch the database and its write-ahead log at different moments. A
  clean stop folds the log into the database, so the archive is that one
  file.

  ```sh
  systemctl --user stop pmss-fleet-manager
  systemctl --user is-active pmss-fleet-manager   # inactive
  podman volume export pmss-fleet-data -o pmss-fleet-data.tar
  systemctl --user start pmss-fleet-manager
  ```

  To restore into a fresh volume, import the archive and give the volume
  back to the container's user: Podman sets a new volume's owner from the
  image only when it is empty at first use, so an imported one is left
  owned by your own user and the dashboard cannot write it ("attempt to
  write a readonly database").

  ```sh
  podman volume create pmss-fleet-data
  podman volume import pmss-fleet-data pmss-fleet-data.tar
  podman unshare chown -R 65532:65532 "$(podman volume inspect -f '{{.Mountpoint}}' pmss-fleet-data)"
  ```

  The restored database needs the same credential secret it was
  encrypted with.
- **Healthcheck.** Podman does not take the Dockerfile's healthcheck from
  an OCI image, so set it in the unit (`HealthCmd=CMD ...`: the leading
  `CMD` selects exec form, and the image has no `/bin/sh`).
  `Notify=healthy` makes systemd count the unit as started only once a
  check passes, and `HealthOnFailure=kill` with `Restart=on-failure`
  restarts a container that stops serving. The first regular check runs
  one `HealthInterval` after the start, so on its own `Notify=healthy`
  holds the start for a minute; the startup check in the unit below
  (`HealthStartupCmd`, every 2 s until it passes) gets it there in about a
  second.
- **Firewall.** With rootless Podman's default `pasta` networking a
  published port is an ordinary host socket, so the host firewall's INPUT
  rules (UFW, nftables) apply to it, unlike rootful Docker. Publishing on
  one interface address (`PublishPort=100.x.y.z:8080:8080`) works, but the
  address must exist when the container starts.
- **Start at boot.** A rootless Quadlet runs in your user's systemd
  instance; `sudo loginctl enable-linger "$USER"` starts that instance at
  boot without a login. It cannot wait on the system's
  `network-online.target`; Quadlet in Podman 5 adds its own user-level
  wait for the network, so the unit needs no network dependency of its
  own.
- **Pin a version.** Releases are tagged `X.Y.Z`, `X.Y` and `latest`. An
  encrypted database cannot go back to a release before 1.9 (before 1.12
  once 1.12 has run with the secret) without switching encryption off, and
  `podman auto-update` restarts onto whatever the tag points to, so pin
  `X.Y.Z` or a minor tag rather than `latest`.

A complete unit, `~/.config/containers/systemd/pmss-fleet-manager.container`:

```ini
[Unit]
Description=PMSS Fleet Manager

[Container]
Image=ghcr.io/alteredparadox/pmss-fleet-manager:1.25
ContainerName=pmss-fleet-manager
PublishPort=127.0.0.1:8080:8080
Volume=pmss-fleet-data:/data
Environment=TZ=America/Chicago
Secret=pmss-fleet-auth,type=mount,target=/run/secrets/pmss-fleet-auth,uid=65532,gid=65532,mode=0400
Environment=PMSS_AUTH_FILE=/run/secrets/pmss-fleet-auth
Secret=pmss-fleet-credkey,type=mount,target=/run/secrets/pmss-fleet-credkey,uid=65532,gid=65532,mode=0400
Environment=PMSS_SECRET_FILE=/run/secrets/pmss-fleet-credkey
Secret=pmss-fleet-key,type=mount,target=/run/secrets/pmss-fleet-key,uid=65532,gid=65532,mode=0400
Environment=PMSS_SSH_KEY=/run/secrets/pmss-fleet-key
ReadOnly=true
NoNewPrivileges=true
DropCapability=all
HealthCmd=CMD /pmss-fleet-manager healthcheck
HealthInterval=60s
HealthTimeout=5s
HealthRetries=3
HealthStartPeriod=20s
HealthStartupCmd=CMD /pmss-fleet-manager healthcheck
HealthStartupInterval=2s
HealthOnFailure=kill
Notify=healthy

[Service]
Restart=on-failure
TimeoutStartSec=300

[Install]
WantedBy=default.target
```

```sh
sudo loginctl enable-linger "$USER"
systemctl --user daemon-reload
systemctl --user start pmss-fleet-manager
```

`PMSS_AUTH_FILE`, `PMSS_SSH_KEY` and the healthcheck need 1.11.0 or later;
with 1.10 or earlier, use `Secret=pmss-fleet-auth,type=env,target=PMSS_AUTH`
for the login (it then shows in the container's environment), mount the key
at `/home/nonroot/.ssh/id_ed25519` instead, and leave out the `Health*` and
`Notify` lines. To listen on another port, set `PMSS_LISTEN` rather than
passing `-listen`, so the healthcheck finds it.

### Adding a box

Open the UI and use **add box**. The wizard connects, pins the host key, runs
the probe and shows what it found (quota, traffic limit, qBittorrent binary and
WebUI port, Docker socket, CPU) before you confirm. SSH auth can be a key file,
your ssh-agent, or a password; with "auto" it tries the `-ssh-key` default
if one is set, then `~/.ssh/id_ed25519`, `id_ecdsa` and `id_rsa`, then the
agent, then a password if one is set.

### Editing a box

Blank password fields keep the saved passwords. They are only ever used for
the host, port and user they were saved for: moving a box to a different
endpoint with a blank SSH or WebUI password is refused until you re-enter
it (or remove it), both on save and on "test connection". Before any action
that logs in to the WebUI the dashboard re-reads the box's socket table to
confirm the port is still bound by your account. Switching SSH auth to a key or the agent
removes the saved SSH password; a checkbox removes the saved WebUI password.
Over the API, an edit (`PUT /api/boxes/{id}`) must carry the record's
`revision` as `GET` returned it; a stale one is refused with 409 and the
current record, which the edit form reloads into itself. Every request
that acts on a box (torrent, client, discovery, container, transfer and
password actions, adding torrents) must carry `?rev=` with the box's `box_rev` from
`GET /api/state`: 400 without it, 409 when the box was edited since.
An edit that moves the box to another host, port or account, or forgets
the pinned host key, starts it over as a new machine: nothing the old one
reported is carried or restored, its alerts except the renewal one are
resolved, and actions on it (qBittorrent, WebUI, containers, log reads)
answer 409 until the first complete probe; the page greys those buttons
meanwhile and `GET` shows the box's `ready` flag.
The pinned host key belongs to the host and port: it is kept while they are
unchanged, cleared when they change or when you tick "forget the pinned SSH
host key", and a key the wizard saw never replaces an existing pin. Because
the first connect after forgetting trusts whatever key answers, and with
password auth sends the SSH password to it, ticking "forget" asks you to
confirm.

### rTorrent

A box can run rTorrent beside or instead of qBittorrent; both are monitored
when enabled under edit. The dashboard talks to rTorrent over its SCGI
unix socket (`~/.rtorrent.socket`, read from `~/.rtorrent.rc` and
`~/.rtorrent.rc.custom`, or set per box as `unix:/path`), through the SSH
connection as the tenant, so no password is involved: the socket's
permissions decide who may connect. A socket path, discovered or set, must
be inside the account's home: one elsewhere could be another account's
daemon, so it is not dialed. A loopback TCP endpoint
(`tcp:127.0.0.1:port`) is accepted too, but SCGI has no authentication of
its own and on a shared host every tenant can reach the same loopback port:
anyone on the box could then drive your rTorrent. The dashboard checks that
the port is owned by your account before it connects, which keeps it from
talking to an impostor (on hosts whose socket-table privacy keeps the
socket tables from your account it does not connect at all, unless you
allow the listener check alone for that box, as described under
qBittorrent access), but it
cannot keep others from talking to your rTorrent. Keep the unix socket
unless the host isolates loopback between tenants. The client is PMSS's own, started by the panel's watchdog, so there is no
install, start or stop for it here; the tenant's `~/.rtorrentDisable`
marker is shown and silences the alert. On a box running both clients the
torrents tab shows a table per client, each with its own counts, add button
and column sort; the fleet-wide torrents view has a client column (sortable
like the others). Torrent actions: stop, start, remove,
remove with data, add. Remove with data asks rTorrent for the
torrent's path, erases the torrent, then deletes on the box only after the
box itself resolved the path through symlinks and found it strictly inside
rTorrent's download root, which must itself be strictly inside the home.
The removal and the deletion then run under the dashboard's own deadlines:
closing the browser, editing the box or stopping the dashboard does not cut
them (a stop waits for an admitted deletion to finish). If the deletion
fails after your request has already ended, the outcome is not lost: it is
logged, shown under rTorrent on the box's torrents tab until you dismiss
it, and raised as an alert. Two limits remain.
A hard kill of the dashboard process after the removal and before the
deletion has completed leaves the torrent gone and all or part of its files
behind; those files are visible on the box and can be cleaned up by hand.
And a process of the same account that renames another directory into the
very name being removed, in the instant between the check and the removal,
can have that directory deleted instead; that data is only recoverable from
a backup.

**Peer discovery.** The rTorrent header has DHT and PeX toggles like
qBittorrent's (rTorrent has no local service discovery). A click writes the
setting to `~/.rtorrent.rc.custom`, which PMSS's own `~/.rtorrent.rc` imports
last, so it survives a restart: the first line already setting it (either
spelling, `dht.mode.set` / `dht`, `protocol.pex.set` / `peer_exchange`) is
replaced, later ones are dropped, and the rest of the file is kept as it
was; the file is replaced by a rename and keeps its mode, and a symbolic
link, a non-regular file or one over 1 MiB is refused. The setting is then
applied to the running client, and what the client reports afterwards is
shown. DHT off is written as `off`, not `disable`: both keep DHT from
running, but a client started with `disable` never initialises DHT and so
cannot turn it on until it is restarted; the toast says so, and the toggle
carries ↻ until the running client matches the file. PeX is a default,
not a switch on every torrent: rTorrent copies it into each torrent when the
torrent is loaded, so torrents loaded after the change get it, while those
already loaded keep their own setting, even when stopped and started again
(remove and re-add one to change it). The toggle, toast and indicators say
"default for new torrents" for that reason.

**Labels.** A label (ruTorrent's `custom1`) is attempted once, right after
the torrent is loaded, and never retried: the add's answer says how many
torrents were loaded with the label not applied or confirmed (rTorrent
refused it, or its answer was lost, so the label may or may not be set),
and the dashboard log says why. For a `.torrent` file that is the end of
it. A magnet only has a metadata placeholder at that moment; rTorrent drops
the placeholder's label when the metadata arrives and rebuilds the torrent,
and the dashboard does not set it again, because a later torrent with the
same hash cannot be told from the one you labelled and a missing label
beats a wrong one. Set a magnet's label in ruTorrent once its metadata has
arrived. Labels are a convenience, and the dashboard does not guard them
beyond this; what it
guards without compromise is deleting files, acting on the right machine
and account, and bounded operations against the box.

### qBittorrent access

The WebUI port is read from `~/.config/qBittorrent/qBittorrent.conf` on the
box unless you set one (both the 4.x `[Preferences]` and the 5.x `[WebUI]`
layouts are understood). Requests reach qBittorrent through the SSH tunnel, so
they arrive from the box's own loopback address. On a shared host other tenants
can reach that same loopback port, so keep WebUI authentication on and give the
dashboard the username and password rather than enabling the localhost bypass.

The poller never retries a rejected login: qBittorrent bans an IP after five
failures, its counter never decays, and on PMSS that loopback address is
shared with the `/user-<name>/` web path, so a ban would lock you out of
both. A rejected username/password is held until you change it, re-enter it
under edit, or restart the client from the dashboard (a fresh process has a
fresh counter). A detected ban is held for 65 minutes. Before any login the
probe also checks that the WebUI port is bound by your own uid, since on a
shared host another tenant could bind it while your client is down. It reads
`/proc/net/tcp`; on hosts where Pulsed Media's socket-table privacy option
has made that root-only it falls back to `ss -tlnp`, which still lists every
listener and can attribute your own to you.

"Start client" runs the per-box start command; when none is set it uses
`~/bin/qbt-start` if present, else `"$HOME/bin/qbittorrent-nox" -d`.

### Failures and backoff

A box that fails to poll is retried at the normal interval for the first few
failures, then the retry interval doubles up to ten minutes. The card shows
when the next try is due and offers "retry now", which reconnects at once.
The failure count and status survive edits and dashboard restarts, so a box
that is down stays "offline" (and its alert stays acknowledged) across them.
Disabling a box stops polling, resolves its open alerts and greys out its
actions; enabling it again starts from a clean slate. An alert whose source
could not be read on an otherwise good poll (quota command hung, traffic
file missing, docker daemon down) is kept rather than resolved and re-raised;
switching a source off for the box resolves its alerts.

### Changing an account's password

Pulsed Media sets one password when it creates an account and keeps it
readable in its client panel. PMSS puts that password in three places on
the box, and the *password* button on a box's page sets a new one in each
you tick:

| place | what uses it | how it is changed | what is sent to the box |
|---|---|---|---|
| Linux account | SSH, SFTP, FTP | the box's own `passwd`, the only way a tenant has; it asks for the current password | the current and the new password, as input to `passwd` |
| `~/.lighttpd/.htpasswd` | ruTorrent, the file manager and the other pages under `/user-<name>/`, WebDAV | the account's line is replaced, every other line and the file's mode kept | a bcrypt hash made by the dashboard (`$2y$`, as PMSS writes it) |
| `qBittorrent.conf` | the qBittorrent WebUI | the `Password_PBKDF2` line is replaced (in `[Preferences]`, and in `[WebUI]` where qBittorrent 5.3 moved it) | a PBKDF2 hash made by the dashboard |

The two passwords `passwd` needs travel inside the script the dashboard
sends on the SSH session's input, in a here-document that the box's
`/bin/sh` (dash, on Debian) hands to `passwd` through a pipe: they are
never part of a command line, an environment or a file on the box. A box
whose `/bin/sh` is bash, zsh or ksh is refused, since those may write a
here-document to a temporary file. The two hashes go the same way and are
handled by shell builtins only. For the web panel and qBittorrent the
password itself never leaves the dashboard. Both files are replaced by a
copy renamed over them, and only after every line of the copy was written
and counted: an account that is out of space or over its disk quota keeps
its old file and is told so.

The account goes first. If `passwd` refuses (a wrong current password, a
new one its rules reject: its own reason is shown), nothing else is
touched, so the three do not drift apart by accident. Each place is then
reported on its own: changed, not changed and why, skipped (the box has no
such file, or qBittorrent has no WebUI password set), or outcome unknown.
If the connection drops while `passwd` runs, one SSH login with the new
password, on a fresh connection, settles whether it took; when even that
cannot be tried, the result says that either password may be the valid
one. What already changed is unticked in the form, so a second try covers
only what is left.

qBittorrent writes its whole configuration from memory when it exits, so
the hash is written while no `qbittorrent-nox` of the account runs: a
running client is asked to exit, waited for (up to a minute), the file is
rewritten and read back, and the client is started again with the box's
start command (a panel-managed one is left to Pulsed Media's watchdog).
If something starts the client in the moment between its exit and the
write, it is stopped and the file written once more. The edit is refused
while an interrupted save (`qBittorrent_new.conf`) is pending, which
qBittorrent would load in place of the edited file.

Where the dashboard itself logs in with the password that changed (a
saved SSH password, saved WebUI credentials), the saved one is replaced in
the same step and the box reconnects with it. If that save fails, the
result says so in red: the box then has a password the dashboard does not
know, and its next connection is refused until you enter it on the edit
page. A box that authenticates with a key keeps no copy of the new
password at all, so type the current one from Pulsed Media's panel and
keep the new one in your password manager; the *generate* button makes a
20-character one and shows it for that purpose. With saved WebUI
credentials the dashboard goes on sending that password to qBittorrent at
each login, over the SSH tunnel, as it did before.

Limits worth knowing:

- Pulsed Media's panel is not told. It keeps showing the old password,
  and a password reset from their side (or a reprovision) sets theirs
  again in all three places.
- The new password is 8 to 72 printable ASCII characters (bcrypt reads no
  more than 72 bytes; HTTP, FTP and SSH clients disagree about how
  anything else is encoded), and the box's `passwd` applies its own rules
  on top.
- Deluge and Transmission are not touched: PMSS gives Deluge a generated
  service password of its own and runs Transmission without one. A
  qBittorrent in a container, or one started with its own `--profile`,
  keeps its configuration elsewhere and is not found.
- `passwd` stores the new Linux password in the system's default scheme
  (yescrypt on Debian 11 and later), not the bcrypt PMSS writes; logins do
  not care.
- Refused in monitor-only mode, like every other action on a box.

Over the API: `POST /api/boxes/{id}/password?rev=<box_rev>` with
`{"current":"…","new":"…","targets":["account","web","qbt"]}`; `current`
may be blank when an SSH password is saved. The answer lists each target
with `changed`, `failed`, `skipped` or `unknown` and a reason, the saved
logins that were replaced, and a warning if one could not be.

### Copying between boxes

The transfers tab copies, or moves, one directory from this box to another
box. Pick
the folder to copy with *browse* (or type its path), choose the
destination box (listed as *name — user@host*, with *:port* when it is not
22, so boxes with the same name stay apart; the confirmation and the job
card name both machines the same way), browse to an existing folder there (or type it), and say
where the copy goes: into a **new folder** inside it, which you name and
which must not exist yet; or **straight into that folder**, either
**keeping** the files already there (only what is missing is copied) or
**replacing** those that differ in size or modification time (the previous
version is lost; identical files are skipped). *Review copy* resolves both
paths on their boxes and shows them exactly, with the chosen rule and the
reminder that the source is left untouched; *start copy* then sets it up
and scrolls to its progress card. The picker lists one folder's subfolders
at a time (at most 1000, symlinks not followed), never leaves the
account's home, and shows no files. The data goes straight from box to box
(Pulsed Media does not charge for internal traffic); the dashboard only
sets the copy up, starts it and reads its status. Ticking *move* removes
the source afterwards (see *Moving*, below). There is no sync, no
`--delete`, no queue and no retries.

**Size check.** The confirmation step has an optional *estimate size*
button. It counts the source folder on its box (regular files by size,
and folders; symlinks and special files are not copied, so they are not
counted) with `find` at idle I/O and lowest CPU priority, stopping after
20 seconds, one scan per box at a time. It then compares the total with
the room in the destination's quota at its last poll (quota minus used,
and the file limit where the box reports one), and warns when the copy
looks too big, or would leave less than a tenth of that room. A scan cut
short (a large tree, an unreadable folder) shows *at least* what it
counted. Into an existing folder the files already there are not taken
into account, so the copy may need less. It is a warning, never a gate:
the copy starts the same way whatever it says, and files and free space
can change between the check and the copy. File sizes are what is
counted; on the destination, very many small files take somewhat more
than their sizes add up to, and a sparse file (a torrent client's
preallocated download, say) takes its full size there, which can make a
folder count for more than the source's own quota shows used.

*Parallel streams* (1, 2, 4 or 8; 1 by default) splits the work between
that many rsyncs running at once: the source's files are listed once and
dealt out by size, each to the stream with the fewest bytes so far, and
every stream logs in with the same job key at the start. One connection
is limited by the CPU it spends on encryption, so several can be faster
when the boxes' disks keep up (between two boxes, one rsync managed
108 MB/s and four 227 MB/s on cached data; the same disks read uncached
data at 14 MB/s, where streams would not help). What one rsync does not
do the same way: a single large file still goes in one stream; folder
modification times may not match the source's (other streams keep writing
into a folder after its time is set); a read-only folder arrives writable
by its owner (for the same reason; files keep their modes); and each
stream is one more login,
SSH connection and rrsync process on both boxes. A source that cannot be
listed whole (an unreadable folder in it) is not copied at all. The
job's exit code is 0 only if every stream's is, otherwise the gravest
one, and a move removes its source only after a 0.

How it is authenticated, per copy:

1. The source box generates a fresh ed25519 key in
   `~/.config/pmss-fleet-manager/transfers/<job>/`. The private half never
   leaves that directory and is deleted when the copy ends.
2. The dashboard adds the public half to the destination's
   `~/.ssh/authorized_keys` as one line,
   `restrict,expiry-time="<setup + 30 min>",command="/usr/bin/rrsync -wo -no-del -munge '<chosen dir>'"`:
   no shell, no forwarding, no PTY; it can only write into the chosen
   directory, cannot read anything and cannot use rsync's delete options;
   symlinks it sends are munged on arrival, so even a source that turned
   hostile (it holds the key) cannot use one to write outside the
   directory; no new login with it after 30 minutes (each rsync connects
   once, at the start, so a long copy is not cut off). A copy in parallel
   streams adds `-no-lock`: rrsync otherwise lets one session at a time
   into its directory, and that lock confines nothing (rrsync checks
   every path either way).
   The file is edited under a lock by copy-and-rename; no other line is
   touched, and removal puts it back byte for byte (including `~/.ssh` and
   the file themselves if the copy created them).
3. The source connects to the destination's host name with the host key
   the dashboard has pinned for it, written into the job's own
   `known_hosts` (an RSA pin is negotiated with SHA-2 signatures): no trust
   on first use on the box, no agent, no forwarding of the dashboard's
   credentials. When the source's CPU has AES instructions, the
   connection prefers AES-GCM to OpenSSH's default ChaCha20, which
   needs about twice the CPU per byte (between two boxes, one rsync went
   from 108 to 131 MB/s); a destination that offers neither gets the
   default choice.

Prerequisites: `rsync`, `rrsync` (Debian's rsync 3.2.4 or later ships it as
`/usr/bin/rrsync`) and OpenSSH 7.7 or later on the destination, and sshd
accepting public keys for your account. The key is forced into
`/usr/bin/rrsync` itself, never an `rrsync` found elsewhere on the PATH, and
only if it and its folder are root's and writable only by root. A
destination without it is refused; there is no fallback to an unrestricted
key. Both boxes need a
pinned host key (any box that has been polled once has one).

The copy runs as a detached process on the source, so it does not depend
on the dashboard or on an SSH session staying open; the dashboard reads its
status every 5 seconds. After a dashboard restart it goes on reading and
never starts a copy again (a launch can only ever run once). A copy is over
when rsync's exit code says so, not when its percentage reaches the end;
losing contact with the source shows "last seen", never a result. Its
output is kept bounded on the box (a few KiB per job, however long it runs).

Rules: both paths must resolve inside the account's home directory; a new
destination folder must not exist yet (it is created atomically, so a
collision is refused); an existing destination folder must be writable
and may not be the home itself, `~/.ssh`, `~/.config` or the dashboard's
control directory `~/.config/pmss-fleet-manager`, nor contain or lie inside
those, and may not contain any symlink (see below); the source may not
overlap the control directory; symlinks and special files are skipped and
counted, hard links arrive as separate files; one copy at a time per
source box and per destination account. Free space is shown as a hint,
not checked: a copy that does not fit ends with "destination out of space
or quota". Files that change during the copy may arrive inconsistent, and
files that vanish give "completed with warnings". A partial copy is never
deleted. Cancel stops the copy: the files that arrived complete stay, the
one in flight is discarded by rsync. Cancel stops the copy the dashboard
started; it does not end other sessions opened with the job key while it
was valid (only a compromised source could open one, and it could still
only write into the chosen directory). A job binds to the
account and machine it started on: after an edit that points a box record
elsewhere, or forgets its pinned key, the job refuses to touch that box and
lists what may need removing by hand. An unfinished copy whose source box
was removed or now points elsewhere can be forgotten; the dashboard then
says it may still be running and does nothing on either box. A source
that simply stops answering (down, unreachable, or withholding its status)
leaves the copy listed as "source not answering" after three minutes, and
offers two recoveries that need no source, each on its own confirmation:
"revoke destination key" removes the job's line from the destination's
`authorized_keys` (a session already open keeps running, as the key's own
30-minute expiry would have let it; no new login is possible afterwards;
the action runs under the destination box's own revision, so it is there
even after the source box record was deleted),
and "stop tracking" forgets the job here, which frees the source box and
the destination account for new transfers. Stopping tracking is never
automatic and is not implied by the key's expiry: the copy, or a move's
removal step, may still be running on the source, and a later move into
the same account would not know files may still be landing there; the
confirmation says so. Cleanup that could not be confirmed
(a box unreachable when the copy ended) is shown as "credential cleanup
needed" with a retry button, never as a failed copy.

Copying into an existing folder, in detail. Nothing that is only on the
destination is ever removed, in either rule. The copy does not set the
folder's (or its subfolders') timestamps to the source's; a folder's own
time still moves when a file lands in it, as with any write. *Replace*
decides by size and modification time, rsync's quick check: a file that
differs with the same size and time is left alone, so this is not content
verification. A file and a folder of the same name, one on each side, is
a name conflict: with *keep* both are left as they are and counted (a
source folder meeting a destination file then has its own files fail, so
that copy ends "partial"); with *replace* a destination file gives way to
the source's folder, an empty destination folder to the source's file,
and a non-empty one fails that item ("partial", the rest arrives). Stop
anything using the destination folder too: a torrent client seeding a
file that gets replaced fails its checks. After a hard kill (a reboot)
rsync's temporary files (`.name.XXXXXX`) can be left in the folder.

Moving. A move is the same copy, run by the same job on the source, with
one more step once rsync has exited 0: the regular files in the source
folder that were not modified since the copy started are deleted, then
the folders that leaves empty, the source folder itself included. Nothing
is removed after any other outcome: a partial copy (code 23), files that
vanished (24), a cancel, a failure or an interrupted runner all leave the
source exactly as it is, and the result says so. Exit code 0 is the check:
rsync verifies every file it transfers against a whole-file checksum on
arrival, retransmits one that fails and reports the failure in its exit
code, so a second pass over the data would prove nothing more (and could
not reuse the job key, which takes no new login 30 minutes after setup).
What that code does not cover is handled by what the removal leaves
behind: a file modified after the copy started (something still writing
to the source) may differ from what arrived, so it stays; symlinks and
special files are never copied, so they stay; anything that could not be
deleted stays; and a folder holding any of these stays with them. The
card then reads "moved, source not empty" and the result counts the
entries left. A move into an existing folder may *replace* but not *keep*:
a kept destination file may differ from the source's, whose only copy the
removal would then discard, so that combination is refused. *Replace*
skips files identical to the destination's by size and modification time
without transferring them, rsync's rule, and the removal trusts it; that
also makes a repeated move cheap after a cancel or a failure. The removal
cannot be cancelled once it begins (every file it deletes is on the
destination by then); a dashboard restart or lost contact does not affect
it, since the runner on the source does it. The removal deletes by
timestamp, not from a list of what rsync sent, so the dashboard keeps its
own copies away from a move's source account: while a move from an
account runs, nothing is copied into that account (a copy arriving with
its old timestamps could otherwise be removed without ever having been
copied on), and a move does not start from an account a copy is still
writing into; both are refused with a message until the other job ends.
In practice: for as long as a move runs (hours, for terabytes), the box
it runs from takes no other transfer in, even into an unrelated folder;
copies from it, and transfers between other boxes, are not affected.
Stop anything else writing to the source first, as for a copy: a program
that writes files with an old modification time (a client that preserves
timestamps) could have one removed that was never copied.

Why an existing folder may not contain symlinks: `-munge` neutralises the
links the copy *writes*, not one already there. Through a link already in
the folder, a source that turned hostile (it holds the job key) can name
the link's parent as rsync's partial directory and cut the transfer,
leaving a file of its choosing where the link points, for instance over
`~/.ssh/authorized_keys` (reproduced; the test suite keeps the case). The
claim therefore walks the folder (bounded to 60 s on the box, failing
closed: an unfinished or failed walk refuses) and refuses one with any
symlink, or any file that has a name outside the folder (a hard link: the
file is the same one under both names, and with `--inplace` such a source
writes it, so the outside name would change too; reproduced against
rsync/rrsync 3.5.0 in the 2026-11 security audits, and the test suite
keeps that case as well). The walk counts each hard-linked file's names
inside the folder against its link count, so a library that hard-links
within the chosen folder (cross-seeding, Sonarr and Radarr imports)
passes, and only a file with a name elsewhere refuses; choose the folder
that holds all its names, or copy into a new one. The walk is a
setup-time check against links present when the job is set up; the
destination account's own processes are trusted, since they already own
the data, and a link one of them creates afterwards is not covered. What such a source can
still do inside the chosen folder: overwrite or remove anything (rrsync
blocks the delete options, not `--force` or `--inplace`), whatever the
rule chosen (the keep/replace rule is the copy's own behaviour, not
enforced by the destination; rrsync 3.3.0+ could enforce *keep* with
`-no-overwrite`, which the boxes' 3.2.7 lacks; Debian 12's security
update carries 3.5.0, and CI tests both). The dashboard's own copy
replaces by rename and never writes through a link. With the folder
holding neither kind of link, nothing outside it is reachable.

## Security and hardening

The code went through a fourteen-round adversarial review before 1.0 (SSH
resiliency, remote-command safety, web/API, concurrency, parsers, dead code).
These are the design decisions that came out of it.

- **The threat model stops at the machine that runs the dashboard.** The
  design treats the boxes as hostile territory (tenant-only reads, pinned
  host keys, credentials never sent to a port you do not own) and the
  dashboard's own host as yours. There, 0600 files and the optional
  encryption restrict other UIDs, `-auth` protects the dashboard, and the
  default loopback bind limits remote network access; it does not keep
  other local users off the port. None of this defends against
  privileged access: root, another tenant with a kernel exploit, or the
  provider's staff. That is why the dashboard must not run on a seedbox,
  a storage box or any other shared host: it holds the keys to the whole
  fleet, and on a shared host the people you are keeping those keys from
  are on the same machine, with the loopback port in reach.

- **Tenant-only on a shared host.** Everything the dashboard reads comes from
  your own account: `/proc`, your cgroup, your home directory and the kernel's
  socket table. Probe output is tagged with a per-run secret delivered on
  stdin, so another process on the host cannot inject a section, and every
  remote string is length-bounded before it reaches state, the cache or the
  browser.
- **WebUI credentials never go to a port you do not own.** The qBittorrent
  password is sent only when the socket table (`/proc/net/tcp`, or `ss -tlnp`
  where that is root-only) shows the port bound by your uid
  alone, re-read live over the same SSH connection immediately before any
  stop, pause or resume; and after every new tunnel connection, before a
  byte is written, the established sockets on that port are checked to be
  yours too, so a co-tenant who grabs the port between the check and the
  connect gets the connection closed, not the credentials. One login attempt runs at a time per box and its
  outcome is shared with every request that was waiting on it, so a burst of
  actions sends the credentials once. A rejected login is held until the
  credentials change or the client is restarted from the dashboard, and a
  ban is held 65 minutes, so a bad password cannot walk the box's loopback
  into qBittorrent's IP ban.
- **Hosts that hide their socket tables.** The after-connect check reads
  `/proc/net/tcp`. Where Pulsed Media's socket-table privacy keeps it from
  your account (also on hosts where PMSS's `ss` filter did not load, PMSS
  #1303), the dashboard checks the **listening** socket instead, which
  privacy leaves visible: just before connecting and again just after
  (before a byte is sent), `ss` must report exactly one listener a
  connection to 127.0.0.1 can reach, owned by your account (the kernel's
  uid), with the same socket cookie both times. Nothing else can bind that
  address while it is held, so the connection reached your own client. A
  changed socket (the client restarted, or something else took the port)
  or a foreign one refuses, with no fallback.
- **Listener-only, per box, off by default.** Only for a box whose `ss`
  reports the listener's owner but not its socket cookie: the card then
  says **WebUI verification blocked by host socket privacy · review**, and
  one click opens the box's *verification* page, which explains the
  trade-off and lets you allow the owner check alone for that box. What it
  risks: if your client stops, a co-tenant watching for that moment could
  take the port between the check and the connection and receive your
  WebUI login, and with it run commands as your account through the
  client's settings. A box with it allowed carries a **listener-only** tag
  (orange while a connection relies on it). Moving the box to another
  host, port or account, or replacing its host key, turns it off. A box
  that reports no owner at all stays blocked.
- **Host keys.** Trust on first use, pinned to host and port. A supplied key
  never silently replaces a pin; a host or port change, or "forget the pinned
  SSH host key" after a reinstall, clears it. Saved SSH and WebUI passwords
  are reused only for the exact host, port and user they were saved for;
  moving a box means re-entering them.
- **Secrets on disk.** Box credentials, the Pulsed Media API key, the
  qBittorrent start commands and download URL are
  stored in the SQLite file, which is created mode 0600 before SQLite opens
  it so the -wal and -shm side files inherit the mode; the data directory
  is created 0700. They are plain text unless a secret is configured
  (`PMSS_SECRET` or `-secret-file`), in which case they are AES-256-GCM
  ciphertext under a key the database does not hold, so a copy of the
  file alone is harmless; a dashboard started without the secret refuses
  to run rather than present ciphertext as a password. The design and its
  limits are under *Encrypting stored credentials*. Prefer SSH keys or the
  agent regardless. Neither key is ever sent to the browser and passwords
  are never serialised.

- **A password change sends a hash wherever a hash will do.** Changing an
  account's password writes a bcrypt hash to the web panel's password file
  and a PBKDF2 hash to qBittorrent's configuration, both computed on the
  dashboard; only the Linux account needs the password itself, because a
  tenant can only change it through the box's `passwd`. That one travels
  as `passwd`'s input inside the SSH session, never as a command-line
  argument, an environment variable or a file, and a box whose `/bin/sh`
  might spool a here-document to disk is refused. Neither password is
  logged, echoed in an answer or kept in an error; text read back from the
  box is scrubbed of both before it is shown. Root on the shared host can
  still read a process's memory or wrap `passwd`: this keeps the password
  out of the places other tenants and routine logging can see, and out of
  Pulsed Media's panel, not out of reach of the host's administrator.
- **The hardware catalogue is untrusted input.** With the pmdb.fyi
  integration on, the dashboard reads a third-party service that could be
  compromised or replaced. Its answers are bounded in size and read for a
  few facts only (which DNS-shaped hostnames exist, with odd rows skipped;
  the plan names it accepts; the numbers, booleans and four strings of one
  host's row), the bytes counted are the entity's before any content
  decoding (compression is never asked for and a compressed answer is
  refused rather than decoded, since a gzip stream of any length can unpack
  to two bytes; transfer framing is bounded by Go's parser and the request
  deadline), no text from any response is kept in state, logged or shown
  (an error is a fixed message or a status code), every request has its own
  HTTP/1.1 connection that is never reused, whatever the server answers
  (bytes a server sends after the answer it declared would otherwise be
  found on an idle connection and quoted into Go's standard logger, below
  anything the code can intercept; over HTTP/2 the byte caps would count
  data after framing and a stream's clean-up writes have no deadline of
  their own), the list is streamed with a hard row cap so a flood of tiny
  elements costs no more than its bytes, response headers are capped small
  and a submission's answer is its status code alone (the body is never
  read, so an acceptance cannot be turned into a failure by what follows
  it), a transport failure or a redirect is reported as a fixed message
  rather than Go's own text (which would carry a Location the service
  controls), redirects are refused, one run has a total time budget, stops
  at a rate limit or a service failure, and never attempts more than 25
  submissions in ten minutes, every list failure holds the next runs for an
  hour, and the automatic cost is bounded whatever the service sends (a
  check after an inventory fetches the list only while a host is due and at
  most every ten minutes; the six-hourly check and "check now" always fetch
  unless a hold applies). What the catalogue says decides two things: the
  standing shown for a host (listed or not), and what travels back to it
  when a submission of ours lacks a value its row has, because the
  catalogue replaces a host's row whole and an omitted value becomes
  unknown for everyone: a number or boolean from its row is repeated as it
  is, a string only when it passes the catalogue's own text rule (otherwise
  the host is skipped and shown as such, never posted with the value
  missing). Whether a host is submitted is decided by the dashboard's own
  receipts (the row it built, the identifier, the time), never by the
  catalogue's list, so a list that lies cannot make the fleet post again. It
  cannot change what is collected or shown about a box. What a compromised
  catalogue can still do is inherent in talking to it: misreport which
  hosts are listed, hand back made-up numbers for a host's unknown fields
  (which are then posted for that host), refuse or throttle, and see the
  request itself.
- **Bounded everything.** SSH dials, handshakes (including the agent),
  sessions and remote commands are bounded by contexts; a hung `quota` is run
  through a detached helper so it cannot stall the probe; remote stdout is
  capped at 16 MiB, and the probe's at 6 MiB (its sections add up to about
  3 MiB at the very most; a box that sends more fails its poll, whatever
  was kept, and an overrun that then hangs is an overrun, not a timeout);
  the probe's parsers bound their rows while reading, so a section filled
  to the cap costs a small multiple of its size, not its row count's
  (2026-11 audits); error texts and alert titles are clipped; directory
  listings keep the 500 largest entries; the services feed may list a
  thousand services, counted before they are decoded, and is refused
  beyond that wherever it came from; the small-reply SSH calls (socket
  tables, folder listings, job scripts) have their own output budgets;
  an SSH key file must be a regular file under 64 KiB, checked before it
  is opened, so a misconfigured path cannot stall a dial. A qBittorrent
  torrent list is read as a stream of at most 64 MiB and 20 000 torrents
  (every other WebUI answer: 16 MiB); reading a real list costs about its
  own size in memory (18 MiB at the peak for a 14.5 MiB list), freed once
  it is merged. The cap bounds the bytes, not the shape: a WebUI that
  answers with a single value as large as the cap, which only a broken or
  compromised client would, costs about four times the cap for that one
  request (256 MiB measured), per box and until the request ends. The Docker container list is bounded
  by its own 16 MiB response cap and a container count, not per container (names,
  ports): only your own account's daemon writes it, and the cap keeps it
  finite; the alerts it feeds are capped per box (above), and resolved
  alerts are kept 30 days and at most 500 per box.
- **Honest state across edits and restarts.** Failed polls are persisted too,
  so a box that is down comes back as down after a dashboard restart and its
  acknowledged alert stays acknowledged. An alert whose source could not be
  read on a poll is kept rather than resolved and re-raised. Retries back off
  to every ten minutes, with "retry now" to reconnect at once. Every
  request that acts on a box (torrent, client, discovery and container
  actions, adding torrents) carries the box revision the page was drawn at
  as `?rev=` and is refused with 409 after an edit; an edit landing in the moment between that check and the action
  reaching the box is not locked out, which is accepted for a dashboard
  with one operator.
- **Monitor-only mode.** `-monitor-only` refuses, server-side, every action
  on a box's torrents, clients, discovery settings, containers, transfers
  and password, and the UI leaves those controls out. It is deny-by-default: a mutating route counts as box-changing unless
  it is listed as touching only the dashboard's own records or only reading
  from a box, so a route added later is refused until it is classified. It
  restricts what this web interface can do, not what the SSH accounts can
  do: the dashboard still holds working keys or passwords for every box, and
  anyone with the database and the secret can use them directly. It is not
  a promise that nothing is ever written on a box: monitoring runs as
  usual, as the account, with the side effects it always has (temporary
  files, and qBittorrent logging its own start when its version is read).
- **Web surface.** No authentication by default and bound to loopback: use
  `-auth` with a long random password, and put it behind a reverse proxy
  with TLS (and its own authentication or rate limiting) before exposing it
  further. The built-in throttle on wrong passwords is per client address,
  which behind a proxy is the proxy's, so it is deliberately a brake on
  presented wrong credentials only: the right password is never refused
  (a stranger cannot lock you out of a proxied instance), a request with
  no credential just gets the login prompt, and a guesser who ignores the
  429s is not slowed, which is why the proxy and the password matter. Requests whose Host header is not a listen address, localhost or an
  `-allowed-hosts` entry are refused (on a wildcard bind, whose addresses
  cannot be listed, any IP address is served as well); every mutating request
  must carry the `X-PMSS-Request` header the page sends (a form cannot), pass
  the browser's `Sec-Fetch-Site`, and be same-origin. A reverse proxy must pass the client's Host header
  through, port included (nginx: `proxy_set_header Host $http_host;`), and
  that name must be listed in `-allowed-hosts`; otherwise mutating requests
  fail the same-origin check or every request is refused. CSP is set; request
  bodies are capped at 1 MiB, torrent uploads at 40 MiB; there are no
  state-changing GETs; every API string is HTML-escaped. The page makes no
  request to any third party: its JetBrains Mono web font is embedded
  (SIL Open Font License, see `THIRD_PARTY_LICENSES.md`), so viewers' addresses
  stay with your dashboard and it works offline. Settings saves are
  serialised and the fleet-view shortcuts write only their own field, and
  other tabs are told to refresh, so one tab never reverts another.
- **Scripts on the box** run as your user and are embedded in the binary
  (documented in `internal/collect/qbtinstall.go`). Install verifies the
  download's sha256 against a `#sha256=` pin on the URL or the GitHub
  release digest (refusing a non-default URL with neither; the digest is fetched by the
  dashboard host, compared on the box, so a swapped file on either path
  fails), then the ELF magic and `--version` output, before swapping the
  binary in atomically;
  restart only signals processes of your uid; autostart distinguishes "no
  crontab" from a failed read before it ever pipes into `crontab -`, saves
  the previous crontab first, replaces only lines that run nothing but the
  helper, and prints what it replaced. Downloads use curl, which refuses a
  redirect to plain HTTP and bounds the size; without curl the install is
  refused (the wget fallback followed such a redirect, which the 2026-11
  audits reproduced, and every PMSS box has curl).

## Development

```sh
make vet     # gofmt -l + go vet
make test    # go test ./...
make build   # static binary with the version stamped in (`pmss-fleet-manager --version`)
```

CI runs the same targets plus the race suite and govulncheck on every pull
request; `check` is the required status on `main`. Pushing a `vX.Y.Z` tag
builds linux amd64 and arm64 binaries and publishes a GitHub Release with
checksums. Dependabot keeps Go modules and pinned actions current weekly.

[SonarCloud](https://sonarcloud.io/project/overview?id=AlteredParadox_pmss-fleet-manager)
analyses every push and pull request and is kept at zero open issues. Rules
the project deliberately does not follow are listed in
`sonar-project.properties` with a reason each (the escaped-innerHTML rendering
style of the single-file frontend, the two loopback `http://` URLs, and
cognitive complexity in the 17-25 band for parsers and view renderers);
anything scoring higher than that has been split. The scan hands
`SONAR_TOKEN` to pull requests from branches of this repository (not forks or
Dependabot), so everyone who can push a branch here is trusted with that
token; today that is the maintainer alone. Before giving anyone else (a
collaborator, a bot, an app or deploy key) push access, move the scan with
the token to pushes of `main` only.

The frontend is vanilla JS and CSS in `internal/web/static`, embedded into the
binary; there is no build step. `docs/ARCHITECTURE.md` lists the tenant-readable
data sources on a PMSS box and the package layout. The design mockup the UI
follows is in `design/`.

Set `PMSS_PMAPI_URL` to point the customer API client at a mock server when
working on that feature, and `PMSS_PMPLANS_URL` likewise for the plan page
reader (`internal/pmplans/testdata/eternal.html` is a copy of the page's card
section).

## License

pmss-fleet-manager is free software under the **GNU Affero General Public
License v3 or later** ([`LICENSE`](LICENSE)).

**Derived code.** The host tab's "node vs. you · 24 h" panel is a port of
the same panel in [PMSS](https://github.com/MagnaCapax/PMSS)
(`etc/skel/www/statsLive.php`, its ADR 0126), so that the two agree: the
averaging arithmetic in `internal/collect/live.go` and the share cell and
trend drawing in `app.js` follow that file closely. That code is Copyright
MagnaCapax / the PMSS Team, GPL-3.0-only; GPLv3 §13 permits combining it
with this AGPL program, and the derived parts stay under GPL-3.0 (noted in
their file headers; `THIRD_PARTY_LICENSES.md` carries the credit and the
full GPL-3.0 text from `licenses/GPL-3.0.txt`). The host cpu figures
use the same `/proc/stat` accounting as PMSS's live-stats cron.

The AGPL's §13 obligation is to offer the Corresponding Source to everyone who
interacts with the program *over a network*, so these three routes are
deliberately served **without basic auth**, since a login wall would defeat
the offer:

| Route | Serves |
| --- | --- |
| `/license` | the AGPL text embedded in this binary |
| `/third-party-licenses` | every linked dependency's licence and notices |
| `/source` | redirects to the Corresponding Source, pinned to the running version |

They are linked from **Settings → about & licensing**. A stamped release
points `/source` at its own tag, so the source you are offered is the source
that is running; an unstamped build can only point at the repository.

`THIRD_PARTY_LICENSES.md` is generated from the modules **actually linked into
the binary** (read back off a probe build with `go version -m`):

```sh
make notices        # regenerate (also runs as part of `make build`)
make notices-check  # fail if the committed copy is stale
```

`notices-check` gates the release workflow rather than every PR, because
Dependabot bumps go.mod but cannot regenerate the file. Every first-party
source file carries the AGPL header; `make license-check` enforces that on
every PR and `make license-headers` stamps any new file.

## Status

1.27.4 is the current release. The code was written against five real Pulsed
Media boxes (KVM, Dragon-R, Mesitorvi N100, M1000) running PMSS with
qBittorrent 5.2.x and 5.3.x and reviewed as described under *Security and hardening*.
Other setups should work but have not been tried. Issues and pull requests
welcome. Releases on GitHub carry linux amd64 and arm64 binaries with
checksums, and a matching container image on GHCR.

### Release history

Newest first; each release's full notes are on the
[releases page](https://github.com/AlteredParadox/pmss-fleet-manager/releases).

**1.27.4**

- **Fixed: a qBittorrent holding more than about 8,000 torrents showed as
  not responding** (#260, issue #259). Every WebUI answer shared one 16 MiB
  cap, and a full torrent list is about 2 KiB per torrent on qBittorrent
  5.2, so the cap was reached well short of the 20 000 torrents a box may
  hold. The box was then degraded with no torrents, and only when a full
  list was needed, so it could look healthy until the dashboard or the
  client restarted. The torrent list now has its own cap of 64 MiB and is
  decoded while it arrives instead of being held whole, which also takes
  less memory for a list that fit before (18 MiB at the peak instead of
  47 MiB for a 14.5 MiB list). A list over the cap is refused as too large,
  by name. Every other answer keeps the 16 MiB cap; what an answer as large
  as the new cap can cost is under *Security and hardening* ("Bounded
  everything").
- **Fixed: no progress for a copy between boxes on rsync 3.5.2** (#261).
  That release writes a `B` after the byte count of its progress line and
  the rate in powers of 1000, which neither the copy's runner nor the
  dashboard read: such a copy showed no progress and finished without its
  size and file count. Both shapes are read now, and the `??:??:??` time
  rsync 3.5.3 shows while nothing is moving. Debian 12's rsync on the
  boxes (3.2.7, or 3.5.0 from its security updates) was not affected; it
  showed up in CI, whose runner moved to 3.5.2.
- Dependency updates: golang.org/x/crypto 0.62.0 (#255, with the
  third-party notices regenerated to match in #262), which reorders the
  default SSH key exchanges and removes none; the Go 1.27 builder image's
  digest (#257); and, for the tooling, ESLint 10.17.0 (#256) and
  sonarqube-scan-action 9.0.0 (#258).

**1.27.3**

- Go 1.27.5, for six standard-library advisories govulncheck reported
  against 1.27.4: GO-2026-7037, GO-2026-7049 and GO-2026-7051 in
  `net/http`, GO-2026-7052 in its HTTP/2 code, GO-2026-7039 in
  `mime/multipart` and GO-2026-7038 in `encoding/json`. (#252)
- Dependency updates: golang.org/x/crypto 0.60.0 and golang.org/x/sys
  0.51.0 (#250, with the third-party notices regenerated to match in #253),
  and actions/setup-node 7.2.0 in CI (#251). No new features. x/crypto
  0.60.0 no longer re-checks an already accepted SSH host key on a re-key;
  the dashboard's check only compares the key with the pinned one, so its
  answer is the same.

**1.27.2**

- Dependency updates only: modernc.org/sqlite 1.64.0 (#247, with the
  third-party notices regenerated to match in #248) and ESLint 10.16.0 for
  the frontend lint tooling (#246). No new features. SQLite 1.64.0 scans rows
  faster on Go 1.27 and allocates less per `Exec`, with the same values
  scanned; its other changes (persistent prepared statements, finalizing
  statements on a connection's close) do not reach the dashboard, which
  prepares no statements and goes through `database/sql`.

**1.27.1**

- Dependency updates only: modernc.org/sqlite 1.63.0 (#239, with the
  third-party notices regenerated to match), cross-spawn 7.1.2 for the
  frontend lint tooling (#243), and the workflows' sonarqube-scan-action
  8.5.1 (#240). No new features. SQLite 1.63.0's own changes (a
  connection's mutex mode, zero-length BLOBs) do not reach the dashboard,
  which uses it through `database/sql` with one connection and has no BLOB
  columns.

**1.27.0**

- **New: `pmss-fleet-manager tui`, the fleet in a terminal** (#241, by
  vasilvestre). A read-only client of the running dashboard's own API
  (`/api/state`, `/api/alerts`, `/api/boxes/{id}`): the same numbers as
  the web page, no second poller, and no box credentials held a second
  time. It has no write path: no actions, no acknowledgements. The fleet
  table keeps the box name, status and alert count at any width and drops
  rates and the torrent count first; `enter` opens a box's detail page
  (disk, traffic window, CPU/RAM, host load and iowait, clients,
  containers, watched apps, plan, last error). On the detail page an
  unmeasured CPU, iowait, rate or torrent count reads as unknown rather
  than zero, and a failed refresh keeps the last good fleet with its age. See *TUI* above.
- **`tui -once`, `-json` and `-box`, for scripts and agents** (#241, by
  vasilvestre). `-once` prints the table as plain text and exits (implied
  when stdout is not a terminal). `-json` prints the decoded fleet and
  alerts, and `-json -box <name or id>` one box with only its alerts; a
  failed alert read is the field `alerts_error`, not an empty list. Exit
  codes: 0 printed, 1 nothing could be fetched, 2 bad usage, 3 `-once`
  printed the table but not the alerts.
- **The TUI's login stays on TLS.** `-auth`/`-auth-file` are only sent
  over `https://` or to loopback, credentials in the `-api` URL are
  refused, and redirects are not followed. Remote text (box names, alert
  titles, errors, the HTTP status line) is stripped of terminal control
  characters before it is printed; `-json` escapes C0 only, so a program
  that prints the document to a terminal should strip C1 and DEL itself.
- **Detail page follow-ups** (#242): an empty iowait window shows `-`
  rather than `0.0%`, a running qBittorrent whose WebUI did not answer
  shows "not responding" rather than a zero torrent count, and the host
  and apps lines say why a box has no data.

**1.26.0**

- **Fixed: an occasional "accepted by another account (uid 0)" refusal**
  of the qBittorrent connection, a few times a day on a busy box (#237). The
  kernel can list a socket with no owner yet, one not yet taken with
  `accept()` or one still closing, as uid 0 with no inode, so it looked
  like a root-owned one. On the box that showed it, it was a closing
  socket (FIN_WAIT1). Such a socket is now read again for up to about
  1.5 s, nothing sent
  meanwhile, and judged once it has an owner; one that never gets one, or
  gets someone else's, is still refused. The refusal names the socket's
  state, inode and timer.
- **The qBittorrent alert can wait for a second failed poll**
  (*Settings → qbittorrent → client down alert*). It covers both "Web API
  not responding" and "qbittorrent-nox is not running". The default stays
  the first failed poll; "after 2 failed polls in a row" lets one slow
  answer pass. A WebUI port held by another account is still raised at
  once. Setting key `qbt_alert_polls` (1 or 2) (#237).

**1.25.1**

- **The sidebar folds away** (#235, by vasilvestre). A `«` button in the
  sidebar's top row hides it and gives its 220px back to the page, for a
  phone or the dashboard inside a Home Assistant panel; a `☰` button in the
  top-left corner brings it back. The choice is kept in this browser
  (`pfm.navCollapsed` in local storage), across reloads and new tabs, and
  is restored on load without waiting for the API. Keyboard focus moves to
  whichever button is shown.

**1.25.0**

- **Fixed: saving settings failed with a qBittorrent download URL saved
  before 1.24** (#233). 1.24.0 accepted no `#` fragment in that URL other than a
  `#sha256=` pin, and checked the stored URL on every save, so a URL copied
  with a fragment from a GitHub releases page made any settings change fail.
  Other fragments are accepted again (they are never sent, and are ignored),
  and the URL is checked only when it is changed. Note that a releases
  *page* is not a download: install wants the asset itself, e.g.
  `https://github.com/userdocs/qbittorrent-nox-static/releases/download/release-5.1.4_v1.2.20/x86_64-qbittorrent-nox`,
  whose sha256 GitHub publishes.
- **Services has its own page, with search and filters** (#229, Discord
  request). The Services table moved from the bottom of Settings to a
  *services* page in the sidebar (shown once a Pulsed Media API key is
  set), with a text search, a status choice and a choice between services
  with a box in this dashboard and those not added here, each with its
  count. It replaces the per-status toggles, which only appeared once the
  feed held two statuses; a status hidden with them is listed again.
- **Settings is a dialog** (#232). A *settings* button at the bottom of the
  sidebar opens it over whatever page you are on, with a section list
  (general, polling and alerts, Pulsed Media, plan priorities, pmdb.fyi,
  qBittorrent, about) instead of one long page. Changes are a draft until
  *save*; *cancel*, Escape or a click outside asks before dropping them,
  and a theme preview reverts. `#/settings` (or `#/settings/<section>`)
  still opens it. On a phone it fills the screen.
- **`-frame-ancestors` / `PMSS_FRAME_ANCESTORS`** (#231, by vasilvestre,
  issue #230): origins allowed to show the dashboard in a frame, for a
  wrapper such as a Home Assistant app. Unset (the default) keeps the
  refusal of every frame. Set, the CSP allows the dashboard's own origin and
  the listed ones, and `X-Frame-Options` is dropped (it cannot name more
  than one). Each value must be an origin (http or https, a DNS name or
  IPv4 address, an optional port); an invalid one stops the start before
  the database is opened. List only a parent you trust. Embedding under
  Home Assistant's ingress was confirmed after the release by vasilvestre on Home
  Assistant OS (issue #230). Reached over ingress, the dashboard runs
  without its own `-auth` (Home Assistant signs the user in), so do not
  also expose that unauthenticated port directly.

**1.24.0**

- **Upgrade notes.** With credential encryption on, the first start of
  1.24 re-encrypts every saved box credential in a new format, and
  **releases before 1.24 then refuse the database**: take a backup before
  upgrading if you may roll back. **Restoring a backup that holds box
  credentials encrypted before 1.24 needs `-old-credentials`**: `keep`
  only if nobody else could have changed the file, otherwise `drop` and
  enter those passwords again. **`-accept-plain-credentials`** is only for
  a plain-text backup you made yourself and now restore with a secret
  configured; don't use it to override unexpected plain text in an
  encrypted backup (both below). **A custom qBittorrent download URL now needs a sha256**
  (below). The default SSH connect timeout is now 45 s (was 15 to 25 s),
  so an unreachable box takes longer to show as down; `-ssh-timeout`
  sets it.
- **Saved box credentials are tied to their box** (#222, Codex audit of
  1.23.0). With credential encryption on, an encrypted backup edited by
  someone without the secret could point a box at their own server: the
  restore accepted it, and the next poll sent them the saved password.
  Each box's SSH password, WebUI password and start command are now
  encrypted together with its ID, host, port and user, so such a file is
  refused. The first start converts existing credentials in place. **After
  that, releases before 1.24 refuse the database**: keep a backup from
  before the upgrade if you may roll back. **Restoring a backup that holds
  box credentials encrypted before 1.24 needs `-old-credentials keep`**
  (only if nobody else could have changed the file) **or
  `-old-credentials drop`** (re-enter those passwords).
  Restore also refuses plain text where an encrypted credential belongs
  (someone without the secret could have written their own start command
  or download link there); **restoring a plain-text backup you made
  yourself with a secret configured now needs
  `-accept-plain-credentials`**; don't use it to override unexpected plain
  text in an encrypted backup. Restore also never
  installs a backup's database schema: the rows are copied into a fresh
  database with this version's tables, and a file with triggers, views or
  virtual tables is refused.
- **Boxes with the same name read apart everywhere** (#227). Where a box is
  named away from its own page (the alerts list, the fleet torrents list
  and its notes, the Services table, the password panel and its
  confirmation, and the remove, delete-files, autostart and listener-only
  confirmations), it is shown as *name — user@host*, with *:port* when it
  is not 22, as the transfer forms have since 1.21. A fleet with many
  boxes named alike (often the account name on each machine) no longer
  shows one bare name for all of them. The torrents filter matches the
  user and host too.
- **A custom qBittorrent download URL needs a sha256** (#224, Codex audit
  of 1.23.0). Install used to go ahead unverified when the URL was not a
  GitHub release asset. Now any URL other than the default needs a digest:
  GitHub's for a release asset, or yours, added as `#sha256=<digest>` to
  the URL in settings. **If you use a mirror or a private build, add its
  digest before the next install or update.**
- The security headers (CSP, `X-Frame-Options`, `nosniff`, referrer
  policy) are now sent on the Host-check, login and throttle refusals too
  (#224).
- **`-ssh-timeout` / `PMSS_SSH_TIMEOUT`** (#223, by vasilvestre): one
  value, 45 s by default, for an SSH connection to come up and for the
  detection and poll probes to run, for boxes too busy to answer in time.
  The add wizard's detection gets twice that plus 45 s.
- **The Containers tab shows the docker storage driver** (#225, by
  vasilvestre), read on every poll, with a short note on what the slow
  fallbacks (`fuse-overlayfs`, `vfs`) cost. No alert, and no advice to
  switch.
- **The disk panel shows PMSS's disk bonus** (#226, by vasilvestre): the
  applied Free Bonus Disk percent (`~/.bonus`) and, where PMSS wrote one,
  the additional disk already included in the quota (`~/.bonusQuota`), as
  two separate figures.

**1.23.0**

- **Boxes that hide their socket tables are verified again, without an
  opt-in** (#219). Before sending your WebUI login, the dashboard checks
  that the connection reached your own client. Where Pulsed Media's
  socket-table privacy keeps `/proc/net/tcp` from your account (also on
  hosts where its `ss` filter did not load, PMSS #1303), it now checks the
  listening socket instead: just before connecting and just after (before a
  byte is sent), `ss` must report exactly one listener on 127.0.0.1 owned
  by your account with the same socket cookie. A changed or foreign
  listener refuses, with no fallback. Checked on kernel 6.1: a listener
  swapped in between the two checks received zero bytes.
- **Action needed on privacy hosts: qBittorrent's WebUI (and rTorrent's
  SCGI over TCP) must listen on 127.0.0.1.** The check only accepts a
  listener bound to exactly 127.0.0.1 (PMSS's default for qBittorrent). qBittorrent's own default is all addresses; a client
  installed that way is refused on such a host, with a message saying so.
  Set qBittorrent's WebUI address to 127.0.0.1.
- **Listener-only, a per-box opt-in, off by default** (#218). Only for a
  box whose `ss` reports the listener's owner but not its socket cookie;
  the box's card then says *WebUI verification blocked by host socket
  privacy · review*, and its new *verification* page explains the risk and
  holds the switch. **What it risks:** if your client stops, a co-tenant
  watching for that moment could take the port and receive your WebUI
  login, and with it run commands as your account through the client's
  settings. A box with it on carries a *listener-only* tag. Moving the box,
  or replacing its host key, turns it off; turning it off closes the
  connections made under it.
- **Upgrade notes.** Boxes that used to drop to the port-owner check
  silently on privacy hosts are now verified by the listener check instead.
  A box whose `ss` cannot report the listener's owner at all is now
  **blocked** rather than connected unverified. On hosts where PMSS's `ss`
  filter did not load (PMSS #1303), qBittorrent (and rTorrent over TCP)
  was refused on every connection before; it connects again when it listens
  on exactly 127.0.0.1 and `ss` reports the listener's owner and socket
  cookie (the same rule as on other privacy hosts; rTorrent's Unix socket
  was never affected).
- **The port-owner check on privacy hosts no longer trusts `ss -p`**
  (#219). It matched sockets to processes by inode number, a wrapping
  counter, so a co-tenant squatting a port could in principle have been
  labelled as you; it now uses the owner uid the kernel reports.
- **Fixed: repeated "qBittorrent not responding" alerts** (#217). When
  qBittorrent closed an idle connection, the kernel's leftover record of it
  (listed as uid 0) made the next connection's check refuse for up to a
  minute. Those records are now recognised (inode 0 and the time-wait
  timer); a live socket of another account still refuses.

**1.22.3**

- **Search and status filter on the fleet overview**, for fleets too big to
  scan (#215). A search box above the cards and the table narrows both by
  name, host, type, plan, CPU model or status (every word must match, any
  case), and status buttons with counts show only the online, degraded or
  offline boxes. "showing N of M boxes · clear" says when boxes are hidden;
  the headline tiles stay fleet-wide. The filter is kept when you open a box
  and come back, not across a reload.
- Search and filter boxes keep the caret, the page's scroll position and
  an input method's composition when a poll redraws the page; the torrents
  and log filters lost focus mid-typing before (#215).

**1.22.2**

- Dependency updates only: golang.org/x/crypto 0.59.0 (#211) with the
  third-party notices regenerated to match (#213), a refreshed
  golang:1.27-alpine build image (#209), ESLint 10.15.0 for the frontend
  lint (#210, and the `minimatch` override it made unnecessary is gone,
  #213), and the workflows' actions/setup-go 7.1.0 and
  sonarqube-scan-action 8.5.0 (#212). No behaviour changes.

**1.22.1**

- **Slow-hour threshold in Settings.** The history tab and the compare
  page count an hour as slow when its mean host iowait is over 20 % by
  default (it was a fixed 10 %); *Settings → polling & alerts → slow hour*
  offers 10 to 50 %. The counts are worked out from the stored hours, so
  a change applies to the whole window at once, and both views label the
  count with the threshold it was made at. The history tab's slow-hour
  tile now counts out of the hours with an iowait reading, as the compare
  page does. (#207)

**1.22.0**

- **Backup and restore commands.** `pmss-fleet-manager backup -out FILE`
  takes a consistent copy of the dashboard's database while it runs
  (`-out -` for stdout, e.g. through `docker exec`); `restore -in FILE`
  replaces it while the dashboard is stopped. Restore first checks that
  the file is an intact database the dashboard would start with under the
  configured secret, and keeps the database it replaces beside it. The
  credential secret is not in a backup: keep it apart. The server now
  holds a lock on its data directory, so a restore cannot run under it
  and a second server cannot share the directory. See *Backing up the
  dashboard*. (#202)
- **Size check before a transfer.** The confirmation step has an optional
  *estimate size* button: the source folder is counted on its box (at low
  priority, up to 20 seconds) and compared with the destination's free
  quota and file limit at its last poll. It warns; it never stops a copy.
  (#203)
- **History tab.** Each box shows the last 7 or 30 days hour by hour: disk
  used against quota, the host's iowait (hourly mean and worst poll) and
  CPU busy, with the window's disk growth, average iowait, worst hour and
  hours over 10 %, next to PMSS's daily traffic. The hours come from the
  dashboard's own polls and are kept 31 days, so the history starts with
  this release. (#204)
- **Compare page.** Every box side by side: free space, files left,
  upload left in the rolling 30 days, host iowait over the last hour and
  the history window, I/O and CPU priority, price per month and per TB.
  Every column sorts, unknown values go last, and a box that is offline
  or has not answered for ten minutes shows its last readings greyed and
  sorts them as unknown. Nothing is ranked or chosen for you. (#205)

**1.21.0**

- **Follows recent PMSS changes** (from a check of PMSS upstream,
  2026-10-20 → 2026-11-15). (#198)
  - Bonus traffic: the effective upload limit is now limit + bonus, as
    PMSS enforces it since its ADR 0213; the bonus is no longer capped at
    the base limit.
  - Disk usage on Docker accounts: PMSS's `~/.quota` now also counts
    files the account's rootless containers own (its ADR 0285). The live
    quota command still supplies the limits; usage and inode counts come
    from a fresh snapshot when it shows more (source "live quota limits ·
    usage from ~/.quota").
  - qBittorrent config: PMSS now keeps the WebUI settings in both
    `[Preferences]` and `[WebUI]`. The section read is chosen as PMSS
    does (`[Preferences]` below 5.3, `[WebUI]` from `MigrationVersion`
    11), preferring the running client's reported build while the same
    process can be identified, with the installed build as fallback.
- **Transfers tell boxes apart.** The destination picker, the selected
  destination, the folder browser, the confirmation and the job cards
  show each box as *name — user@host* (with *:port* when it is not 22),
  so several boxes named after the same username no longer read alike.
  (#197, #199, #200)

**1.20.0**

- **Parallel streams for box-to-box copies and moves.** The copy form has
  a *parallel streams* choice (1, 2, 4 or 8; 1 by default, as before):
  the source's files are split by size between that many rsyncs running
  at once. One SSH connection is limited by the CPU it spends on
  encryption, so several can be faster when the disks keep up; a single
  large file still goes in one stream, folder modification times may not
  match the source's, and a read-only folder arrives writable by its
  owner. A move still removes its source only after every stream exited 0.
  Multi-stream key lines add rrsync's `-no-lock`. (#195)
- **Faster encryption for copies.** When the source's CPU has AES
  instructions, the copy's SSH connection prefers AES-GCM to OpenSSH's
  default ChaCha20 (one rsync between two boxes: 108 → 131 MB/s). (#194)

**1.19.2**

- Dependency updates only: modernc.org/sqlite 1.62.0 (#187) with the
  third-party notices regenerated to match (#192), and the release
  workflow's docker/login-action 4.8.0 (#188). No behaviour changes.

**1.19.1**

- **Hide service statuses in the Services table.** The Services table on
  the settings page has a toggle per status in the Pulsed Media feed, each
  with its row count. Switch one off (Cancelled, say) and its rows are left
  out; the count then reads "4 of 6 services". The choice is remembered by
  the browser. It only chooses the rows listed: costs, renewal alerts and
  box matching are unchanged. (#186, #189)
- Go 1.27.4, for GO-2026-6859 in `net/http`. (#190)

**1.19.0**

- **Change an account's password from the box page.** Pulsed Media's setup
  puts one provisioning password in three places and its client panel can
  show it again. The new **password** button replaces it in the Linux
  account (the box's own `passwd`), in `~/.lighttpd/.htpasswd` and in
  qBittorrent's WebUI setting, then replaces the dashboard's own saved SSH
  and WebUI logins where they used it. Only `passwd` receives the password
  itself, on its input over SSH; the web panel and qBittorrent get a hash
  computed on the dashboard, and qBittorrent is stopped for the edit and
  started again. Nothing secret is put on a command line, in the
  environment or in a file on the box. The account goes first, and a
  refusal there leaves everything else untouched. Deluge and Transmission
  keep their own credentials, and Pulsed Media's panel is not told. See
  *Changing an account's password*. New API route
  `POST /api/boxes/{id}/password`, refused in monitor-only mode.

**1.18.1**

- **Hardening notes from the 2026-11 audits.** The socket-table reads,
  folder listings and transfer job scripts run under their own SSH output
  budgets instead of the transport's 16 MiB; an SSH key file must be a
  regular file under 64 KiB, checked before it is opened; one alert
  evaluation logs at most ten new alerts individually and counts the rest.
  The fleet-wide hook lock the audits flagged was re-measured with the
  container-alert cap in place: 9 ms for a box reporting 2,000 rotating
  containers, against 28 s before the cap, so it stays as it is.

**1.18.0**

- **A transfer whose source stops answering can be recovered.** After three
  minutes without a status read the copy shows "source not answering" and
  offers, each on its own confirmation, to revoke the job's key line on the
  destination and to stop tracking the job, which frees both accounts for
  new transfers. Before, such a job could only be closed by editing or
  deleting the source box record, and its key line was never removed
  (2026-11 audits). Neither action claims the copy ended: the confirmation
  says it may still be running, and a move's removal step with it. New
  route `POST /api/boxes/{dst}/transfers/{tid}/revoke-key` (with the
  destination's `?rev=`; refused in monitor-only mode).
- **qBittorrent downloads need curl.** The wget fallback followed a
  redirect from https to plain http (reproduced by the 2026-11 audits);
  with a custom URL and no release digest that put an unauthenticated
  download through the checks and into `~/bin`. The installer now refuses
  without curl, which every PMSS box has. The container image's Dockerfile
  frontend is pinned by digest like its base images.

- **Input bounds from the 2026-11 security audits.** Container alerts are
  capped at twenty per box plus one alert counting the rest (an open alert
  whose container still fails is always kept, acknowledgement included),
  and resolved alerts are bounded at 500 per box as well as by age, so a
  box inventing two thousand container names a poll no longer adds two
  thousand rows a poll or pushes other boxes' alerts out of the listing.
  The probe's stdout is budgeted at 6 MiB instead of the transport's
  16 MiB, an overrun fails the poll even when it ends in a hang, and the
  process, log and directory parsers bound their rows while reading
  instead of trimming afterwards. The Pulsed Media services feed is
  refused beyond a thousand services, counted before decoding, and the
  byte cap now applies to the cached copy too.
- **Transfer hardening from the 2026-11 security audits.** An existing
  destination folder is also refused when a file in it has a name outside
  the folder (a hard link: with `--inplace` a source that turned hostile
  writes that outside name too; links within the folder, as a seedbox
  library makes them, pass). A line starting `ERR ` inside rsync's copied
  stderr no longer reads as the job script refusing, which could keep a
  finished job active with no way to close it. A co-tenant's listener on
  `[::ffff:0.0.0.0]` counts as reachable from 127.0.0.1, so the port-owner
  check sees it like one on `0.0.0.0`.

**1.17.1**

- **No "firewalled" alert for an idle qBittorrent.** libtorrent reports
  `firewalled` until the first peer connects inbound, and with no torrents
  no peer can learn the port, so an idle client stays firewalled for good
  whatever the port (one box sat so for eleven days). A client with no
  torrents is no longer timed or alerted on that status; the ten-minute
  clock starts with its first torrent. The overview says "firewalled (no
  torrents yet)" without a warning colour. `disconnected` (no listen
  socket) is alerted as before.

**1.17.0**

- **Moving a folder to another box.** The transfers tab's form has a
  *move* option: the same box-to-box copy, and once rsync has exited 0
  (every file delivered and checked against its whole-file checksum) the
  runner on the source deletes the source folder's regular files not
  modified since the copy started and the folders that leaves empty. Any
  other outcome, a cancel included, leaves the source as it is; symlinks,
  special files and files changed meanwhile stay behind and are counted
  ("moved, source not empty"). Not with *keep* (a kept destination file
  may differ from the source's); while a move runs nothing is copied into
  its source account, and a move does not start from an account still
  receiving a copy. `POST /api/boxes/{id}/transfers` takes `move`;
  transfers carry `move`, `stage` and `move_state` (stored with the
  result); the `transfers` table gains `move` and `move_state`. See
  *Moving* under *Copying between boxes*.
- CI runs the transfer tests on both rsync versions a Debian 12 box can
  have: 3.2.7 (the bookworm suite, what the boxes run today) and 3.5.0
  (bookworm-security since DSA-6282-1, what a box gets with its next
  security update).

**1.16.0**

- **Plan I/O and CPU priority.** Every Pulsed Media plan has an I/O
  priority and a CPU priority, weights on systemd's scale (Archive below
  100, Standard from 100, Performance from 500, High from 1000) that
  decide the box's share of the disk or the processor when the host is
  busy. The customer API does not report them; the public plan page
  (`https://pulsedmedia.com/eternal-vainamoinen.php`) prints them for
  every plan on sale, so the dashboard reads that page (`GET` /
  `POST /api/plans[/sync]`; body bounded, HTTP/1.1 only, no redirects,
  nothing about the account sent) and matches its listings to each box's
  plan name word by word, the way the API dresses names up ("Eternal
  Väinämöinen - Seedbox 1TB R5 10G", "Dragon-R Trophy 100 Years
  GiveAway"). A card tag (`IO 100 · CPU 500`), two overview rows marked
  with their source, and a settings panel with the listings. Read on
  demand, or on its own while an API key is set when a matched product is
  missing from the last read (once per product, at least an hour apart).
  A name the page sells twice with different priorities shows nothing;
  plans no longer sold are not listed: type the weights on the box's edit
  form (`io_weight` / `cpu_weight` on the box API, 0 = from the page),
  which also overrides the page.
- **Host iowait on the fleet view.** The card's title line and a table
  column show the host's iowait from the last poll and its mean over the
  dashboard's polls of the last 15, 30 and 60 minutes (the windows restart
  with the dashboard; a window with no poll yet shows as unknown).
  `host_sys.iowait` on the state.
- The page fixture under `testdata/` is excluded from the AGPL header
  check and from Sonar as data, not code.

**1.15.0**

- **Copies into an existing folder.** The transfers tab can put a copy
  straight into a folder that already exists on the other box (`~/data`
  to `~/data`), keeping the files already there or replacing those that
  differ in size or time; a new folder stays the default. Existing files
  kept and name conflicts are counted on the card and in the result. An
  existing destination may not be the home, `~/.ssh`, `~/.config` or the
  dashboard's control directory, and may not contain symlinks (a link
  already there would let a compromised source place a file outside the
  folder through rsync's partial directory; reproduced and tested); one
  active copy per destination account. `POST /api/boxes/{id}/transfers`
  takes `dst_mode` (`new`, `keep`, `replace`), transfers carry `dst_mode`,
  `kept` and `conflicts`; the `transfers` table gains `dst_mode`. See
  *Copying between boxes*.
- CI also runs the transfer tests on Debian 12's rsync 3.2.7, the version
  every PMSS box has (ubuntu-latest had moved to 3.4.1).
- `AGENTS.md` states the working principles for agents editing this
  repository (`CLAUDE.md` points at it).
- The lint-only npm tree overrides `minimatch` to 11.0.5
  (GHSA-g3hv-75wg-m249); third-party notices regenerated for
  modernc.org/sqlite 1.61.1.

**1.14.1**

- **The catalogue's clock and storage figures are measured YABS's way.**
  Most pmdb.fyi rows come from yabs.sh uploads, which report the live
  clock from `/proc/cpuinfo` and the total of every local filesystem,
  while the dashboard sent the nominal clock and the home filesystem, so
  the two kinds of contributor kept replacing each other's figures. The
  probe now measures those two the way yabs.sh does, only while the
  integration is on (`PMSS_PMDB=1` in the probe; `host_sys.cpu_mhz_yabs`
  and `disk_yabs`, carried over probes that did not ask), and the row
  uses them when present. The clock, a live reading, is left out of the
  change detection so a host with frequency scaling is not posted every
  quarter hour; it rides along with the next submission, as on a YABS
  upload. One deliberate difference: the storage total is printed as a
  float, since the mawk of Debian 11 and 12 wraps yabs.sh's own `%d`
  at 2 TiB, so a YABS upload from such a host can show less than the
  dashboard does above that size. Each host is posted once more after
  the upgrade, the storage figure having changed.

**1.14.0**

- **pmdb.fyi catalogue, second edition.** The catalogue dropped its upload
  key and now takes a submission identifier, replaces a host's row on every
  submission, and records KVM, operating system, account count and plan.
  The dashboard follows: `pmdb_username` replaces `pmdb_upload_key` in the
  settings (the stored key is deleted at the first start; a store with
  encryption on vacuums once more, as the secrets inventory moves to 3),
  every host is submitted once under the identifier and again only when
  its facts change, after 30 days or under a new identifier (receipts in
  the new `pmdb_submissions` table survive restarts), the row carries the
  new fields from the probe's new inventory facts `host_sys.virt`,
  `distro`, `arch`, `users` and `users_known`, and a submission that would
  turn a value the catalogue holds into unknown first reads that value back
  and repeats it, or skips the host. At most 25 submissions in ten minutes.
  `GET /api/pmdb` hosts carry `listed`, `plan` and `submitted_at`, and the
  settings page links each host to its catalogue page. (#153, #155)

**1.13.1**

- The qBittorrent panel no longer fails for several minutes after the
  dashboard loses its SSH connection to a box (a network or DNS blip).
  The box's sshd keeps the lost session's connection to qBittorrent until
  it notices the session is gone, and that half-closed leftover (CLOSE-WAIT,
  its accepting socket already closed) made the accepted-socket check
  refuse every new connection ("the socket that accepted the connection
  ... is not visible"). Such a leftover has no reader on the other side and
  is now skipped; at least one connection must still be accepted by this
  account, and any other unpaired connection still refuses.

**1.13.0**

- Box-to-box copy (transfers tab): one directory to a new directory on
  another box, rsync straight between the boxes (internal traffic) with a
  per-copy key restricted to `/usr/bin/rrsync` write-only (symlinks
  munged) into that directory and expiring after 30 minutes; detached on
  the source, so it survives dashboard restarts; progress, cancel, cleanup
  retry, and a forget button for a copy whose source box is gone. See
  *Copying between boxes* for the prerequisites (rsync and rrsync on both
  boxes; all current PMSS boxes have them). New routes
  `GET /api/transfers`, `POST /api/boxes/{id}/transfers`,
  `POST /api/boxes/{id}/transfers/{tid}/{cancel|cleanup}` (both with
  `?rev=`; refused in monitor-only mode) and
  `POST /api/transfers/{tid}/dismiss`; new `transfers` table and
  `transfers` event.
- Transfers: folder picker for the source folder and the destination's
  parent folder, and a confirmation step that shows both resolved paths
  and that the source stays untouched; after the start the page scrolls
  to the new transfer's card. New read-only route
  `POST /api/boxes/{id}/transfers/dirs?rev=` (`{"path": ...}`: one
  folder's subfolders, inside the home, at most 1000).
- Three daybreak review rounds before release (PRs #144 to #146): the
  control directory, resolved source and destination paths are checked
  byte for byte (symlinks, control characters, trailing newlines) before
  a key exists; the source's answer must carry exactly one path and one
  key; rrsync is pinned and must be root's; box output is size-capped
  before it is parsed; a result is stored before the cleanup that deletes
  its evidence; a runner that cannot write its pid never starts rsync and
  stays cancellable; launch, cancel and completion wording only claim
  what was proved; scripts run under `/bin/sh` with a system-only PATH.

**1.12.0**

Upgrade notes, read these first:

- **API change for scripts.** Every request that changes a box (torrent,
  qBittorrent client, add-torrent, discovery and container actions) must
  now carry `?rev=` with the box's `box_rev` from `GET /api/state`. Without
  it the answer is 400; with a revision from before the box was last edited
  it is 409. The dashboard's own pages already send it; a script or cron job
  calling these routes directly (a nightly qBittorrent restart, for one)
  has to read `box_rev` first.
- **No going back below 1.12 with encryption on.** With a secret set, the
  first start encrypts the qBittorrent start commands and download URL
  too. A 1.11 or older build would read them as plain text: starting
  qBittorrent would run the ciphertext as a command on the box, and
  installs would refuse the URL. To downgrade, switch encryption off first
  as *Encrypting stored credentials* describes (the current secret given
  as the previous one, and `PMSS_SECRET`, `PMSS_SECRET_FILE` and
  `-secret-file` all removed), then go back. The same first
  start also vacuums the database once.

Changes:

- Monitor-only mode (`-monitor-only` / `PMSS_MONITOR_ONLY=1`): the web UI
  takes no actions on the boxes. Torrent, client, discovery and container
  actions are refused with 403 and their controls hidden; monitoring runs
  as usual, and the discovery settings still show their state (with ↻ while
  rTorrent waits for a restart). (Request from a rootless
  Podman user.)
- Every action on a box, not only torrent actions, carries the box revision
  the page was drawn at (`?rev=`, required over the API) and is refused with
  409 after an edit, so a tab drawn before an edit cannot act on the edited
  box. **API change:** a script that calls these routes directly (a nightly
  qBittorrent restart, adding torrents, discovery or container actions)
  now gets 400 without `?rev=` and 409 with an old one. Read the box's
  `box_rev` from `GET /api/state` first and pass it as `?rev=`. The
  dashboard's own pages already do.
- Panel-managed qBittorrent: start is refused and restart only stops the
  client, leaving the start to Pulsed Media's watchdog, as install and
  autostart already were.
- Container actions and log reads take the full container id the poll
  lists; an abbreviated one is refused. qBittorrent sync keeps removed
  hashes lower-cased like the rows; the download URL is checked by one rule
  at save and at install (https, URL characters, at most 2048 bytes); an
  edit whose read-back fails says so instead of answering 200 with nothing.
- The qBittorrent start command and download URL are encrypted with the
  stored credentials when a secret is set, since either may carry a token;
  the first start of this release with a secret encrypts them in place.
  With an encrypted database, do not go back to an earlier release without
  switching encryption off first (see *Encrypting stored credentials*).
- A PMSS traffic file larger than 256 KiB reads as unavailable for that
  poll, and a decoded traffic value is capped at 16384 array entries
  (real files are a few KiB).
- Smaller hardening: a `-ssh-key` file other users can read is warned
  about at startup, like the secret and auth files (a box's own key path
  is not checked: it is your file on the dashboard host, as the database
  is); each event-stream
  frame has a 30 s write deadline, so a tab that stops reading frees its
  stream slot; GitHub release answers are read whole and refused past
  1 MiB or with trailing data; `.dockerignore` also keeps `.aws`,
  `.docker`, `.gnupg`, `.netrc`, `.agents` and `.codex` out of the build
  context.
- With a secret set, the first start of 1.12 vacuums the database once
  more (a fourth settings row, `secrets_inventory`, records which columns
  are encrypted), so a start-command token cleared before the upgrade does
  not stay in free pages.
- Small fixes: Pulsed Media amounts are JSON-decoded before they are read
  (an escaped decimal point or an exponent no longer garbles a price); the
  download URL must parse as https with a host and no user info; an
  rTorrent start or stop that fails part-way says so; the traffic file cap
  is checked before trimming.

**1.11.0**

- The torrents tab shows a separate table per client, and every torrent
  table sorts by any column from its heading. The fleet-wide list puts the
  name first and ends with its own client column and the seedbox.
- rTorrent DHT / PeX toggles, saved to `~/.rtorrent.rc.custom` and applied
  live where the client allows (PeX as the default for newly loaded
  torrents).
- Torrent row actions are icons (start, pause, stop, remove, remove with
  files, each named on hover), and the rows are more compact. A button that
  does not apply to the torrent's state is greyed out and says why. Pause is
  rTorrent's and offered in its own table (the torrent stays open, start
  resumes it); qBittorrent 5 has no pause of its own (its stop is the old
  pause), and the fleet-wide list keeps start / stop for both.
- Containers: the login can come from a file (`-auth-file` /
  `PMSS_AUTH_FILE`), a default SSH key can be set for every box
  (`-ssh-key` / `PMSS_SSH_KEY`), and `pmss-fleet-manager healthcheck`
  (with a no-login `/healthz`) gives the distroless image a healthcheck,
  declared in the Dockerfile. Torrent uploads no longer need a writable
  `/tmp`, so the image runs on a read-only root filesystem with only
  `/data` writable; CI now starts it read-only with every capability
  dropped. A new README section covers rootless Podman with a Quadlet
  unit. (Requests from a rootless Podman user.)
- qBittorrent's "pause all" / "resume all" are now named "stop all" /
  "start all", as qBittorrent 5 names them (same actions as before).
- rTorrent's start now also resumes a torrent paused in ruTorrent: d.start
  alone left it paused.
- Safety fixes from an audit of this batch: a torrent button drawn before
  the box was edited is refused (reload and retry) rather than acting on
  whatever the box now points at; an rTorrent socket set under edit must be
  inside the account's home, like a discovered one; qBittorrent rows always
  take their hash from the sync key, so a row and its actions name the same
  torrent; and qBittorrent's version output is capped in bytes.
- Smaller fixes from the same audit: an rTorrent add that stopped before
  sending its next entry no longer says that entry may have been accepted;
  the alert badge keeps its last count when the count cannot be read,
  instead of dropping to zero; an alert raised in a poll that then fails to
  list the open ones is still notified; JSON request bodies must hold
  exactly one value; a version part like "foo2" no longer reads as 2; the
  GitHub release lookup and the secret file are read with a size cap; and
  the Docker build context leaves out common local secret files.

**1.10.0**

- rTorrent support. A box can run rTorrent beside or instead of
  qBittorrent, monitored over its SCGI unix socket through the SSH
  connection (endpoint read from `~/.rtorrent.rc`, or set per box under
  edit; a loopback TCP endpoint is accepted with an ownership check and a
  warning that it is unauthenticated on a shared host). The torrents tab
  groups torrents by client, and the fleet view names the client after
  each torrent. Actions: stop, start, remove, remove with files, and add.
- Remove with files deletes only inside rTorrent's download folder as read
  from the box's own config, checked on the box against the resolved path
  before rTorrent is touched, and runs on its own SSH connection under the
  dashboard's deadlines, so closing the browser, an edit or a stop does not
  cut it. A deletion that fails after the request ended is kept as a notice
  on the box with an alert until dismissed.
- Labels are attempted once, right after a load, and only when the
  torrent's hash is proven unique; a torrent whose label could not be
  applied or confirmed still counts as added, and the dashboard log says
  why. A magnet's label lands on its metadata placeholder, which rTorrent
  drops when the metadata arrives: set it in ruTorrent then.
- Forwarded SSH streams now end within a bounded grace on a transport that
  stops answering, and a box removal keeps the box on screen if its
  database row cannot be deleted.

**1.9.1**

- The WebUI port, login bypass and username are read from
  `qBittorrent.conf` again on qBittorrent 5.x. Version 5 keeps the WebUI
  settings in their own `[WebUI]` section with bare keys; the probe only
  looked for the 4.x `WebUI\Port=` form under `[Preferences]`, so the file
  read as empty on every 5.x box and a box without a pinned port fell back
  to 8080 ("nothing is listening on port 8080" while qBittorrent was up on
  its real port). Boxes whose port was pinned when they were added were not
  affected. Both layouts are understood now; only the keys the dashboard
  uses are read, never the password hash.

**1.9.0** adds optional encryption of the stored credentials. The minor
bump is for the new flags `-secret-file`, `-previous-secret-file` and
`-forget-encrypted-credentials`, their environment twins, `PMSS_SECRET`
and `PMSS_SECRET_PREVIOUS`, and three new rows in the settings table
(`secrets_sealed`, `secrets_check`, `secrets_cleanup`). Without a secret,
nothing changes.

- **Encrypted stored credentials, opt-in.** Box SSH passwords, qBittorrent
  WebUI passwords, the Pulsed Media API key and the pmdb.fyi upload key can
  be stored as AES-256-GCM ciphertext under a key derived (HKDF-SHA256)
  from a secret kept outside the database: `PMSS_SECRET`, or a file named
  by `-secret-file`. The first start with the secret encrypts what is
  already there and scrubs the old bytes from the file; a start without
  the secret, with a different one, or with damaged encryption metadata
  is refused rather than let a poller present ciphertext to a box as the
  password. The secret is verified at every start even with no credential
  stored. `PMSS_SECRET_PREVIOUS` (or `-previous-secret-file`) changes or
  removes the secret in one start with the credentials kept;
  `-forget-encrypted-credentials` is the way out after losing it, dropping
  only what no longer decrypts. The whole thing protects a copy of the
  database on its own (a backup, an appdata share, a bug-report
  attachment), not against whoever can read the process environment on
  the same host; *Encrypting stored credentials* says where the secret
  may and may not live, including why an Unraid template variable is the
  wrong place. Three rounds of external audit and the Codex reviewer went
  into the recovery state machine. (#117, #118)
- **Do not roll back to 1.8.x or earlier with an encrypted database.** An
  older build knows nothing about the encryption and would present the
  ciphertext as the password. Switch encryption off first (see
  *Encrypting stored credentials*), then downgrade.
- **Run it on a machine you control.** The README now says plainly that
  the dashboard holds the keys to the whole fleet and must not run on a
  Pulsed Media seedbox, storage box or any other shared host, and states
  the threat model: file modes and the encryption restrict other user
  accounts, `-auth` protects the dashboard, the loopback bind only limits
  remote access, and none of it defends against privileged access.

**1.8.0** adds the first outbound integration, opt-in. The minor bump is
for the new settings fields `pmdb_enabled` / `pmdb_upload_key`, the
endpoints `GET /api/pmdb` and `POST /api/pmdb/sync`, and the new inventory
facts `host_sys.swap_total` / `swap_known` / `cpu_mhz`.

- **pmdb.fyi hardware catalogue.** [pmdb.fyi](https://pmdb.fyi) is a
  community table of Pulsed Media host hardware kept by another PMSS user.
  Tick the box in settings and enter the catalogue's shared upload key, and
  the dashboard looks up the host each of your boxes runs on in the public
  list and submits the ones that are missing, from facts the probe already
  reads (hostname, CPU model, core count, nominal clock, RAM, swap, home
  filesystem size, Intel GPU present). Nothing about your account leaves
  the dashboard, an existing row is never replaced, and each host is
  decided once per process. The catalogue's answers are treated as
  untrusted input throughout: bounded, streamed, never kept as text, one
  HTTP/1.1 connection per request, holds after any failure. Five rounds of
  external review went into that stance; the details are under *Security
  and hardening*. (#114)
- **A qbt-start helper that keys on `$USER` is rewritten.** `$USER` is
  empty under cron, so such a helper's `pgrep` fails and it starts another
  copy of qBittorrent every five minutes. The dashboard now flags one next
  to the autostart row, and "reapply" rewrites it after saving the old one
  to `~/.config/pmss-fleet-manager/qbt-start.bak`; any other existing
  helper is still left alone. (#115)

**1.7.1**

- The overview's cpu / ram tile is a snapshot against your own quota and
  memory limit again, with the near-limit colour on the ram bar; your share
  of the whole host stays as text, now for ram as well as cpu. 1.7.0's
  host-in-grey bars made the tile about the host, which the host tab
  already covers. No API change. (#112)

**1.7.0** follows PMSS's new "Node load vs. your share" panel (its ADR
0126) so the two dashboards agree about the host. The minor bump is for the
new figures in the API: `host_sys.cpu_ok` / `cpu_busy_pct` / `cpu_iowait_pct`
/ `cpu_steal_pct`, `cpu.host_pct`, and `live` on every box.

- **Host cpu as PMSS counts it.** The probe reads `/proc/stat` every poll
  and the poller turns two readings into host-wide busy, iowait and steal
  over the interval (busy is all but idle and iowait, steal inside it). The
  host tab's load tile became a cpu tile: busy with iowait stacked lighter,
  steal when it reaches half a percent, the load averages as text. On the
  fleet iowait runs 12-38 % of lifetime and one KVM host loses 12 % to
  steal, neither of which a load meter could show. Your own usage gains a
  share-of-the-whole-host figure beside the quota-relative one. (#107)
- **Node vs. you over 24 hours.** The inventory sections read the two ring
  files PMSS's panel draws from (the node's sums, world-readable; your
  account's samples, readable by you) and the host tab shows the same
  15 min / 1 h / 24 h averages and 24 h trend, computed server-side as that
  panel computes them: cpu as a share of every host core, ram against the
  host's memory, traffic in Mbit/s. Slots are validated and bounded; hosts
  without the PMSS release that writes the rings get a notice. (#108)
- **Credit where due.** That panel's arithmetic and drawing were ported from
  PMSS's `statsLive.php`, which is GPL-3.0-only; the derived parts carry
  MagnaCapax / PMSS Team's notice, the README's licence section explains
  the GPLv3 §13 combination, and the embedded notices now reproduce the
  full GPL-3.0 text (`licenses/GPL-3.0.txt`). (#109)
- **Overview bars in the same style.** The overview's cpu and ram bars show
  the host in grey with your slice inside in blue, on one scale, with a
  thin meter under each keeping your usage against your own quota or
  memory limit in the warn / bad colour. An unknown share or sample shows
  as a dash, never as 0 %. The bars render in a DOM-free `view.js` with a
  Node test under `make jscheck`. (#110)
- ESLint 10 (Dependabot, #105).

**1.6.0** closes the fourth external review (of 1.5.1; fourteen findings,
two accepted as they stand, one deferred until Pulsed Media exposes a
tenant's own sockets on privacy hosts). The minor bump is for the API
additions: every box carries `ready`, false until its first complete probe,
and its qBittorrent, WebUI, container and log actions answer 409 until then
(refresh, directory scan and watch changes are not gated); every event and `/api/state`
carry `alerts_rev`; and the JavaScript lint is pinned by a Node manifest and
lockfile, so `make jscheck` needs `npm` where it finds it.

- **A moved box starts fresh.** A box's identity is its SSH host, port,
  account and pinned host key. An edit that keeps them carries the live
  state over; one that changes them starts the poller from the record alone,
  drops the old machine's cached state and directory sizes, and resolves its
  alerts except the renewal one. Cached rows carry that identity and are
  refused across it, so a crash in the middle of a move cannot bring the old
  machine's data back. Actions that use probed facts wait for the first
  probe (409, greyed in the page), the Docker client follows the probed account, and the directory
  scan is joined on stop, keeps the last good result when interrupted and
  retries an hour later. (#101)
- **The right password is never locked out.** A request with no credential
  gets the challenge and is not counted; a wrong one is throttled as before,
  now with `Retry-After`; the right one is never refused and clears the
  budget. Behind a reverse proxy every client shares the proxy's address, so
  refusing it let a stranger lock the one real user out with one wrong
  password per wait. The trade-off (a guesser who ignores the 429s is no
  longer slowed) is stated under *Security and hardening*. (#102)
- **A wedged SSH transport is closed, not waited on.** Every blocking SSH
  operation (command start and wait, keepalive, tunnel dial) gives an ended
  context two seconds to finish, then drops the connection and joins; the
  poller reconnects on its next ping. Before, a peer that stopped answering
  could keep goroutines parked on it indefinitely. Tested against an
  in-process SSH server behind a proxy that stops forwarding. (#104)
- The small batch (#103): every event and snapshot carry an alert revision
  and the page keeps the highest, so a late response cannot restore a stale
  badge; state, services and alerts loads are sequenced per resource; the
  settings form sends only the fields you touched; a command whose stdout hit
  the 16 MiB cap is an error whatever its exit status, so a cut directory
  listing is never a short measurement; a process list cut at 2 000 entries
  neither raises nor resolves app alerts; `%`, `?` and `#` in the data path
  work; a box without `flock` skips the bounded `df`/`quota` helpers instead
  of failing the probe; ESLint is pinned by `package-lock.json` (10.13.0
  after #105) and runs on Node 24 in CI.

**1.5.1**

- The WebUI connection check works again on socket-table-privacy hosts
  after the PMSS update of 2026-10-22, which made `/etc/seedbox` root-only
  on some of them: the opt-in marker file the check looked for is out of a
  tenant's reach there, so every connection was refused as "could not
  inspect the box's socket table". The policy is now also recognised by its
  signature (the kernel's socket tables present but denied, `ss` still
  listing listeners and reporting no other socket); an incomplete
  signature still refuses. The same update made the PMSS version file
  root-only, so that field stays blank until Pulsed Media reopens it. (#99)

**1.5.0** closes the remaining findings of the external review of 1.4.0
(twenty-three in all; the cheap ones shipped in 1.4.0) and clears Sonar's
list. The minor bump is for one API change: an edit over the API
(`PUT /api/boxes/{id}`) must carry the record's `revision` as `GET` returned
it, and a stale one is refused with 409 and the current record, so two tabs
or scripts can no longer overwrite each other's edit.

- **Edits are compare-and-set.** The edit form carries the revision it
  loaded and reloads on a 409; a stale save can no longer bind a saved
  password to an endpoint another edit just moved the box to. (#92)
- **The accepted socket is verified too.** After every new tunnel connection
  to the WebUI, before a byte is written, the socket that accepted it is
  checked to be yours; a co-tenant who grabs the port between the listener
  check and the connect gets the connection closed. On hosts whose
  socket-table privacy hides established sockets the listener check is what
  applies. (#93)
- **The live view is in one order.** Every change to a box's state goes
  through one commit path with a fleet-wide revision; `/api/state` reports
  the revision it was taken at, every event carries one, the page merges
  snapshots and events by revision and resyncs on every stream open, and the
  stream is subscribed before it is answered, so a box removed or updated
  while the page was loading is never shown stale or brought back. The
  services feed is matched inside the commit, so a feed swap never leaves a
  box on the old feed. (#94)
- **Incremental qBittorrent sync.** The first poll fetches everything; later
  polls send the last response id and merge only what changed, decoded as a
  stream capped at 20 000 torrents with bounded retained memory. The Docker
  reader uses the same cap-plus-one pattern and a 2 000-container cap. (#95)
- **Two probe cadences.** Every poll measures; host identity, the installed
  client and its version gate, the crontab and the log catalogue are read on
  the first poll, every 15 minutes and on demand (a refresh, an install or
  autostart, or the logs tab finding its listing older than ten minutes,
  which also has a rescan button). Process arguments stream through `cut`
  with an end marker instead of being held whole in a shell variable. (#96)
- The small batch (#91): a per-command lock on the bounded `df`/`quota`
  helpers so a hung filesystem cannot pile up processes; the WebUI auth hold
  is scoped to the box's SSH endpoint; ambiguous login failures have a
  budget; a services sync that fetched but could not persist says so; the
  installer's URL and the start command reach the box on stdin, off any
  argv; release tags are validated and the image waits for the build; and
  hardening: a per-address throttle on basic-auth failures (429), at most 32
  event streams (503), a two-minute body deadline on mutating requests, and
  the localhost auth bypass shown as unsafe.
- Sonar's six open smells cleared; the page's revision merge has a Node
  test, run by `make jscheck`. (#94, #97)

**1.4.0** adds three features chosen from the gaps between the
[PMSS stack](https://wiki.pulsedmedia.com/wiki/PM_Software_Stack) and this
dashboard, then puts the result through a six-reviewer round and an external
review. The minor bump is for the new tabs and for one API change: every
mutating request now needs the `X-PMSS-Request` header the page sends, so a
script that POSTs to the API has to add it.

- **Services tab.** Every process the account runs on the shared host,
  grouped into the applications PMSS ships or customers install (qBittorrent,
  rTorrent, Deluge, the *arr apps, Jellyfin, Plex, SABnzbd, pyLoad, FlexGet,
  Cloudplow, rclone, Syncthing, Resilio, lighttpd, Docker, sessions), with
  CPU share, memory, uptime, listening ports and a link to where PMSS serves
  each. "Watch" an application to be alerted when it is not running. (#80,
  #83, #84)
- **Logs tab.** Log files found in the usual places under the home and every
  container's output, the last 300 lines read on demand (gzip rotations
  decompressed on the box), with a line filter. (#85)
- **qBittorrent connectivity.** Connection status and listen port on the
  overview; an alert when the client stays firewalled or disconnected for
  more than ten minutes, with the clock surviving Web API failures and
  restarting for a new client process. (#82)
- The probe asks `qbittorrent-nox --version` only when the binary changed:
  every call wrote a start/exit block into the box's qBittorrent log and
  forced rotations. (#86)
- Review round 20 and an external review (#87, #88, #89): false alerts on a
  watch toggle before the first poll, bounded memory for gzip log tails, a
  NaN mtime or a far-off box clock no longer break an endpoint, the Edit page
  (broken in 1.3.1 by an undefined helper) works again and the frontend is
  now linted in CI, a `200 {}` from the customer API no longer wipes the last
  good feed, the host-key pin is persisted before any work runs over a
  first-contact connection, `-h` no longer prints `PMSS_AUTH`, failed chmods
  on the secrets database are fatal, and alert title or severity changes
  reach an open alerts page.
- Go 1.27.3. (#81)

**1.3.1**

- The add-box shortcut in the Services table no longer looks as if it drops
  the plan and renewal date. Those fields stay blank on purpose so the box
  keeps showing the live API values; the wizard now says so, uses the
  service's plan as the placeholder and previews both values in the review
  step, marked as API-sourced. (#77, #78)
- The page counts a Suspended service's due date as a renewal, matching the
  server since 1.3.0.

**1.3.0** takes in a full read-through of the code by Väinämöinen, the PMSS
maintainers' review agent (thanks, [MagnaCapax](https://github.com/MagnaCapax)),
plus the follow-ups it suggested. The minor bump is for the first item, a
behaviour change.

- The Host-header check stays on for wildcard binds (every container): IP
  addresses and localhost are served, any other name needs `-allowed-hosts`.
- Autostart no longer removes crontab lines that merely mention
  `~/bin/qbt-start`, runs byte-wise so odd bytes cannot corrupt the crontab,
  and saves the previous crontab to `~/.config/pmss-fleet-manager/crontab.bak`.
- qBittorrent switched on in the Pulsed Media panel is detected and left to
  PMSS's own watchdog; install and autostart are not offered there.
- The installer verifies downloads against the sha256 digest GitHub
  publishes for the release asset; curl is preferred over wget.
- The JetBrains Mono web font is embedded, so the page makes no third-party
  requests.
- Also: fractional `cpu_hours` no longer reject the billing feed; suspended
  services count towards costs and renewals; an acknowledged alert comes
  back when it escalates; the throttle meter shows only while throttled;
  oversize qBittorrent responses are an explicit error; `-auth` needs both
  halves; the wizard shows the detected WebUI port as a hint instead of
  pinning it; forgetting a pinned host key asks for confirmation; an
  unreadable SSH key in the container is named in the error.

**1.2.4**

- The WebUI port-ownership check keeps working on hosts where Pulsed Media's
  socket-table privacy option has made `/proc/net/tcp` root-only: the probe
  falls back to `ss -tlnp`.
- A container that cannot write its data directory says so and names the
  fix (Unraid: `--user 99:100`).

**1.2.3** adds the container image on GHCR, built by the same release
pipeline as the binaries, with Go 1.27.

**1.2.2** adds `-base-path` for running under a reverse-proxy sub-path, the
first outside contribution (thanks, [doomio](https://github.com/doomio)).

**1.2.1** is a hardening release from two rounds of an independent external
review.

- One qBittorrent login attempt at a time per box, shared across concurrent
  actions, so a dropped or rejected login can never be repeated into a ban.
- The Pulsed Media feed cache is tied to the API key that fetched it and
  dropped the moment the key changes; the key is never forwarded on a
  redirect.
- Cancelled services no longer count towards costs or renewal alerts.
- Box edits clear and save secrets in one write.
- The installer downloads over HTTPS under a size limit.
- Renewal days are calendar days in the dashboard host's zone.
- The browser recovers from a failed first load and coalesces torrent-view
  refreshes.

**1.2.0** adds torrent management.

- Per-torrent stop, start and remove (with or without files); adding
  torrents by magnet, URL or `.torrent` file.
- DHT / PeX / LSD shown per box and toggled from the torrents header.
- A fleet-wide torrents view with lifetime transfer and swarm columns.
- Per-box links to the data directory and the qBittorrent web UI.

**1.1.0** is a code-quality release: SonarCloud findings, complexity
refactors by pure extraction, no behaviour change.

**1.0.0** is the first release, after ten rounds of adversarial review of the
probe, the credential gate and the UI.
