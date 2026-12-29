package view

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/draft"
	"github.com/psurti/inloop/internal/testrepo"
)

// drafted has a comment on lines, one on a file, and a reply.
func drafted(t *testing.T, w, height int) (*driver, *testrepo.Hub, string) {
	t.Helper()
	d, h, head := talked(t, w, height, func(h *testrepo.Hub) []map[string]any {
		return []map[string]any{h.Thread("a.txt", 30, "ann:first")}
	})
	d.press("N", "C").writes("A reply", "a").press("esc")
	d.goTo("line 28")
	keys := []string{"m", "down", "down", "a"}
	if w < 100 { // the old line has a row of its own
		keys = slices.Insert(keys, 1, "down")
	}
	d.writes("Three\n\nlines", keys...)
	d.press("]").writes("On b", "a")
	return d, h, head
}

const all = "a.txt:RIGHT:28-RIGHT:30 Three\n\nlines\nre PRRT_a.txt_30_ann:first A reply\nb.txt:FILE On b\n"

// seen checks what everyone can see on GitHub, and what is left here.
func (d *driver) seen(h *testrepo.Hub, want string, drafts int) {
	d.t.Helper()
	reviews := 0
	if want != "" {
		reviews = 1
	}
	if s, n := h.Desk.Seen(); s != want || n != reviews {
		d.t.Fatalf("GitHub shows %d reviews with %q", n, s)
	}
	if n := len(d.stored()); n != drafts {
		d.t.Fatalf("%d drafts are left", n)
	}
}

func (d *driver) asked(h *testrepo.Hub) (s string) {
	h.Desk.Do(func(d *testrepo.Desk) { s = strings.Join(d.Asked, " "); d.Asked = nil })
	return
}

func TestSend(t *testing.T) {
	for _, w := range []int{70, 170} {
		d, h, head := drafted(t, w, 40)
		if s := d.asked(h); s != "" {
			t.Errorf("writing asks for %q", s)
		}
		d.press("S").has("Not sent: 3 comments on acme/app #1", "a.txt, lines 28 to 30", "a.txt, reply to ann on line 30", "b.txt, whole file", "Three", "A reply", "On b", "Send 3 comments as me? y sends")
		d.hasNot("newer")
		for _, k := range []string{"enter", "o", "a", "n", "x", "down", "?", "1"} {
			d.press(k).has("y sends")
		}
		d.Mouse(30, 20, "left")
		d.press().has("y sends")
		for _, k := range []string{"esc", "q", "ctrl+g", "S"} {
			d.press(k).hasNot("y sends")
			d.press("S")
		}
		if s := d.asked(h); strings.Trim(s, "standig ") != "" || d.Quit {
			t.Errorf("looking at it asks for %q", s)
		}
		d.seen(h, "", 3)
		h.Threads(1, head, h.Thread("a.txt", 30, "ann:first", "me:A reply", "me:now from GitHub"))
		d.press("y").has("Sent 3 comments on #1 as me")
		d.seen(h, all, 0)
		if s := d.asked(h); s != "standing start reply file publish" {
			t.Errorf("sending asks for %q", s)
		}
		h.Desk.Do(func(k *testrepo.Desk) {
			if k.Reviews[0].Commit != head {
				t.Error("for another commit")
			}
		})
		d.press("home").has("1 unresolved").hasNot("not sent")
		d.press("N", "C").has("now from GitHub")
		d.press("esc", "S").has("You have no comments to send")
		if strings.Contains(h.Asked(), "Three") {
			t.Error("the text is in the arguments")
		}
	}
}

