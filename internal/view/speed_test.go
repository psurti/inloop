package view

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/testrepo"
)

// TestLargePage measures key presses on a page of almost 5 MB. The limit is
// the viewer's: 95 of 100 within 100 ms, together with writing to the screen.
func TestLargePage(t *testing.T) {
	if race {
		t.Skip("the race detector makes everything slow")
	}
	one := "## Title\n\nSome *text* with a [link](https://example.com/a) and `code` that is long enough to wrap over two rows of a page.\n\n- item one\n- item two\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\nfunc main() {}\n```\n\n"
	old := strings.Repeat(one, (5<<20-5000)/len(one))
	g := testrepo.New(t)
	g.Write("big.md", old)
	g.Commit("one")
	g.Write("big.md", strings.Replace(strings.Replace(old, "item one", "item 1", 3), "wrap over", "wrap across", 2)+"\nThe end.\n")
	d := start(t, g.Dir, 170, 50).press("v") // the diff
	for _, mode := range []string{"v", "s"} {
		began := time.Now()
		d.press(mode)
		t.Logf("%s: ready after %v", mode, time.Since(began))
		if f := d.doc.files[0]; !f.md.paged || f.md.two != (mode == "s") {
			t.Fatal("not a page: ", d.msg)
		}
		var ts []time.Duration
		for _, k := range strings.Fields(strings.Repeat("down pgdown n up pgup p ", 20) + "end home f f / t h e space e n d esc { } b b v v") {
			began := time.Now()
			d.Key(k)
			d.Frame()
			ts = append(ts, time.Since(began))
			d.Run()
		}
		for _, w := range []int{120, 90, 170} {
			began := time.Now()
			d.Resize(w, 50)
			d.Frame()
			ts = append(ts, time.Since(began))
		}
		d.settle()
		sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
		p := ts[len(ts)*95/100]
		t.Logf("%s: 95 of 100 within %v, slowest %v", mode, p, ts[len(ts)-1])
		if p > 100*time.Millisecond {
			t.Error("too slow")
		}
	}
}
