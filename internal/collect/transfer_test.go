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

package collect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"pmss-fleet-manager/internal/sshx"
)

func TestValidXferPath(t *testing.T) {
	for _, c := range []struct {
		p    string
		dest bool
		ok   bool
	}{
		{"data/films", false, true},
		{"/home/u/data", false, true},
		{"it's \"q\" dir", false, true},
		{"it's", true, false},
		{`a"b`, true, false},
		{`a\b`, true, false},
		{"a,b", true, false},
		{"new copy", true, true},
		{"", false, false},
		{"-rf", false, false},
		{"a/../b", false, false},
		{"..", true, false},
		{"a\nb", false, false},
		{"a\rb", false, false},
		{"a\x7fb", false, false},
		{"/", true, false},
		{".", true, false},
	} {
		if err := validXferPath(c.p, c.dest); (err == nil) != c.ok {
			t.Errorf("validXferPath(%q, %v) = %v, want ok=%v", c.p, c.dest, err, c.ok)
		}
	}
}

func needTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, x := range tools {
		if _, err := exec.LookPath(x); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s not available (CI installs it)", x)
			}
			t.Skipf("%s not available", x)
		}
	}
}

// runCap feeds input to cap.pl under a 64 MiB address-space limit and
// returns the directory it wrote to.
func runCap(t *testing.T, mode string, input func(w *os.File)) string {
	t.Helper()
	needTools(t, "perl")
	dir := t.TempDir()
	script := filepath.Join(dir, "cap.pl")
	if err := os.WriteFile(script, []byte(xferCapScript), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", `ulimit -v 65536 && exec perl "$0" "$1" "$2"`, script, mode, dir)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin = r
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.Close()
	input(w)
	w.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("cap.pl: %v %s", err, stderr.String())
	}
	return dir
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeN(t *testing.T, w *os.File, chunk []byte, total int) {
	t.Helper()
	for n := 0; n < total; n += len(chunk) {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
}

func TestXferCapNoSeparators(t *testing.T) {
	chunk := bytes.Repeat([]byte("x"), 1<<20)
	for _, mode := range []string{"progress", "errors"} {
		dir := runCap(t, mode, func(w *os.File) { writeN(t, w, chunk, 200<<20) })
		var got string
		if mode == "progress" {
			// Not a progress line, however long: nothing is kept of it.
			if got = readFile(t, filepath.Join(dir, "progress")); got != "\n" {
				t.Errorf("progress: %d bytes, %q...", len(got), got[:min(40, len(got))])
			}
		} else {
			got = readFile(t, filepath.Join(dir, "errors"))
			if len(got) > 257+len(" [truncated]") || readFile(t, filepath.Join(dir, "errors.count")) != "1\n" {
				t.Errorf("errors: %d bytes", len(got))
			}
		}
	}
}

func TestXferCapProgress(t *testing.T) {
	dir := runCap(t, "progress", func(w *os.File) {
		var b strings.Builder
		b.WriteString("skipping non-regular file \"link\"\n")
		for i := 0; i < 3000; i++ { // ~150 KiB of \r-only progress, crossing many 4 KiB reads
			b.WriteString("     1,234,567  45%   12.34MB/s    0:01:23 (xfr#1, to-chk=5/9)\r")
		}
		b.WriteString("skipping non-regular file \"fifo\"\n")
		b.WriteString("    20,971,520 100%    1.95MB/s    0:00:10 (xfr#11, to-chk=0/14)") // no terminator at EOF
		w.WriteString(b.String())
	})
	if got := readFile(t, filepath.Join(dir, "progress")); got != "    20,971,520 100%    1.95MB/s    0:00:10 (xfr#11, to-chk=0/14)\n" {
		t.Errorf("progress = %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "skipped")); got != "2\n" {
		t.Errorf("skipped = %q", got)
	}
	// rsync 3.5.2 writes a B after the byte count (its own output).
	dir = runCap(t, "progress", func(w *os.File) {
		w.WriteString("skipping non-regular file \"l\"\n\r         32,768B   1%      0B/s    0:00:00  \r      3,145,733B  99%    445MB/s    0:00:00 (xfr#2, to-chk=0/5)\n")
	})
	if got := readFile(t, filepath.Join(dir, "progress")); got != "      3,145,733B  99%    445MB/s    0:00:00 (xfr#2, to-chk=0/5)\n" {
		t.Errorf("progress from rsync 3.5.2 = %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "skipped")); got != "1\n" {
		t.Errorf("skipped = %q", got)
	}
}

// Existing files kept (mode keep) are counted by the shape of rsync's
// skip2 lines, conflicts apart; a name over the cap counts for nothing,
// and no such line ever stands in for the progress (GPT review of the
// plan: a long "exists" line used to replace it).
func TestXferCapKeptAndConflicts(t *testing.T) {
	long := strings.Repeat("d/", 300) + "f"
	dir := runCap(t, "progress", func(w *os.File) {
		w.WriteString("     1,234,567  45%   12.34MB/s    0:01:23 (xfr#1, to-chk=5/9)\r")
		w.WriteString("a.txt exists\n")
		w.WriteString("sub/b.txt exists (uptodate)\n")
		w.WriteString("c exists (file change)\n")
		w.WriteString("d exists (attr change)\n")
		w.WriteString("e exists (type change)\n")
		w.WriteString("sub exists (type change)\n")
		w.WriteString("it exists exists\n")
		w.WriteString(long + " exists\n")
		w.WriteString("created directory /x\n")
		w.WriteString("skipping non-regular file \"link\"\n")
	})
	for name, want := range map[string]string{
		"progress":  "     1,234,567  45%   12.34MB/s    0:01:23 (xfr#1, to-chk=5/9)\n",
		"kept":      "5\n",
		"conflicts": "2\n",
		"skipped":   "1\n",
	} {
		if got := readFile(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestXferCapErrors(t *testing.T) {
	dir := runCap(t, "errors", func(w *os.File) {
		for i := 1; i <= 100; i++ {
			w.WriteString("rsync: error " + strings.Repeat("e", i*5) + "\n")
		}
	})
	got := readFile(t, filepath.Join(dir, "errors"))
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != 61 || lines[40] != "... 40 more ..." || len(got) > 16384 {
		t.Fatalf("errors: %d lines, %d bytes, line 41 %q", len(lines), len(got), lines[min(40, len(lines)-1)])
	}
	if readFile(t, filepath.Join(dir, "errors.count")) != "100\n" {
		t.Error("count")
	}
	for _, l := range lines {
		if len(l) > 256+len(" [truncated]") {
			t.Errorf("line of %d bytes", len(l))
		}
	}
}

// runJobScript runs a job script locally with HOME=home.
func runJobScript(t *testing.T, home, vars, script string, extraEnv ...string) string {
	t.Helper()
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(vars + xferPrelude + script)
	cmd.Env = append(append(os.Environ(), "HOME="+home), extraEnv...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil || strings.Contains(out.String(), "ERR ") {
		t.Fatalf("script failed: %v\n%s", err, out.String())
	}
	return out.String()
}

const testBlob = "AAAAC3NzaC1lZDI1NTE5AAAAIGq0b1mXc7m1v0sYx0kq9xX0eWQ9b6m1C2n8Jt2P1aBc"

func TestXferKeyAddRemoveRestoresFile(t *testing.T) {
	needTools(t, "perl", "flock", "rrsync")
	tok := "0123456789abcdef0123456789abcdef"
	for name, before := range map[string]*string{
		"no dot ssh":          nil,
		"trailing newline":    ptr("ssh-ed25519 AAAAone a@b\nssh-rsa AAAAtwo c@d\n"),
		"no trailing newline": ptr("ssh-ed25519 AAAAone a@b"),
		"crlf":                ptr("ssh-ed25519 AAAAone a@b\r\nssh-rsa AAAAtwo c@d\r\n"),
		"empty":               ptr(""),
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			ak := filepath.Join(home, ".ssh", "authorized_keys")
			if before != nil {
				os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
				if err := os.WriteFile(ak, []byte(*before), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			out := runJobScript(t, home, xferVars("TOKEN", tok, "DST", "copy dest", "BLOB", testBlob), xferDstClaimScript+xferKeyAddScript)
			line := xferField(strings.Split(out, "\n"), "KEYLINE")
			if !strings.HasPrefix(line, `restrict,expiry-time="`) || !strings.Contains(line, xferRrsyncOpts+` '`+home+`/copy dest'" ssh-ed25519 `+testBlob+" pfm-xfer-"+tok) {
				t.Fatalf("key line %q", line)
			}
			mid := readFile(t, ak)
			if !strings.HasSuffix(mid, line+"\n") {
				t.Fatalf("not appended: %q", mid)
			}
			if fi, _ := os.Stat(ak); before != nil && fi.Mode().Perm() != 0o640 {
				t.Errorf("mode %v", fi.Mode().Perm())
			}
			runJobScript(t, home, xferVars("TOKEN", tok, "BLOB", testBlob), xferKeyRemoveScript)
			if before == nil {
				if _, err := os.Stat(filepath.Join(home, ".ssh")); !os.IsNotExist(err) {
					t.Errorf("~/.ssh left behind: %v", err)
				}
			} else if got := readFile(t, ak); got != *before {
				t.Errorf("after removal %q, want %q", got, *before)
			}
			// A second removal finds nothing and changes nothing.
			if out := runJobScript(t, home, xferVars("TOKEN", tok, "BLOB", testBlob), xferKeyRemoveScript); !strings.Contains(out, "NOTFOUND") {
				t.Errorf("second removal: %s", out)
			}
		})
	}
}

func TestXferKeyRemoveKeepsLineAddedAfterOurs(t *testing.T) {
	needTools(t, "perl", "flock", "rrsync")
	tok := "0123456789abcdef0123456789abcdef"
	home := t.TempDir()
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	ak := filepath.Join(home, ".ssh", "authorized_keys")
	os.WriteFile(ak, []byte("ssh-ed25519 AAAAone a@b"), 0o600)
	runJobScript(t, home, xferVars("TOKEN", tok, "DST", "d", "BLOB", testBlob), xferDstClaimScript+xferKeyAddScript)
	f, _ := os.OpenFile(ak, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("ssh-rsa AAAAlater x@y\n")
	f.Close()
	runJobScript(t, home, xferVars("TOKEN", tok, "BLOB", testBlob), xferKeyRemoveScript)
	if got := readFile(t, ak); got != "ssh-ed25519 AAAAone a@b\nssh-rsa AAAAlater x@y\n" {
		t.Errorf("got %q", got)
	}
}

func TestXferDstClaimRefusesExisting(t *testing.T) {
	needTools(t, "rrsync")
	home := t.TempDir()
	os.Mkdir(filepath.Join(home, "taken"), 0o700)
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "taken") + xferPrelude + xferDstClaimScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "ERR destination already exists") {
		t.Errorf("got %s", out)
	}
	// No DST line: the Go side marks the directory as this job's (and so
	// removable while empty) only on that answer (Codex on PR 142).
	if xferField(strings.Split(string(out), "\n"), "DST") != "" {
		t.Errorf("a refused claim named a directory: %s", out)
	}
}

func TestXferSrcRefusesControlDirOverlap(t *testing.T) {
	needTools(t, "ssh-keygen", "rsync", "perl", "setsid")
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".config", "pmss-fleet-manager"), 0o700)
	for _, src := range []string{".config", ".config/pmss-fleet-manager", home} {
		cmd := exec.Command("sh")
		cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "SRC", src) + xferPrelude + xferSrcPrepareScript)
		cmd.Env = append(os.Environ(), "HOME="+home)
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(string(out), "ERR source") {
			t.Errorf("%s: got %s", src, out)
		}
	}
}

// A transfers directory that is a symlink into the source is refused
// before anything is changed through it: no chmod on the source, no job
// directory or key inside it (daybreak review B1).
func TestXferSrcRefusesSymlinkedTransfersDir(t *testing.T) {
	needTools(t, "ssh-keygen", "rsync", "perl", "setsid")
	home := t.TempDir()
	src := filepath.Join(home, "data")
	os.Mkdir(src, 0o755)
	os.MkdirAll(filepath.Join(home, ".config", "pmss-fleet-manager"), 0o700)
	os.Symlink(src, filepath.Join(home, ".config", "pmss-fleet-manager", "transfers"))
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "SRC", "data") + xferPrelude + xferSrcPrepareScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "ERR") || !strings.Contains(string(out), "is a symlink") {
		t.Errorf("got %s", out)
	}
	if fi, _ := os.Stat(src); fi.Mode().Perm() != 0o755 {
		t.Errorf("source mode changed to %v", fi.Mode().Perm())
	}
	if ents, _ := os.ReadDir(src); len(ents) != 0 {
		t.Errorf("source gained %v", ents)
	}
}

// The destination goes into command="..." resolved: a parent reached
// through a symlink must not bring in a quote or a comma (daybreak review).
func TestXferDstClaimRefusesUnsafeResolvedPath(t *testing.T) {
	needTools(t, "rrsync")
	home := t.TempDir()
	os.Mkdir(filepath.Join(home, `a,"b`), 0o700)
	os.Symlink(filepath.Join(home, `a,"b`), filepath.Join(home, "ln"))
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "ln/new") + xferPrelude + xferDstClaimScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "ERR the resolved destination") {
		t.Errorf("got %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, `a,"b`, "new")); !os.IsNotExist(err) {
		t.Errorf("directory created: %v", err)
	}
}

// A symlink on the way can resolve a clean typed path to one with a
// newline, which would split the SRC line: refused on the box before the
// control directory or a key exists, and an answer with a second SRC or
// PUB line is refused on the dashboard (daybreak review B1).
func TestXferSrcRefusesControlCharInResolvedPath(t *testing.T) {
	needTools(t, "ssh-keygen", "rsync", "perl", "setsid")
	home := t.TempDir()
	odd := filepath.Join(home, "a\nb")
	os.MkdirAll(filepath.Join(odd, "child"), 0o700)
	os.Symlink(odd, filepath.Join(home, "safe"))
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "SRC", "safe/child") + xferPrelude + xferSrcPrepareScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "ERR the resolved source path contains a control character") {
		t.Errorf("got %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".config")); !os.IsNotExist(err) {
		t.Errorf("control directory created: %v", err)
	}
	pub := "PUB ssh-ed25519 " + testBlob + " pfm-xfer-0123456789abcdef0123456789abcdef"
	for name, lines := range map[string][]string{
		"second SRC":  {"SRC /home/u/x", "SRC /home/u", pub},
		"second PUB":  {"SRC /home/u/x", pub, pub},
		"relative":    {"SRC home/u/x", pub},
		"no PUB":      {"SRC /home/u/x"},
		"bad PUB":     {"SRC /home/u/x", "PUB ssh-rsa AAAA x"},
		"invalid utf": {"SRC /home/u/\xff", pub},
	} {
		if r, _, err := parseSrcPrepare(lines); err == nil {
			t.Errorf("%s: accepted %q", name, r)
		}
	}
	if r, b, err := parseSrcPrepare([]string{"SRC /home/u/x y", pub}); err != nil || r != "/home/u/x y" || b != testBlob {
		t.Errorf("clean answer: %q %q %v", r, b, err)
	}
}

// Two ways a name could still lose bytes on the box (fred on PR 145): a
// literal backslash-n, which dash's echo would turn into a newline, must
// round-trip exactly; a name that is only a newline, reached as "safe/.",
// must not be dropped by $(...) and leave $HOME as the source.
func TestXferSrcPathBytesSurvive(t *testing.T) {
	needTools(t, "ssh-keygen", "rsync", "perl", "setsid")
	prepare := func(home, src string) (string, string) {
		cmd := exec.Command("sh")
		cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "SRC", src) + xferPrelude + xferSrcPrepareScript)
		cmd.Env = append(os.Environ(), "HOME="+home)
		out, _ := cmd.CombinedOutput()
		return string(out), home
	}
	home := t.TempDir()
	os.Mkdir(filepath.Join(home, `\nchild`), 0o700)
	out, _ := prepare(home, `\nchild`)
	if r, _, err := parseSrcPrepare(strings.Split(strings.TrimRight(out, "\n"), "\n")); err != nil || r != home+`/\nchild` {
		t.Errorf("backslash-n source came back as %q (%v):\n%s", r, err, out)
	}
	home = t.TempDir()
	os.Mkdir(filepath.Join(home, "\n"), 0o700)
	os.Symlink(filepath.Join(home, "\n"), filepath.Join(home, "safe"))
	out, _ = prepare(home, "safe/.")
	if !strings.Contains(out, "ERR the resolved source path contains a control character") {
		t.Errorf("newline-named source: %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".config")); !os.IsNotExist(err) {
		t.Errorf("control directory created: %v", err)
	}
}

// The destination's parent is resolved byte for byte too: a parent whose
// name ends in a newline is refused, not taken for its newline-less
// neighbour (fred on PR 145).
func TestXferDstParentBytesSurvive(t *testing.T) {
	needTools(t, "rrsync")
	home := t.TempDir()
	os.Mkdir(filepath.Join(home, "x"), 0o700)
	os.Mkdir(filepath.Join(home, "x\n"), 0o700)
	os.Symlink(filepath.Join(home, "x\n"), filepath.Join(home, "ln"))
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "ln/new") + xferPrelude + xferDstClaimScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, _ := cmd.CombinedOutput()
	if !strings.Contains(string(out), "ERR the resolved destination path") {
		t.Errorf("got %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, "x", "new")); !os.IsNotExist(err) {
		t.Errorf("created in the neighbour: %v", err)
	}
}

// The job key is forced into the system's rrsync, whatever PATH finds
// first, and only one that is root's and root-only writable (daybreak
// review B2).
func TestXferDstClaimPinsRrsync(t *testing.T) {
	needTools(t, "perl", "flock", "rrsync")
	if _, err := os.Stat(xferRrsync); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("%s not present (CI installs rsync)", xferRrsync)
		}
		t.Skipf("%s not present", xferRrsync)
	}
	home, bin := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(bin, "rrsync"), []byte("#!/bin/sh\nexec sh\n"), 0o755)
	// Group-writable: untrusted whoever runs the test, root included
	// (Codex on PR 145).
	os.Chmod(filepath.Join(bin, "rrsync"), 0o775)
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	out := runJobScript(t, home, xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "copy", "BLOB", testBlob), xferDstClaimScript+xferKeyAddScript, env...)
	line := xferField(strings.Split(out, "\n"), "KEYLINE")
	if !strings.Contains(line, `command="`+xferRrsync+` `+xferRrsyncOpts+` '`) || strings.Contains(line, bin) {
		t.Errorf("key line %q", line)
	}
	// One the account could replace is refused before anything changes.
	home = t.TempDir()
	script := strings.Replace(xferDstClaimScript, "rr="+xferRrsync+"\n", "rr="+filepath.Join(bin, "rrsync")+"\n", 1)
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "copy", "BLOB", testBlob) + xferPrelude + script + xferKeyAddScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	b, _ := cmd.CombinedOutput()
	if !strings.Contains(string(b), "not trusting it as rrsync") {
		t.Errorf("user-owned rrsync: %s", b)
	}
	if _, err := os.Stat(filepath.Join(home, "copy")); !os.IsNotExist(err) {
		t.Errorf("destination created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".ssh")); !os.IsNotExist(err) {
		t.Errorf("~/.ssh touched: %v", err)
	}
}