// Whatever goes wrong at whatever step, the comments arrive once or not at all,
// and nothing is lost.
func TestSendTrouble(t *testing.T) {
	for _, step := range []string{"start", "reply", "file", "publish"} {
		for _, trouble := range []string{"refuse", "nothing", "offline", "lose"} {
			for _, also := range []string{"", "discard", "state", "discard state"} {
				if step == "start" && also != "" { // there is no review yet
					continue
				}
				t.Run(step+" "+trouble+" "+also, func(t *testing.T) {
					d, h, _ := drafted(t, 170, 40)
					d.press("S")
					h.Desk.Do(func(k *testrepo.Desk) {
						k.Trouble[step] = trouble
						for _, x := range strings.Fields(also) {
							k.Trouble[x] = "offline"
						}
					})
					d.press("y")
					arrived := step == "publish" && trouble == "lose"
					known := arrived && !strings.Contains(also, "state")
					switch {
					case known:
						d.has("Sent 3 comments")
						d.seen(h, all, 0)
						return
					case arrived:
						d.has("They may have been sent", "Press S to find out")
						d.seen(h, all, 3)
						d.press("S").has("may have been sent already").press("y")
						d.seen(h, all, 3)
						d.press("esc")
					case step == "start":
						d.has("Nothing is sent, and your comments are kept")
						d.seen(h, "", 3)
					default:
						if strings.Contains(also, "discard") {
							d.has("They may have been sent")
						} else {
							d.has("Nothing is sent, and your comments are kept")
							if s := map[string]string{"reply": "a.txt, reply to ann on line 30: ", "file": "b.txt, whole file: "}[step]; !strings.Contains(d.msg, s) {
								t.Error(d.msg)
							}
						}
						d.seen(h, "", 3)
					}
					h.Desk.Do(func(k *testrepo.Desk) { clear(k.Trouble) })
					if d.press("S"); step == "start" && trouble == "lose" { // inloop does not know that it is its own
						d.has("You have an unfinished review").press("y")
						d.seen(h, "", 3)
						return
					}
					if arrived {
						d.has("GitHub has the comments that were sent before")
						d.hasNot("y sends")
						d.seen(h, all, 0)
						return
					}
					d.has("y sends").press("y")
					d.seen(h, all, 0)
				})
			}
		}
	}
}

// inloop ends in the middle of sending.
func TestSendQuit(t *testing.T) {
	for _, step := range []string{"start", "reply", "file", "publish"} {
		t.Run(step, func(t *testing.T) {
			d, h, _ := drafted(t, 170, 40)
			d.press("S")
			h.Desk.Do(func(k *testrepo.Desk) { k.Trouble[step] = "hang" })
			d.Key("y")
			d.until("it has begun", func() bool {
				fs, _ := filepath.Glob(filepath.Join(support(t), "comments/github.com/acme/app/pull/1/sending"))
				return d.sending && (step == "start" || len(fs) == 1)
			})
			for _, k := range []string{"S", "a"} {
				d.Key(k)
				d.has("inloop is sending")
			}
			if s := d.Close(); len(s) != 1 || !strings.Contains(s[0], "being sent") {
				t.Errorf("%q", s)
			}
			// What GitHub received can still be carried out.
			h.Desk.Do(func(k *testrepo.Desk) { clear(k.Trouble) })
			d = review(t, h.Mine.Dir, 170, 40)
			d.press("enter").has("3 not sent").press("S")
			switch s, _ := h.Desk.Seen(); {
			case step == "start" && !strings.Contains(d.screen(), "y sends"):
				d.has("You have an unfinished review")
				d.seen(h, "", 3)
			case s != "":
				d.has("GitHub has the comments that were sent before")
				d.seen(h, all, 0)
			default:
				d.has("y sends").press("y")
				d.seen(h, all, 0)
			}
		})
	}
}

func TestSendBlocked(t *testing.T) {
	d, h, head := drafted(t, 170, 40)
	desk := h.Desk.Do

	// A review that was started in the browser.
	desk(func(k *testrepo.Desk) {
		k.Reviews = append(k.Reviews, &testrepo.Review{ID: "browser", State: "PENDING", Author: "me"})
	})
	d.asked(h)
	d.press("S").has("You have an unfinished review", "Three").press("y", "enter").press("esc")
	if s := d.asked(h); s != "standing" {
		t.Errorf("asks for %q", s)
	}
	// One is started after the list was made.
	desk(func(k *testrepo.Desk) { k.Reviews[0].State = "DELETED" })
	d.press("S").has("y sends")
	desk(func(k *testrepo.Desk) { k.Reviews[0].State = "PENDING" })
	d.press("y").has("only have one pending review")
	d.seen(h, "", 3)
	desk(func(k *testrepo.Desk) {
		if k.Reviews[0].State != "PENDING" {
			t.Error("inloop removed it")
		}
		k.Reviews[0].State = "DELETED"
	})

	// gh was switched to another login since.
	d.press("S").has("as me?")
	desk(func(k *testrepo.Desk) { k.Login = "work" })
	d.press("y").has("gh uses the account work now")
	d.seen(h, "", 3)
	d.press("S").has("as work?").press("esc")
	desk(func(k *testrepo.Desk) { k.Login = "me" })

	desk(func(k *testrepo.Desk) { k.Trouble["standing"] = "offline" })
	d.press("S").has("cannot be sent now", "error connecting").press("y")
	d.seen(h, "", 3)
	desk(func(k *testrepo.Desk) { k.Trouble["standing"] = "hang" })
	d.press("esc")
	d.Key("S")
	d.Key("y")
	d.has("Asking GitHub", "has not answered yet")
	desk(func(k *testrepo.Desk) { clear(k.Trouble); k.Head = strings.Repeat("a", 40) })
	d.settle()
	d.has("newer commits", "press r", "Three").hasNot("y sends")
	d.press("y", "esc")
	d.seen(h, "", 3)
	desk(func(k *testrepo.Desk) { k.Head = head })
	d.press("S").has("y sends")
	desk(func(k *testrepo.Desk) { k.Head = strings.Repeat("a", 40) }) // pushed while the list is open
	d.press("y").has("Nothing is sent", "newer commits. Press r")
	desk(func(k *testrepo.Desk) { k.Head = head })
	d.press("S").has("y sends")

	// Another inloop is sending.
	unlock, err := draft.Lock(support(t))
	if err != nil {
		t.Fatal(err)
	}
	d.press("y").has("another inloop is sending")
	unlock()
	d.seen(h, "", 3)

	// Another inloop changes one while the list is open.
	o := review(t, h.Mine.Dir, 170, 40)
	o.press("enter")
	d.press("S").has("y sends")
	o.goTo("b.txt")
	o.writes("On b, changed", "a")
	d.press("y").has("have changed, so nothing is sent", "On b, changed", "y sends")
	d.seen(h, "", 3)
	h.Threads(1, strings.Repeat("a", 40))
	d.press("y").has("Sent 3 comments", "has new commits. Press r")
	d.seen(h, strings.Replace(all, "On b", "On b, changed", 1), 0)
	desk(func(k *testrepo.Desk) { // the version that was read, and not the newest
		if r := k.Reviews[len(k.Reviews)-1]; r.Commit != head {
			t.Error(r.Commit)
		}
	})
}

