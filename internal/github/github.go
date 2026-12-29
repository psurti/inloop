// Package github reads pull requests through GitHub's own command, gh. Only
// send.go changes something on GitHub: it sends comments that the user confirmed.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Most is the number of pull requests that List gives at most.
const Most = 100

// Client asks about the repository in a folder, or about a project by its name.
type Client struct {
	Dir     string
	Project string        // such as "github.com/owner/name", or "" for that of the folder
	Limit   time.Duration // for one answer

	bases sync.Map // what Base has answered
}

// Pull is one pull request.
type Pull struct {
	Number         int
	Title, Author  string
	Body           string
	URL            string
	Base, Head     string // branches: where it goes, and where it comes from
	BaseID, HeadID string
	Draft          bool
	Fork           bool // the head is in another repository
	Created        time.Time
}

var ErrNoGh = errors.New("inloop review needs GitHub's command gh, which was not found. See https://cli.github.com")

// New fails if gh is not installed.
func New(dir string) (*Client, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, ErrNoGh
	}
	return &Client{Dir: dir, Limit: 30 * time.Second}, nil
}

func (c *Client) gh(ctx context.Context, args ...string) ([]byte, error) {
	b, err := c.run(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// run gives the output even if gh fails, because it can hold GitHub's reason.
func (c *Client) run(ctx context.Context, in []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Limit)
	defer cancel()
	x := exec.CommandContext(ctx, "gh", args...)
	x.Dir = c.Dir
	x.WaitDelay = time.Second // a program that gh started may hold its output open
	x.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1", "CLICOLOR_FORCE=0", "GH_FORCE_TTY=")
	if in != nil {
		x.Stdin = bytes.NewReader(in)
	}
	if c.Project != "" {
		x.Env = append(x.Env, "GH_REPO="+c.Project)
	}
	var e bytes.Buffer
	x.Stderr = &e
	b, err := x.Output()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) { // gh itself succeeded
		return b, nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return b, fmt.Errorf("GitHub did not answer within %v", c.Limit)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 4 {
		return b, errors.New("gh is not logged in to GitHub. Run gh auth login")
	}
	m, _, _ := strings.Cut(strings.TrimSpace(e.String()), "\n")
	m = strings.TrimPrefix(m, "gh: ") // gh api says it itself
	switch {
	case strings.Contains(m, "none of the git remotes"), strings.Contains(m, "no git remotes"):
		m = "this repository has no remote on GitHub"
	case m == "":
		m = "gh: " + err.Error()
	default:
		m = "gh: " + m
	}
	return b, errors.New(m)
}

const fields = "number,title,author,body,url,baseRefName,headRefName,baseRefOid,headRefOid,isDraft,createdAt,isCrossRepository"

type answer struct {
	Number int
	Title  string
	Author *struct{ Login string }
	Body   string
	URL    string

	BaseRefName, HeadRefName string
	BaseRefOid, HeadRefOid   string
	IsDraft                  bool
	IsCrossRepository        bool
	CreatedAt                time.Time
	State                    string
}

func (a *answer) pull() (p Pull, err error) {
	for _, id := range []string{a.BaseRefOid, a.HeadRefOid} {
		if !isID(id) { // it becomes an argument of git
			return p, fmt.Errorf("gh gave %q as a commit of pull request %d", id, a.Number)
		}
	}
	p = Pull{Number: a.Number, Title: a.Title, Author: "ghost", Body: strings.ReplaceAll(a.Body, "\r\n", "\n"), URL: a.URL,
		Base: a.BaseRefName, Head: a.HeadRefName, BaseID: a.BaseRefOid, HeadID: a.HeadRefOid, Draft: a.IsDraft, Fork: a.IsCrossRepository, Created: a.CreatedAt}
	if a.Author != nil && a.Author.Login != "" { // a deleted account has none
		p.Author = a.Author.Login
	}
	return p, nil
}

func isID(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

func read(b []byte, err error, to any) error {
	if err != nil {
		return err
	}
	if json.Unmarshal(b, to) != nil {
		return errors.New("inloop cannot read the answer of gh")
	}
	return nil
}

// List gives the open pull requests, newest first, and whether there are more.
func (c *Client) List(ctx context.Context) (ps []Pull, more bool, err error) {
	b, err := c.gh(ctx, "pr", "list", "--state", "open", "--limit", strconv.Itoa(Most+1), "--json", fields)
	var as []answer
	if err = read(b, err, &as); err != nil {
		return nil, false, err
	}
	if more = len(as) > Most; more {
		as = as[:Most]
	}
	for i := range as {
		p, err := as[i].pull()
		if err != nil {
			return nil, false, err
		}
		ps = append(ps, p)
	}
	return ps, more, nil
}

// Waiting gives the numbers of those that wait for the user's review.
func (c *Client) Waiting(ctx context.Context) (map[int]bool, error) {
	b, err := c.gh(ctx, "pr", "list", "--search", "review-requested:@me", "--limit", strconv.Itoa(Most), "--json", "number")
	var as []answer
	if err = read(b, err, &as); err != nil {
		return nil, err
	}
	m := map[int]bool{}
	for _, a := range as {
		m[a.Number] = true
	}
	return m, nil
}

// One reads a single pull request. Its state is "open", "closed" or "merged".
func (c *Client) One(ctx context.Context, address string) (p Pull, state string, err error) {
	b, err := c.gh(ctx, "pr", "view", address, "--json", fields+",state")
	var a answer
	if err = read(b, err, &a); err != nil {
		return p, "", err
	}
	p, err = a.pull()
	return p, strings.ToLower(a.State), err
}

// Common gives the newest commit that a pull request and its target share. A
// repository without the history cannot tell.
func (c *Client) Common(ctx context.Context, p Pull) (string, error) {
	between := p.BaseID + "..." + p.HeadID
	if id, ok := c.bases.Load(between); ok {
		return id.(string), nil
	}
	host, path, _ := strings.Cut(p.Project(), "/")
	if path == "" {
		return "", errors.New("the pull request has no usable address")
	}
	// The first page would hold all changes.
	b, err := c.gh(ctx, "api", "repos/"+path+"/compare/"+between+"?per_page=1&page=2", "--hostname", host, "--jq", ".merge_base_commit.sha")
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(b))
	if !isID(id) { // it becomes an argument of git
		return "", fmt.Errorf("gh gave %q as the common commit of pull request %d and its target", id, p.Number)
	}
	c.bases.Store(between, id)
	return id, nil
}

// Name gives the present name of a project, such as "github.com/owner/name",
// which can differ from the one it is asked about. Without a project, it is that
// of the client. It is "" if not known.
func (c *Client) Name(ctx context.Context, project string) string {
	args := []string{"repo", "view", "--json", "url"}
	if project == "" {
		project = c.Project // gh repo view does not read GH_REPO
	}
	if project != "" {
		args = append(args, project)
	}
	b, err := c.gh(ctx, args...)
	var a answer
	if read(b, err, &a) != nil {
		return ""
	}
	return projectOf(a.URL)
}

// Project names the repository that a pull request belongs to.
func (p *Pull) Project() string { return projectOf(p.URL) }

func projectOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	s := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(s) < 2 {
		return ""
	}
	return u.Host + "/" + s[0] + "/" + s[1]
}