// A runner that cannot publish its pid could not be cancelled: it records
// an error and never starts rsync; the key goes (daybreak review S1).
func TestXferRunnerNeedsPid(t *testing.T) {
	j := startLocalJob(t, true, func(dir string) { os.Mkdir(filepath.Join(dir, "pid.tmp"), 0o700) })
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" && !l.alive })
	if l.rc != "error: cannot write the pid file" || xferDecide(xferRunning, l, false) != xferFinished {
		t.Fatalf("status %+v", l)
	}
	if !j.keyGone(t) {
		t.Error("key left")
	}
	if pid := readFileOr(filepath.Join(j.bin, "ssh.pid")); pid != "" {
		t.Errorf("rsync connected (ssh stand-in pid %s)", pid)
	}
}

// Neither the pid nor the rc can be written (a full disk): the runner
// takes its started marker back, so the launch stays unconfirmed instead
// of the job reading as running forever with nothing to cancel; cancel
// then ends it, and it cannot be launched again (daybreak review).
func TestXferRunnerNoPidNoRc(t *testing.T) {
	j := startLocalJob(t, true, func(dir string) {
		os.Mkdir(filepath.Join(dir, "pid.tmp"), 0o700)
		os.Mkdir(filepath.Join(dir, "rc.tmp"), 0o700)
	})
	if !strings.Contains(j.launch, "UNCONFIRMED") {
		t.Errorf("launch: %s", j.launch)
	}
	l := j.waitStatus(t, func(l xferLive) bool { return !l.started && !l.alive })
	if l.rc != "" || xferDecide(xferUnconfirmed, l, false) != xferUnconfirmed || xferDecide(xferUnconfirmed, l, true) != xferInterrupted {
		t.Errorf("status %+v", l)
	}
	if !j.keyGone(t) {
		t.Error("key left")
	}
	run := xferVars("SRC", "x", "DEST", "u@h:", "PORT", "22", "HKALG", "ecdsa-sha2-nistp256", "SSH", filepath.Join(j.bin, "ssh"), "ROPTS", "")
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", j.tok, "KNOWN", "x", "RUNVARS", run) + xferPrelude + xferLaunchScript)
	cmd.Env = append(append(os.Environ(), "HOME="+j.home), j.env...)
	if out, _ := cmd.CombinedOutput(); !strings.Contains(string(out), "ERR job key missing") {
		t.Errorf("relaunch: %s", out)
	}
	if pid := readFileOr(filepath.Join(j.bin, "ssh.pid")); pid != "" {
		t.Errorf("rsync connected (ssh stand-in pid %s)", pid)
	}
}

