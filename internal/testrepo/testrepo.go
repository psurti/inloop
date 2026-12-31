// Package testrepo makes throwaway git repositories for tests.
package testrepo

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type Repo struct {
	T   testing.TB
	Dir string
}

// New makes an empty repository that ignores the user's own git settings.
func New(t testing.TB) *Repo {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(v+"_NAME", "Test Person")
		t.Setenv(v+"_EMAIL", "test@example.com")
	}
	for _, v := range []string{"GIT_EDITOR", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_CONFIG"} {
		t.Setenv(v, "") // so that the old value comes back after the test
		os.Unsetenv(v)
	}
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{t, d}
	r.Git("init", "-q", "-b", "main")
	return r
}

func (r *Repo) Try(args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir = r.Dir
	b, err := c.CombinedOutput()
	return strings.TrimSpace(string(b)), err
}

func (r *Repo) Git(args ...string) string {
	r.T.Helper()
	s, err := r.Try(args...)
	if err != nil {
		r.T.Fatalf("git %v: %v\n%s", args, err, s)
	}
	return s
}

func (r *Repo) Write(name, text string) {
	r.T.Helper()
	p := filepath.Join(r.Dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.T.Fatal(err)
	}
}

// Age sets when a file was last modified, in minutes before now.
func (r *Repo) Age(name string, minutes int) {
	r.T.Helper()
	at := time.Now().Add(-time.Duration(minutes) * time.Minute)
	if err := os.Chtimes(filepath.Join(r.Dir, name), at, at); err != nil {
		r.T.Fatal(err)
	}
}

// Level gives all files the same time, so that changes are listed in git's order.
func (r *Repo) Level() {
	r.T.Helper()
	at := time.Now()
	err := filepath.WalkDir(r.Dir, func(p string, e os.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.Name() == ".git" && e.IsDir():
			return filepath.SkipDir
		case e.Type()&os.ModeSymlink != 0: // it would set the time of the target
			return nil
		}
		return os.Chtimes(p, at, at)
	})
	if err != nil {
		r.T.Fatal(err)
	}
}

