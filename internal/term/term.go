// Package term connects the view to the terminal: drawing, keys, the mouse,
// the clipboard and the user's editor.
package term

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/gdamore/tcell/v3"

	"github.com/psurti/inloop/internal/view"
)

type colours uint8

const (
	full colours = iota
	by256
	none
)

func detect() colours {
	switch {
	case os.Getenv("NO_COLOR") != "":
		return none
	case strings.Contains(os.Getenv("COLORTERM"), "truecolor"), strings.Contains(os.Getenv("COLORTERM"), "24bit"):
		return full
	case os.Getenv("WT_SESSION") != "" && !strings.HasPrefix(os.Getenv("TERM"), "screen") && !strings.HasPrefix(os.Getenv("TERM"), "tmux"):
		return full // Windows Terminal, which does not set COLORTERM in WSL. tmux and screen may have fewer
	}
	return by256
}

const syncEnd = "\x1b[?2026l"

// tty adds pictures and exactly placed characters to the end of each frame.
type tty struct {
	tcell.Tty
	over []byte
}

func (t *tty) Write(b []byte) (int, error) {
	n := len(b)
	if len(t.over) > 0 {
		b = append([]byte(nil), b...)
		if i := bytes.LastIndex(b, []byte(syncEnd)); i >= 0 { // show everything at once
			b = append(b[:i], b[i+len(syncEnd):]...)
			t.over = append(t.over, syncEnd...)
		}
		b = append(b, t.over...)
		t.over = nil
	}
	if _, err := t.Tty.Write(b); err != nil {
		return 0, err
	}
	return n, nil
}

type screen struct {
	tcell.Screen
	tty    *tty
	mode   colours
	theme  *view.Theme
	styles map[view.Style]tcell.Style
	last   []view.Overlay
	pics   pictures
}

func (s *screen) style(v view.Style) tcell.Style {
	if t, ok := s.styles[v]; ok {
		return t
	}
	t := tcell.StyleDefault.Bold(v.Bold).Italic(v.Italic).StrikeThrough(v.Strike).Underline(v.Under)
	switch s.mode {
	case full:
		t = t.Foreground(tcell.NewHexColor(int32(s.theme.RGB(v.FG)))).Background(tcell.NewHexColor(int32(s.theme.RGB(v.BG))))
	case by256:
		t = t.Foreground(tcell.PaletteColor(int(s.theme.Low(v.FG)))).Background(tcell.PaletteColor(int(s.theme.Low(v.BG))))
	case none:
		t = t.Reverse(v.Mark == view.Current || v.Mark == view.Match).Underline(v.Mark == view.Differs || v.Mark == view.Match)
	}
	s.styles[v] = t
	return t
}

// sgr is the same style as style gives, as a terminal command.
func (s *screen) sgr(v view.Style) string {
	p := "0"
	if v.Bold {
		p += ";1"
	}
	if v.Italic {
		p += ";3"
	}
	if v.Strike {
		p += ";9"
	}
	if v.Under {
		p += ";4"
	}
	switch s.mode {
	case full:
		fg, bg := s.theme.RGB(v.FG), s.theme.RGB(v.BG)
		p += fmt.Sprintf(";38;2;%d;%d;%d;48;2;%d;%d;%d", fg>>16, fg>>8&255, fg&255, bg>>16, bg>>8&255, bg&255)
	case by256:
		p += fmt.Sprintf(";38;5;%d;48;5;%d", s.theme.Low(v.FG), s.theme.Low(v.BG))
	case none:
		if v.Mark == view.Current || v.Mark == view.Match {
			p += ";7"
		}
		if v.Mark == view.Differs || v.Mark == view.Match {
			p += ";4"
		}
	}
	return "\x1b[" + p + "m"
}

// overlay writes characters whose width the terminal and tcell see
// differently. tcell holds ordinary characters in those cells. The real ones
// go over them at exact columns, and the cursor returns to where it was.
func (s *screen) overlay(f *view.Frame) []byte {
	if len(f.Over) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("\x1b7")
	for _, o := range f.Over {
		at := fmt.Sprintf("\x1b[%d;%dH", o.Y+1, o.X+1)
		b.WriteString(at + s.sgr(o.St) + strings.Repeat(" ", o.W) + at + o.S)
	}
	b.WriteString("\x1b8")
	return []byte(b.String())
}

func (s *screen) draw(f *view.Frame) {
	if f.Theme != s.theme {
		s.theme = f.Theme
		clear(s.styles)
		s.pics.again = true // the cells below them are written
	}
	for i, c := range f.C {
		if c.S != "" {
			s.Put(i%f.W, i/f.W, c.S, s.style(c.St))
		}
	}
	s.ShowCursor(f.CurX, f.CurY) // -1 hides it
	s.tty.over = append(s.pics.update(f), s.overlay(f)...)
	s.Show()
	if len(s.tty.over) > 0 { // tcell had nothing to write
		o := s.tty.over
		s.tty.over = nil
		s.tty.Tty.Write(o)
	}
}