// fakeSSH stands in for ssh in the local runner test: it drops the
// options (all its arguments go to $FAKE_ARGSFILE when that is set), then
// runs the remote command the way sshd runs a forced command: the key
// line's own command when $FAKE_FORCED holds it, otherwise rrsync
// confined to $FAKE_DST.
const fakeSSH = `#!/bin/sh
[ -n "${FAKE_ARGSFILE:-}" ] && printf '%s\n' "$*" >"$FAKE_ARGSFILE"
while [ $# -gt 0 ]; do
  case "$1" in -F|-p|-i|-o|-l) shift 2;; -*) shift;; *) break;; esac
done
shift
[ -n "${FAKE_PIDFILE:-}" ] && echo $$ >>"$FAKE_PIDFILE"
[ -n "${FAKE_SLEEP:-}" ] && sleep "$FAKE_SLEEP"
[ -n "${FAKE_FORCED:-}" ] && SSH_ORIGINAL_COMMAND="$*" exec sh -c "$FAKE_FORCED"
SSH_ORIGINAL_COMMAND="$*" exec rrsync ` + xferRrsyncOpts + ` "$FAKE_DST"
`

type localJob struct {
	home, bin, tok, blob, dst, src string
	env                            []string
	launch                         string // the launch script's answer
}

// startLocalJob runs prepare, claim and launch locally, with real rsync
// and rrsync and a stand-in for ssh; with slow, the stand-in waits before
// connecting, so the runner is still running when the test acts on it.
// The destination is a new directory "copy" in the home.
func startLocalJob(t *testing.T, slow bool, beforeLaunch ...func(jobDir string)) localJob {
	t.Helper()
	return startLocalJobTo(t, xferModeNew, "copy", slow, nil, beforeLaunch...)
}

// startLocalJobTo is startLocalJob with the destination mode and path
// chosen; prepare, if given, fills the home (an existing destination,
// say) before the claim.
func startLocalJobTo(t *testing.T, mode, dstPath string, slow bool, prepare func(home string), beforeLaunch ...func(jobDir string)) localJob {
	t.Helper()
	return startLocalJobOpts(t, localOpts{mode: mode, dst: dstPath, slow: slow, prepare: prepare, beforeLaunch: beforeLaunch})
}

// localOpts shapes a local job: the destination mode and path, a move,
// a slow stand-in ssh, a home filled before the claim, a source without
// its symlink, hooks run before the launch.
type localOpts struct {
	mode, dst    string
	slow, move   bool
	noLink       bool
	streams      int              // rsyncs at once (0: 1)
	fill         func(src string) // adds to the source before the copy
	prepare      func(home string)
	beforeLaunch []func(jobDir string)
}

func startLocalJobOpts(t *testing.T, o localOpts) localJob {
	t.Helper()
	needTools(t, "perl", "flock", "rrsync", "rsync", "ssh-keygen", "setsid", "mkfifo")
	home := t.TempDir()
	mode, dstPath, slow, prepare, beforeLaunch := o.mode, o.dst, o.slow, o.prepare, o.beforeLaunch
	if prepare != nil {
		prepare(home)
	}
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o700)
	src := filepath.Join(home, "src dir")
	os.MkdirAll(filepath.Join(src, "sub"), 0o700)
	os.WriteFile(filepath.Join(src, `it's "q".txt`), []byte("hello"), 0o600)
	os.WriteFile(filepath.Join(src, "sub", "big"), bytes.Repeat([]byte("z"), 3<<20), 0o600)
	if !o.noLink {
		os.Symlink("/etc/passwd", filepath.Join(src, "link"))
	}
	if o.fill != nil {
		o.fill(src)
	}
	tok := "0123456789abcdef0123456789abcdef"
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "FAKE_ARGSFILE=" + filepath.Join(bin, "ssh.args")}
	if slow {
		env = append(env, "FAKE_SLEEP=30", "FAKE_PIDFILE="+filepath.Join(bin, "ssh.pid"))
	}
	out := runJobScript(t, home, xferVars("TOKEN", tok, "SRC", "src dir"), xferSrcPrepareScript, env...)
	lines := strings.Split(out, "\n")
	if xferField(lines, "SRC") != src {
		t.Fatalf("prepare: %s", out)
	}
	blob := strings.Fields(xferField(lines, "PUB"))[1]
	streams := max(o.streams, 1)
	nolock := "0"
	if streams > 1 {
		nolock = "1"
	}
	out = runJobScript(t, home, xferVars("TOKEN", tok, "DST", dstPath, "BLOB", blob, "MODE", mode, "NOLOCK", nolock), xferDstClaimScript+xferKeyAddScript, env...)
	dst, created, err := parseDstClaim(strings.Split(out, "\n"))
	if err != nil || created != (mode == xferModeNew) {
		t.Fatalf("claim: %v created=%v\n%s", err, created, out)
	}
	// The stand-in runs exactly the command the key line forces.
	forced := regexp.MustCompile(`command="([^"]*)"`).FindStringSubmatch(xferField(strings.Split(out, "\n"), "KEYLINE"))
	if forced == nil {
		t.Fatalf("no forced command in the key line:\n%s", out)
	}
	env = append(env, "FAKE_DST="+dst, "FAKE_FORCED="+forced[1])
	for _, f := range beforeLaunch {
		f(filepath.Join(home, xferJobDir, tok))
	}
	mv := "0"
	if o.move {
		mv = "1"
	}
	run := xferVars("SRC", src, "DEST", "u@example.invalid:", "PORT", "22", "HKALG", "ecdsa-sha2-nistp256", "SSH", filepath.Join(bin, "ssh"), "ROPTS", xferRsyncOpts(mode), "MOVE", mv, "STREAMS", strconv.Itoa(streams))
	out = runJobScript(t, home, xferVars("TOKEN", tok, "KNOWN", "example.invalid ecdsa-sha2-nistp256 AAAA", "RUNVARS", run), xferLaunchScript, env...)
	if !strings.Contains(out, "LAUNCHED") && len(beforeLaunch) == 0 {
		t.Fatalf("launch: %s", out)
	}
	j := localJob{home: home, bin: bin, tok: tok, blob: blob, dst: dst, src: src, env: env, launch: out}
	t.Cleanup(func() { // never leave a runner behind
		if pid := strings.TrimSpace(readFileOr(filepath.Join(home, xferJobDir, tok, "pid"))); pid != "" {
			exec.Command("kill", "-KILL", "--", "-"+pid).Run()
		}
	})
	return j
}

func readFileOr(p string) string { b, _ := os.ReadFile(p); return string(b) }

// procGone: pid has exited. A zombie counts: in a container whose PID 1
// does not reap (GitHub's job containers run under tail -f), a killed
// orphan keeps its /proc entry, state Z, until something waits for it.
func procGone(pid string) bool {
	b, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return true
	}
	// "pid (comm) S ..."; comm may hold spaces or parens, so take the
	// state after the last ')'.
	i := strings.LastIndexByte(string(b), ')')
	return i < 0 || i+2 >= len(b) || b[i+2] == 'Z'
}

func (j localJob) status(t *testing.T) xferLive {
	t.Helper()
	return parseXferStatus(runJobScript(t, j.home, xferVars("TOKEN", j.tok), xferStatusScript))
}