func (r *Repo) Commit(msg string) string {
	r.T.Helper()
	r.Git("add", "-A")
	r.Git("commit", "-q", "--allow-empty", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}

// Commits adds many empty commits, "number 0" and so on, much faster than Commit.
func (r *Repo) Commits(n int) {
	r.T.Helper()
	var b strings.Builder
	for i := range n {
		msg := fmt.Sprint("number ", i)
		fmt.Fprintf(&b, "commit refs/heads/main\ncommitter Test Person <test@example.com> %d +0000\ndata %d\n%s\n", 1700000000+i, len(msg), msg)
	}
	c := exec.Command("git", "fast-import", "--quiet")
	c.Dir, c.Stdin = r.Dir, strings.NewReader(b.String())
	if out, err := c.CombinedOutput(); err != nil {
		r.T.Fatalf("git fast-import: %v\n%s", err, out)
	}
}

// Conflict leaves a merge stopped: the two branches change name differently.
func (r *Repo) Conflict(name, base, ours, theirs string) {
	r.T.Helper()
	r.Write(name, base)
	r.Commit("base")
	r.Git("checkout", "-q", "-b", "other")
	r.Write(name, theirs)
	r.Commit("theirs")
	r.Git("checkout", "-q", "main")
	r.Write(name, ours)
	r.Commit("ours")
	r.Try("merge", "other")
}

// Hub is a stand-in for GitHub: a gh command that answers from files, and a
// repository to fetch from.
type Hub struct {
	*Repo        // what the server holds
	Mine   *Repo // the user's clone, with it as origin
	folder string
	told   map[int]bool // the pull requests with threads that a test has set
	Desk   *Desk
}

const script = `#!/bin/sh
d=%q
all="$*"
echo "$all" >> "$d/asked"
echo "$GH_REPO" > "$d/project"
case "$all" in *"--input -")
	f=$(mktemp "$d/ask.XXXXXX"); cat > "$f"; mv "$f" "$f.q"
	while [ ! -e "$f.a" ]; do sleep 0.01; done
	cat "$f.a"; cat "$f.e" >&2; exit "$(cat "$f.s")" ;;
esac
case "$all" in
*statusCheckRollup*after=*) f="checks-${all##*after=}" ;;
*statusCheckRollup*) c="${all##*commit=}"; f="checks-${c%%%% *}" ;;
*after=*) f="threads-${all##*after=}" ;;
*review-requested*) f=waiting ;;
"pr list"*) f=list ;;
"pr view"*) f=one ;;
"repo view"*) f=name ;;
"api repos/"*"/compare/"*) f=common ;;
"api graphql"*) n="${all##*number=}"; f="threads-${n%%%% *}" ;;
esac
while [ -e "$d/$f.hang" ]; do sleep 0.02; done
if [ -e "$d/$f.fail" ]; then cat "$d/$f.fail" >&2; exit "$(cat "$d/$f.status")"; fi
if [ "$f" = common ] && [ ! -e "$d/common" ]; then
	r="${2#*/compare/}"; r="${r%%%%\?*}"
	exec git -C %q merge-base "${r%%%%...*}" "${r##*...}"
fi
case "$f" in checks-*) [ -e "$d/$f" ] || f=nochecks ;; esac
cat "$d/$f"
`

const server = `#!/bin/sh
d=%q
echo x >> "$d/fetched"
while [ -e "$d/fetch.hang" ]; do sleep 0.02; done
exec git upload-pack "$@"
`

// NewHub puts the stand-in first in PATH. Its project is github.com/acme/app.
func NewHub(t testing.TB) *Hub {
	t.Helper()
	h := &Hub{Repo: New(t), folder: t.TempDir(), told: map[int]bool{}}
	h.Mine = New(t)
	h.Mine.Git("config", "url."+h.Dir+".insteadOf", "https://github.com/acme/app")
	h.Mine.Git("remote", "add", "origin", "https://github.com/acme/app")
	// No test may reach a real server.
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:ssh")
	h.Mine.Git("config", "core.sshCommand", "false")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "server"), fmt.Appendf(nil, server, h.folder), 0o755); err != nil {
		t.Fatal(err)
	}
	h.Mine.Git("config", "remote.origin.uploadpack", filepath.Join(bin, "server"))
	if err := os.WriteFile(filepath.Join(bin, "gh"), fmt.Appendf(nil, script, h.folder, h.Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	h.Answer("list", "[]")
	h.Answer("waiting", "[]")
	h.Answer("nochecks", h.ChecksPage(""))
	h.Answer("name", `{"url":"https://github.com/acme/app"}`)
	h.Desk = newDesk(t, h.folder)
	return h
}

// Clone gives the user what is on the server's main branch now.
func (h *Hub) Clone() {
	h.T.Helper()
	h.Mine.Git("fetch", "-q", "origin", "main")
	h.Mine.Git("reset", "-q", "--hard", "FETCH_HEAD")
	os.Remove(filepath.Join(h.folder, "fetched"))
}

// Anywhere lets a hidden copy reach the server, by the user's global settings.
// More settings can follow, as git config takes them.
func (h *Hub) Anywhere(more ...[2]string) {
	h.T.Helper()
	h.Git("config", "uploadpack.allowFilter", "true") // as on GitHub
	h.Git("config", "uploadpack.allowAnySHA1InWant", "true")
	p := filepath.Join(h.T.TempDir(), "global")
	h.T.Setenv("GIT_CONFIG_GLOBAL", p)
	for _, s := range append([][2]string{
		{"url." + h.Dir + ".insteadOf", "https://github.com/acme/app"},
		{"remote.origin.uploadpack", h.Mine.Git("config", "remote.origin.uploadpack")},
	}, more...) {
		h.Git("config", "--global", "--add", s[0], s[1])
	}
}

// Project is what GH_REPO told gh the last time.
func (h *Hub) Project() string {
	b, _ := os.ReadFile(filepath.Join(h.folder, "project"))
	return strings.TrimSpace(string(b))
}

// put writes a file at once, because gh may be reading it.
func (h *Hub) put(name, text string) {
	h.T.Helper()
	p := filepath.Join(h.folder, name)
	if err := os.WriteFile(p+".new", []byte(text), 0o644); err != nil {
		h.T.Fatal(err)
	}
	if err := os.Rename(p+".new", p); err != nil {
		h.T.Fatal(err)
	}
}

// Answer sets what gh prints for "list", "waiting", "one", "name" or
// "threads-1", or for the threads after a cursor, as in "threads-abc".
func (h *Hub) Answer(f, text string) {
	h.T.Helper()
	h.put(f, text)
	os.Remove(filepath.Join(h.folder, f+".fail"))
	os.Remove(filepath.Join(h.folder, f+".hang")) // last, because gh goes on then
}

// Fail makes gh refuse a question.
func (h *Hub) Fail(f string, status int, text string) {
	h.T.Helper()
	h.put(f+".status", fmt.Sprint(status))
	h.put(f+".fail", text)
}

// Hang makes gh not answer a question until Answer or Go. With "fetch", the
// server keeps git waiting.
func (h *Hub) Hang(f string) { h.put(f+".hang", "") }

// Go ends Hang.
func (h *Hub) Go(f string) { os.Remove(filepath.Join(h.folder, f+".hang")) }

// Fetched counts the fetches from origin since Clone.
func (h *Hub) Fetched() int {
	b, _ := os.ReadFile(filepath.Join(h.folder, "fetched"))
	return len(b) / 2
}

// Asked gives the questions so far, one on each line.
func (h *Hub) Asked() string {
	b, _ := os.ReadFile(filepath.Join(h.folder, "asked"))
	return string(b)
}

// Pull describes a pull request from a commit into the server's main branch.
func (h *Hub) Pull(n int, title, head string) map[string]any {
	h.T.Helper()
	if !h.told[n] {
		h.Answer(fmt.Sprint("threads-", n), h.ThreadsPage(head, ""))
	}
	base := h.Git("rev-parse", "main")
	h.Desk.Do(func(d *Desk) { d.BaseID = base })
	return map[string]any{"number": n, "title": title, "author": map[string]any{"login": "octocat"}, "body": "What it does\r\nand why",
		"url": fmt.Sprint("https://github.com/acme/app/pull/", n), "baseRefName": "main", "headRefName": fmt.Sprint("topic-", n),
		"baseRefOid": base, "headRefOid": head, "isDraft": false, "createdAt": "2026-12-01T10:00:00Z", "state": "OPEN"}
}

// One makes gh answer with this pull request when it is asked for a single one.
func (h *Hub) One(p map[string]any) {
	h.T.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		h.T.Fatal(err)
	}
	h.Answer("one", string(b))
}

