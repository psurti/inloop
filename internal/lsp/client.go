package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Pool holds the servers that run on one folder.
type Pool struct {
	mu sync.Mutex
	m  map[*Server]*client
}

// get gives the running server, or starts it.
func (p *Pool) get(s *Server, root string) (*client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.m[s]; c != nil {
		select {
		case <-c.dead: // it has crashed, or could not start
		default:
			return c, nil
		}
	}
	c, err := start(s, root)
	if err != nil {
		return nil, err
	}
	if p.m == nil {
		p.m = map[*Server]*client{}
	}
	p.m[s] = c
	return c, nil
}

// Close ends the servers. The next question starts them again.
func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.m {
		c.stop()
	}
	p.m = nil
}

type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *failure        `json:"error,omitempty"`
}

type failure struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type client struct {
	s    *Server
	root string
	cmd  *exec.Cmd

	out   chan []byte
	dead  chan struct{} // closed when the server has ended
	ready chan struct{} // closed when it takes questions
	read  chan struct{} // closed when it has read the project

	mu      sync.Mutex
	why     error // why it ended
	last    string
	n       int
	calls   map[string]chan message
	sent    map[string]string // the text of each file that the server was told
	version int
	can     map[string]json.RawMessage
	bytes   bool // columns count bytes, and not UTF-16 units
	once    sync.Once
}

func start(s *Server, root string) (*client, error) {
	words, err := s.find()
	if err != nil {
		return nil, err
	}
	c := &client{s: s, root: root, out: make(chan []byte, 64), dead: make(chan struct{}), ready: make(chan struct{}),
		read: make(chan struct{}), calls: map[string]chan message{}, sent: map[string]string{}}
	if s.loaded == nil {
		c.hasRead()
	}
	c.cmd = exec.Command(words[0], words[1:]...)
	c.cmd.Dir = root
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // without the user's terminal, and with a group to end
	in, err := c.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c.cmd.Stderr = &tail{c: c}
	c.cmd.WaitDelay = time.Second
	if err := c.cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s does not start: %w", s.Name, err)
	}
	go func() {
		for {
			select {
			case b := <-c.out:
				if _, err := fmt.Fprintf(in, "Content-Length: %d\r\n\r\n%s", len(b), b); err != nil {
					return
				}
			case <-c.dead:
				return
			}
		}
	}()
	go func() {
		err := c.listen(bufio.NewReader(out))
		c.kill(syscall.SIGKILL) // it has closed its output, or sent nonsense
		c.cmd.Wait()
		c.mu.Lock()
		if c.why == nil {
			c.why = fmt.Errorf("%s has stopped", s.Name)
			if err != nil && err != io.EOF {
				c.why = fmt.Errorf("%s has stopped: %w", s.Name, err)
			} else if c.last != "" {
				c.why = fmt.Errorf("%s has stopped: %s", s.Name, c.last)
			}
		}
		c.mu.Unlock()
		close(c.dead)
	}()
	go c.greet()
	return c, nil
}

// tail keeps the last line that the server writes about its problems.
type tail struct {
	c    *client
	line []byte
}

func (t *tail) Write(b []byte) (int, error) {
	for _, x := range b {
		if x != '\n' {
			if len(t.line) < 500 {
				t.line = append(t.line, x)
			}
			continue
		}
		if s := strings.TrimSpace(string(t.line)); s != "" {
			t.c.mu.Lock()
			t.c.last = s
			t.c.mu.Unlock()
		}
		t.line = t.line[:0]
	}
	return len(b), nil
}

func (c *client) hasRead() { c.once.Do(func() { close(c.read) }) }

func (c *client) kill(s syscall.Signal) { syscall.Kill(-c.cmd.Process.Pid, s) }

func (c *client) stop() {
	c.mu.Lock()
	if c.why == nil {
		c.why = errors.New(c.s.Name + " was ended")
	}
	c.mu.Unlock()
	select {
	case <-c.dead:
		return // its number may belong to another program by now
	default:
	}
	c.kill(syscall.SIGTERM)
	go func() {
		select {
		case <-c.dead:
		case <-time.After(time.Second):
			c.kill(syscall.SIGKILL)
		}
	}()
}

func (c *client) reason() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.why
}

func (c *client) send(m message) {
	m.Version = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	select {
	case c.out <- b:
	case <-c.dead:
	}
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only values made here are given
	}
	return b
}

