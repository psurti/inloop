package github

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/testrepo"
)

func client(t *testing.T) (*testrepo.Hub, *Client) {
	h := testrepo.NewHub(t)
	h.Write("a", "1\n")
	h.Commit("one")
	c, err := New(h.Mine.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return h, c
}

func TestList(t *testing.T) {
	h, c := client(t)
	ctx := context.Background()
	if ps, more, err := c.List(ctx); err != nil || len(ps) != 0 || more {
		t.Errorf("none: %v %v %v", ps, more, err)
	}
	id := h.Git("rev-parse", "main")
	p, gone := h.Pull(7, "A title", id), h.Pull(6, "By nobody", id)
	p["isDraft"], p["isCrossRepository"], gone["author"] = true, true, nil
	h.List(p, gone)
	ps, more, err := c.List(ctx)
	if err != nil || more || len(ps) != 2 {
		t.Fatalf("%v %v %v", ps, more, err)
	}
	want := Pull{7, "A title", "octocat", "What it does\nand why", "https://github.com/acme/app/pull/7", "main", "topic-7", id, id, true, true, time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	if ps[0] != want {
		t.Errorf("%+v", ps[0])
	}
	if ps[1].Author != "ghost" || ps[1].Draft || ps[1].Fork {
		t.Errorf("%+v", ps[1])
	}
	if s := ps[0].Project(); s != "github.com/acme/app" {
		t.Error(s)
	}

	var many []map[string]any
	for i := range Most + 1 {
		many = append(many, h.Pull(500-i, "x", id))
	}
	h.List(many[:Most]...)
	if ps, more, err = c.List(ctx); err != nil || more || len(ps) != Most {
		t.Errorf("%d %v %v", len(ps), more, err)
	}
	h.List(many...)
	if ps, more, err = c.List(ctx); err != nil || !more || len(ps) != Most || ps[0].Number != 500 {
		t.Errorf("%d %v %v", len(ps), more, err)
	}

	h.Answer("waiting", `[{"number":7},{"number":9}]`)
	if m, err := c.Waiting(ctx); err != nil || len(m) != 2 || !m[7] || !m[9] {
		t.Error(m, err)
	}
	p["state"] = "MERGED"
	b, _ := json.Marshal(p)
	h.Answer("one", string(b))
	if q, state, err := c.One(ctx, want.URL); err != nil || state != "merged" || q != want {
		t.Error(q, state, err)
	}
	h.Answer("name", `{"url":"https://github.com/new/name"}`)
	if s := c.Name(ctx, "github.com/acme/app"); s != "github.com/new/name" {
		t.Error(s)
	}
	c.Name(ctx, "")
	c.Project = "github.com/acme/app"
	c.Name(ctx, "")
	if s := h.Asked(); !strings.HasSuffix(strings.TrimSpace(s), "repo view --json url\nrepo view --json url github.com/acme/app") {
		t.Error(s)
	}
	c.Project = ""
	h.Fail("name", 1, "no")
	if s := c.Name(ctx, "github.com/acme/app"); s != "" {
		t.Error(s)
	}
}

func TestFailures(t *testing.T) {
	h, c := client(t)
	ctx := context.Background()
	fails := func(want string) {
		t.Helper()
		_, _, err := c.List(ctx)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%v, not %q", err, want)
		}
	}
	h.Answer("list", "{")
	fails("cannot read the answer")
	for _, id := range []string{"", "--upload-pack=x", strings.Repeat("g", 40), strings.Repeat("a", 41)} {
		h.List(h.Pull(1, "x", id))
		fails("as a commit of pull request 1")
	}
	h.Fail("list", 4, "To get started with GitHub CLI, please run:  gh auth login\nmore")
	fails("gh auth login")
	h.Fail("list", 1, "none of the git remotes configured for this repository point to a known GitHub host.")
	fails("no remote on GitHub")
	h.Fail("list", 1, "no git remotes found")
	fails("no remote on GitHub")
	h.Fail("list", 1, "HTTP 502: Bad gateway\nmore")
	fails("gh: HTTP 502: Bad gateway")
	h.Fail("list", 1, "")
	fails("exit status 1")
	h.Hang("list")
	c.Limit = 200 * time.Millisecond
	fails("did not answer within 200ms")

	// gh succeeds, and a program that it started goes on.
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nsleep 5 &\necho '[{\"number\":7}]'\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	c.Limit = 20 * time.Second
	if m, err := c.Waiting(ctx); err != nil || !m[7] {
		t.Error(m, err)
	}

	t.Setenv("PATH", t.TempDir())
	if _, err := New(h.Dir); !errors.Is(err, ErrNoGh) {
		t.Error(err)
	}
}

func TestCommon(t *testing.T) {
	h, c := client(t)
	base := h.Git("rev-parse", "main")
	head := h.Topic("topic", map[string]string{"b": "1\n"})
	h.Write("c", "1\n")
	p := Pull{Number: 7, URL: "https://github.com/acme/app/pull/7", BaseID: h.Commit("later"), HeadID: head}
	for range 2 { // the second answer is known already
		if id, err := c.Common(context.Background(), p); id != base || err != nil {
			t.Error(id, err)
		}
	}
	want := "api repos/acme/app/compare/" + p.BaseID + "..." + head + "?per_page=1&page=2 --hostname github.com --jq .merge_base_commit.sha\n"
	if s := h.Asked(); s != want {
		t.Errorf("gh was asked %q", s)
	}
	h.Answer("common", base)
	p.URL = "https://example.org/a/b/pull/7"
	p.HeadID = strings.Repeat("a", 40)
	if _, err := c.Common(context.Background(), p); err != nil || !strings.Contains(h.Asked(), "repos/a/b/compare/") || !strings.Contains(h.Asked(), "--hostname example.org ") {
		t.Error(h.Asked(), err)
	}
	p.HeadID = strings.Repeat("b", 40)
	for _, s := range []string{"null", "", "--upload-pack=x"} {
		h.Answer("common", s)
		if id, err := c.Common(context.Background(), p); err == nil {
			t.Errorf("%q gives %q", s, id)
		}
	}
	h.Fail("common", 1, "gh: No common ancestor between a and b. (HTTP 404)")
	if _, err := c.Common(context.Background(), p); err == nil || err.Error() != "gh: No common ancestor between a and b. (HTTP 404)" {
		t.Error(err)
	}
}
