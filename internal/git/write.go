package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Stage, Remove and Fetch are the only functions that change the user's
// repository. Only the package resolve may call the first two. Fetch adds
// objects, and touches no branch, tag, setting or file. In a hidden copy, which
// is inloop's own, it also makes references.

// Stage records the working file, and with it that its conflict is resolved.
func (r *Repo) Stage(path string) error {
	_, err := r.git("add", "--", literal(path))
	return err
}

// Remove deletes the working file and records the deletion.
func (r *Repo) Remove(path string) error {
	_, err := r.git("rm", "-q", "--", literal(path))
	return err
}

// CheckStaged compares the index with the working file. want is false if the
// file must be gone.
func (r *Repo) CheckStaged(path string, want bool) error {
	out, err := r.git("ls-files", "-s", "-z", "--full-name", "--", literal(path))
	if err != nil {
		return err
	}
	var id string
	n := 0
	for _, l := range strings.Split(string(out), "\x00") {
		head, name, ok := strings.Cut(l, "\t")
		p := strings.Fields(head)
		if !ok || name != path || len(p) != 3 {
			continue
		}
		if p[2] != "0" {
			return errors.New("git still records a conflict")
		}
		id = p[1]
		n++
	}
	if !want {
		if n > 0 {
			return errors.New("git still records the file")
		}
		return nil
	}
	if n != 1 {
		return errors.New("git does not record the file")
	}
	h, err := r.git("hash-object", "--path="+path, "--", r.Working(path))
	if err != nil {
		return err
	}
	if string(bytes.TrimSpace(h)) != id {
		return errors.New("the staged content differs from the file")
	}
	return nil
}

// Has tells whether commits are in the repository, without the network.
func (r *Repo) Has(ids ...string) bool {
	for _, id := range ids {
		c := r.command("cat-file", "-e", id+"^{commit}")
		c.Env = append(c.Env, "GIT_NO_LAZY_FETCH=1")
		if c.Run() != nil {
			return false
		}
	}
	return true
}

// stall is how long a fetch may go on without any sign of progress.
var stall = 30 * time.Second

// Fetch gets commits from a remote. Once they are here, git checks them without
// a word, which can take longer than stall in a large project.
func (r *Repo) Fetch(ctx context.Context, remote string, ids ...string) error {
	if r.Hidden() {
		return r.bring(ctx, ids)
	}
	return r.fetch(ctx, remote, nil, []string{"--no-filter", "--", remote}, ids)
}

// fetch runs git fetch with its last options and what they apply to. in is for
// its input, and makes git fetch exactly that and compare nothing.
func (r *Repo) fetch(ctx context.Context, remote string, in []byte, how, ids []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a := append(append([]string{}, safe...),
		"-c", "core.hooksPath=/dev/null", // one of them runs even if no branch changes
		"-c", "fetch.writeCommitGraph=false",
		"-c", "fetch.unpackLimit=1", // one pack: all of a commit arrives, or nothing
	)
	if in != nil {
		a = append(a, "-c", "fetch.negotiationAlgorithm=noop")
	}
	a = append(a, "fetch", "--progress", "--no-write-fetch-head", "--no-tags", "--no-prune", "--no-prune-tags",
		"--no-recurse-submodules", "--no-auto-maintenance")
	c := exec.CommandContext(ctx, "git", append(append(a, how...), ids...)...)
	if in != nil {
		c.Stdin = bytes.NewReader(in)
	}
	like := r.command()
	c.Dir, c.Env = like.Dir, like.Env
	// Without a terminal of its own, ssh cannot ask for a password on the screen.
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) } // ssh too
	c.WaitDelay = 2 * time.Second
	out, end := io.Pipe()
	c.Stderr = end
	var stalled atomic.Bool
	watch := time.AfterFunc(stall, func() {
		stalled.Store(true)
		cancel()
	})
	defer watch.Stop()
	said := make(chan []string)
	go func() {
		var ls []string
		b := bufio.NewReader(out)
		var l []byte
		here := false
		for {
			x, err := b.ReadByte()
			if err != nil || x == '\n' || x == '\r' {
				s := strings.TrimSpace(string(l))
				// The server's own lines begin with "remote:".
				here = here || strings.HasPrefix(s, "Receiving objects: 100%") && strings.HasSuffix(s, "done.")
				if here {
					watch.Stop()
				} else {
					watch.Reset(stall)
				}
				if s != "" {
					if len(ls) == 1000 { // the reason for a failure comes last
						ls = ls[1:]
					}
					ls = append(ls, s)
				}
				l = l[:0]
			} else if len(l) < 1000 {
				l = append(l, x)
			}
			if err != nil {
				said <- ls
				return
			}
		}
	}()
	err := c.Run()
	end.Close()
	ls := <-said
	switch {
	case err == nil, errors.Is(err, exec.ErrWaitDelay): // git succeeded, and ssh may still run
		return nil
	case stalled.Load():
		return fmt.Errorf("%s has not answered for %v", remote, stall)
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return errors.New(refusal(ls, err))
}