func (c *client) tell(method string, params any) {
	c.send(message{Method: method, Params: raw(params)})
}

// call asks a question and waits for the answer.
func (c *client) call(ctx context.Context, method string, params, result any) error {
	c.mu.Lock()
	c.n++
	id := strconv.Itoa(c.n)
	got := make(chan message, 1)
	c.calls[id] = got
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.calls, id)
		c.mu.Unlock()
	}()
	c.send(message{ID: json.RawMessage(id), Method: method, Params: raw(params)})
	select {
	case m := <-got:
		if m.Error != nil {
			return fmt.Errorf("%s: %s", c.s.Name, m.Error.Message)
		}
		if err := json.Unmarshal(m.Result, result); err != nil && len(m.Result) > 0 {
			return fmt.Errorf("inloop cannot read the answer of %s", c.s.Name)
		}
		return nil
	case <-c.dead:
		return c.reason()
	case <-ctx.Done():
		c.tell("$/cancelRequest", map[string]any{"id": json.RawMessage(id)})
		return ctx.Err()
	}
}

const largest = 256 << 20 // of one message

func (c *client) listen(r *bufio.Reader) error {
	for {
		h, err := textproto.NewReader(r).ReadMIMEHeader()
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(h.Get("Content-Length"))
		if err != nil || n < 0 || n > largest {
			return errors.New("it does not follow the protocol")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return err
		}
		var m message
		if json.Unmarshal(b, &m) != nil {
			return errors.New("it does not follow the protocol")
		}
		switch {
		case m.Method == "":
			c.mu.Lock()
			got := c.calls[string(m.ID)]
			delete(c.calls, string(m.ID))
			c.mu.Unlock()
			if got != nil {
				got <- m
			}
		case len(m.ID) > 0:
			a := c.answer(m)
			go c.send(a) // reading must go on, or both could wait for each other
		case c.s.loaded != nil && c.s.loaded(m.Method, m.Params):
			c.hasRead()
		}
	}
}

// answer replies to a question of the server.
func (c *client) answer(m message) message {
	r := message{ID: m.ID, Result: json.RawMessage("null")}
	switch m.Method {
	case "workspace/configuration":
		var p struct{ Items []struct{ Section string } }
		json.Unmarshal(m.Params, &p)
		vs := make([]any, len(p.Items))
		for i, x := range p.Items {
			vs[i] = c.s.settings[x.Section]
		}
		r.Result = raw(vs)
	case "workspace/workspaceFolders":
		r.Result = raw(c.folders())
	case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create", "window/showMessageRequest":
	default:
		r.Result, r.Error = nil, &failure{-32601, "inloop does not do this"}
	}
	return r
}

func address(path string) string { return (&url.URL{Scheme: "file", Path: path}).String() }

func (c *client) folders() any {
	return []any{map[string]any{"uri": address(c.root), "name": "inloop"}}
}

// greet agrees with the server on what both can do.
func (c *client) greet() {
	var got struct {
		Capabilities map[string]json.RawMessage
	}
	// A link names the word itself. A plain location can be the whole function.
	link := map[string]any{"linkSupport": true}
	err := c.call(context.Background(), "initialize", map[string]any{
		"processId":  syscall.Getpid(), // it ends when inloop does
		"clientInfo": map[string]any{"name": "inloop"},
		"rootUri":    address(c.root), "workspaceFolders": c.folders(),
		"initializationOptions": c.s.options,
		"capabilities": map[string]any{
			"general":      map[string]any{"positionEncodings": []string{"utf-8", "utf-16"}},
			"workspace":    map[string]any{"configuration": true, "workspaceFolders": true},
			"textDocument": map[string]any{"definition": link, "implementation": link, "references": map[string]any{}, "callHierarchy": map[string]any{}},
			"experimental": map[string]any{"serverStatusNotification": true},
		},
	}, &got)
	if err != nil {
		c.mu.Lock()
		if c.why == nil {
			c.why = err
		}
		c.mu.Unlock()
		c.kill(syscall.SIGKILL)
		return
	}
	c.can = got.Capabilities
	c.bytes = string(got.Capabilities["positionEncoding"]) == `"utf-8"`
	c.tell("initialized", map[string]any{})
	if c.s.settings != nil {
		c.tell("workspace/didChangeConfiguration", map[string]any{"settings": c.s.settings})
	}
	close(c.ready)
	if c.s.patience > 0 {
		time.AfterFunc(c.s.patience, c.hasRead)
	}
}