// waitStatus polls the job's status until cond holds (10 s at most).
func (j localJob) waitStatus(t *testing.T, cond func(xferLive) bool) xferLive {
	t.Helper()
	var l xferLive
	for i := 0; i < 100; i++ {
		if l = j.status(t); cond(l) {
			return l
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("status never matched: %+v", l)
	return l
}

func (j localJob) keyGone(t *testing.T) bool {
	_, err := os.Stat(filepath.Join(j.home, xferJobDir, j.tok, "key"))
	return os.IsNotExist(err)
}

// TestXferRunnerLocal: a copy runs to its exit code, a second launch is a
// no-op, symlinks are skipped, and cleanup leaves nothing.
func TestXferRunnerLocal(t *testing.T) {
	j := startLocalJob(t, false)
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	// Launching again, after the runner ended and deleted its key, is
	// still a no-op: the started marker is checked first.
	run := xferVars("SRC", "x", "DEST", "u@h:", "PORT", "22", "HKALG", "ecdsa-sha2-nistp256", "ROPTS", "")
	if out := runJobScript(t, j.home, xferVars("TOKEN", j.tok, "KNOWN", "x", "RUNVARS", run), xferLaunchScript, j.env...); !strings.Contains(out, "LAUNCHED already") {
		t.Errorf("relaunch: %s", out)
	}
	if l.rc != "0" || l.skipped != 1 || xferDecide(xferRunning, l, false) != xferFinished {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, false); !strings.HasPrefix(res, "copied 3.0 MiB in 2 files; 1 symlinks") {
		t.Errorf("result %q", res)
	}
	if !j.keyGone(t) {
		t.Error("key left on the source")
	}
	// One stream keeps rrsync's one-session lock.
	if ak := readFile(t, filepath.Join(j.home, ".ssh", "authorized_keys")); strings.Contains(ak, xferRrsyncNoLock) {
		t.Errorf("single-stream key line has %s: %s", xferRrsyncNoLock, ak)
	}
	// The transport prefers AES-GCM exactly when this CPU has AES.
	cpu, _ := os.ReadFile("/proc/cpuinfo")
	aes := regexp.MustCompile(`(?m)^(flags|Features)\s*:.*\baes\b`).Match(cpu)
	if args := readFileOr(filepath.Join(j.bin, "ssh.args")); args == "" {
		t.Error("the ssh stand-in recorded no arguments")
	} else if got := strings.Contains(args, "-o Ciphers=^"+xferCiphers+" "); got != aes {
		t.Errorf("cipher preference = %v with aes %v: %s", got, aes, args)
	}
	if readFile(t, filepath.Join(j.dst, `it's "q".txt`)) != "hello" {
		t.Error("file not copied")
	}
	if _, err := os.Lstat(filepath.Join(j.dst, "link")); !os.IsNotExist(err) {
		t.Error("symlink copied")
	}
	runJobScript(t, j.home, xferVars("TOKEN", j.tok, "BLOB", j.blob), xferKeyRemoveScript)
	runJobScript(t, j.home, xferVars("TOKEN", j.tok), xferSrcCleanupScript)
	if _, err := os.Stat(filepath.Join(j.home, xferJobDir)); !os.IsNotExist(err) {
		t.Error("transfers directory left behind")
	}
	if _, err := os.Stat(filepath.Join(j.home, ".ssh")); !os.IsNotExist(err) {
		t.Error("~/.ssh left behind")
	}
}

// TestXferRunnerCancel: cancel signals the runner's process group; the
// trap records "cancelled" and deletes the key, and nothing of the group
// keeps running.
func TestXferRunnerCancel(t *testing.T) {
	j := startLocalJob(t, true)
	j.waitStatus(t, func(l xferLive) bool { return l.alive })
	// Cleanup refuses while the runner lives (so nothing else is cleaned).
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", j.tok) + xferPrelude + xferSrcCleanupScript)
	cmd.Env = append(os.Environ(), "HOME="+j.home)
	if out, _ := cmd.CombinedOutput(); !strings.Contains(string(out), "ERR the runner is still running") {
		t.Errorf("cleanup of a live job: %s", out)
	}
	sshPid := ""
	for i := 0; i < 50 && sshPid == ""; i++ {
		sshPid = strings.TrimSpace(readFileOr(filepath.Join(j.bin, "ssh.pid")))
		time.Sleep(50 * time.Millisecond)
	}
	out := runJobScript(t, j.home, xferVars("TOKEN", j.tok), xferCancelScript)
	if !strings.Contains(out, "SIGNALLED") {
		t.Fatalf("cancel: %s", out)
	}
	// The trap writes rc just before the runner exits: wait for both.
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" && !l.alive })
	if l.rc != "cancelled" || xferDecide(xferRunning, l, true) != xferFinished || xferResult(xferFinished, l, false) != "cancelled" {
		t.Fatalf("after cancel: %+v %q", l, xferResult(xferFinished, l, false))
	}
	if !j.keyGone(t) {
		t.Error("key left after cancel")
	}
	if sshPid != "" {
		for i := 0; i < 40 && !procGone(sshPid); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		if !procGone(sshPid) {
			t.Error("the transport process survived the cancel")
		}
	}
	// A second cancel finds nothing running.
	if out := runJobScript(t, j.home, xferVars("TOKEN", j.tok), xferCancelScript); !strings.Contains(out, "NOTRUNNING") {
		t.Errorf("second cancel: %s", out)
	}
}

// TestXferRunnerInterrupted: a runner killed outright (a reboot, an OOM
// kill) leaves no exit code; the status read proves it gone, the job is
// interrupted (not failed, not finished), and cleanup still removes the
// key files the trap never got to and the destination key line.
func TestXferRunnerInterrupted(t *testing.T) {
	j := startLocalJob(t, true)
	l := j.waitStatus(t, func(l xferLive) bool { return l.alive })
	if xferDecide(xferRunning, l, false) != xferRunning {
		t.Fatal("a live runner must stay running")
	}
	pid := strings.TrimSpace(readFile(t, filepath.Join(j.home, xferJobDir, j.tok, "pid")))
	if err := exec.Command("kill", "-KILL", "--", "-"+pid).Run(); err != nil {
		t.Fatal(err)
	}
	l = j.waitStatus(t, func(l xferLive) bool { return !l.alive })
	if l.rc != "" || !l.started || !l.pidFile {
		t.Fatalf("after kill: %+v", l)
	}
	if got := xferDecide(xferRunning, l, false); got != xferInterrupted {
		t.Fatalf("decided %s", got)
	}
	if res := xferResult(xferInterrupted, l, false); !strings.HasPrefix(res, "interrupted: the runner ended without a result") {
		t.Errorf("result %q", res)
	}
	if j.keyGone(t) {
		t.Fatal("SIGKILL cannot run the trap; the key should still be there for cleanup to remove")
	}
	if out := runJobScript(t, j.home, xferVars("TOKEN", j.tok, "BLOB", j.blob), xferKeyRemoveScript); !strings.Contains(out, "REMOVED") {
		t.Errorf("key removal: %s", out)
	}
	if out := runJobScript(t, j.home, xferVars("TOKEN", j.tok), xferSrcCleanupScript); !strings.Contains(out, "REMOVED") {
		t.Errorf("source cleanup: %s", out)
	}
	if _, err := os.Stat(filepath.Join(j.home, xferJobDir)); !os.IsNotExist(err) {
		t.Error("job files left behind")
	}
}

// TestXferRrsyncRefuses checks that the restricted command refuses a read
// and --delete, through the same stand-in.
func TestXferRrsyncRefuses(t *testing.T) {
	needTools(t, "rrsync", "rsync")
	bin, dst, src := t.TempDir(), t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o700)
	os.WriteFile(filepath.Join(dst, "secret"), []byte("s"), 0o600)
	env := append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_DST="+dst)
	for name, args := range map[string][]string{
		"read":   {"-rt", "-e", "ssh", "--", "u@h:", src + "/"},
		"delete": {"-rt", "--delete", "-e", "ssh", "--", src + "/", "u@h:"},
	} {
		cmd := exec.Command("rsync", args...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("%s was allowed: %s", name, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "secret")); err != nil {
		t.Error("destination file touched")
	}
}

// TestXferRrsyncHostile: a source that turned hostile holds the job key
// and can run any rsync client. A planted symlink used as --backup-dir
// must not let it write outside the directory (here: over
// ~/.ssh/authorized_keys); rrsync's -munge is what stops it (Codex
// security review on PR 142). Absolute and ".." paths in options are
// refused by rrsync itself.
func TestXferRrsyncHostile(t *testing.T) {
	needTools(t, "rrsync", "rsync")
	home, bin, seed, link := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	dst := filepath.Join(home, "copy")
	os.Mkdir(dst, 0o700)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	ak := filepath.Join(home, ".ssh", "authorized_keys")
	os.WriteFile(ak, []byte("ORIGINAL\n"), 0o600)
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o700)
	env := append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_DST="+dst)
	rsync := func(args ...string) {
		cmd := exec.Command("rsync", args...)
		cmd.Env = env
		cmd.CombinedOutput() // refusals are the point; the files tell
	}
	os.WriteFile(filepath.Join(seed, "authorized_keys"), []byte("ATTACKER\n"), 0o600)
	rsync("-rt", "-e", "ssh", "--", seed+"/", "u@h:")
	os.Symlink("../.ssh", filepath.Join(link, ".backup"))
	os.WriteFile(filepath.Join(link, "authorized_keys"), []byte("new\n"), 0o600)
	rsync("-rlt", "-b", "--backup-dir=.backup", "-e", "ssh", "--", link+"/", "u@h:")
	rsync("-rt", "--backup-dir=../.ssh", "-b", "-e", "ssh", "--", link+"/", "u@h:")
	rsync("-rt", "--temp-dir=/tmp", "-e", "ssh", "--", seed+"/", "u@h:")
	if got := readFile(t, ak); got != "ORIGINAL\n" {
		t.Fatalf("authorized_keys outside the directory was replaced: %q", got)
	}
	if fi, err := os.Lstat(filepath.Join(dst, ".backup")); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if target, _ := os.Readlink(filepath.Join(dst, ".backup")); !strings.HasPrefix(target, "/rsyncd-munged/") {
			t.Errorf("symlink arrived unmunged: %s", target)
		}
	}
}

