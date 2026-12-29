package git

import (
	"context"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/testrepo"
)

func hub(t *testing.T) (h *testrepo.Hub, base, head string) {
	h = testrepo.NewHub(t)
	h.Write("a", "1\n")
	h.Commit("one")
	h.Clone()
	head = h.Topic("topic", map[string]string{"b": "2\n"})
	h.Write("a", "3\n")
	return h, h.Commit("later"), head
}

// A fetch adds objects and changes nothing else, whatever the settings say.
func TestFetchAddsOnlyObjects(t *testing.T) {
	h, base, head := hub(t)
	h.Git("tag", "newtag")
	m := h.Mine
	m.Git("update-ref", "refs/remotes/origin/gone", "HEAD")
	m.Git("tag", "mine")
	for _, kv := range []string{"fetch.prune=true", "fetch.pruneTags=true", "remote.origin.tagOpt=--tags", "fetch.writeCommitGraph=true",
		"gc.auto=1", "maintenance.auto=true", "remote.origin.followRemoteHEAD=always", "submodule.recurse=true", "fetch.output=full"} {
		k, v, _ := strings.Cut(kv, "=")
		m.Git("config", k, v)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	m.Write(".git/hooks/reference-transaction", "#!/bin/sh\necho x >> '"+ran+"'\n")
	os.Chmod(filepath.Join(m.Dir, ".git/hooks/reference-transaction"), 0o755)
	r := open(t, m.Dir)
	if r.Has(base, head) {
		t.Fatal("already there")
	}
	before := snapshot(t, m.Dir)
	if err := r.Fetch(context.Background(), "origin", base, head); err != nil {
		t.Fatal(err)
	}
	objects := filepath.Join(m.Dir, ".git", "objects")
	after := snapshot(t, m.Dir)
	for p, s := range after {
		if before[p] != s && !strings.HasPrefix(p, objects) {
			t.Errorf("%s changed", p)
		}
		delete(before, p)
	}
	for p := range before {
		t.Errorf("%s is gone", p)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a hook ran")
	}
	if !r.Has(base, head) {
		t.Error("not there")
	}
	if got := list(compared(t, r, base+"..."+head).Files); len(got) != 1 || !strings.Contains(got[0], "A b") {
		t.Error(got)
	}
}

func TestFetchFails(t *testing.T) {
	h, base, head := hub(t)
	r := open(t, h.Mine.Dir)
	ctx := context.Background()
	fails := func(want, remote string, ids ...string) {
		t.Helper()
		err := r.Fetch(ctx, remote, ids...)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%v, not %q", err, want)
		}
	}
	fails("not our ref", "origin", strings.Repeat("1", 40))
	h.Mine.Git("remote", "add", "far", "ssh://git@nowhere/acme/app")
	ssh := func(body string) {
		h.Mine.Write("ssh", "#!/bin/sh\n"+body)
		os.Chmod(filepath.Join(h.Mine.Dir, "ssh"), 0o755)
		h.Mine.Git("config", "core.sshCommand", "'"+filepath.Join(h.Mine.Dir, "ssh")+"'")
	}
	ssh("echo 'git@nowhere: Permission denied (publickey).' >&2; exit 255\n")
	fails("Permission denied", "far", base, head)
	// ssh asks for a password through the terminal, and must not find one.
	ssh("if (: < /dev/tty) 2>/dev/null; then echo 'fatal: found a terminal' >&2; else echo 'fatal: found none' >&2; fi; exit 255\n")
	fails("found none", "far", base, head)
	// The reason comes after more output than inloop keeps.
	ssh("i=0; while [ $i -lt 1500 ]; do echo \"line $i\" >&2; i=$((i+1)); done; echo 'fatal: the reason' >&2; exit 255\n")
	fails("the reason", "far", base, head)
	defer func(d time.Duration) { stall = d }(stall)
	stall = 300 * time.Millisecond
	ssh("exec sleep 100\n")
	start := time.Now()
	fails("has not answered for 300ms", "far", base, head)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
}

// A program that ssh leaves behind does not make a fetch fail.
func TestFetchLeavesProgram(t *testing.T) {
	h, base, head := hub(t)
	h.Mine.Write("ssh", "#!/bin/sh\nsleep 6 </dev/null >/dev/null &\nexec git upload-pack '"+h.Dir+"'\n")
	os.Chmod(filepath.Join(h.Mine.Dir, "ssh"), 0o755)
	h.Mine.Git("config", "core.sshCommand", "'"+filepath.Join(h.Mine.Dir, "ssh")+"'")
	h.Mine.Git("remote", "add", "far", "ssh://git@nowhere/acme/app")
	r := open(t, h.Mine.Dir)
	if err := r.Fetch(context.Background(), "far", base, head); err != nil || !r.Has(base, head) {
		t.Error(err)
	}
}