// List makes gh answer with these pull requests.
func (h *Hub) List(ps ...map[string]any) {
	h.T.Helper()
	b, err := json.Marshal(ps)
	if err != nil {
		h.T.Fatal(err)
	}
	h.Answer("list", string(b))
}

// Threads makes gh answer with these threads for a version of a pull request.
// Until then it has none.
func (h *Hub) Threads(n int, head string, ts ...map[string]any) {
	h.T.Helper()
	h.told[n] = true
	h.Answer(fmt.Sprint("threads-", n), h.ThreadsPage(head, "", ts...))
}

// ThreadsPage is the text of such an answer. With a next cursor, there are more.
func (h *Hub) ThreadsPage(head, next string, ts ...map[string]any) string {
	h.T.Helper()
	if ts == nil {
		ts = []map[string]any{}
	}
	b, err := json.Marshal(map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequest": map[string]any{"headRefOid": head,
		"reviewThreads": map[string]any{"pageInfo": map[string]any{"hasNextPage": next != "", "endCursor": next}, "nodes": ts}}}}})
	if err != nil {
		h.T.Fatal(err)
	}
	return string(b)
}

// Thread describes an unresolved thread on a line of the new text. Each
// comment is an author, a colon and a text.
func (h *Hub) Thread(path string, line int, comments ...string) map[string]any {
	var cs []map[string]any
	for i, c := range comments {
		who, text, _ := strings.Cut(c, ":")
		cs = append(cs, map[string]any{"author": map[string]any{"login": who}, "createdAt": fmt.Sprintf("2026-12-02T10:%02d:00Z", i), "body": text,
			"url": fmt.Sprintf("https://github.com/acme/app/pull/1#%s-%d-%d", path, line, i), "state": "SUBMITTED", "isMinimized": false, "minimizedReason": nil,
			"diffHunk": "@@ -1 +1 @@\n context\n+the earlier code"})
	}
	return map[string]any{"id": fmt.Sprintf("PRRT_%s_%d_%s", path, line, strings.Join(comments[:min(1, len(comments))], "")), "isResolved": false, "isOutdated": false, "subjectType": "LINE", "path": path, "diffSide": "RIGHT",
		"startLine": nil, "line": line, "originalStartLine": nil, "originalLine": line, "comments": map[string]any{"totalCount": len(cs), "nodes": cs}}
}