func TestXferLaunchVars(t *testing.T) {
	for _, c := range []struct {
		key, host string
		port      int
		known     string
		alg       string
	}{
		{"ecdsa-sha2-nistp256 AAAAE2", "Box.Example.com", 22, "box.example.com ecdsa-sha2-nistp256 AAAAE2", "ecdsa-sha2-nistp256"},
		{"ssh-ed25519 AAAAC3", "h", 2222, "[h]:2222 ssh-ed25519 AAAAC3", "ssh-ed25519"},
		// An RSA pin stays exactly as pinned in known_hosts, and is
		// negotiated with SHA-2 signatures, never SHA-1 (fred on PR 142).
		{"ssh-rsa AAAAB3", "h", 22, "h ssh-rsa AAAAB3", "rsa-sha2-512,rsa-sha2-256"},
	} {
		v, err := xferLaunchVars(strings.Repeat("a", 32), "/home/u/src", xferDest{User: "u", Host: c.host, Port: c.port, HostKey: c.key}, xferModeNew, false, 1)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(v, "KNOWN="+shellQuote(c.known)+"\n") || !strings.Contains(v, "HKALG="+strings.ReplaceAll(shellQuote(c.alg), "'", `'\''`)) {
			t.Errorf("%s: %s", c.key, v)
		}
	}
	if _, err := xferLaunchVars("t", "s", xferDest{HostKey: ""}, xferModeNew, false, 1); err == nil {
		t.Error("no pinned key accepted")
	}
	if _, err := xferLaunchVars("t", "s", xferDest{HostKey: "BAD;TYPE AAAA"}, xferModeNew, false, 1); err == nil {
		t.Error("odd key type accepted")
	}
}

func ptr(s string) *string { return &s }

// runClaim runs the claim script and returns its output, refusal or not.
func runClaim(t *testing.T, home, vars, script string) string {
	t.Helper()
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(vars + xferPrelude + script)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

// An existing destination (modes keep and replace) is answered DIR, never
// DST, and refused when it is not a writable directory inside the home,
// is or touches the home, ~/.ssh or the control directory, or holds a
// symlink anywhere (a link already there is a way out of the directory
// for a source that turned hostile). The scan fails closed.
func TestXferDstClaimExisting(t *testing.T) {
	needTools(t, "rrsync", "timeout")
	home := t.TempDir()
	tok := "0123456789abcdef0123456789abcdef"
	for _, d := range []string{"data/sub", "withlink/sub", ".config/pmss-fleet-manager", ".ssh", "unreadable/sub", "keyed"} {
		os.MkdirAll(filepath.Join(home, d), 0o700)
	}
	os.WriteFile(filepath.Join(home, "data", "f"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(home, "file"), []byte("x"), 0o600)
	os.Symlink("f", filepath.Join(home, "withlink", "sub", "l"))
	os.MkdirAll(filepath.Join(home, "hardlinked", "sub"), 0o700)
	os.Link(filepath.Join(home, "file"), filepath.Join(home, "hardlinked", "sub", "notes.txt")) // its other name is outside the folder
	os.MkdirAll(filepath.Join(home, "innerlinks", "dl"), 0o700)
	os.MkdirAll(filepath.Join(home, "innerlinks", "lib"), 0o700)
	os.WriteFile(filepath.Join(home, "innerlinks", "dl", "ep1.mkv"), []byte("x"), 0o600)
	os.Link(filepath.Join(home, "innerlinks", "dl", "ep1.mkv"), filepath.Join(home, "innerlinks", "lib", "ep1.mkv")) // a seedbox library: both names inside
	os.Link(filepath.Join(home, "innerlinks", "dl", "ep1.mkv"), filepath.Join(home, "innerlinks", "lib", "ep1 again.mkv"))
	os.Symlink(t.TempDir(), filepath.Join(home, "outlink"))
	os.Symlink("data", filepath.Join(home, "inlink"))
	os.Chmod(filepath.Join(home, "unreadable", "sub"), 0)
	t.Cleanup(func() { os.Chmod(filepath.Join(home, "unreadable", "sub"), 0o700) })
	for _, c := range []struct{ dst, mode, want string }{
		{"data", "keep", "DIR " + home + "/data\n"},
		{"data/", "replace", "DIR " + home + "/data\n"},
		{"data/sub", "keep", "DIR " + home + "/data/sub\n"},
		{"inlink", "keep", "DIR " + home + "/data\n"}, // a symlink leaf resolving inside the home
		{"missing", "keep", "ERR destination folder does not exist"},
		{"file", "keep", "ERR destination is not a directory"},
		{".", "keep", "ERR destination is your whole home directory"},
		{".config", "keep", "ERR destination is, contains or lies inside " + home + "/.config/pmss-fleet-manager"},
		{".config/pmss-fleet-manager", "replace", "ERR destination is, contains or lies inside"},
		{".ssh", "keep", "ERR destination is, contains or lies inside " + home + "/.ssh"},
		{"outlink", "keep", "ERR destination is not inside your home directory"},
		{"withlink", "keep", "ERR the folder contains symlinks"},
		{"hardlinked", "keep", "ERR a file in the folder has another name outside it"},
		{"hardlinked", "replace", "ERR a file in the folder has another name outside it"},
		{"innerlinks", "keep", "DIR " + home + "/innerlinks\n"}, // hard links whose names all lie inside pass
		{"innerlinks/lib", "keep", "ERR a file in the folder has another name outside it"},
		{"unreadable", "keep", "ERR could not check the folder for links: find:"},
		{"data", "new", "ERR destination already exists"},
		{"newdir", "keep", "ERR destination folder does not exist"},
		{"newdir", "new", "DST " + home + "/newdir\n"},
		{"data", "merge", "ERR bad destination mode"},
	} {
		if c.dst == "unreadable" && os.Getuid() == 0 {
			continue
		}
		out := runClaim(t, home, xferVars("TOKEN", tok, "DST", c.dst, "MODE", c.mode), xferDstClaimScript)
		if !strings.Contains(out, c.want) {
			t.Errorf("%s (%s): got %q, want %q", c.dst, c.mode, out, c.want)
		}
		if c.mode != "new" && strings.Contains(out, "DST ") {
			t.Errorf("%s (%s): an existing directory answered as created: %s", c.dst, c.mode, out)
		}
	}
	for _, d := range []string{"missing", "newdir/x"} {
		if _, err := os.Lstat(filepath.Join(home, d)); !os.IsNotExist(err) {
			t.Errorf("%s created", d)
		}
	}
	// The scan's own bound, apart from the script deadline: a walk that
	// does not finish refuses, it does not pass.
	slow := strings.Replace(xferDstClaimScript, `timeout `+xferScanTimeout+` find "$d" \( -type l -printf 'l\n' \) -o \( -type f -links +1 -printf '%D %i %n\n' \)`, `timeout 0.1 sleep 5`, 1)
	if slow == xferDstClaimScript {
		t.Fatal("scan command not found in the script")
	}
	if out := runClaim(t, home, xferVars("TOKEN", tok, "DST", "data", "MODE", "keep"), slow); !strings.Contains(out, "ERR could not finish checking the folder for links within "+xferScanTimeout+" s") {
		t.Errorf("timeout: %s", out)
	}
	// The key line names the existing directory, with the usual options.
	out := runJobScript(t, home, xferVars("TOKEN", tok, "DST", "keyed", "BLOB", testBlob, "MODE", "keep"), xferDstClaimScript+xferKeyAddScript)
	if line := xferField(strings.Split(out, "\n"), "KEYLINE"); !strings.Contains(line, `command="`+xferRrsync+` `+xferRrsyncOpts+` '`+home+`/keyed'" ssh-ed25519 `+testBlob) {
		t.Errorf("key line %q", line)
	}
}

func TestParseDstClaim(t *testing.T) {
	for _, c := range []struct {
		lines   []string
		dir     string
		created bool
		ok      bool
	}{
		{[]string{"KEYLINE x", "DST /h/new"}, "/h/new", true, true},
		{[]string{"DIR /h/data", "KEYLINE x"}, "/h/data", false, true},
		{[]string{"DST /h/new", "DIR /h/data"}, "", false, false},
		{[]string{"DIR /h/a", "DIR /h/b"}, "", false, false},
		{[]string{"DIR rel"}, "", false, false},
		{[]string{"DIR /h/a\x01"}, "", false, false},
		{[]string{"DIR /h/\xff"}, "", false, false},
		{[]string{"ERR nope"}, "", false, false},
		{nil, "", false, false},
	} {
		dir, created, err := parseDstClaim(c.lines)
		if dir != c.dir || created != c.created || (err == nil) != c.ok {
			t.Errorf("%q: %q %v %v", c.lines, dir, created, err)
		}
	}
}

// TestXferRrsyncHostilePreexistingLink: rrsync -munge covers links the
// copy writes, not one already in the directory. With a link there, a
// hostile source names its parent as --partial-dir (a relative one that
// rrsync cannot resolve, it is per file) and cuts the transfer: the
// partial file, named like the destination file, lands through the link
// in ~/.ssh (reproduced against rsync/rrsync 3.4.1; --backup-dir and a
// linked directory in the tree are replaced by real directories instead).
// That is why an existing destination holding any symlink is refused at
// the claim.
func TestXferRrsyncHostilePreexistingLink(t *testing.T) {
	needTools(t, "rrsync", "rsync")
	home, bin, seed := t.TempDir(), t.TempDir(), t.TempDir()
	dst := filepath.Join(home, "data")
	os.MkdirAll(filepath.Join(dst, "x"), 0o700)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	ak := filepath.Join(home, ".ssh", "authorized_keys")
	os.WriteFile(ak, []byte("ORIGINAL\n"), 0o600)
	os.Symlink("../../.ssh", filepath.Join(dst, "x", "pd"))
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o700)
	env := append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_DST="+dst)
	os.MkdirAll(filepath.Join(seed, "x"), 0o700)
	os.WriteFile(filepath.Join(seed, "x", "authorized_keys"), append([]byte("ssh-ed25519 ATTACKER\n"), bytes.Repeat([]byte("x"), 20<<20)...), 0o600)
	cmd := exec.Command("rsync", "-rt", "--partial-dir=pd", "--bwlimit=2000", "-e", "ssh", "--", seed+"/", "u@h:")
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	cmd.Process.Kill()
	cmd.Wait()
	if got := readFile(t, ak); !strings.HasPrefix(got, "ssh-ed25519 ATTACKER\n") {
		t.Logf("this rsync/rrsync did not write through the link (authorized_keys %q); the refusal below is still required", got)
	}
	out := runClaim(t, home, xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "data", "MODE", "keep"), xferDstClaimScript)
	if !strings.Contains(out, "ERR the folder contains symlinks") {
		t.Errorf("claim: %s", out)
	}
}