// Stopping a fetch also stops what ssh has started.
func TestFetchStopsPrograms(t *testing.T) {
	h, base, head := hub(t)
	pid := filepath.Join(t.TempDir(), "pid")
	h.Mine.Write("ssh", "#!/bin/sh\nsleep 100 &\necho $! > '"+pid+".new'\nmv '"+pid+".new' '"+pid+"'\nwait\n")
	os.Chmod(filepath.Join(h.Mine.Dir, "ssh"), 0o755)
	h.Mine.Git("config", "core.sshCommand", "'"+filepath.Join(h.Mine.Dir, "ssh")+"'")
	h.Mine.Git("remote", "add", "far", "ssh://git@nowhere/acme/app")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error)
	go func() { done <- open(t, h.Mine.Dir).Fetch(ctx, "far", base, head) }()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("never: %s", what)
			}
		}
	}
	n := 0
	wait("started", func() bool {
		b, _ := os.ReadFile(pid)
		n, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return n > 0
	})
	cancel()
	if err := <-done; err == nil {
		t.Error("no error")
	}
	defer syscall.Kill(n, syscall.SIGKILL)
	wait("stopped", func() bool { return syscall.Kill(n, 0) != nil })
}

// A clone that lacks files must not fetch without being asked, and must get
// all the files of a pull request.
func TestFetchPartialClone(t *testing.T) {
	h, _, _ := hub(t)
	h.Git("config", "uploadpack.allowFilter", "true")
	h.Git("config", "uploadpack.allowAnySHA1InWant", "true")
	d := filepath.Join(t.TempDir(), "p")
	h.Git("clone", "-q", "--filter=blob:none", "file://"+h.Dir, d)
	head := h.Topic("new", map[string]string{"n": "new\n"})
	r := open(t, d)
	if r.Has(head) {
		t.Error("Has used the network")
	}
	if err := r.Fetch(context.Background(), "origin", head); err != nil {
		t.Fatal(err)
	}
	c := r.command("cat-file", "-e", head+":n")
	c.Env = append(c.Env, "GIT_NO_LAZY_FETCH=1")
	if c.Run() != nil {
		t.Error("a file is missing")
	}

	// git fetches an older file by itself, without the user's terminal.
	log := filepath.Join(t.TempDir(), "group")
	ssh := filepath.Join(t.TempDir(), "ssh")
	os.WriteFile(ssh, []byte("#!/bin/sh\nps -o pgid= -p $$ > '"+log+"'\nexec git upload-pack '"+h.Dir+"'\n"), 0o755)
	h.Git("-C", d, "config", "core.sshCommand", "'"+ssh+"'")
	h.Git("-C", d, "remote", "set-url", "origin", "ssh://git@nowhere/acme/app")
	if out, err := r.git("cat-file", "-p", h.Git("rev-parse", "HEAD~1:a")); err != nil || string(out) != "1\n" {
		t.Fatalf("%q %v", out, err)
	}
	b, _ := os.ReadFile(log)
	if n, _ := strconv.Atoi(strings.TrimSpace(string(b))); n == 0 || n == syscall.Getpgrp() {
		t.Errorf("ssh ran in group %q, and inloop in %d", b, syscall.Getpgrp())
	}
}

// What a stopped fetch leaves behind must not look complete.
func TestFetchStopped(t *testing.T) {
	h, base, _ := hub(t)
	big := make([]byte, 12<<20)
	rand.New(rand.NewSource(1)).Read(big)
	head := h.Topic("large", map[string]string{"z": string(big), "c": "x\n"})
	r := open(t, h.Mine.Dir)
	stopped := 0
	for ms := 5; ms < 2000 && !r.Has(head); ms = ms*5/4 + 1 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(ms)*time.Millisecond)
		if r.Fetch(ctx, "origin", base, head) != nil {
			stopped++
		}
		cancel()
		if r.Has(head) {
			if s, err := h.Mine.Try("rev-list", "--objects", "--quiet", head); err != nil {
				t.Fatalf("after %d ms: %s", ms, s)
			}
		}
	}
	if stopped == 0 {
		t.Error("no fetch was stopped")
	}
	if err := r.Fetch(context.Background(), "origin", base, head); err != nil {
		t.Fatal(err)
	}
	h.Mine.Git("rev-list", "--objects", "--quiet", head)
}

func TestShallow(t *testing.T) {
	h, base, head := hub(t)
	r := open(t, h.Mine.Dir)
	if r.Shallow() {
		t.Error("shallow")
	}
	d := filepath.Join(t.TempDir(), "s")
	h.Git("clone", "-q", "--depth", "1", "file://"+h.Dir, d)
	r = open(t, d)
	if !r.Shallow() {
		t.Error("not shallow")
	}
	if err := r.Fetch(context.Background(), "origin", base, head); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Resolve(Question{Dir: d, Revisions: []string{base + "..." + head}}); err == nil || !strings.Contains(err.Error(), "no common ancestor") {
		t.Error(err)
	}
}

