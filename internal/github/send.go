package github

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// This file has all requests that change something on GitHub: they build a
// review with the comments that the user wrote and confirmed, publish it, or
// remove one that was not published. Nothing else may be changed there.

// Refused is an answer in which GitHub declines a request. Other errors leave
// open whether the request was carried out.
type Refused struct{ Kind, Text string }

func (r *Refused) Error() string { return r.Text }

// Missing is true if GitHub does not know what a request was about.
func Missing(err error) bool {
	r := &Refused{}
	return errors.As(err, &r) && r.Kind == "NOT_FOUND"
}

// ask sends one request. Its values go through standard input, because other
// programs can read arguments.
func (c *Client) ask(ctx context.Context, p *Pull, query string, values map[string]any, to any) error {
	host, _, _ := strings.Cut(p.Project(), "/")
	if host == "" {
		return errors.New("the pull request has no usable address")
	}
	in, err := json.Marshal(map[string]any{"query": query, "variables": values})
	if err != nil {
		return err
	}
	b, err := c.run(ctx, in, "api", "graphql", "--hostname", host, "--input", "-")
	var a struct {
		Data   json.RawMessage
		Errors []struct{ Type, Message string }
	}
	if bad := json.Unmarshal(b, &a); bad == nil && len(a.Errors) > 0 && a.Errors[0].Type != "" { // gh fails too
		return &Refused{a.Errors[0].Type, a.Errors[0].Message}
	}
	return read(a.Data, err, to)
}

// Standing is what must be known before sending.
type Standing struct {
	Account string // whose login gh uses
	ID      string // of the pull request
	HeadID  string // its newest commit
	Base    string // the branch that it goes into
	BaseID  string // and the commit of it that GitHub compares with
	Pending bool   // the user has an unfinished review of it
}

func (c *Client) Standing(ctx context.Context, p Pull) (s Standing, err error) {
	parts := strings.Split(p.Project(), "/")
	if len(parts) != 3 {
		return s, errors.New("the pull request has no usable address")
	}
	var a struct {
		Viewer     struct{ Login string }
		Repository *struct {
			PullRequest *struct {
				ID, HeadRefOid, BaseRefName, BaseRefOid string
				Reviews                                 struct{ TotalCount int }
			}
		}
	}
	err = c.ask(ctx, &p, `query($owner: String!, $name: String!, $number: Int!) {
  viewer { login }
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) { id headRefOid baseRefName baseRefOid reviews(states: PENDING, first: 1) { totalCount } }
  }
}`, map[string]any{"owner": parts[1], "name": parts[2], "number": p.Number}, &a)
	switch {
	case err != nil:
		return s, err
	case a.Repository == nil || a.Repository.PullRequest == nil || a.Viewer.Login == "" || a.Repository.PullRequest.ID == "":
		return s, errors.New("GitHub does not know this pull request")
	}
	q := a.Repository.PullRequest
	return Standing{a.Viewer.Login, q.ID, q.HeadRefOid, q.BaseRefName, q.BaseRefOid, q.Reviews.TotalCount > 0}, nil
}

// Remark is a new comment on lines. First is 0 for a single line.
type Remark struct {
	Path            string
	Side, FirstSide int // 0 for the old text, 1 for the new
	Line, First     int
	Body            string
}

var sides = [2]string{"LEFT", "RIGHT"}

// Start begins a review that only the user can see. It gives its id and who
// GitHub takes for its author. The comments on lines must all be here: GitHub
// would count the lines of later ones in the newest version, and not in commit.
func (c *Client) Start(ctx context.Context, p Pull, pull, commit string, rs []Remark) (id, author string, err error) {
	in := map[string]any{"pullRequestId": pull, "commitOID": commit}
	var ts []map[string]any
	for _, r := range rs {
		t := map[string]any{"path": r.Path, "line": r.Line, "side": sides[r.Side], "body": r.Body}
		if r.First > 0 {
			t["startLine"], t["startSide"] = r.First, sides[r.FirstSide]
		}
		ts = append(ts, t)
	}
	if ts != nil {
		in["threads"] = ts
	}
	var a struct {
		AddPullRequestReview *struct {
			PullRequestReview *struct {
				ID     string
				Author *struct{ Login string }
			}
		}
	}
	err = c.ask(ctx, &p, `mutation($in: AddPullRequestReviewInput!) {
  addPullRequestReview(input: $in) { pullRequestReview { id author { login } } }
}`, map[string]any{"in": in}, &a)
	if err != nil {
		return "", "", err
	}
	if a.AddPullRequestReview == nil || a.AddPullRequestReview.PullRequestReview == nil || a.AddPullRequestReview.PullRequestReview.ID == "" {
		return "", "", errNothing
	}
	r := a.AddPullRequestReview.PullRequestReview
	if r.Author != nil {
		author = r.Author.Login
	}
	return r.ID, author, nil
}