// TestXferRrsyncHostileInplaceHardLink: a regular file in the destination
// folder with a second name outside it (a hard link already there) is the
// same file; rrsync -wo -no-del -munge does not stop a hostile source's
// --inplace, which writes the shared inode and so the outside name
// (reproduced against rsync/rrsync 3.5.0 by both 2026-11 audits; the
// dashboard's own copy replaces by rename and never does). That is why the
// claim refuses a file with a name outside the folder like a symlink.
func TestXferRrsyncHostileInplaceHardLink(t *testing.T) {
	needTools(t, "rrsync", "rsync")
	home, bin, seed := t.TempDir(), t.TempDir(), t.TempDir()
	dst := filepath.Join(home, "data")
	os.MkdirAll(dst, 0o700)
	outside := filepath.Join(home, "outside.txt")
	os.WriteFile(outside, []byte("ORIGINAL\n"), 0o600)
	if err := os.Link(outside, filepath.Join(dst, "notes.txt")); err != nil {
		t.Skip("no hard links here:", err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC) // differs from the source's, so rsync's quick check transfers it
	os.Chtimes(outside, old, old)
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o700)
	env := append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_DST="+dst)
	os.WriteFile(filepath.Join(seed, "notes.txt"), []byte("ATTACKER\n"), 0o600)
	cmd := exec.Command("rsync", "-rt", "--inplace", "-e", "ssh", "--", seed+"/", "u@h:")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("rsync --inplace through rrsync: %v %s", err, out)
	}
	if got := readFile(t, outside); got != "ATTACKER\n" {
		t.Logf("this rsync/rrsync did not write through the hard link (outside.txt %q); the refusal below is still required", got)
	}
	for _, mode := range []string{"keep", "replace"} {
		out := runClaim(t, home, xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "data", "MODE", mode), xferDstClaimScript)
		if !strings.Contains(out, "ERR a file in the folder has another name outside it") {
			t.Errorf("claim (%s): %s", mode, out)
		}
	}
	// The same file linked a second time inside the folder still has a
	// name outside; moving the outside name in makes the folder whole.
	os.Link(outside, filepath.Join(dst, "again.txt"))
	if out := runClaim(t, home, xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "data", "MODE", "keep"), xferDstClaimScript); !strings.Contains(out, "ERR a file in the folder has another name outside it") {
		t.Errorf("claim with two inside names of three: %s", out)
	}
	os.Rename(outside, filepath.Join(dst, "moved-in.txt"))
	if out := runClaim(t, home, xferVars("TOKEN", "0123456789abcdef0123456789abcdef", "DST", "data", "MODE", "keep"), xferDstClaimScript); !strings.HasPrefix(out, "DIR ") {
		t.Errorf("claim with all names inside: %s", out)
	}
}

// TestXferScanStopsAtErrors: the status script copies the job's errors
// file after "--errors"; a line there that starts with "ERR " is rsync's
// stderr (the destination's transport can write it), not a refusal, and
// the recorded rc still finishes the job. A refusal before the marker
// still is one.
func TestXferScanStopsAtErrors(t *testing.T) {
	needTools(t, "flock")
	home := t.TempDir()
	tok := "0123456789abcdef0123456789abcdef"
	j := filepath.Join(home, xferJobDir, tok)
	os.MkdirAll(filepath.Join(j, "started"), 0o700)
	os.WriteFile(filepath.Join(j, "pid"), []byte("2147483646\n"), 0o600) // no such process
	os.WriteFile(filepath.Join(j, "rc"), []byte("0\n"), 0o600)
	os.WriteFile(filepath.Join(j, "errors.count"), []byte("1\n"), 0o600)
	os.WriteFile(filepath.Join(j, "errors"), []byte("ERR forged by destination transport\n"), 0o600)
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", tok) + xferPrelude + xferStatusScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("status script: %v\n%s", err, out)
	}
	lines, err := xferScan(out, nil, nil)
	if err != nil {
		t.Fatalf("a copied ERR line became a refusal: %v\n%s", err, out)
	}
	l := parseXferStatus(strings.Join(lines, "\n"))
	if l.rc != "0" || l.errors != "ERR forged by destination transport" || xferDecide(xferRunning, l, false) != xferFinished {
		t.Errorf("status: %+v -> %s", l, xferDecide(xferRunning, l, false))
	}
	// The script's own refusal, which comes before any marker.
	cmd = exec.Command("sh")
	cmd.Stdin = strings.NewReader(xferVars("TOKEN", "nothex") + xferPrelude + xferStatusScript)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, _ = cmd.Output()
	var ref *xferRefusal
	if _, err := xferScan(out, nil, nil); !errors.As(err, &ref) {
		t.Errorf("a bad token must refuse: %v\n%s", err, out)
	}
	// ERR after the marker in a hand-built answer, and the marker alone.
	if _, err := xferScan([]byte("rc=1\n--errors\nERR x\n"), nil, nil); err != nil {
		t.Errorf("got %v", err)
	}
	if _, err := xferScan([]byte("ERR real\n--errors\nERR x\n"), nil, nil); !errors.As(err, &ref) || ref.msg != "real" {
		t.Errorf("got %v", err)
	}
	// Through xferRun itself: a client with no transport answers the
	// error, not a refusal.
	if _, err := xferRun(context.Background(), &sshx.Client{}, xferVars("TOKEN", tok), xferStatusScript); err == nil || errors.As(err, &ref) {
		t.Errorf("no transport: %v", err)
	}
}

func mtimeOf(t *testing.T, p string) time.Time {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime()
}

// Mode keep into an existing directory: a file already there is kept
// whatever its content, missing files arrive, destination-only files
// stay, and the kept count is reported.
func TestXferRunnerKeep(t *testing.T) {
	j := startLocalJobTo(t, xferModeKeep, "data", false, func(home string) {
		os.MkdirAll(filepath.Join(home, "data"), 0o700)
		os.WriteFile(filepath.Join(home, "data", `it's "q".txt`), []byte("OLD"), 0o600)
		os.WriteFile(filepath.Join(home, "data", "extra.txt"), []byte("mine"), 0o600)
	})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || l.kept != 1 || l.conflicts != 0 || l.skipped != 1 {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, false); !strings.Contains(res, "; 1 existing files kept") {
		t.Errorf("result %q", res)
	}
	for name, want := range map[string]string{`it's "q".txt`: "OLD", "extra.txt": "mine"} {
		if got := readFile(t, filepath.Join(j.dst, name)); got != want {
			t.Errorf("%s = %q", name, got)
		}
	}
	if fi, err := os.Stat(filepath.Join(j.dst, "sub", "big")); err != nil || fi.Size() != 3<<20 {
		t.Errorf("missing file not copied: %v", err)
	}
	if !j.keyGone(t) {
		t.Error("key left")
	}
}

// Mode keep where everything exists already: nothing is written and the
// directory's own timestamp is left alone (-O), not set to the source's;
// a file meeting a directory of its name, or the reverse, is a conflict
// counted apart from kept files. Both are left as they are; a source
// directory meeting a file still has its contents fail, so the run ends
// partial (rsync 23), which the result says along with the counts.
func TestXferRunnerKeepConflictsAndTimes(t *testing.T) {
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	j := startLocalJobTo(t, xferModeKeep, "data", false, func(home string) {
		os.MkdirAll(filepath.Join(home, "data", `it's "q".txt`), 0o700) // a directory where the source has a file
		os.WriteFile(filepath.Join(home, "data", "sub"), []byte("a file where the source has a directory"), 0o600)
		os.Chtimes(filepath.Join(home, "data"), old, old)
	})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "23" || l.kept != 0 || l.conflicts != 2 {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, false); !strings.HasPrefix(res, "partial: some files could not be transferred; ") || !strings.Contains(res, "; 2 name conflicts (a file against a folder) skipped — ") {
		t.Errorf("result %q", res)
	}
	if fi, _ := os.Stat(filepath.Join(j.dst, `it's "q".txt`)); fi == nil || !fi.IsDir() {
		t.Error("directory replaced by the source's file")
	}
	if got := readFile(t, filepath.Join(j.dst, "sub")); got != "a file where the source has a directory" {
		t.Errorf("file replaced by the source's directory: %q", got)
	}
	if got := mtimeOf(t, j.dst); !got.Equal(old) {
		t.Errorf("directory mtime changed to %v", got)
	}
}