// refusal picks the line that explains a failed fetch. ssh gives its reason
// before git's general remark.
func refusal(ls []string, err error) string {
	for _, l := range ls {
		for _, s := range []string{"Permission denied", "Could not resolve host", "Host key verification failed", "Repository not found"} {
			if strings.Contains(l, s) {
				return l
			}
		}
	}
	for _, l := range ls {
		if m, ok := strings.CutPrefix(l, "fatal: "); ok {
			return m
		}
	}
	return "git fetch: " + err.Error()
}

// RemoteFor finds the remote of a project, such as "github.com/owner/name".
// If no remote has that name, current is asked for the present names, because
// GitHub still answers to the old name of a project that has moved. If current
// is nil, only a remote on the same host counts, and nothing uses the network.
func (r *Repo) RemoteFor(project string, current func(string) string) (string, error) {
	host, path, _ := strings.Cut(project, "/")
	type entry struct{ name, host, path string }
	var es []entry
	add := func(name, address string) {
		h, p, web := place(address)
		if p == "" || web && !strings.EqualFold(h, host) {
			return
		}
		es = append(es, entry{name, h, p})
	}
	// Both forms count: as written, and with git's own abbreviations replaced.
	out, _ := r.git("config", "--null", "--get-regexp", `^remote\..*\.url$`)
	seen := map[string]bool{} // git fetches only from the first address of a remote
	for _, l := range strings.Split(string(out), "\x00") {
		if k, v, ok := strings.Cut(l, "\n"); ok && !seen[k] {
			seen[k] = true
			add(strings.TrimSuffix(strings.TrimPrefix(k, "remote."), ".url"), v)
		}
	}
	out, _ = r.git("remote", "-v")
	for _, l := range strings.Split(string(out), "\n") {
		if name, v, ok := strings.Cut(l, "\t"); ok && strings.Contains(v, " (fetch)") {
			v, _, _ = strings.Cut(v, " (fetch)")
			add(name, v)
		}
	}
	other := ""
	for _, e := range es {
		if strings.EqualFold(e.path, path) {
			if strings.EqualFold(e.host, host) {
				return e.name, nil
			}
			if other == "" { // a name for the host that only ssh knows
				other = e.name
			}
		}
	}
	missing := fmt.Errorf("no remote leads to %s. Add one with git remote add", project)
	if current == nil {
		return "", missing
	}
	if other != "" {
		return other, nil
	}
	asked := map[string]bool{}
	for _, e := range es {
		p := host + "/" + e.path
		if !asked[p] && strings.EqualFold(current(p), project) {
			return e.name, nil
		}
		asked[p] = true
	}
	return "", missing
}

// place splits the address of a remote into its host and the project's path.
// web is true if the host is certain, and not perhaps a name in ssh's settings.
func place(address string) (host, path string, web bool) {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		host, path, web = u.Hostname(), u.Path, u.Scheme != "ssh"
		if web {
			host = u.Host
		}
	} else if h, p, ok := strings.Cut(address, ":"); ok && !strings.Contains(h, "/") {
		host, path = h[strings.LastIndexByte(h, '@')+1:], p
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if strings.Count(path, "/") != 1 {
		return "", "", false
	}
	return host, path, web
}

// Shallow tells whether the clone lacks older commits.
func (r *Repo) Shallow() bool {
	b, err := r.git("rev-parse", "--is-shallow-repository")
	return err == nil && strings.TrimSpace(string(b)) == "true"
}