// Checks makes gh answer with these checks for a commit. Until then it has none.
func (h *Hub) Checks(head string, cs ...map[string]any) {
	h.T.Helper()
	h.Answer("checks-"+head, h.ChecksPage("", cs...))
}

// ChecksPage is the text of such an answer. With a next cursor, there are more.
func (h *Hub) ChecksPage(next string, cs ...map[string]any) string {
	h.T.Helper()
	var u any
	var suites []map[string]any
	cs = slices.DeleteFunc(slices.Clone(cs), func(c map[string]any) bool {
		if c["checkRuns"] == nil {
			return false
		}
		suites = append(suites, c)
		return true
	})
	if len(cs) > 0 {
		u = map[string]any{"contexts": map[string]any{"pageInfo": map[string]any{"hasNextPage": next != "", "endCursor": next}, "nodes": cs}}
	}
	b, err := json.Marshal(map[string]any{"data": map[string]any{"repository": map[string]any{"object": map[string]any{"checkSuites": map[string]any{"nodes": suites}, "statusCheckRollup": u}}}})
	if err != nil {
		h.T.Fatal(err)
	}
	return string(b)
}

// Check describes a job of a workflow in GitHub Actions. suite counts how often
// the workflow was started. Without a result it is not finished.
func (h *Hub) Check(workflow, name string, suite int, result string) map[string]any {
	var end any
	if result != "" {
		end = result
	}
	return map[string]any{"name": name, "conclusion": end, "startedAt": fmt.Sprintf("2026-12-02T10:%02d:00Z", suite), "detailsUrl": fmt.Sprintf("https://github.com/acme/app/actions/runs/%d/job/%s", suite, name),
		"checkSuite": map[string]any{"databaseId": suite, "app": map[string]any{"name": "GitHub Actions"},
			"workflowRun": map[string]any{"event": "pull_request", "workflow": map[string]any{"name": workflow}}}}
}

// Suite describes one start of a workflow, with the number of its jobs. GitHub
// lists these beside the checks.
func (h *Hub) Suite(workflow string, suite, jobs int, result string) map[string]any {
	return map[string]any{"databaseId": suite, "conclusion": result, "createdAt": fmt.Sprintf("2026-12-02T10:%02d:00Z", suite), "checkRuns": map[string]any{"totalCount": jobs},
		"workflowRun": map[string]any{"url": fmt.Sprint("https://github.com/acme/app/actions/runs/", suite), "event": "pull_request", "workflow": map[string]any{"name": workflow}}}
}

// Status describes the result that another service reports for a commit.
func (h *Hub) Status(name, state, address string) map[string]any {
	return map[string]any{"context": name, "state": state, "targetUrl": address}
}

// Topic commits files on a branch that leaves the server's main, or adds to it.
func (h *Hub) Topic(branch string, files map[string]string) string {
	h.T.Helper()
	if _, err := h.Try("checkout", "-q", branch); err != nil {
		h.Git("checkout", "-q", "-b", branch, "main")
	}
	for name, text := range files {
		h.Write(name, text)
	}
	id := h.Commit("work on " + branch)
	h.Git("checkout", "-q", "main")
	return id
}