func TestRemoteFor(t *testing.T) {
	const want = "github.com/acme/app"
	// GitHub Enterprise has another host, perhaps with a port.
	for _, x := range [][3]string{
		{"ghe.example.com/acme/app", "a=https://github.com/acme/app b=https://ghe.example.com/acme/app.git", "b"},
		{"ghe.example.com/acme/app", "a=git@github.com:acme/app b=git@ghe.example.com:acme/app", "b"},
		{"ghe.example.com:8443/acme/app", "a=https://github.com/acme/app b=https://ghe.example.com:8443/acme/app", "b"},
		{"ghe.example.com/acme/app", "a=https://github.com/acme/app", ""},
	} {
		g := testrepo.New(t)
		for _, w := range strings.Fields(x[1]) {
			n, u, _ := strings.Cut(w, "=")
			g.Git("remote", "add", n, u)
		}
		if got, err := open(t, g.Dir).RemoteFor(x[0], func(p string) string { return p }); got != x[2] || (err == nil) != (got != "") {
			t.Errorf("%s in %s: %q %v", x[0], x[1], got, err)
		}
	}
	g := testrepo.New(t) // git fetches only from the first address
	g.Git("remote", "add", "a", "https://gitlab.com/acme/app")
	g.Git("remote", "set-url", "--add", "a", "https://github.com/acme/app")
	g.Git("remote", "add", "b", "https://github.com/acme/app")
	if got, err := open(t, g.Dir).RemoteFor(want, func(p string) string { return p }); got != "b" {
		t.Error(got, err)
	}
	for _, x := range []struct {
		remotes, name string
		asked         string
	}{
		{"origin=https://github.com/acme/app.git", "origin", ""},
		{"origin=https://user@github.com/Acme/App/", "origin", ""},
		{"origin=git@github.com:acme/app.git", "origin", ""},
		{"origin=ssh://git@github.com:22/acme/app", "origin", ""},
		{"origin=work:acme/app.git", "origin", ""},
		{"a=work:acme/app b=git@github.com:acme/app", "b", ""},
		{"origin=git@github.com:me/app upstream=git@github.com:acme/app", "upstream", ""},
		{"origin=short:app", "origin", ""},                                    // git's own abbreviation
		{"origin=git@github.com:old/app.git", "origin", "github.com/old/app"}, // renamed
		{"fork=git@github.com:me/app origin=work:old/app", "origin", "github.com/me/app github.com/old/app"},
		{"origin=git@github.com:me/app", "", "github.com/me/app"},
		{"origin=https://gitlab.com/acme/app", "", ""},
		{"origin=/some/folder other=../x", "", ""},
		{"", "", ""},
	} {
		g := testrepo.New(t)
		g.Git("config", "url.https://github.com/acme/.insteadOf", "short:")
		for _, w := range strings.Fields(x.remotes) {
			n, u, _ := strings.Cut(w, "=")
			g.Git("remote", "add", n, u)
		}
		var asked []string
		got, err := open(t, g.Dir).RemoteFor(want, func(p string) string {
			asked = append(asked, p)
			if p == "github.com/old/app" {
				return want
			}
			return p
		})
		if got != x.name || (err == nil) != (x.name != "") || err != nil && !strings.Contains(err.Error(), want) || strings.Join(asked, " ") != x.asked {
			t.Errorf("%s: %q %v, asked %v", x.remotes, got, err, asked)
		}
	}
}

// git checks a large project without a word once it is here. Before that,
// silence means that the connection is dead.
func TestFetchSilence(t *testing.T) {
	h, base, head := hub(t)
	defer func(d time.Duration) { stall = d }(stall)
	stall = time.Second
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, x := range []struct{ last, err string }{
		{"Receiving objects: 100% (7/7), 485 bytes | 485.00 KiB/s, done.", ""},
		{"Receiving objects: 100% (7/7)", "has not answered"},
		{"remote: Compressing objects: 100% (4/4), done.        ", "has not answered"},
	} {
		s := "#!/bin/sh\ncase \"$*\" in *' fetch '*) echo '" + x.last + "' >&2; sleep 2;; esac\nexec '" + real + "' \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
		r := open(t, h.Mine.Dir)
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		err := r.Fetch(context.Background(), "origin", base, head)
		if (err == nil) != (x.err == "") || err != nil && !strings.Contains(err.Error(), x.err) {
			t.Errorf("%s: %v", x.last, err)
		}
	}
}

// By an address, only a remote on the same host is certain to be the project.
func TestRemoteOnSameHost(t *testing.T) {
	g := testrepo.New(t)
	r := open(t, g.Dir)
	for a, ok := range map[string]bool{
		"https://github.com/acme/app": true, "git@github.com:Acme/App.git": true, "ssh://git@github.com/acme/app": true,
		"git@gitlab.com:acme/app": false, "work:acme/app": false, "https://github.com/me/app": false,
	} {
		g.Try("remote", "remove", "up")
		g.Git("remote", "add", "up", a)
		if n, err := r.RemoteFor("github.com/acme/app", nil); (err == nil) != ok || ok && n != "up" {
			t.Errorf("%s: %q %v", a, n, err)
		}
	}
}
