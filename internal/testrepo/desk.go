package testrepo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Desk is the part of the stand-in for GitHub that takes reviews. It behaves
// as GitHub did in tests with a real project.
type Desk struct {
	mu sync.Mutex
	// What a test can set, under Do.
	Login   string
	Head    string            // the newest commit of every pull request
	Base    string            // the branch that they go into
	BaseID  string            // and its commit
	Trouble map[string]string // for a kind of request: "refuse", "nothing", "offline", "lose" (done, but the answer is lost) or "hang"
	Reviews []*Review
	Asked   []string // the kinds of requests so far
}

// Review is one that was started. State is PENDING, COMMENTED or DELETED.
type Review struct {
	ID, State, Commit, Author string
	Remarks                   []map[string]any
}

// Do lets a test read and change the desk.
func (d *Desk) Do(fn func(d *Desk)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	fn(d)
}

// Seen gives the comments that everyone can see, one on each line, and how
// many reviews they came in.
func (d *Desk) Seen() (s string, reviews int) {
	d.Do(func(d *Desk) {
		for _, r := range d.Reviews {
			if r.State != "COMMENTED" {
				continue
			}
			reviews++
			for _, m := range r.Remarks {
				at := fmt.Sprint(m["path"], ":", m["side"], ":", m["line"])
				if m["startLine"] != nil {
					at = fmt.Sprint(m["path"], ":", m["startSide"], ":", m["startLine"], "-", m["side"], ":", m["line"])
				}
				if m["subjectType"] != nil {
					at = fmt.Sprint(m["path"], ":", m["subjectType"])
				}
				if t := m["pullRequestReviewThreadId"]; t != nil {
					at = fmt.Sprint("re ", t)
				}
				s += fmt.Sprintln(at, m["body"])
			}
		}
	})
	return
}

func newDesk(t testing.TB, folder string) *Desk {
	d := &Desk{Login: "me", Base: "main", Trouble: map[string]string{}}
	stop := make(chan bool)
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(3 * time.Millisecond):
			}
			qs, _ := filepath.Glob(filepath.Join(folder, "ask.*.q"))
			for _, q := range qs {
				b, _ := os.ReadFile(q)
				out, bad, ok := d.take(b)
				if !ok {
					continue // it hangs
				}
				os.Remove(q)
				f, status := strings.TrimSuffix(q, ".q"), "0"
				if bad != "" {
					status = "1"
				}
				os.WriteFile(f+".e", []byte(bad), 0o600)
				os.WriteFile(f+".s", []byte(status), 0o600)
				os.WriteFile(f+".b", []byte(out), 0o600)
				os.Rename(f+".b", f+".a")
			}
		}
	}()
	return d
}

func (d *Desk) take(b []byte) (out, bad string, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var q struct {
		Query     string
		Variables struct {
			ID string
			In map[string]any
		}
	}
	if json.Unmarshal(b, &q) != nil {
		return "", "gh: cannot be read", true
	}
	kinds := map[string]string{"viewer": "standing", "addPullRequestReview(": "start", "addPullRequestReviewThread(": "file", "addPullRequestReviewThreadReply(": "reply",
		"submitPullRequestReview(": "publish", "deletePullRequestReview(": "discard", "node(": "state"}
	kind := ""
	for k, v := range kinds {
		if strings.Contains(q.Query, k) {
			kind = v
		}
	}
	trouble := d.Trouble[kind]
	if trouble == "hang" {
		return "", "", false
	}
	d.Asked = append(d.Asked, kind)
	refuse := func(kind, text string) (string, string, bool) {
		b, _ := json.Marshal(map[string]any{"data": nil, "errors": []any{map[string]any{"type": kind, "message": text}}})
		return string(b), "gh: " + text, true
	}
	switch trouble {
	case "refuse":
		return refuse("UNPROCESSABLE", "No "+kind+" today")
	case "nothing":
		return `{"data":{}}`, "", true
	case "offline":
		return "", "error connecting to api.github.com", true
	}
	in := q.Variables.In
	find := func(id any) *Review {
		i := slices.IndexFunc(d.Reviews, func(r *Review) bool { return r.ID == id && r.State != "DELETED" })
		if i < 0 {
			return nil
		}
		return d.Reviews[i]
	}
	const missing = "Could not resolve to a node"
	pending := slices.ContainsFunc(d.Reviews, func(r *Review) bool { return r.State == "PENDING" && r.Author == d.Login })
	var data map[string]any
	r := find(in["pullRequestReviewId"])
	switch kind {
	case "standing":
		n := 0
		if pending {
			n = 1
		}
		data = map[string]any{"viewer": map[string]any{"login": d.Login}, "repository": map[string]any{"pullRequest": map[string]any{"id": "PR_1", "headRefOid": d.Head, "baseRefName": d.Base, "baseRefOid": d.BaseID, "reviews": map[string]any{"totalCount": n}}}}
	case "start":
		if pending {
			return refuse("UNPROCESSABLE", "User can only have one pending review per pull request")
		}
		r = &Review{ID: fmt.Sprint("PRR_", len(d.Reviews)+1), State: "PENDING", Commit: fmt.Sprint(in["commitOID"]), Author: d.Login}
		ts, _ := in["threads"].([]any)
		for _, t := range ts {
			r.Remarks = append(r.Remarks, t.(map[string]any))
		}
		d.Reviews = append(d.Reviews, r)
		data = map[string]any{"addPullRequestReview": map[string]any{"pullRequestReview": map[string]any{"id": r.ID, "author": map[string]any{"login": d.Login}}}}
	case "state":
		if r = find(q.Variables.ID); r == nil {
			return refuse("NOT_FOUND", missing)
		}
		data = map[string]any{"node": map[string]any{"state": r.State}}
	default:
		if r == nil {
			return refuse("NOT_FOUND", missing)
		}
		switch kind {
		case "file":
			r.Remarks = append(r.Remarks, in)
			data = map[string]any{"addPullRequestReviewThread": map[string]any{"thread": map[string]any{"id": "T"}}}
		case "reply":
			r.Remarks = append(r.Remarks, in)
			data = map[string]any{"addPullRequestReviewThreadReply": map[string]any{"comment": map[string]any{"id": "C"}}}
		case "publish":
			if r.State != "PENDING" {
				return refuse("UNPROCESSABLE", "Could not comment pull request review.")
			}
			r.State = "COMMENTED"
			data = map[string]any{"submitPullRequestReview": map[string]any{"pullRequestReview": map[string]any{"state": r.State}}}
		case "discard":
			if r.State != "PENDING" {
				return refuse("UNPROCESSABLE", "Can not delete a non-pending pull request review")
			}
			r.State = "DELETED"
			data = map[string]any{"deletePullRequestReview": map[string]any{"pullRequestReview": map[string]any{"id": r.ID}}}
		}
	}
	if trouble == "lose" {
		return "", "error connecting to api.github.com", true
	}
	b, _ = json.Marshal(map[string]any{"data": data})
	return string(b), "", true
}