// A draft that changes while it is being sent is not lost.
func TestSendAndChange(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	o := review(t, h.Mine.Dir, 170, 40)
	o.press("enter").goTo("b.txt")
	d.press("S")
	h.Desk.Do(func(k *testrepo.Desk) { k.Trouble["publish"] = "hang" })
	d.Key("y")
	d.until("publishing", func() bool {
		n := 0
		h.Desk.Do(func(k *testrepo.Desk) {
			if len(k.Reviews) > 0 {
				n = len(k.Reviews[0].Remarks)
			}
		})
		return n == 3
	})
	o.writes("another thought", "a")
	h.Desk.Do(func(k *testrepo.Desk) { clear(k.Trouble) })
	d.settle()
	d.seen(h, all, 1)
	if ds := d.stored(); ds[0].Text != "another thought" {
		t.Errorf("%+v", ds[0])
	}
}

// Drafts from an earlier version go to the lines where they are now.
func TestSendMoved(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	d.press("n", "n").goTo("line 41")
	d.writes("far down", "a")
	next := h.Topic("first", map[string]string{"a.txt": strings.Repeat("new\n", 10) + numbered(60, "30=thirty"), "b.txt": numbered(60)})
	h.List(h.Pull(1, "The first", next))
	h.Threads(1, next, h.Thread("a.txt", 40, "ann:first"))
	h.Desk.Do(func(k *testrepo.Desk) { k.Head = next })
	d = review(t, h.Mine.Dir, 170, 40)
	d.press("enter").press("S").has("a.txt, lines 38 to 40", "not changed any more", "Send 1 comment as me?").press("y")
	d.seen(h, "a.txt:RIGHT:38-RIGHT:40 Three\n\nlines\n", 3)
}

// A large file is not loaded until the user asks for it.
func TestSendUnloaded(t *testing.T) {
	h := testrepo.NewHub(t)
	h.Write("a.txt", "a\n")
	h.Commit("one")
	h.Clone()
	lines := numbered(500_000)
	open := func(text string) *driver {
		head := h.Topic("first", map[string]string{"big.txt": text})
		h.List(h.Pull(1, "The first", head))
		h.Desk.Do(func(k *testrepo.Desk) { k.Head = head })
		d := review(t, h.Mine.Dir, 170, 40)
		d.press("enter")
		return d
	}
	d := open(lines)
	d.goTo("big.txt")
	d.press("enter").goTo("line 5")
	d.writes("moves", "a").press("down", "down", "down", "down").writes("stays behind", "a")
	d = open("new\n" + strings.Replace(lines, "line 9\n", "changed\n", 1))
	d.has("Large file").press("S")
	d.has("big.txt, line 6", "This one is not sent: its lines have changed", "Send 1 comment as me?").press("y")
	d.seen(h, "big.txt:RIGHT:6 moves\n", 1)
}

