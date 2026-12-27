package github

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Outcome says how a check ended, the ones that need attention first.
type Outcome int

const (
	Failed Outcome = iota
	Cancelled
	Unapproved // a workflow that a maintainer has to allow first
	Unfinished
	Passed
	Skipped
	Outcomes // how many there are
)

// Check is the result of a test or another check of a commit.
type Check struct {
	Name    string // with its workflow in front, if it has one
	Outcome Outcome
	Word    string // what to call the outcome of this one
	URL     string // where its details are, or ""
}

// MostChecks is how many checks Checks reads at most.
const MostChecks = 1000

const checksQuery = `query($owner: String!, $name: String!, $commit: GitObjectID!, $after: String) {
  repository(owner: $owner, name: $name) {
    object(oid: $commit) {
      ... on Commit {
        checkSuites(first: 100) {
          nodes { databaseId conclusion createdAt checkRuns(first: 1) { totalCount } workflowRun { url event workflow { name } } }
        }
        statusCheckRollup {
          contexts(first: 100, after: $after) {
            pageInfo { hasNextPage endCursor }
            nodes {
              ... on CheckRun {
                name conclusion detailsUrl startedAt
                checkSuite { databaseId app { name } workflowRun { event workflow { name } } }
              }
              ... on StatusContext { context state targetUrl }
            }
          }
        }
      }
    }
  }
}`

type checksAnswer struct {
	Data struct {
		Repository *struct {
			Object *struct {
				CheckSuites       struct{ Nodes []suiteNode }
				StatusCheckRollup *struct { // null without checks
					Contexts struct {
						PageInfo struct {
							HasNextPage bool
							EndCursor   string
						}
						Nodes []checkNode
					}
				}
			}
		}
	}
}

type suiteNode struct {
	DatabaseID  int64
	Conclusion  string
	CreatedAt   time.Time
	CheckRuns   struct{ TotalCount int }
	WorkflowRun *struct { // null for other apps than GitHub Actions
		URL, Event string
		Workflow   struct{ Name string }
	}
}

type checkNode struct {
	// A check run.
	Name, Conclusion, DetailsURL string // "" for null
	StartedAt                    *time.Time
	CheckSuite                   *struct {
		DatabaseID  int64
		App         *struct{ Name string }
		WorkflowRun *struct {
			Event    string
			Workflow struct{ Name string }
		}
	}
	// A commit status.
	Context, State, TargetURL string
}

// Checks gives the checks of the commit that a pull request ends with, and
// whether there are more than it reads. Of a check that ran again, it gives
// only the newest run.
func (c *Client) Checks(ctx context.Context, p Pull) (cs []Check, more bool, err error) {
	s := strings.Split(p.Project(), "/")
	if len(s) != 3 {
		return nil, false, errors.New("the pull request has no usable address")
	}
	args := []string{"api", "graphql", "--hostname", s[0], "-f", "query=" + checksQuery,
		"-f", "owner=" + s[1], "-f", "name=" + s[2], "-f", "commit=" + p.HeadID}
	var all []checkNode
	var suites []suiteNode
	for after := ""; ; {
		ask := args
		if after != "" {
			ask = append(args[:len(args):len(args)], "-f", "after="+after)
		}
		b, err := c.gh(ctx, ask...)
		var a checksAnswer
		if err = read(b, err, &a); err != nil {
			return nil, false, err
		}
		if a.Data.Repository == nil || a.Data.Repository.Object == nil {
			return nil, false, errors.New("GitHub does not know this commit")
		}
		suites = a.Data.Repository.Object.CheckSuites.Nodes
		u := a.Data.Repository.Object.StatusCheckRollup
		if u == nil {
			break
		}
		all = append(all, u.Contexts.Nodes...)
		page := u.Contexts.PageInfo
		if !page.HasNextPage || page.EndCursor == "" || page.EndCursor == after {
			break
		}
		if more = len(all) >= MostChecks; more {
			break
		}
		after = page.EndCursor
	}
	cs = append(newest(all), unapproved(suites)...)
	slices.SortStableFunc(cs, func(x, y Check) int {
		return cmp.Or(cmp.Compare(x.Outcome, y.Outcome), cmp.Compare(x.Name, y.Name))
	})
	return cs, more, nil
}

