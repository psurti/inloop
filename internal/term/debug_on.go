//go:build inloopdebug

package term

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"

	"github.com/psurti/inloop/internal/view"
)

// debug writes each frame as text, and how long each key took, for the tests
// that run inloop in a simulated terminal.
type debug struct {
	n     int
	waits []time.Time
	times *os.File
	first bool
	from  time.Time
}

func (d *debug) event(ev tcell.Event) {
	if k, ok := ev.(*tcell.EventKey); ok && k.Str() == "X" {
		panic("test of an internal error")
	}
	switch ev.(type) {
	case *tcell.EventKey, *tcell.EventMouse, *tcell.EventResize:
		d.waits = append(d.waits, time.Now())
	}
}

func (h *handler) drawn(f *view.Frame) {
	now := time.Now()
	d := &h.debug
	d.n++
	if p := os.Getenv("INLOOP_TIMES"); p != "" {
		if d.times == nil {
			d.times, _ = os.Create(p)
		}
		for _, t := range d.waits {
			fmt.Fprintf(d.times, "%d\n", now.Sub(t).Microseconds())
		}
	}
	d.waits = d.waits[:0]
	if p := os.Getenv("INLOOP_DUMP"); p != "" {
		var pic strings.Builder
		for _, r := range rects(f) {
			fmt.Fprintf(&pic, "%d %d %d %d %d %d %d\n", h.s.pics.sent[r.pic], r.px, r.py, r.w, r.h, r.x, r.y)
		}
		os.WriteFile(p+".pic", []byte(pic.String()), 0o600)
		os.WriteFile(p+".cur", []byte(fmt.Sprintf("%d %d", f.CurX, f.CurY)), 0o600)
		os.WriteFile(p+".new", []byte(fmt.Sprintf("%d %v\n%s", d.n, h.a.Ready(), f.Dump())), 0o600)
		os.Rename(p+".new", p)
	}
}