// Mode replace: a file that differs is replaced, one that matches in
// size and time is left alone, destination-only files stay, a file gives
// way to the source's directory of that name and an empty directory to
// the source's file. (A hard-linked destination file no longer reaches
// the runner: the claim refuses the folder.)
func TestXferRunnerReplace(t *testing.T) {
	j := startLocalJobTo(t, xferModeReplace, "data", false, func(home string) {
		os.MkdirAll(filepath.Join(home, "src dir"), 0o700)
		os.WriteFile(filepath.Join(home, "src dir", "shared"), []byte("NEW SHARED"), 0o600)
		os.MkdirAll(filepath.Join(home, "data", `it's "q".txt`), 0o700) // empty directory vs source file
		os.WriteFile(filepath.Join(home, "data", "sub"), []byte("file vs source directory"), 0o600)
		os.WriteFile(filepath.Join(home, "data", "extra.txt"), []byte("mine"), 0o600)
		os.WriteFile(filepath.Join(home, "data", "link"), []byte("a file where the source has a symlink"), 0o600)
		os.WriteFile(filepath.Join(home, "data", "shared"), []byte("OLD SHARED"), 0o600)
		old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC) // same size as the source's: the time must differ
		os.Chtimes(filepath.Join(home, "data", "shared"), old, old)
	})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || l.kept != 0 || l.conflicts != 0 || l.skipped != 1 {
		t.Fatalf("status: %+v", l)
	}
	for name, want := range map[string]string{`it's "q".txt`: "hello", "extra.txt": "mine", "shared": "NEW SHARED", "link": "a file where the source has a symlink"} {
		if got := readFile(t, filepath.Join(j.dst, name)); got != want {
			t.Errorf("%s = %q", name, got)
		}
	}
	if fi, err := os.Stat(filepath.Join(j.dst, "sub", "big")); err != nil || fi.Size() != 3<<20 {
		t.Errorf("sub did not become the source's directory: %v", err)
	}
}

// Mode replace, a non-empty directory where the source has a file: that
// item fails (rsync 23, partial), the rest of the copy arrives, and
// nothing of the directory is removed.
func TestXferRunnerReplaceNonEmptyConflict(t *testing.T) {
	j := startLocalJobTo(t, xferModeReplace, "data", false, func(home string) {
		os.MkdirAll(filepath.Join(home, "data", `it's "q".txt`, "inner"), 0o700)
		os.WriteFile(filepath.Join(home, "data", `it's "q".txt`, "inner", "keepme"), []byte("k"), 0o600)
	})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "23" {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, false); !strings.HasPrefix(res, "partial: some files could not be transferred") {
		t.Errorf("result %q", res)
	}
	if got := readFile(t, filepath.Join(j.dst, `it's "q".txt`, "inner", "keepme")); got != "k" {
		t.Errorf("non-empty directory touched: %q", got)
	}
	if fi, err := os.Stat(filepath.Join(j.dst, "sub", "big")); err != nil || fi.Size() != 3<<20 {
		t.Errorf("the rest did not arrive: %v", err)
	}
}

// A move: the copy runs as ever, then the source's files go and the
// folders they leave empty; the symlink, never copied, stays with its
// folder, and the result counts it. The copy's key is gone like any job's.
func TestXferRunnerMove(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", move: true})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || l.stage != "remove" || l.move != "left 1" || l.skipped != 1 || l.removeErr != "" {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, true); !strings.HasPrefix(res, "moved: copied; 1 entries left in the source folder (symlinks and special files, which are never copied; ") || !strings.Contains(res, "; 3.0 MiB in 2 files; 1 symlinks or special files skipped") {
		t.Errorf("result %q", res)
	}
	if readFile(t, filepath.Join(j.dst, `it's "q".txt`)) != "hello" {
		t.Error("file not copied")
	}
	if fi, err := os.Stat(filepath.Join(j.dst, "sub", "big")); err != nil || fi.Size() != 3<<20 {
		t.Errorf("big file not copied: %v", err)
	}
	for _, p := range []string{`it's "q".txt`, "sub/big", "sub"} {
		if _, err := os.Lstat(filepath.Join(j.src, p)); !os.IsNotExist(err) {
			t.Errorf("%s left in the source", p)
		}
	}
	if target, err := os.Readlink(filepath.Join(j.src, "link")); err != nil || target != "/etc/passwd" {
		t.Errorf("the symlink should stay untouched: %q %v", target, err)
	}
	if !j.keyGone(t) {
		t.Error("key left")
	}
}

// A source of regular files only is removed entirely.
func TestXferRunnerMoveAll(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", move: true, noLink: true})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || l.move != "moved" {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, true); res != "moved: copied and the source folder removed; 3.0 MiB in 2 files" {
		t.Errorf("result %q", res)
	}
	if _, err := os.Lstat(j.src); !os.IsNotExist(err) {
		t.Error("source folder left")
	}
	if readFile(t, filepath.Join(j.dst, `it's "q".txt`)) != "hello" {
		t.Error("file not copied")
	}
}

// A move whose copy did not end clean (here mode replace against a
// non-empty directory, rsync 23) removes nothing and says so.
func TestXferRunnerMovePartialKeepsSource(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeReplace, dst: "data", move: true, prepare: func(home string) {
		os.MkdirAll(filepath.Join(home, "data", `it's "q".txt`, "inner"), 0o700)
		os.WriteFile(filepath.Join(home, "data", `it's "q".txt`, "inner", "keepme"), []byte("k"), 0o600)
	}})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "23" || l.move != "" || l.stage != "" {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, true); !strings.HasPrefix(res, "partial: some files could not be transferred; ") || !strings.Contains(res, "; the source was left in place — ") {
		t.Errorf("result %q", res)
	}
	for _, p := range []string{`it's "q".txt`, "sub/big", "link"} {
		if _, err := os.Lstat(filepath.Join(j.src, p)); err != nil {
			t.Errorf("%s gone from the source: %v", p, err)
		}
	}
}

// The removal step alone, against a prepared tree: files not modified
// since the copy started go, with the folders that leaves empty; a file
// changed since, a symlink and the folder holding either stay and are
// counted; the source folder itself goes only when nothing is left.
func TestXferRemoveSnippet(t *testing.T) {
	needTools(t, "find")
	home := t.TempDir()
	j := filepath.Join(home, "job")
	src := filepath.Join(home, "src")
	os.MkdirAll(j, 0o700)
	os.MkdirAll(filepath.Join(src, "sub", "deeper"), 0o700)
	os.MkdirAll(filepath.Join(src, "later"), 0o700)
	os.MkdirAll(filepath.Join(src, "empty"), 0o700)
	old := time.Now().Add(-time.Hour)
	for _, p := range []string{"a.txt", "sub/b", "sub/deeper/c"} {
		os.WriteFile(filepath.Join(src, p), []byte("x"), 0o600)
		os.Chtimes(filepath.Join(src, p), old, old)
	}
	os.WriteFile(filepath.Join(j, "started_at"), []byte("1\n"), 0o600)
	os.WriteFile(filepath.Join(src, "later", "n"), []byte("written during the copy"), 0o600)
	future := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(src, "later", "n"), future, future)
	os.Symlink("/etc/passwd", filepath.Join(src, "link"))
	run := func() string {
		cmd := exec.Command("sh")
		cmd.Stdin = strings.NewReader(xferVars("SRC", src, "J", j) + "set -u\n" + xferRemoveSnippet)
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, b)
		}
		return strings.TrimSpace(readFile(t, filepath.Join(j, "move")))
	}
	if got := run(); got != "left 3" {
		t.Fatalf("move = %q", got)
	}
	for _, p := range []string{"a.txt", "sub", "empty"} {
		if _, err := os.Lstat(filepath.Join(src, p)); !os.IsNotExist(err) {
			t.Errorf("%s not removed", p)
		}
	}
	if readFile(t, filepath.Join(src, "later", "n")) != "written during the copy" {
		t.Error("a file modified after the copy started was removed")
	}
	if _, err := os.Lstat(filepath.Join(src, "link")); err != nil {
		t.Error("symlink removed")
	}
	if s := readFile(t, filepath.Join(j, "remove_err")); s != "" {
		t.Errorf("remove_err %q", s)
	}
	// Run again once what was left is gone by hand: the folder goes too.
	os.Remove(filepath.Join(src, "link"))
	os.RemoveAll(filepath.Join(src, "later"))
	if got := run(); got != "moved" {
		t.Errorf("move = %q", got)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Error("source folder left")
	}
}

func TestXferRsyncOpts(t *testing.T) {
	for mode, want := range map[string]string{xferModeNew: "--info=progress2", "": "--info=progress2", xferModeKeep: "-O --ignore-existing --info=progress2,skip2", xferModeReplace: "-O --info=progress2"} {
		if got := xferRsyncOpts(mode); got != want {
			t.Errorf("%q: %q", mode, got)
		}
	}
	v, err := xferLaunchVars(strings.Repeat("a", 32), "/home/u/src", xferDest{User: "u", Host: "h", Port: 22, HostKey: "ssh-ed25519 AAAAC3"}, xferModeKeep, false, 1)
	if err != nil || !strings.Contains(v, "ROPTS="+strings.ReplaceAll(shellQuote("-O --ignore-existing --info=progress2,skip2"), "'", `'\''`)) || !strings.Contains(v, "MOVE='\\''0'\\''") {
		t.Errorf("launch vars: %v %s", err, v)
	}
	if v, err = xferLaunchVars(strings.Repeat("a", 32), "/home/u/src", xferDest{User: "u", Host: "h", Port: 22, HostKey: "ssh-ed25519 AAAAC3"}, xferModeNew, true, 1); err != nil || !strings.Contains(v, "MOVE='\\''1'\\''") {
		t.Errorf("launch vars (move): %v %s", err, v)
	}
}