// unapproved gives the workflows that have not started, because a maintainer
// has to allow them first. GitHub does not count them among the checks.
func unapproved(suites []suiteNode) (cs []Check) {
	type key struct{ workflow, event string }
	last := map[key]*suiteNode{}
	for i := range suites {
		x := &suites[i]
		if x.WorkflowRun == nil {
			continue
		}
		k := key{x.WorkflowRun.Workflow.Name, x.WorkflowRun.Event}
		if l := last[k]; l == nil || cmp.Or(x.CreatedAt.Compare(l.CreatedAt), cmp.Compare(x.DatabaseID, l.DatabaseID)) > 0 {
			last[k] = x
		}
	}
	for k, x := range last {
		if x.Conclusion == "ACTION_REQUIRED" && x.CheckRuns.TotalCount == 0 {
			cs = append(cs, Check{k.workflow, Unapproved, "needs approval", usable(x.WorkflowRun.URL)})
		}
	}
	return cs
}

// newest leaves out the runs that were followed by another one. GitHub calls
// one start of a workflow a suite. Two jobs of one suite can have the same name.
// Two suites can begin in the same second, so the start of the check decides.
func newest(all []checkNode) (cs []Check) {
	type key struct{ name, app, workflow, event string }
	keyOf := func(x *checkNode) key {
		k := key{name: x.Name}
		if x.CheckSuite.App != nil {
			k.app = x.CheckSuite.App.Name
		}
		if w := x.CheckSuite.WorkflowRun; w != nil {
			k.workflow, k.event = w.Workflow.Name, w.Event
		}
		return k
	}
	last := map[key]*checkNode{}
	for i := range all {
		x := &all[i]
		if x.CheckSuite == nil {
			continue
		}
		k := keyOf(x)
		if l := last[k]; l == nil || x.after(l) {
			last[k] = x
		}
	}
	for i := range all {
		x := &all[i]
		c := Check{Name: x.Name, URL: usable(x.DetailsURL)}
		result := x.Conclusion
		switch {
		case x.Context != "": // GitHub gives only the newest of these
			c.Name, c.URL, result = x.Context, usable(x.TargetURL), x.State
		case x.Name == "":
			continue
		case x.CheckSuite != nil:
			k := keyOf(x)
			if last[k].CheckSuite.DatabaseID != x.CheckSuite.DatabaseID {
				continue
			}
			if k.workflow != "" {
				c.Name = k.workflow + " / " + x.Name
			}
		}
		c.Outcome, c.Word = outcome(result)
		cs = append(cs, c)
	}
	return cs
}

// after is true if a check run is newer than another. One that waits to start is
// newer than all others. One that ended can lack a start too, for example if it
// was cancelled before. Then the suite decides.
func (x *checkNode) after(y *checkNode) bool {
	waits := func(z *checkNode) bool { return z.StartedAt == nil && z.Conclusion == "" }
	if waits(x) != waits(y) {
		return waits(x)
	}
	if x.StartedAt != nil && y.StartedAt != nil && !x.StartedAt.Equal(*y.StartedAt) {
		return x.StartedAt.After(*y.StartedAt)
	}
	return x.CheckSuite.DatabaseID > y.CheckSuite.DatabaseID
}

func outcome(result string) (Outcome, string) {
	switch result {
	case "SUCCESS":
		return Passed, "passed"
	case "SKIPPED", "NEUTRAL":
		return Skipped, "skipped"
	case "CANCELLED":
		return Cancelled, "cancelled"
	case "", "PENDING", "EXPECTED", "STALE":
		return Unfinished, "not finished"
	case "FAILURE", "ERROR", "STARTUP_FAILURE":
		return Failed, "failed"
	case "TIMED_OUT":
		return Failed, "timed out"
	case "ACTION_REQUIRED":
		return Failed, "needs action"
	}
	return Failed, strings.ReplaceAll(strings.ToLower(result), "_", " ") // it must not pass unnoticed
}

// usable gives an address back if it is one of the web, and otherwise "".
// Whoever reports a check chooses it.
func usable(address string) string {
	if u, err := url.Parse(address); err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	return address
}