// GitHub answers so to some requests that it does not carry out.
var errNothing = &Refused{"", "GitHub did not accept it, and gave no reason"}

// AddFile adds a comment on a whole file to a review that is not published.
func (c *Client) AddFile(ctx context.Context, p Pull, review, path, body string) error {
	var a struct {
		AddPullRequestReviewThread *struct{ Thread *struct{ ID string } }
	}
	err := c.ask(ctx, &p, `mutation($in: AddPullRequestReviewThreadInput!) {
  addPullRequestReviewThread(input: $in) { thread { id } }
}`, map[string]any{"in": map[string]any{"pullRequestReviewId": review, "path": path, "subjectType": "FILE", "body": body}}, &a)
	if err == nil && (a.AddPullRequestReviewThread == nil || a.AddPullRequestReviewThread.Thread == nil) {
		err = errNothing
	}
	return err
}

// AddReply adds an answer to a thread to a review that is not published.
func (c *Client) AddReply(ctx context.Context, p Pull, review, thread, body string) error {
	var a struct {
		AddPullRequestReviewThreadReply *struct{ Comment *struct{ ID string } }
	}
	err := c.ask(ctx, &p, `mutation($in: AddPullRequestReviewThreadReplyInput!) {
  addPullRequestReviewThreadReply(input: $in) { comment { id } }
}`, map[string]any{"in": map[string]any{"pullRequestReviewId": review, "pullRequestReviewThreadId": thread, "body": body}}, &a)
	if err == nil && (a.AddPullRequestReviewThreadReply == nil || a.AddPullRequestReviewThreadReply.Comment == nil) {
		err = errNothing
	}
	return err
}

// Publish shows a review to everyone. It neither approves nor requests changes.
func (c *Client) Publish(ctx context.Context, p Pull, review string) error {
	var a struct {
		SubmitPullRequestReview *struct{ PullRequestReview *struct{ State string } }
	}
	err := c.ask(ctx, &p, `mutation($in: SubmitPullRequestReviewInput!) {
  submitPullRequestReview(input: $in) { pullRequestReview { state } }
}`, map[string]any{"in": map[string]any{"pullRequestReviewId": review, "event": "COMMENT"}}, &a)
	if err == nil && (a.SubmitPullRequestReview == nil || a.SubmitPullRequestReview.PullRequestReview == nil) {
		err = errNothing
	}
	return err
}

// Discard removes a review. GitHub refuses this once it is published.
func (c *Client) Discard(ctx context.Context, p Pull, review string) error {
	var a struct {
		DeletePullRequestReview *struct{ PullRequestReview *struct{ ID string } }
	}
	err := c.ask(ctx, &p, `mutation($in: DeletePullRequestReviewInput!) {
  deletePullRequestReview(input: $in) { pullRequestReview { id } }
}`, map[string]any{"in": map[string]any{"pullRequestReviewId": review}}, &a)
	if err == nil && (a.DeletePullRequestReview == nil || a.DeletePullRequestReview.PullRequestReview == nil) {
		err = errNothing
	}
	return err
}

// Published says whether a review is visible to everyone.
func (c *Client) Published(ctx context.Context, p Pull, review string) (bool, error) {
	var a struct{ Node *struct{ State string } }
	err := c.ask(ctx, &p, `query($id: ID!) { node(id: $id) { ... on PullRequestReview { state } } }`, map[string]any{"id": review}, &a)
	switch {
	case err != nil:
		return false, err
	case a.Node == nil || a.Node.State == "":
		return false, errNothing
	}
	return a.Node.State != "PENDING", nil
}
