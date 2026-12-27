package github

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestThreads(t *testing.T) {
	h, c := client(t)
	ctx := context.Background()
	id := h.Git("rev-parse", "main")
	h.List(h.Pull(7, "A title", id))
	ps, _, err := c.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := ps[0]
	if ts, more, err := c.Threads(ctx, p); err != nil || more || len(ts) != 0 {
		t.Errorf("none: %v %v %v", ts, more, err)
	}
	if s := h.Asked(); !strings.Contains(s, "--hostname github.com") || !strings.Contains(s, "-f owner=acme -f name=app -F number=7") {
		t.Error(s)
	}

	done := h.Thread("a", 1, "ann:resolved")
	done["isResolved"] = true
	many := h.Thread("a", 5, "ann:one\r\ntwo\r\n", "bob:a reply")
	many["startLine"], many["originalStartLine"], many["originalLine"] = 3, 1, 2
	many["comments"].(map[string]any)["totalCount"] = 120
	old := h.Thread("b", 0, "ann:gone")
	old["line"], old["originalLine"], old["isOutdated"], old["diffSide"] = nil, 9, true, "LEFT"
	old["startDiffSide"] = "RIGHT" // without a line it says nothing
	many["startDiffSide"] = "LEFT"
	whole := h.Thread("c", 1, "ann:whole", "ann:spam", "ann:odd")
	whole["subjectType"] = "FILE"
	cs := whole["comments"].(map[string]any)["nodes"].([]map[string]any)
	cs[0]["author"], cs[0]["state"] = nil, "PENDING"
	cs[1]["isMinimized"], cs[1]["minimizedReason"] = true, "SPAM"
	cs[2]["isMinimized"] = true
	h.Answer("threads-7", h.ThreadsPage(id, "next", done, many))
	h.Answer("threads-next", h.ThreadsPage(id, "", old, whole))
	ts, more, err := c.Threads(ctx, p)
	if err != nil || more || len(ts) != 3 {
		t.Fatalf("%v %v %v", ts, more, err)
	}
	x := ts[0]
	if x.Path != "a" || x.Side != 1 || x.FirstSide != 0 || x.First != 3 || x.Line != 5 || x.WasFirst != 1 || x.WasLine != 2 || x.OnFile || x.Outdated || x.Total != 120 || x.Code != "the earlier code" || len(x.Comments) != 2 {
		t.Errorf("%+v", x)
	}
	if want := (Comment{Author: "ann", Time: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), Body: "one\ntwo", URL: "https://github.com/acme/app/pull/1#a-5-0"}); x.Comments[0] != want {
		t.Errorf("%+v", x.Comments[0])
	}
	if x = ts[1]; x.Side != 0 || x.FirstSide != 0 || x.First != 0 || x.Line != 0 || x.WasFirst != 9 || x.WasLine != 9 || !x.Outdated {
		t.Errorf("%+v", x)
	}
	if x = ts[2]; !x.OnFile || x.Code != "" || x.Comments[0].Author != "ghost" || !x.Comments[0].Unsent || x.Comments[1].Hidden != "spam" || x.Comments[2].Hidden != "no reason given" || x.Comments[1].Unsent {
		t.Errorf("%+v", x)
	}

	// A push between two pages.
	h.Answer("threads-next", h.ThreadsPage(strings.Repeat("1", 40), "", old))
	if ts, _, err := c.Threads(ctx, p); !errors.Is(err, ErrNewer) || ts != nil {
		t.Error(ts, err)
	}

	h.Answer("threads-7", `{"data":{"repository":{"pullRequest":null}}}`)
	if _, _, err := c.Threads(ctx, p); err == nil || !strings.Contains(err.Error(), "does not know") {
		t.Error(err)
	}
	h.Fail("threads-7", 1, "gh: Resource not accessible\nmore")
	if _, _, err := c.Threads(ctx, p); err == nil || err.Error() != "gh: Resource not accessible" {
		t.Error(err)
	}
	p.URL = "nonsense"
	if _, _, err := c.Threads(ctx, p); err == nil {
		t.Error("an address without a project")
	}
}

func TestMostThreads(t *testing.T) {
	h, c := client(t)
	id := h.Git("rev-parse", "main")
	h.List(h.Pull(7, "A title", id))
	ps, _, _ := c.List(context.Background())
	page := func(i int) (ts []map[string]any) {
		for range 100 {
			ts = append(ts, h.Thread("a", i+1, "ann:x"))
		}
		return
	}
	h.Answer("threads-7", h.ThreadsPage(id, "p1", page(0)...))
	for i := 1; i < 11; i++ {
		h.Answer(fmt.Sprint("threads-p", i), h.ThreadsPage(id, fmt.Sprint("p", i+1), page(i)...))
	}
	if ts, more, err := c.Threads(context.Background(), ps[0]); err != nil || !more || len(ts) != MostThreads || ts[999].Line != 10 {
		t.Error(len(ts), more, err)
	}
	h.Answer("threads-p9", h.ThreadsPage(id, "", page(9)...))
	if ts, more, err := c.Threads(context.Background(), ps[0]); err != nil || more || len(ts) != MostThreads {
		t.Error(len(ts), more, err)
	}
}

// GitHub keeps the old line of a comment that was written on an earlier
// version, and names that version.
func TestThreadEarlier(t *testing.T) {
	h, c := client(t)
	ctx := context.Background()
	id := h.Git("rev-parse", "main")
	h.List(h.Pull(7, "A title", id))
	ps, _, err := c.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	on := func(commit any, hunk string, kv ...any) map[string]any {
		x := h.Thread("a", 5, "ann:x", "bob:y")
		n := x["comments"].(map[string]any)["nodes"].([]map[string]any)[0]
		n["commit"], n["diffHunk"] = commit, hunk
		for i := 0; i < len(kv); i += 2 {
			x[kv[i].(string)] = kv[i+1]
		}
		return x
	}
	old, now := map[string]any{"oid": strings.Repeat("1", 40)}, map[string]any{"oid": id}
	const hunk = "@@ -1,4 +1,4 @@ @@\n one\r\n-two\n+2\n\n+last"
	for i, w := range []struct {
		x       map[string]any
		earlier bool
		hunk    string
	}{
		{on(old, hunk), true, "one|2||last"},
		{on(old, hunk+"\n\\ No newline at end of file"), true, "one|2||last"},
		{on(old, "@@ -1,2 +1 @@\n one\n-two", "diffSide", "LEFT"), true, "one|two"},
		{on(old, hunk, "diffSide", "LEFT"), true, ""}, // it does not end there
		{on(old, ""), true, ""},
		{on(now, hunk), false, ""},
		{on(nil, hunk), false, ""},
		{on(old, hunk, "isOutdated", true), false, ""},
		{on(old, hunk, "subjectType", "FILE"), false, ""},
		{on(old, hunk, "line", nil), false, ""},
	} {
		h.Threads(7, id, w.x)
		ts, _, err := c.Threads(ctx, ps[0])
		if err != nil || len(ts) != 1 || ts[0].Earlier != w.earlier || strings.Join(ts[0].Hunk, "|") != w.hunk {
			t.Errorf("%d: %+v %v", i, ts, err)
		}
	}
}
