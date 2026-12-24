// Package lsp is the language server: it shows notes in an editor, and can stand
// in front of the language's own server.
package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// message is any JSON-RPC message. Which fields are set says what it is.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (m *message) request() bool  { return m.Method != "" && len(m.ID) > 0 }
func (m *message) response() bool { return m.Method == "" && len(m.ID) > 0 }

// readMessage reads one message with its header.
func readMessage(r *bufio.Reader) (*message, error) {
	size := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			if size >= 0 {
				break
			}
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(k, "Content-Length") {
			if size, err = strconv.Atoi(strings.TrimSpace(v)); err != nil || size < 0 {
				return nil, fmt.Errorf("bad header %q", line)
			}
		}
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	m := &message{}
	if err := json.Unmarshal(b, m); err != nil {
		return nil, fmt.Errorf("bad message: %w", err)
	}
	return m, nil
}

// conn writes messages to the other side, one at a time, without holding up the
// server when the other side is slow to read.
type conn struct {
	mu    sync.Mutex
	more  *sync.Cond
	queue [][]byte
	done  bool
	idle  chan struct{}
}

func newConn(w io.Writer) *conn {
	c := &conn{idle: make(chan struct{})}
	c.more = sync.NewCond(&c.mu)
	go func() {
		defer close(c.idle)
		for {
			c.mu.Lock()
			for len(c.queue) == 0 && !c.done {
				c.more.Wait()
			}
			if len(c.queue) == 0 {
				c.mu.Unlock()
				return
			}
			b := c.queue[0]
			c.queue = c.queue[1:]
			c.mu.Unlock()
			if _, err := w.Write(b); err != nil {
				return
			}
		}
	}()
	return c
}

func (c *conn) send(m *message) {
	m.JSONRPC = "2.0"
	if m.response() && m.Result == nil && m.Error == nil {
		m.Result = json.RawMessage("null")
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	c.mu.Lock()
	c.queue = append(c.queue, append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(b))), b...))
	c.mu.Unlock()
	c.more.Signal()
}

func (c *conn) close() {
	c.mu.Lock()
	c.done = true
	c.mu.Unlock()
	c.more.Signal()
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// The parts of LSP that needl uses.

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type span struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type location struct {
	URI   string `json:"uri"`
	Range span   `json:"range"`
}

type related struct {
	Location location `json:"location"`
	Message  string   `json:"message"`
}

type diagnostic struct {
	Range    span           `json:"range"`
	Severity int            `json:"severity"`
	Code     string         `json:"code"`
	Source   string         `json:"source"`
	Message  string         `json:"message"`
	Related  []related      `json:"relatedInformation,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
}

type lspCommand struct {
	Title     string `json:"title"`
	Command   string `json:"command"`
	Arguments []any  `json:"arguments,omitempty"`
}

type codeLens struct {
	Range   span           `json:"range"`
	Command lspCommand     `json:"command"`
	Data    map[string]any `json:"data,omitempty"`
}

type codeAction struct {
	Title       string            `json:"title"`
	Kind        string            `json:"kind"`
	Diagnostics []json.RawMessage `json:"diagnostics,omitempty"`
	Command     lspCommand        `json:"command"`
	Data        map[string]any    `json:"data,omitempty"`
}

// filePath gives the path in a file: or notebook cell address, or "".
func filePath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Path == "" {
		return ""
	}
	switch u.Scheme {
	case "file", "vscode-notebook-cell", "vscode-notebook":
	default:
		return ""
	}
	p := u.Path
	if len(p) > 2 && p[0] == '/' && p[2] == ':' { // /c:/dir
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

func fileURI(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	return strings.NewReplacer("(", "%28", ")", "%29").Replace(u.String())
}

// width is how long a line is in the units that the client counts in.
func width(s, encoding string) int {
	switch encoding {
	case "utf-8":
		return len(s)
	case "utf-32":
		return utf8.RuneCountInString(s)
	}
	n := 0
	for _, r := range s {
		if n++; r > 0xffff {
			n++
		}
	}
	return n
}

// offset turns a position into an index into the text.
func offset(text string, p position, encoding string) int {
	i := 0
	for range p.Line {
		n := strings.IndexByte(text[i:], '\n')
		if n < 0 {
			return len(text)
		}
		i += n + 1
	}
	end := len(text)
	if n := strings.IndexByte(text[i:], '\n'); n >= 0 {
		end = i + n
	}
	for c := p.Character; c > 0 && i < end; {
		r, n := utf8.DecodeRuneInString(text[i:end])
		switch encoding {
		case "utf-8":
			c -= n
		case "utf-32":
			c--
		default:
			if c--; r > 0xffff {
				c--
			}
		}
		i += n
	}
	return i
}
