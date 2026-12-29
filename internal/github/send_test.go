package github

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/testrepo"
)

func TestReview(t *testing.T) {
	h := testrepo.NewHub(t)
	c, err := New(h.Mine.Dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, p := context.Background(), Pull{Number: 1, URL: "https://github.com/acme/app/pull/1"}
	h.Desk.Do(func(d *testrepo.Desk) { d.Head, d.BaseID = "abc", "def" })
	at, err := c.Standing(ctx, p)
	if err != nil || at != (Standing{"me", "PR_1", "abc", "main", "def", false}) {
		t.Fatal(at, err)
	}
	odd := "\"quoted\" $(x) \\ \u65e5\u672c\n\x01 --flag"
	id, who, err := c.Start(ctx, p, at.ID, "abc", []Remark{{Path: "a", Side: 1, Line: 3, Body: odd}, {Path: "b", FirstSide: 0, First: 1, Side: 1, Line: 2, Body: "range"}})
	if err != nil || id == "" || who != "me" {
		t.Fatal(id, who, err)
	}
	if at, _ := c.Standing(ctx, p); !at.Pending {
		t.Error("it is not pending")
	}
	if yes, err := c.Published(ctx, p, id); yes || err != nil {
		t.Error(yes, err)
	}
	if s, n := h.Desk.Seen(); n != 0 {
		t.Error(s)
	}
	if err := errors.Join(c.AddFile(ctx, p, id, "a", "file"), c.AddReply(ctx, p, id, "T", "reply"), c.Publish(ctx, p, id)); err != nil {
		t.Fatal(err)
	}
	if s, n := h.Desk.Seen(); n != 1 || s != "a:RIGHT:3 "+odd+"\nb:LEFT:1-RIGHT:2 range\na:FILE file\nre T reply\n" {
		t.Errorf("%q", s)
	}
	if yes, err := c.Published(ctx, p, id); !yes || err != nil {
		t.Error(yes, err)
	}
	refused := &Refused{}
	if err := c.Discard(ctx, p, id); !errors.As(err, &refused) || Missing(err) {
		t.Error(err)
	}
	if _, err := c.Published(ctx, p, "none"); !Missing(err) {
		t.Error(err)
	}
	if strings.Contains(h.Asked(), "quoted") {
		t.Error("the text is in the arguments")
	}

	do := map[string]func() error{
		"standing": func() error { _, err := c.Standing(ctx, p); return err },
		"start":    func() error { _, _, err := c.Start(ctx, p, "PR_1", "abc", nil); return err },
		"file":     func() error { return c.AddFile(ctx, p, id, "a", "x") },
		"reply":    func() error { return c.AddReply(ctx, p, id, "T", "x") },
		"publish":  func() error { return c.Publish(ctx, p, id) },
		"discard":  func() error { return c.Discard(ctx, p, id) },
		"state":    func() error { _, err := c.Published(ctx, p, id); return err },
	}
	for kind, fn := range do {
		for trouble, want := range map[string]string{"refuse": "today", "nothing": "", "offline": "error connecting"} {
			h.Desk.Do(func(d *testrepo.Desk) { d.Trouble = map[string]string{kind: trouble} })
			err := fn()
			if err == nil || !strings.Contains(err.Error(), want) || Missing(err) || errors.As(err, &refused) != (trouble != "offline") && kind != "standing" {
				t.Errorf("%s, %s: %v", kind, trouble, err)
			}
		}
	}
	h.Desk.Do(func(d *testrepo.Desk) {
		if !slices.Contains(d.Asked, "state") {
			t.Error(d.Asked)
		}
	})
}