func TestListScrolls(t *testing.T) {
	d, h, _ := talked(t, 90, 24, none)
	d.goTo("thirty")
	d.writes(strings.Repeat("a line\n\n", 40)+"the end", "a").press("S").has("Rows 1 to", "y sends")
	d.hasNot("the end")
	for range 12 {
		d.press("ctrl+v")
	}
	d.has("the end", "y sends").press("esc v").hasNot("the end")
	d.Mouse(20, 10, "down")
	for range 40 {
		d.Mouse(20, 10, "down")
	}
	d.has("the end")
	for _, s := range [][2]int{{40, 10}, {41, 12}, {200, 60}} {
		d.Resize(s[0], s[1])
		d.press().has("Not sent: 1 comment")
	}
	d.press("y")
	if _, n := h.Desk.Seen(); n != 1 {
		t.Error("not sent")
	}
}

func TestSendElsewhere(t *testing.T) {
	h, _, _ := pulls(t)
	start(t, h.Mine.Dir, 170, 40).refuses("only in the pull requests of inloop review", "S")
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter").refuses("no comments to send", "S")
	d.press("1", "enter").refuses("Press 3 for it", "S")
}

// A line of the old text, and a range from the old to the new.
func TestSendSides(t *testing.T) {
	d, h, _ := talked(t, 170, 40, none)
	d.press("s").goTo("line 30")
	d.writes("both", "m", "down", "a")
	for !strings.Contains(d.here(), "- line 40") {
		d.press("down")
	}
	d.writes("removed", "a")
	d.press("S").has("line 30 of the old text to line 30 of the new text", "b.txt, line 40 of the old text").press("y")
	d.seen(h, "a.txt:LEFT:30-RIGHT:30 both\nb.txt:LEFT:40 removed\n", 0)
}

func TestSendRecordStays(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	d.press("S")
	dir := filepath.Join(support(t), "comments/github.com/acme/app/pull/1")
	os.Chmod(dir, 0o500) // the record cannot be written, so nothing may be published
	defer os.Chmod(dir, 0o700)
	d.press("y").has("Nothing is sent")
	d.seen(h, "", 3)
	if s := d.asked(h); !slices.Contains(strings.Fields(s), "discard") {
		t.Errorf("asks for %q", s)
	}
}

// A record is left from an earlier run.
func TestSendRecord(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	s, err := draft.New(support(t), "https://github.com/acme/app/pull/1")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, x := range d.stored() {
		ids[x.ID] = x.Text
	}
	begun := func(want bool) {
		t.Helper()
		if r, err := s.Begun(); (r != nil) != want || err != nil {
			t.Fatal(r, err)
		}
	}
	if err := s.Begin(&draft.Sending{Review: "PRR_1", Account: "work", Texts: ids}); err != nil {
		t.Fatal(err)
	}
	// Another login may not be able to see that review, so its answer means nothing.
	d.press("S").has("may have been sent as work, but gh uses the account me").press("y", "esc")
	d.seen(h, "", 3)
	begun(true)

	s.Begin(&draft.Sending{Review: "PRR_1", Account: "me", Texts: ids})
	h.Desk.Do(func(k *testrepo.Desk) { k.Trouble["state"] = "offline" })
	d.press("S").has("may have been sent already").press("y", "esc")
	d.seen(h, "", 3)
	begun(true)

	// The review was removed, and only the record was left.
	h.Desk.Do(func(k *testrepo.Desk) { clear(k.Trouble) })
	d.press("S").has("y sends")
	begun(false)
	d.press("y")
	d.seen(h, all, 0)
}

// The list is about the version on the screen. A newer one closes it.
func TestListOfEarlierVersion(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	h.Hang("list")
	d.Key("r")
	d.until("asked", func() bool { return strings.Count(h.Asked(), "pr list --state") == 2 })
	d.Key("S")
	d.until("the list is ready", func() bool { return d.out != nil && d.out.ready })
	next := h.Topic("first", map[string]string{"a.txt": "new\n" + numbered(60, "30=thirty")})
	h.List(h.Pull(1, "The first", next))
	d.settle()
	d.hasNot("y sends")
	d.press("y")
	d.seen(h, "", 3)
}

