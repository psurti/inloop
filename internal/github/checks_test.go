package github

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestChecks(t *testing.T) {
	h, c := client(t)
	ctx := context.Background()
	id := h.Git("rev-parse", "main")
	h.List(h.Pull(7, "A title", id))
	ps, _, err := c.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := ps[0]
	if cs, more, err := c.Checks(ctx, p); err != nil || more || len(cs) != 0 {
		t.Errorf("none: %v %v %v", cs, more, err)
	}
	if s := h.Asked(); !strings.Contains(s, "--hostname github.com") || !strings.Contains(s, "-f owner=acme -f name=app -f commit="+id) || strings.Contains(s, "mutation") {
		t.Error(s)
	}

	app := h.Check("", "scan", 5, "NEUTRAL")
	app["checkSuite"].(map[string]any)["workflowRun"] = nil
	other := h.Check("", "scan", 6, "SUCCESS") // of another app
	other["checkSuite"].(map[string]any)["workflowRun"] = nil
	other["checkSuite"].(map[string]any)["app"] = nil
	pushed := h.Check("Tests", "Linux", 1, "FAILURE")
	pushed["checkSuite"].(map[string]any)["workflowRun"].(map[string]any)["event"] = "push"
	h.Answer("checks-"+id, h.ChecksPage("next",
		h.Check("Tests", "Linux", 2, "SUCCESS"), h.Check("Tests", "Linux", 1, "CANCELLED"), // the older run comes second
		h.Check("Tests", "twice", 3, "SUCCESS"), h.Check("Tests", "twice", 3, "FAILURE"), // two jobs of one run
		pushed, app, other))
	h.Answer("checks-next", h.ChecksPage("",
		h.Check("Tests", "Mac", 2, "CANCELLED"), h.Check("Tests", "Mac", 4, ""), // on two pages with the next
		h.Check("Slow", "a", 1, "TIMED_OUT"), h.Check("Slow", "b", 1, "ACTION_REQUIRED"), h.Check("Slow", "c", 1, "STARTUP_FAILURE"),
		h.Check("Slow", "d", 1, "STALE"), h.Check("Slow", "e", 1, "SKIPPED"), h.Check("Slow", "f", 1, "CANCELLED"), h.Check("Slow", "g", 1, "NEW_THING"),
		h.Status("ci/ok", "SUCCESS", "javascript:alert(1)"), h.Status("ci/bad", "ERROR", "http://ci.example/1"), h.Status("ci/wait", "PENDING", ""), h.Status("ci/later", "EXPECTED", ""),
		h.Suite("Release", 8, 0, "ACTION_REQUIRED"), h.Suite("Release", 7, 3, "SUCCESS"), h.Suite("Docs", 1, 0, "ACTION_REQUIRED"),
		h.Suite("Allowed", 1, 0, "ACTION_REQUIRED"), h.Suite("Allowed", 2, 4, "SUCCESS"), h.Suite("Agree", 1, 1, "ACTION_REQUIRED")))
	cs, more, err := c.Checks(ctx, p)
	if err != nil || more {
		t.Fatal(more, err)
	}
	var got []string
	for _, c := range cs {
		got = append(got, fmt.Sprint(c.Outcome, " ", c.Word, ": ", c.Name))
	}
	want := []string{"0 timed out: Slow / a", "0 needs action: Slow / b", "0 failed: Slow / c", "0 new thing: Slow / g", "0 failed: Tests / Linux", "0 failed: Tests / twice", "0 failed: ci/bad",
		"1 cancelled: Slow / f",
		"2 needs approval: Docs", "2 needs approval: Release",
		"3 not finished: Slow / d", "3 not finished: Tests / Mac", "3 not finished: ci/later", "3 not finished: ci/wait",
		"4 passed: Tests / Linux", "4 passed: Tests / twice", "4 passed: ci/ok", "4 passed: scan",
		"5 skipped: Slow / e", "5 skipped: scan"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range cs {
		if want := map[string]string{"Slow / a": "https://github.com/acme/app/actions/runs/1/job/a", "ci/ok": "", "ci/bad": "http://ci.example/1", "ci/wait": ""}; c.URL != want[c.Name] && (want[c.Name] != "" || strings.HasPrefix(c.Name, "ci/")) {
			t.Errorf("%s: %q", c.Name, c.URL)
		}
	}

	// Two starts in the same second: the job that began later counts, although
	// its suite has the lower number. One that waits to begin is newer still.
	early, late := h.Check("Tests", "Linux", 9, "CANCELLED"), h.Check("Tests", "Linux", 8, "SUCCESS")
	early["startedAt"], late["startedAt"] = "2026-12-02T10:00:00Z", "2026-12-02T10:00:20Z"
	h.Checks(id, late, early)
	if cs, _, _ := c.Checks(ctx, p); len(cs) != 1 || cs[0].Outcome != Passed {
		t.Error(cs)
	}
	waits := h.Check("Tests", "Linux", 1, "")
	waits["startedAt"] = nil
	h.Checks(id, late, waits, early)
	if cs, _, _ := c.Checks(ctx, p); len(cs) != 1 || cs[0].Outcome != Unfinished {
		t.Error(cs)
	}

	// It was cancelled before it began.
	never := h.Check("Tests", "Linux", 1, "CANCELLED")
	never["startedAt"] = nil
	for _, cs := range [][]map[string]any{{never, late}, {late, never}} {
		h.Checks(id, cs...)
		if cs, _, _ := c.Checks(ctx, p); len(cs) != 1 || cs[0].Outcome != Passed {
			t.Error(cs)
		}
	}

	// Nothing has started.
	h.Checks(id, h.Suite("Tests", 1, 0, "ACTION_REQUIRED"))
	if cs, _, err := c.Checks(ctx, p); err != nil || len(cs) != 1 || cs[0] != (Check{"Tests", Unapproved, "needs approval", "https://github.com/acme/app/actions/runs/1"}) {
		t.Error(cs, err)
	}

	h.Answer("checks-"+id, `{"data":{"repository":{"object":null}}}`)
	if _, _, err := c.Checks(ctx, p); err == nil || !strings.Contains(err.Error(), "does not know this commit") {
		t.Error(err)
	}
	h.Fail("checks-"+id, 1, "gh: Resource not accessible\nmore")
	if _, _, err := c.Checks(ctx, p); err == nil || err.Error() != "gh: Resource not accessible" {
		t.Error(err)
	}
	p.URL = "nonsense"
	if _, _, err := c.Checks(ctx, p); err == nil {
		t.Error("an address without a project")
	}
}

func TestMostChecks(t *testing.T) {
	h, c := client(t)
	id := h.Git("rev-parse", "main")
	h.List(h.Pull(7, "A title", id))
	ps, _, _ := c.List(context.Background())
	for i := range 11 {
		var cs []map[string]any
		for k := range 100 {
			cs = append(cs, h.Check("w", fmt.Sprint(i, "-", k), 1, "SUCCESS"))
		}
		name := fmt.Sprint("checks-p", i)
		if i == 0 {
			name = "checks-" + id
		}
		h.Answer(name, h.ChecksPage(fmt.Sprint("p", i+1), cs...))
	}
	if cs, more, err := c.Checks(context.Background(), ps[0]); err != nil || !more || len(cs) != MostChecks {
		t.Error(len(cs), more, err)
	}
	h.Answer("checks-p9", h.ChecksPage("", h.Check("w", "last", 1, "SUCCESS")))
	if cs, more, err := c.Checks(context.Background(), ps[0]); err != nil || more || len(cs) != 901 {
		t.Error(len(cs), more, err)
	}
}
