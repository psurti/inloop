package page

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Go cannot stop a function that takes too long, but the system can stop a
// process. Reading and drawing therefore happen in a second copy of inloop that
// has no screen and only sees the text it is given.
const (
	hidden       = "--hidden-copy"
	readTask     = "read"
	describeTask = "describe"
	drawTask     = "draw"
)

// Limit is how long a hidden copy may work. Only tests change it, before Child.
var Limit = 2 * time.Second

// Child does the work of a hidden copy, if this process is one. It must be
// called before anything else, and does not return in that case.
func Child() {
	if len(os.Args) != 3 || os.Args[1] != hidden {
		return
	}
	time.AfterFunc(Limit+Limit/2, func() { os.Exit(3) }) // inloop may have gone
	src, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(1)
	}
	var out any
	switch os.Args[2] {
	case readTask:
		out = Read(src)
	case describeTask:
		out = Describe(src)
	case drawTask:
		w, _ := strconv.Atoi(os.Getenv("COLUMNS"))
		if c := cellFromEnv(); c.W > 0 && c.H > 0 {
			look, _ := strconv.Atoi(os.Getenv(lookVar))
			out = drawPicture(string(src), w, c, Look(look))
		} else {
			out = drawDiagram(string(src), w)
		}
	case "stick": // for tests
		for {
		}
	default:
		os.Exit(2)
	}
	if gob.NewEncoder(os.Stdout).Encode(out) != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// Helper starts hidden copies. No more than a few run at once.
type Helper struct {
	ctx  context.Context
	free chan struct{}
}

// NewHelper makes a helper whose copies end with ctx.
func NewHelper(ctx context.Context) *Helper { return &Helper{ctx, make(chan struct{}, 4)} }

var errSlow = errors.New("it took more than two seconds")

func (h *Helper) run(task, in string, env []string, out any) (warned bool, err error) {
	select {
	case h.free <- struct{}{}:
	case <-h.ctx.Done():
		return false, h.ctx.Err()
	}
	defer func() { <-h.free }()
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(h.ctx, Limit)
	defer cancel()
	c := exec.CommandContext(ctx, exe, hidden, task)
	c.Env = append(os.Environ(), env...)
	c.Dir = "/"
	c.Stdin = strings.NewReader(in)
	c.WaitDelay = 200 * time.Millisecond
	var got, said bytes.Buffer
	c.Stdout, c.Stderr = &got, &said
	err = c.Run()
	if ctx.Err() != nil {
		return false, errSlow
	}
	if err == nil {
		err = gob.NewDecoder(&got).Decode(out)
	}
	if err != nil {
		return false, errors.New("an internal error")
	}
	return said.Len() > 0, nil
}

// Read finds the parts of a document.
func (h *Helper) Read(src string) (*Doc, error) {
	d := &Doc{}
	_, err := h.run(readTask, src, nil, d)
	return d, err
}

// Describe finds the parts of a pull request's description.
func (h *Helper) Describe(src string) (*Doc, error) {
	d := &Doc{}
	_, err := h.run(describeTask, src, nil, d)
	return d, err
}

// Draw draws a diagram. There is always a result, which may be a reason.
func (h *Helper) Draw(w Want) *Drawing {
	g := &Drawing{}
	env := []string{w.Cell.env(), "COLUMNS=" + strconv.Itoa(w.W), lookVar + "=" + strconv.Itoa(int(w.Look))}
	warned, err := h.run(drawTask, w.Src, env, g)
	switch {
	case err != nil && w.Cell != Cell{}: // text may be quicker, or avoid a mistake
		w.Cell, w.Look = Cell{}, Dark
		return h.Draw(w)
	case err != nil:
		return &Drawing{Reason: "This diagram could not be drawn: " + err.Error()}
	case warned && g.Reason == "":
		return &Drawing{Reason: incomplete}
	}
	return g
}