// A renamed file goes by its new name, also for its old text.
func TestSendRenamed(t *testing.T) {
	h := testrepo.NewHub(t)
	h.Write("old.txt", numbered(60))
	h.Commit("one")
	h.Clone()
	h.Git("checkout", "-q", "-b", "move")
	h.Git("mv", "old.txt", "new.txt")
	h.Write("new.txt", numbered(60, "30=thirty"))
	head := h.Commit("move")
	h.Git("checkout", "-q", "main")
	h.List(h.Pull(1, "The first", head))
	h.Desk.Do(func(k *testrepo.Desk) { k.Head = head })
	d := review(t, h.Mine.Dir, 170, 40)
	d.press("enter", "s").goTo("line 30")
	d.writes("before", "a").goTo("thirty")
	d.writes("after", "a").press("S").has("new.txt, line 30 of the old text").press("y")
	d.seen(h, "new.txt:LEFT:30 before\nnew.txt:RIGHT:30 after\n", 0)
}

// If a file cannot be read, nobody knows where its comments belong now.
func TestSendUnreadable(t *testing.T) {
	h := testrepo.NewHub(t)
	h.Write("a.txt", "a\n")
	h.Commit("one")
	h.Clone()
	lines := numbered(500_000)
	open := func(text string) *driver {
		head := h.Topic("first", map[string]string{"big.txt": text})
		h.List(h.Pull(1, "The first", head))
		h.Desk.Do(func(k *testrepo.Desk) { k.Head = head })
		d := review(t, h.Mine.Dir, 170, 40)
		d.press("enter")
		return d
	}
	d := open(lines)
	d.goTo("big.txt")
	d.press("enter").goTo("line 5")
	d.writes("moves", "a")
	d = open(strings.Repeat("new\n", 10) + lines)
	objects := filepath.Join(h.Mine.Dir, ".git/objects")
	os.Rename(objects, objects+".away")
	d.press("S").has("This one is not sent: its file cannot be read").hasNot("y sends")
	d.press("y")
	d.seen(h, "", 1)
	os.Rename(objects+".away", objects)
	d.press("esc", "S").has("big.txt, line 15").press("y")
	d.seen(h, "big.txt:RIGHT:15 moves\n", 0)
}

// Another inloop sends the same comments just after the user has confirmed.
func TestSendTwice(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	o := review(t, h.Mine.Dir, 170, 40)
	o.press("enter").press("S").has("y sends")
	l := o.out
	d.press("S").press("y").has("Sent 3")
	s, err := draft.New(support(t), l.doc.pull.URL)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := o.send(*l.doc.pull, s, support(t), l.at, l.items) // what y starts
	if sent || err == nil || !strings.Contains(err.Error(), "have changed meanwhile") {
		t.Error(sent, err)
	}
	d.seen(h, all, 0)
}

// GitHub compares with something else now, so its lines can be others.
func TestSendOtherTarget(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	set := func(base, id string) {
		h.Desk.Do(func(k *testrepo.Desk) { k.Base, k.BaseID = base, id })
	}
	id := h.Git("rev-parse", "main")
	for _, c := range []struct{ base, id, want string }{
		{"develop", id, "goes into develop now, and not into main"},
		{"main", strings.Repeat("b", 40), "a newer version of main"},
	} {
		set(c.base, c.id)
		d.press("S").has(c.want, "press r").press("y", "esc")
		set("main", id)
		d.press("S").has("y sends")
		set(c.base, c.id)
		d.press("y").has("Nothing is sent", c.want)
		d.seen(h, "", 3)
		set("main", id)
	}
	d.press("S").press("y")
	d.seen(h, all, 0)
}

func TestSendUnseen(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	d.press("S").has("y sends")
	for _, s := range [][2]int{{39, 40}, {170, 9}} {
		d.Resize(s[0], s[1])
		d.press().has("Please enlarge")
		d.press("y")
		d.seen(h, "", 3)
	}
	d.Resize(40, 10)
	d.press().press("y")
	d.seen(h, all, 0)
}

// "Sent" stays visible if the comments cannot be read afterwards.
func TestSentUnread(t *testing.T) {
	d, h, _ := drafted(t, 170, 40)
	d.press("S")
	h.Fail("threads-1", 1, "gh: no network")
	d.press("y").has("Sent 3 comments on #1 as me. The comments are not refreshed")
	d.seen(h, all, 0)
}

// r loads no newer version of a merged pull request.
func TestSendMerged(t *testing.T) {
	d, h, head := drafted(t, 170, 40)
	one := h.Pull(1, "The first", head)
	one["state"] = "MERGED"
	h.List()
	b, err := json.Marshal(one)
	if err != nil {
		t.Fatal(err)
	}
	h.Answer("one", string(b))
	d.press("r").has("has been merged").press("S").has("y sends").press("esc")
	h.Desk.Do(func(k *testrepo.Desk) { k.Head = strings.Repeat("a", 40) })
	d.press("S").has("newer commits, and it has been merged", "Y copies").hasNot("press r")
	d.press("y")
	d.seen(h, "", 3)
}
