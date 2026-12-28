package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	settleTime = 100 * time.Millisecond // how long typing has to stop
	watchTime  = 400 * time.Millisecond // how often git is looked at
)

// server is everything about one editor. Only the loop in Serve touches it.
type server struct {
	client   *conn
	version  string
	encoding string
	docs     map[string]*doc
	dirs     map[string]*workspace // by directory; nil if there is no repository
	roots    map[string]*workspace
	last     *workspace // where the reader was last; two worktrees can have the same note
	opened   int
	linkForm string

	hints      bool // show a quiet hint for each note
	canRelate  bool // related places in diagnostics
	canRefresh bool // code lenses can be asked for again
	canDefine  bool // definition can be registered for needl's pages only
	down       bool // shutdown was asked for

	asked  int
	waits  map[string]func(*message) // answers from the client that we wait for
	typing <-chan time.Time
	inner  *inner
}

// Options are the flags of `needl lsp`.
type Options struct {
	With    string // the command of another server to stand in front of
	Links   string // how links are written: file, command or hash
	Version string
}

// Serve talks to an editor until it goes away.
func Serve(in io.Reader, out io.Writer, o Options) error {
	if o.Links == "" {
		o.Links = "file"
	}
	with := o.With
	s := &server{client: newConn(out), version: o.Version, linkForm: o.Links, encoding: "utf-16", docs: map[string]*doc{}, dirs: map[string]*workspace{}, roots: map[string]*workspace{}, waits: map[string]func(*message){}}
	defer func() {
		s.client.close()
		select {
		case <-s.client.idle:
		case <-time.After(time.Second):
		}
	}()
	if with != "" {
		var err error
		if s.inner, err = newInner(s, with); err != nil {
			return err
		}
		defer s.inner.stop()
	}
	msgs := make(chan *message)
	end := make(chan error, 1)
	go func() {
		r := bufio.NewReader(in)
		for {
			m, err := readMessage(r)
			if err != nil {
				end <- err
				return
			}
			msgs <- m
		}
	}()
	watch := time.NewTicker(watchTime)
	defer watch.Stop()
	var theirs <-chan func()
	if s.inner != nil {
		theirs = s.inner.events
	}
	for {
		select {
		case m := <-msgs:
			if m.Method == "exit" {
				if s.inner != nil {
					s.inner.send(m)
				}
				if !s.down {
					return fmt.Errorf("the editor left without a shutdown")
				}
				return nil
			}
			s.handle(m)
		case f := <-theirs:
			f()
		case <-s.typing:
			s.typing = nil
			for _, ws := range s.roots {
				ws.check()
			}
			s.publish(false)
		case <-watch.C:
			s.look()
		case err := <-end:
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// look reads the notes again if git changed.
func (s *server) look() {
	changed := false
	for _, ws := range s.roots {
		if ws.busy() && ws.fingerprint() != ws.stamp {
			ws.load()
			changed = true
		}
	}
	if changed {
		s.publish(true)
	}
}

// busy says whether any document of the repository is open.
func (ws *workspace) busy() bool {
	for _, d := range ws.s.docs {
		if d.ws == ws {
			return true
		}
	}
	return false
}

func (s *server) ask(method string, params any, then func(*message)) {
	s.asked++
	id := "needl-" + strconv.Itoa(s.asked)
	if then != nil {
		s.waits[id] = then
	}
	s.client.send(&message{ID: raw(id), Method: method, Params: raw(params)})
}

func (s *server) tell(method string, params any) {
	s.client.send(&message{Method: method, Params: raw(params)})
}

func (s *server) log(text string) {
	s.tell("window/logMessage", map[string]any{"type": 2, "message": text})
}

// publish sends the diagnostics that changed. all also asks for code lenses again.
func (s *server) publish(all bool) {
	lenses := all
	for _, d := range s.docs {
		if d.page {
			if d.ws != nil && all {
				d.ws.savePage(strings.TrimSuffix(filepath.Base(d.rel), ".md"))
			}
			continue
		}
		if s.send(d) {
			lenses = true
		}
	}
	if lenses && s.canRefresh {
		s.ask("workspace/codeLens/refresh", nil, nil)
	}
}

// send publishes the diagnostics of one document if they aren't what the client has.
func (s *server) send(d *doc) bool {
	own := s.diagnostics(d)
	list := []json.RawMessage{}
	if d.theirs != nil {
		json.Unmarshal(d.theirs, &list)
	}
	for _, g := range own {
		list = append(list, raw(g))
	}
	b := raw(list)
	if string(b) == d.shown || d.shown == "" && len(list) == 0 && d.theirs == nil {
		return false
	}
	d.shown = string(b)
	s.tell("textDocument/publishDiagnostics", map[string]any{"uri": d.uri, "diagnostics": b})
	return true
}

type docParams struct {
	TextDocument struct {
		URI        string `json:"uri"`
		LanguageID string `json:"languageId"`
		Version    int    `json:"version"`
		Text       string `json:"text"`
	} `json:"textDocument"`
	Position       position `json:"position"`
	Range          span     `json:"range"`
	ContentChanges []struct {
		Range *span  `json:"range"`
		Text  string `json:"text"`
	} `json:"contentChanges"`
	Text    *string `json:"text"`
	Context struct {
		Only        []string          `json:"only"`
		Diagnostics []json.RawMessage `json:"diagnostics"`
	} `json:"context"`
}

func (s *server) handle(m *message) {
	if m.response() {
		var id string
		json.Unmarshal(m.ID, &id)
		if f := s.waits[id]; f != nil {
			delete(s.waits, id)
			f(m)
		} else if s.inner != nil {
			s.inner.answered(id, m)
		}
		return
	}
	var p docParams
	json.Unmarshal(m.Params, &p)
	d := s.docs[p.TextDocument.URI]
	switch m.Method {
	case "initialize":
		s.initialize(m)
		return
	case "initialized":
		if s.canDefine {
			sel := []map[string]string{{"pattern": "**/needl/pages/*.md"}}
			s.ask("client/registerCapability", map[string]any{"registrations": []any{
				map[string]any{"id": "needl-pages", "method": "textDocument/definition", "registerOptions": map[string]any{"documentSelector": sel}},
			}}, nil)
		}
	case "textDocument/didOpen":
		s.open(&p)
	case "textDocument/didChange":
		if d != nil {
			d.version = p.TextDocument.Version
			for _, c := range p.ContentChanges {
				if c.Range == nil {
					d.content = c.Text
					continue
				}
				from, to := offset(d.content, c.Range.Start, s.encoding), offset(d.content, c.Range.End, s.encoding)
				d.content = d.content[:from] + c.Text + d.content[max(from, to):]
			}
			d.text = nil
			s.typing = time.After(settleTime)
		}
	case "textDocument/didSave":
		if d != nil && d.ws != nil {
			if p.Text != nil {
				d.content, d.text = *p.Text, nil
			}
			d.ws.load() // a draft may have found its code
			s.publish(false)
		}
	case "textDocument/didClose":
		if d != nil {
			delete(s.docs, d.uri)
			if d.shown != "" && d.shown != "[]" {
				s.tell("textDocument/publishDiagnostics", map[string]any{"uri": d.uri, "diagnostics": []any{}})
			}
			s.typing = time.After(settleTime)
		}
	case "shutdown":
		s.down = true
		if s.inner == nil {
			s.reply(m, nil)
		}
	}
	if m.request() && s.own(m, &p, d) {
		return
	}
	if s.inner != nil {
		s.inner.pass(m)
		return
	}
	if m.request() && m.Method != "shutdown" {
		s.client.send(&message{ID: m.ID, Error: &rpcError{Code: -32601, Message: "needl doesn't do " + m.Method}})
	}
}

// own answers what needl knows, together with the other server if there is one.
func (s *server) own(m *message, p *docParams, d *doc) bool {
	if d != nil && d.ws != nil && (m.Method == "textDocument/hover" || m.Method == "textDocument/codeAction") {
		s.last = d.ws
	}
	switch m.Method {
	case "textDocument/hover":
		text := ""
		if d != nil {
			s.fresh()
			text = s.hover(d, p.Position.Line)
		}
		s.both(m, text != "", func(theirs json.RawMessage) any { return joinHover(theirs, text) })
	case "textDocument/codeLens":
		own := []codeLens{}
		if d != nil {
			s.fresh()
			own = s.lenses(d)
		}
		s.both(m, len(own) > 0, func(theirs json.RawMessage) any { return joinLists(theirs, raw(own)) })
	case "textDocument/codeAction":
		own := []codeAction{}
		if d != nil {
			s.fresh()
			own = s.actions(d, p.Range, p.Context.Only, p.Context.Diagnostics)
		}
		s.both(m, len(own) > 0, func(theirs json.RawMessage) any { return joinLists(theirs, raw(own)) })
	case "textDocument/documentLink":
		if d == nil || !d.page {
			if s.inner != nil {
				return false
			}
			s.reply(m, []docLink{})
			return true
		}
		s.reply(m, s.links(d))
	case "textDocument/definition":
		if d != nil && d.page {
			s.reply(m, s.jump(d, p.Position))
			return true
		}
		if s.inner == nil {
			s.reply(m, []location{})
			return true
		}
		own := []location{}
		if d != nil {
			s.fresh()
			own = s.linked(d, p.Position.Line)
		}
		s.both(m, len(own) > 0, func(theirs json.RawMessage) any {
			if t := strings.TrimSpace(string(theirs)); len(own) == 0 || t != "" && t != "null" && t != "[]" {
				return theirs
			}
			return own
		})
	case "codeLens/resolve", "codeAction/resolve":
		var x struct {
			Data struct {
				Needl bool `json:"needl"`
			} `json:"data"`
		}
		json.Unmarshal(m.Params, &x)
		if !x.Data.Needl && s.inner != nil {
			return false
		}
		s.reply(m, m.Params)
	case "workspace/executeCommand":
		var c struct {
			Command   string            `json:"command"`
			Arguments []json.RawMessage `json:"arguments"`
		}
		json.Unmarshal(m.Params, &c)
		if !strings.HasPrefix(c.Command, "needl.") {
			return false
		}
		s.fresh()
		res, err := s.execute(c.Command, c.Arguments)
		if err != nil {
			s.client.send(&message{ID: m.ID, Error: &rpcError{Code: -32803, Message: err.Error()}})
			return true
		}
		s.reply(m, res)
	default:
		return false
	}
	return true
}

// fresh makes sure that an answer is about the text and the notes as they are now.
func (s *server) fresh() {
	s.look()
	if s.typing == nil {
		return
	}
	s.typing = nil
	for _, ws := range s.roots {
		ws.check()
	}
	s.publish(false)
}

func (s *server) reply(m *message, result any) {
	s.client.send(&message{ID: m.ID, Result: raw(result)})
}

// both answers with what needl has, joined with the other server's answer.
func (s *server) both(m *message, some bool, join func(theirs json.RawMessage) any) {
	if s.inner == nil {
		s.reply(m, join(nil))
		return
	}
	s.inner.ask(m, some, join)
}

func joinHover(theirs json.RawMessage, own string) any {
	if own == "" {
		if theirs == nil {
			return nil
		}
		return theirs
	}
	var h struct {
		Contents json.RawMessage `json:"contents"`
	}
	json.Unmarshal(theirs, &h)
	if t := asMarkdown(h.Contents); t != "" {
		own = t + "\n\n---\n\n" + own
	}
	return map[string]any{"contents": map[string]string{"kind": "markdown", "value": own}}
}

// asMarkdown reads the four forms that a hover may have.
func asMarkdown(c json.RawMessage) string {
	var one struct{ Kind, Language, Value string }
	var many []json.RawMessage
	var str string
	switch {
	case len(c) == 0:
	case json.Unmarshal(c, &str) == nil:
		return strings.TrimSpace(str)
	case json.Unmarshal(c, &many) == nil:
		var parts []string
		for _, m := range many {
			if t := asMarkdown(m); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n\n")
	case json.Unmarshal(c, &one) == nil && strings.TrimSpace(one.Value) != "":
		switch {
		case one.Language != "":
			return "```" + one.Language + "\n" + one.Value + "\n```"
		case one.Kind == "plaintext":
			return "```text\n" + strings.TrimSpace(one.Value) + "\n```"
		}
		return strings.TrimSpace(one.Value)
	}
	return ""
}

func joinLists(theirs, own json.RawMessage) any {
	var a, b []json.RawMessage
	json.Unmarshal(theirs, &a)
	json.Unmarshal(own, &b)
	return append(append([]json.RawMessage{}, b...), a...)
}

// sameDir says whether two names are one folder, also if a link is on the way.
func sameDir(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return a == b || errA == nil && errB == nil && os.SameFile(x, y)
}

func (s *server) open(p *docParams) {
	t := p.TextDocument
	path := filePath(t.URI)
	if path == "" {
		return
	}
	s.opened++
	d := &doc{uri: t.URI, lang: t.LanguageID, version: t.Version, content: t.Text, order: s.opened}
	s.docs[t.URI] = d
	if dir := filepath.Dir(path); strings.HasSuffix(filepath.ToSlash(dir), "/needl/pages") {
		d.page = true
		d.rel = path
		for _, ws := range s.roots {
			if sameDir(filepath.Dir(ws.pageFile("x")), dir) {
				d.ws = ws
			}
		}
		return
	}
	if strings.HasPrefix(t.URI, "vscode-notebook-cell") {
		d.cell = true
		if m := cellHandle.FindStringSubmatch(t.URI); m != nil {
			d.order, _ = strconv.Atoi(m[1])
		}
	}
	d.ws, d.rel = s.openPath(path)
	if d.ws == nil {
		return
	}
	if d.ws.book == nil {
		d.ws.load()
	} else {
		d.ws.check()
	}
	if s.send(d) && s.canRefresh {
		s.ask("workspace/codeLens/refresh", nil, nil)
	}
}

func (s *server) initialize(m *message) {
	var p struct {
		Capabilities struct {
			TextDocument struct {
				CodeLens           *struct{} `json:"codeLens"`
				PublishDiagnostics struct {
					RelatedInformation bool `json:"relatedInformation"`
				} `json:"publishDiagnostics"`
				Definition struct {
					DynamicRegistration bool `json:"dynamicRegistration"`
				} `json:"definition"`
			} `json:"textDocument"`
			Workspace struct {
				CodeLens struct {
					RefreshSupport bool `json:"refreshSupport"`
				} `json:"codeLens"`
			} `json:"workspace"`
		} `json:"capabilities"`
		InitializationOptions struct {
			Hints *bool  `json:"hints"`
			Links string `json:"links"`
		} `json:"initializationOptions"`
	}
	json.Unmarshal(m.Params, &p)
	clear(s.docs) // a browser that was loaded again greets the same process again
	if l := p.InitializationOptions.Links; l == "file" || l == "command" || l == "hash" {
		s.linkForm = l
	}
	c := p.Capabilities
	s.hints = c.TextDocument.CodeLens == nil
	if h := p.InitializationOptions.Hints; h != nil {
		s.hints = *h
	}
	s.canRelate = c.TextDocument.PublishDiagnostics.RelatedInformation
	s.canRefresh = c.Workspace.CodeLens.RefreshSupport
	s.canDefine = c.TextDocument.Definition.DynamicRegistration
	caps := map[string]any{
		"textDocumentSync":       map[string]any{"openClose": true, "change": 2, "save": map[string]any{"includeText": true}},
		"hoverProvider":          true,
		"codeLensProvider":       map[string]any{},
		"codeActionProvider":     map[string]any{"codeActionKinds": []string{"quickfix"}},
		"documentLinkProvider":   map[string]any{},
		"executeCommandProvider": map[string]any{"commands": ownCommands},
	}
	if s.inner != nil {
		s.inner.initialize(m, caps)
		return
	}
	s.reply(m, map[string]any{"capabilities": caps, "serverInfo": map[string]string{"name": "needl", "version": s.version}})
}