// fillTree adds 20 files over nested folders to a source, names a copy
// must carry byte for byte among them, and an empty folder.
func fillTree(src string) {
	for i := 0; i < 20; i++ {
		d := filepath.Join(src, fmt.Sprintf("d%d", i%3), fmt.Sprintf("sub %d", i%4))
		os.MkdirAll(d, 0o700)
		os.WriteFile(filepath.Join(d, fmt.Sprintf("f%d", i)), bytes.Repeat([]byte{byte('a' + i)}, 1000*(i+1)), 0o600)
	}
	for _, n := range []string{"-dash", "new\nline", "sp ace", "tab\there"} {
		os.WriteFile(filepath.Join(src, n), []byte(n), 0o600)
	}
	os.MkdirAll(filepath.Join(src, "empty", "inner"), 0o700)
}

// sameTree reports the first regular file or folder of src that dst does
// not hold with the same content; symlinks are not expected in dst.
func sameTree(t *testing.T, src, dst string) {
	t.Helper()
	filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(src, p)
		q := filepath.Join(dst, rel)
		switch {
		case d.Type()&os.ModeSymlink != 0:
			if _, err := os.Lstat(q); !os.IsNotExist(err) {
				t.Errorf("symlink %q copied", rel)
			}
		case d.IsDir():
			if fi, err := os.Stat(q); err != nil || !fi.IsDir() {
				t.Errorf("folder %q missing: %v", rel, err)
			}
		default:
			if got, want := readFileOr(q), readFileOr(p); got != want {
				t.Errorf("file %q: %d bytes, want %d", rel, len(got), len(want))
			}
		}
		return nil
	})
}

// TestXferRunnerStreams: four rsyncs copy one tree between them, folders
// (empty ones too) and names of every shape included; the job's counts,
// plan and progress add up over the streams, and the lists go at the end.
func TestXferRunnerStreams(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", streams: 4, fill: fillTree})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || l.skipped != 1 || len(l.plan) != 4 || len(l.sprogress) != 4 {
		t.Fatalf("status: %+v", l)
	}
	var planned int64
	for _, n := range l.plan {
		planned += n
	}
	if planned != 3<<20+5+210000+5+8+6+8 {
		t.Errorf("plan %v adds up to %d", l.plan, planned)
	}
	p := xferProgress(l)
	if p == nil || p.Files != 26 || p.Pct != 100 {
		t.Fatalf("progress %+v from %v", p, l.sprogress)
	}
	if res := xferResult(xferFinished, l, false); !strings.HasPrefix(res, "copied 3.2 MiB in 26 files; 1 symlinks or special files skipped") {
		t.Errorf("result %q", res)
	}
	sameTree(t, j.src, j.dst)
	if ak := readFile(t, filepath.Join(j.home, ".ssh", "authorized_keys")); !strings.Contains(ak, xferRrsyncOpts+" "+xferRrsyncNoLock+" '") {
		t.Errorf("key line without %s: %s", xferRrsyncNoLock, ak)
	}
	jd := filepath.Join(j.home, xferJobDir, j.tok)
	for _, f := range []string{"listing", "list.0", "list.3", "s.0/out"} {
		if _, err := os.Stat(filepath.Join(jd, f)); !os.IsNotExist(err) {
			t.Errorf("%s left in the job directory", f)
		}
	}
	if !j.keyGone(t) {
		t.Error("key left")
	}
}

// One stream per non-empty list only: a source of one file uses one
// login however many streams were asked for, and an empty one none.
func TestXferRunnerStreamsFewFiles(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", streams: 8, noLink: true, slow: false, fill: func(src string) {
		os.RemoveAll(filepath.Join(src, "sub"))
	}})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || len(l.sprogress) != 1 || readFile(t, filepath.Join(j.dst, `it's "q".txt`)) != "hello" {
		t.Fatalf("one file: %+v", l)
	}
	j = startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", streams: 4, noLink: true, fill: func(src string) {
		os.RemoveAll(filepath.Join(src, "sub"))
		os.Remove(filepath.Join(src, `it's "q".txt`))
	}})
	l = j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || len(l.sprogress) != 0 || readFileOr(filepath.Join(j.bin, "ssh.pid")) != "" {
		t.Fatalf("empty source: %+v", l)
	}
	if res := xferResult(xferFinished, l, false); res != "copied" {
		t.Errorf("result %q", res)
	}
}

// Cancel stops every stream: the trap records "cancelled" and no
// transport process of any stream outlives it.
func TestXferRunnerStreamsCancel(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", streams: 3, slow: true, fill: fillTree})
	var pids []string
	for i := 0; i < 100 && len(pids) < 3; i++ {
		pids = strings.Fields(readFileOr(filepath.Join(j.bin, "ssh.pid")))
		time.Sleep(50 * time.Millisecond)
	}
	if len(pids) != 3 {
		t.Fatalf("%d transports connected, want 3", len(pids))
	}
	if out := runJobScript(t, j.home, xferVars("TOKEN", j.tok), xferCancelScript); !strings.Contains(out, "SIGNALLED") {
		t.Fatalf("cancel: %s", out)
	}
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" && !l.alive })
	if l.rc != "cancelled" {
		t.Fatalf("after cancel: %+v", l)
	}
	for _, pid := range pids {
		for i := 0; i < 40 && !procGone(pid); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		if !procGone(pid) {
			t.Errorf("transport %s survived the cancel", pid)
		}
	}
	if !j.keyGone(t) {
		t.Error("key left after cancel")
	}
}

// Mode keep across streams: a file already there is kept and counted
// once, whichever stream met it.
func TestXferRunnerStreamsKeep(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeKeep, dst: "data", streams: 2, prepare: func(home string) {
		os.MkdirAll(filepath.Join(home, "data", "d1", "sub 1"), 0o700)
		os.WriteFile(filepath.Join(home, "data", `it's "q".txt`), []byte("OLD"), 0o600)
		os.WriteFile(filepath.Join(home, "data", "d1", "sub 1", "f1"), []byte("OLD"), 0o600)
	}, fill: fillTree})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || l.kept != 2 || l.skipped != 1 {
		t.Fatalf("status: %+v", l)
	}
	if got := readFile(t, filepath.Join(j.dst, `it's "q".txt`)) + readFile(t, filepath.Join(j.dst, "d1", "sub 1", "f1")); got != "OLDOLD" {
		t.Errorf("kept files changed: %q", got)
	}
	if got := readFile(t, filepath.Join(j.dst, "d2", "sub 3", "f11")); len(got) != 12000 {
		t.Errorf("missing file not copied: %d bytes", len(got))
	}
}

// A read-only folder of the source arrives writable by its owner when
// streams copy it: several streams write into it, and the first to end
// must not make it final while another still writes (Codex on PR 195).
// Its files arrive, whichever stream carried them.
func TestXferRunnerStreamsReadOnlyFolder(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", streams: 4, noLink: true, fill: func(src string) {
		ro := filepath.Join(src, "ro")
		os.Mkdir(ro, 0o700)
		for i := 0; i < 8; i++ {
			os.WriteFile(filepath.Join(ro, fmt.Sprintf("f%d", i)), bytes.Repeat([]byte("r"), 1000*(i+1)), 0o600)
		}
		os.Chmod(ro, 0o555)
	}})
	t.Cleanup(func() {
		os.Chmod(filepath.Join(j.src, "ro"), 0o700)
		os.Chmod(filepath.Join(j.dst, "ro"), 0o700)
	})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" {
		t.Fatalf("status: %+v", l)
	}
	fi, err := os.Stat(filepath.Join(j.dst, "ro"))
	if err != nil || fi.Mode().Perm()&0o200 == 0 {
		t.Fatalf("read-only folder not left writable by its owner: %v %v", fi.Mode(), err)
	}
	for i := 0; i < 8; i++ {
		if got := readFileOr(filepath.Join(j.dst, "ro", fmt.Sprintf("f%d", i))); len(got) != 1000*(i+1) {
			t.Errorf("ro/f%d: %d bytes", i, len(got))
		}
	}
}

// A move in streams removes the source only after every stream exited 0.
func TestXferRunnerStreamsMove(t *testing.T) {
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", streams: 3, move: true, noLink: true, fill: fillTree})
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" })
	if l.rc != "0" || l.move != "moved" {
		t.Fatalf("status: %+v", l)
	}
	if _, err := os.Lstat(j.src); !os.IsNotExist(err) {
		t.Error("source folder left")
	}
	if got := readFile(t, filepath.Join(j.dst, "d0", "sub 0", "f0")); len(got) != 1000 {
		t.Errorf("file not copied: %d bytes", len(got))
	}
}

// A source that cannot be listed whole is not copied in part: the job
// ends with the listing's error, no stream connects, and a move removes
// nothing.
func TestXferRunnerStreamsListingFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads an unreadable folder")
	}
	j := startLocalJobOpts(t, localOpts{mode: xferModeNew, dst: "copy", streams: 2, move: true, fill: func(src string) {
		os.Mkdir(filepath.Join(src, "locked"), 0o700)
		os.WriteFile(filepath.Join(src, "locked", "x"), []byte("x"), 0o600)
		os.Chmod(filepath.Join(src, "locked"), 0)
	}})
	t.Cleanup(func() { os.Chmod(filepath.Join(j.src, "locked"), 0o700) })
	l := j.waitStatus(t, func(l xferLive) bool { return l.rc != "" && !l.alive })
	if l.rc != "error: could not list the whole source folder" || !strings.Contains(l.errors, "Permission denied") || l.stage != "" {
		t.Fatalf("status: %+v", l)
	}
	if res := xferResult(xferFinished, l, true); !strings.HasPrefix(res, "failed on the source before or without copying: could not list the whole source folder; the source was left in place — find: ") {
		t.Errorf("result %q", res)
	}
	if pid := readFileOr(filepath.Join(j.bin, "ssh.pid")); pid != "" {
		t.Errorf("a stream connected (ssh stand-in pid %s)", pid)
	}
	if readFile(t, filepath.Join(j.src, `it's "q".txt`)) != "hello" {
		t.Error("source touched")
	}
}