var names = map[tcell.Key]string{
	tcell.KeyDown: "down", tcell.KeyUp: "up", tcell.KeyLeft: "left", tcell.KeyRight: "right",
	tcell.KeyPgDn: "pgdown", tcell.KeyPgUp: "pgup", tcell.KeyHome: "home", tcell.KeyEnd: "end",
	tcell.KeyEnter: "enter", tcell.KeyTab: "tab", tcell.KeyEscape: "esc", tcell.KeyBackspace: "backspace",
}

func name(e *tcell.EventKey) string {
	k := e.Str()
	if n, ok := names[e.Key()]; ok {
		k = n
	} else if e.Key() >= tcell.KeyCtrlA && e.Key() <= tcell.KeyCtrlZ {
		k = "ctrl+" + string(rune('a'+e.Key()-tcell.KeyCtrlA))
	} else if k == " " {
		k = "space"
	}
	if e.Modifiers()&tcell.ModAlt != 0 {
		k = "alt+" + k
	}
	return k
}

// Run shows the view until the user quits. It returns the signal that stopped
// it, if there was one. The terminal is restored in every case.
func Run(a *view.App, wake <-chan struct{}) (sig os.Signal, err error) {
	dev, err := tcell.NewDevTty()
	if err != nil {
		return nil, errors.New("inloop needs a terminal: " + err.Error())
	}
	s := &screen{tty: &tty{Tty: dev}, mode: detect(), styles: map[view.Style]tcell.Style{}}
	var opts []tcell.TerminfoScreenOption
	if s.mode == full { // tcell looks only at COLORTERM, and would send the nearest of 256
		opts = append(opts, tcell.OptColors(1<<24))
	}
	if s.Screen, err = tcell.NewTerminfoScreenFromTty(s.tty, opts...); err != nil {
		return nil, err
	}
	if err = s.Init(); err != nil {
		return nil, err
	}
	defer func() {
		s.wipe()
		s.Fini()
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v", r)
			if os.Getenv("INLOOP_TRACE") != "" {
				panic(r)
			}
		}
	}()
	s.EnableMouse(tcell.MouseButtonEvents | tcell.MouseDragEvents)
	s.EnablePaste()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(stop)
	s.pics.on = canPictures()
	a.Resize(s.Size())
	a.SetCell(s.cell())
	a.Start()
	h := handler{a: a, s: s}
	for !a.Quit {
		f := a.Frame()
		s.draw(f)
		h.drawn(f)
		select {
		case ev := <-s.EventQ():
			h.handle(ev)
		case <-wake:
			a.Run()
		case sig = <-stop:
			return sig, nil
		}
		for more := true; more && !a.Quit && a.Edit == nil; { // draw once for everything that waits
			select {
			case ev := <-s.EventQ():
				h.handle(ev)
			case <-wake:
				a.Run()
			default:
				more = false
			}
		}
		if a.Edit != nil {
			e := a.Edit
			a.Edit = nil
			s.wipe()
			if err := s.Suspend(); err != nil {
				return nil, err
			}
			note, failed := edit(e)
			if err := s.Resume(); err != nil {
				return nil, err
			}
			s.Sync()
			h.down = false
			a.Resize(s.Size())
			a.SetCell(s.cell())
			a.Edited(note, failed)
		}
	}
	return nil, nil
}

type handler struct {
	a       *view.App
	s       *screen
	down    bool // the button is held
	pasting bool
	debug
}

func (h *handler) handle(ev tcell.Event) {
	h.event(ev)
	switch e := ev.(type) {
	case *tcell.EventResize:
		h.a.Resize(e.Size())
		h.a.SetCell(h.s.cell())
		h.s.pics.wiped = true // tcell clears the screen
	case *tcell.EventPaste:
		h.pasting = e.Start()
	case *tcell.EventKey:
		if h.pasting && !h.a.Typing() {
			return // pasted text must not act as commands
		}
		k := name(e)
		if h.pasting && (k == "enter" || k == "tab") {
			k = "space"
		}
		h.a.Key(k)
	case *tcell.EventMouse:
		x, y := e.Position()
		b := e.Buttons()
		switch {
		case b&tcell.WheelUp != 0:
			h.a.Mouse(x, y, "up")
		case b&tcell.WheelDown != 0:
			h.a.Mouse(x, y, "down")
		case b&tcell.Button1 != 0 && !h.down:
			h.a.Mouse(x, y, "left")
		case b&tcell.Button1 != 0:
			h.a.Mouse(x, y, "drag")
		case h.down:
			h.a.Mouse(x, y, "release")
		}
		h.down = b&tcell.Button1 != 0
	}
}
