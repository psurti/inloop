package github

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Thread is a comment on a file, with its replies.
type Thread struct {
	ID       string
	Path     string
	Side     int  // 0 for the old text, 1 for the new
	OnFile   bool // it is about the whole file
	Outdated bool
	Resolved bool // only for those that Threads was asked for
	// Lines count from 1. First and Line are 0 if GitHub has no place for the
	// thread in the newest version. WasFirst and WasLine are where it began.
	First, Line       int
	FirstSide         int // of First and WasFirst
	WasFirst, WasLine int
	Code              string // the last line that it was written about, or ""
	// Earlier is true if the lines are those of an earlier version, and GitHub
	// has not moved them. It does so only with the next push. Until then, the
	// place must be found by Hunk: the lines of its side up to the last one.
	Earlier  bool
	Hunk     []string
	Comments []Comment
	Total    int // of comments, of which GitHub gave the first ones
}

type Comment struct {
	Author string
	Time   time.Time
	Body   string
	URL    string
	Unsent bool   // part of a review that the user has not sent
	Hidden string // why it is hidden on GitHub, or ""
}

// MostThreads is how many threads Threads reads at most, resolved ones included.
const MostThreads = 1000

// ErrNewer means that GitHub has another version than the one asked about.
var ErrNewer = errors.New("the pull request has new commits")

const threadsQuery = `query($owner: String!, $name: String!, $number: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      headRefOid
      reviewThreads(first: 100, after: $after) {
        pageInfo { hasNextPage endCursor }
        nodes {
          id isResolved isOutdated subjectType path diffSide startDiffSide
          startLine line originalStartLine originalLine
          comments(first: 100) {
            totalCount
            nodes { author { login } createdAt body url state isMinimized minimizedReason diffHunk commit { oid } }
          }
        }
      }
    }
  }
}`

type threadsAnswer struct {
	Data struct {
		Repository *struct {
			PullRequest *struct {
				HeadRefOid    string
				ReviewThreads struct {
					PageInfo struct {
						HasNextPage bool
						EndCursor   string
					}
					Nodes []threadNode
				}
			}
		}
	}
}

type threadNode struct {
	ID                              string
	IsResolved, IsOutdated          bool
	SubjectType, Path, DiffSide     string
	StartDiffSide                   string // "" for null
	StartLine, Line                 int    // 0 for null
	OriginalStartLine, OriginalLine int
	Comments                        struct {
		TotalCount int
		Nodes      []struct {
			Author           *struct{ Login string }
			CreatedAt        time.Time
			Body, URL, State string
			IsMinimized      bool
			MinimizedReason  string
			DiffHunk         string
			Commit           *struct{ Oid string }
		}
	}
}

// Threads gives the unresolved threads of a pull request, and whether there
// are more threads than it reads. It fails with ErrNewer unless all of them
// belong to the version p. The threads in also are given even if they are resolved.
func (c *Client) Threads(ctx context.Context, p Pull, also ...string) (ts []Thread, more bool, err error) {
	s := strings.Split(p.Project(), "/")
	if len(s) != 3 {
		return nil, false, errors.New("the pull request has no usable address")
	}
	args := []string{"api", "graphql", "--hostname", s[0], "-f", "query=" + threadsQuery,
		"-f", "owner=" + s[1], "-f", "name=" + s[2], "-F", "number=" + strconv.Itoa(p.Number)}
	after := ""
	for n := 0; ; {
		ask := args
		if after != "" {
			ask = append(args[:len(args):len(args)], "-f", "after="+after)
		}
		b, err := c.gh(ctx, ask...)
		var a threadsAnswer
		if err = read(b, err, &a); err != nil {
			return nil, false, err
		}
		if a.Data.Repository == nil || a.Data.Repository.PullRequest == nil {
			return nil, false, errors.New("GitHub does not know this pull request")
		}
		q := a.Data.Repository.PullRequest
		if q.HeadRefOid != p.HeadID {
			return nil, false, ErrNewer
		}
		for i := range q.ReviewThreads.Nodes {
			if x := &q.ReviewThreads.Nodes[i]; !x.IsResolved || slices.Contains(also, x.ID) {
				ts = append(ts, x.thread(p.HeadID))
			}
		}
		n += len(q.ReviewThreads.Nodes)
		page := q.ReviewThreads.PageInfo
		if !page.HasNextPage || page.EndCursor == "" || page.EndCursor == after {
			return ts, false, nil
		}
		if n >= MostThreads {
			return ts, true, nil
		}
		after = page.EndCursor
	}
}

func (x *threadNode) thread(head string) Thread {
	t := Thread{ID: x.ID, Resolved: x.IsResolved, Path: x.Path, Side: 1, OnFile: x.SubjectType == "FILE", Outdated: x.IsOutdated,
		First: x.StartLine, Line: x.Line, WasFirst: x.OriginalStartLine, WasLine: x.OriginalLine, Total: x.Comments.TotalCount}
	if x.DiffSide == "LEFT" {
		t.Side = 0
	}
	t.FirstSide = t.Side
	start := x.StartLine
	if x.Line == 0 {
		start = x.OriginalStartLine
	}
	if start != 0 && x.StartDiffSide != "" && x.StartDiffSide != x.DiffSide {
		t.FirstSide = 1 - t.Side
	}
	if t.First == 0 {
		t.First = t.Line
	}
	if t.WasFirst == 0 {
		t.WasFirst = t.WasLine
	}
	// An outdated thread also names an earlier commit, but its line is moved.
	if ns := x.Comments.Nodes; len(ns) > 0 && ns[0].Commit != nil && ns[0].Commit.Oid != head && !t.OnFile && !t.Outdated && t.Line > 0 {
		t.Earlier, t.Hunk = true, sideOf(ns[0].DiffHunk, t.Side)
	}
	for i, n := range x.Comments.Nodes {
		c := Comment{Author: "ghost", Time: n.CreatedAt, Body: strings.TrimRight(strings.ReplaceAll(n.Body, "\r\n", "\n"), " \t\n"), URL: n.URL, Unsent: n.State == "PENDING"}
		if n.Author != nil && n.Author.Login != "" { // a deleted account has none
			c.Author = n.Author.Login
		}
		if n.IsMinimized {
			if c.Hidden = strings.ToLower(n.MinimizedReason); c.Hidden == "" {
				c.Hidden = "no reason given"
			}
		}
		if i == 0 && !t.OnFile && n.DiffHunk != "" {
			h := n.DiffHunk[strings.LastIndexByte(n.DiffHunk, '\n')+1:]
			if h != "" && !strings.HasPrefix(h, "@@") { // without its sign
				t.Code = strings.TrimRight(h[1:], " \t\r")
			}
		}
		t.Comments = append(t.Comments, c)
	}
	return t
}

// sideOf gives the lines of a hunk that one side has. There are none if the
// hunk does not end on that side.
func sideOf(hunk string, side int) (ls []string) {
	if hunk == "" {
		return nil
	}
	ends := false
	for l := range strings.SplitSeq(hunk, "\n") {
		if l == "" { // an empty line without its space
			l = " "
		}
		if l[0] == '\\' || strings.HasPrefix(l, "@@") {
			continue
		}
		if ends = l[0] == ' ' || l[0] == "-+"[side]; ends {
			ls = append(ls, strings.TrimSuffix(l[1:], "\r"))
		}
	}
	if !ends {
		return nil
	}
	return ls
}
