package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// inner is another language server that needl stands in front of. Everything
// passes through; hovers, lenses, actions and diagnostics are joined.
//
// Its goroutines only put functions into events, which the server's loop runs.
type inner struct {
	s      *server
	argv   []string
	events chan func()

	run     int // counts the processes that were started
	cmd     *exec.Cmd
	ended   chan struct{} // closed when the process is gone
	to      *conn
	ready   bool       // it answered initialize
	early   []*message // what came before that
	dead    bool       // given up
	crashes []time.Time

	hello   *message        // the client's initialize
	caps    json.RawMessage // the answer that the client got
	can     map[string]json.RawMessage
	waiting map[string]*waiting        // requests of the client that it hasn't answered
	asking  map[string]json.RawMessage // its requests to the client: its own id by ours
	asked   int
}

type waiting struct {
	id   json.RawMessage
	join func(json.RawMessage) any // nil if needl has nothing to add
	some bool
	then func(*message) // needl's own question, nil if the process ended
}

const (
	patience  = 2 * time.Second  // how long needl holds back its own answer
	helloTime = 30 * time.Second // how long the other server may take to start
	restarts  = 5                // in crashTime, before needl goes on alone
	crashTime = 3 * time.Minute
)

func newInner(s *server, with string) (*inner, error) {
	argv, err := splitWords(with)
	if err != nil {
		return nil, err
	}
	return &inner{s: s, argv: argv, events: make(chan func(), 64), waiting: map[string]*waiting{}, asking: map[string]json.RawMessage{}, can: map[string]json.RawMessage{}}, nil
}

// splitWords splits a command line at spaces, with quotes as in a shell.
func splitWords(s string) ([]string, error) {
	var res []string
	var b strings.Builder
	var quote rune
	in := false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			b.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				res = append(res, b.String())
				b.Reset()
				in = false
			}
		default:
			b.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("--with has an open quote: %s", s)
	}
	if in {
		res = append(res, b.String())
	}
	if len(res) == 0 {
		return nil, errors.New("--with needs the command of a language server")
	}
	return res, nil
}

func (i *inner) start() error {
	i.run++
	run := i.run
	cmd := exec.Command(i.argv[0], i.argv[1:]...)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan struct{})
	i.cmd, i.to, i.ready, i.ended = cmd, newConn(stdin), false, ended
	go func() {
		r := bufio.NewReader(stdout)
		for {
			m, err := readMessage(r)
			if err != nil {
				io.Copy(io.Discard, r)
				break
			}
			i.events <- func() {
				if run == i.run {
					i.got(m)
				}
			}
		}
		err := cmd.Wait()
		close(ended)
		i.events <- func() {
			if run == i.run {
				i.gone(err)
			}
		}
	}()
	return nil
}

func (i *inner) name() string { return i.argv[0] }

// stop ends the process, politely first.
func (i *inner) stop() {
	i.run++ // whatever it still says doesn't matter
	if i.cmd == nil || i.dead {
		return
	}
	go func() { // keep taking what it says, so that it can finish
		for range i.events {
		}
	}()
	i.to.close()
	select {
	case <-i.ended:
	case <-time.After(time.Second):
		i.cmd.Process.Kill()
	}
}

func (i *inner) after(d time.Duration, f func()) {
	time.AfterFunc(d, func() { i.events <- f })
}

// initialize starts the server and answers the client with what both can do.
func (i *inner) initialize(m *message, own map[string]any) {
	i.hello = &message{ID: m.ID, Method: m.Method, Params: m.Params}
	answer := func(theirs json.RawMessage) {
		i.caps = i.joinCaps(theirs, own)
		i.s.client.send(&message{ID: m.ID, Result: i.caps})
	}
	again := i.cmd != nil && !i.dead && i.ready
	if !again {
		if err := i.start(); err != nil {
			i.dead = true
			i.s.log(fmt.Sprintf("needl can't start %s and goes on without it: %v", i.name(), err))
			answer(nil)
			return
		}
	}
	key := string(m.ID)
	run := i.run
	i.waiting[key] = &waiting{id: m.ID, join: func(theirs json.RawMessage) any {
		if len(theirs) == 0 && again && i.caps != nil {
			// The page of a browser was loaded again, and this server only
			// wants to be greeted once.
			return i.caps
		}
		i.ready = true
		i.caps = i.joinCaps(theirs, own)
		for _, e := range i.early {
			i.to.send(e)
		}
		i.early = nil
		return i.caps
	}}
	i.to.send(&message{ID: m.ID, Method: m.Method, Params: m.Params})
	i.after(helloTime, func() {
		if i.run == run && !i.ready && i.waiting[key] != nil {
			delete(i.waiting, key)
			i.giveUp("didn't start in time")
			answer(nil)
		}
	})
}

// joinCaps adds what needl can do to what the other server can do.
func (i *inner) joinCaps(theirs json.RawMessage, own map[string]any) json.RawMessage {
	var res map[string]json.RawMessage
	json.Unmarshal(theirs, &res)
	if res == nil {
		res = map[string]json.RawMessage{}
	}
	caps := map[string]json.RawMessage{}
	json.Unmarshal(res["capabilities"], &caps)
	i.can = map[string]json.RawMessage{}
	for k, v := range caps {
		i.can[k] = v
	}
	var enc string
	if json.Unmarshal(caps["positionEncoding"], &enc) == nil && enc != "" {
		i.s.encoding = enc
	}

	// How the client sends changes is up to the other server.
	sync := map[string]json.RawMessage{}
	var kind int
	if json.Unmarshal(caps["textDocumentSync"], &kind) == nil {
		sync["change"] = raw(kind)
		sync["save"] = raw(map[string]bool{"includeText": false})
	} else {
		json.Unmarshal(caps["textDocumentSync"], &sync)
		json.Unmarshal(sync["change"], &kind)
	}
	if kind == 0 {
		sync["change"] = raw(2)
	}
	if s := string(sync["save"]); s == "" || s == "false" || s == "null" {
		sync["save"] = raw(map[string]bool{"includeText": false})
	}
	sync["openClose"] = raw(true)
	caps["textDocumentSync"] = raw(sync)

	caps["hoverProvider"] = raw(true)
	caps["definitionProvider"] = raw(true)
	for _, k := range []string{"codeLensProvider", "documentLinkProvider"} {
		if !i.has(k) {
			caps[k] = raw(own[k])
		}
	}
	var act struct {
		CodeActionKinds []string `json:"codeActionKinds"`
		ResolveProvider bool     `json:"resolveProvider"`
	}
	if !i.has("codeActionProvider") {
		caps["codeActionProvider"] = raw(own["codeActionProvider"])
	} else if json.Unmarshal(caps["codeActionProvider"], &act) == nil && len(act.CodeActionKinds) > 0 && !slices.Contains(act.CodeActionKinds, "quickfix") {
		act.CodeActionKinds = append(act.CodeActionKinds, "quickfix")
		caps["codeActionProvider"] = raw(act)
	}
	var exe struct {
		Commands []string `json:"commands"`
	}
	json.Unmarshal(caps["executeCommandProvider"], &exe)
	exe.Commands = append(exe.Commands, ownCommands...)
	caps["executeCommandProvider"] = raw(exe)
	res["capabilities"] = raw(caps)
	res["serverInfo"] = raw(map[string]string{"name": "needl with " + i.name(), "version": i.s.version})
	return raw(res)
}

func (i *inner) has(cap string) bool {
	v := string(i.can[cap])
	return v != "" && v != "false" && v != "null"
}

func (i *inner) send(m *message) {
	switch {
	case i.dead || i.to == nil:
	case !i.ready:
		i.early = append(i.early, m)
	default:
		i.to.send(m)
	}
}

// pass hands a message of the client over as it is.
func (i *inner) pass(m *message) {
	if m.request() {
		if i.dead {
			i.s.client.send(&message{ID: m.ID})
			return
		}
		i.waiting[string(m.ID)] = &waiting{id: m.ID}
	}
	i.send(&message{ID: m.ID, Method: m.Method, Params: m.Params})
	if m.Method == "shutdown" {
		i.after(patience, func() { i.finish(string(m.ID), nil) })
	}
}

var provider = map[string]string{
	"textDocument/hover":      "hoverProvider",
	"textDocument/codeLens":   "codeLensProvider",
	"textDocument/codeAction": "codeActionProvider",
	"textDocument/definition": "definitionProvider",
}

// ask hands a request over and joins the answer with needl's own. If needl has
// something to say it doesn't wait long.
func (i *inner) ask(m *message, some bool, join func(json.RawMessage) any) {
	if i.dead || i.ready && !i.has(provider[m.Method]) {
		i.s.reply(m, join(nil))
		return
	}
	key := string(m.ID)
	w := &waiting{id: m.ID, join: join, some: some}
	i.waiting[key] = w
	i.send(&message{ID: m.ID, Method: m.Method, Params: m.Params})
	if some {
		i.after(patience, func() {
			if i.waiting[key] == w {
				i.finish(key, nil)
			}
		})
	}
}

func (i *inner) finish(key string, m *message) {
	w := i.waiting[key]
	if w == nil {
		return
	}
	delete(i.waiting, key)
	switch {
	case w.then != nil:
		w.then(m)
	case w.join != nil && (m == nil || m.Error == nil || w.some):
		var theirs json.RawMessage
		if m != nil {
			theirs = m.Result
		}
		i.s.client.send(&message{ID: w.id, Result: raw(w.join(theirs))})
	case m == nil:
		i.s.client.send(&message{ID: w.id})
	default:
		i.s.client.send(&message{ID: w.id, Result: m.Result, Error: m.Error})
	}
}

// got handles a message of the other server.
func (i *inner) got(m *message) {
	switch {
	case m.response():
		i.finish(string(m.ID), m)
	case m.request():
		i.asked++
		id := "inner-" + strconv.Itoa(i.run) + "-" + strconv.Itoa(i.asked)
		i.asking[id] = m.ID
		i.s.client.send(&message{ID: raw(id), Method: m.Method, Params: m.Params})
	case m.Method == "textDocument/publishDiagnostics":
		var p struct {
			URI         string          `json:"uri"`
			Diagnostics json.RawMessage `json:"diagnostics"`
		}
		json.Unmarshal(m.Params, &p)
		if d := i.s.docs[p.URI]; d != nil && !d.page {
			d.theirs = p.Diagnostics
			i.s.send(d)
			return
		}
		fallthrough
	default:
		i.s.client.send(&message{Method: m.Method, Params: m.Params})
	}
}

// answered takes the client's answer to a request of the other server.
func (i *inner) answered(id string, m *message) {
	if orig, ok := i.asking[id]; ok {
		delete(i.asking, id)
		i.send(&message{ID: orig, Result: m.Result, Error: m.Error})
	}
}

// gone is called when the process ended by itself.
func (i *inner) gone(err error) {
	if i.s.down {
		for _, k := range keysOf(i.waiting) {
			i.finish(k, nil)
		}
		i.dead = true
		return
	}
	why := "stopped"
	if err != nil {
		why = "stopped: " + err.Error()
	}
	hello := !i.ready
	helloKey := string(i.hello.ID)
	for _, k := range keysOf(i.waiting) {
		if hello && k == helloKey {
			continue
		}
		if w := i.waiting[k]; w.join != nil || w.then != nil {
			i.finish(k, nil)
			continue
		}
		// "The content changed": clients ask again and don't bother anybody.
		i.finish(k, &message{Error: &rpcError{Code: -32801, Message: i.name() + " " + why}})
	}
	clear(i.asking)
	for _, d := range i.s.docs {
		d.theirs = nil
	}
	now := time.Now()
	i.crashes = append(slices.DeleteFunc(i.crashes, func(t time.Time) bool { return now.Sub(t) > crashTime }), now)
	if len(i.crashes) > restarts || hello && i.waiting[helloKey] != nil {
		w := i.waiting[helloKey]
		delete(i.waiting, helloKey)
		i.giveUp(why)
		if hello && w != nil {
			i.s.client.send(&message{ID: w.id, Result: raw(w.join(nil))})
		}
		return
	}
	i.s.log(fmt.Sprintf("%s %s; needl starts it again", i.name(), why))
	i.ready = false
	i.run++
	run := i.run
	i.after(time.Duration(len(i.crashes))*300*time.Millisecond, func() {
		if i.run == run {
			i.revive()
		}
	})
}

func (i *inner) giveUp(why string) {
	i.dead = true
	i.early = nil
	i.run++
	if i.cmd != nil && i.cmd.Process != nil {
		i.cmd.Process.Kill()
	}
	i.s.log(fmt.Sprintf("%s %s; needl goes on without it", i.name(), why))
	for _, k := range keysOf(i.waiting) {
		i.finish(k, nil)
	}
}

// revive starts the process again and brings it to where the last one was.
func (i *inner) revive() {
	if err := i.start(); err != nil {
		i.giveUp("can't be started: " + err.Error())
		return
	}
	// Documents are opened again below; what the client said about them since
	// is in there already.
	i.early = slices.DeleteFunc(i.early, func(m *message) bool { return strings.HasPrefix(m.Method, "textDocument/did") })
	id := raw("needl-hello-" + strconv.Itoa(i.run))
	i.waiting[string(id)] = &waiting{id: id, then: func(m *message) {
		if m == nil || m.Error != nil {
			return // gone again, which is counted there
		}
		i.ready = true
		i.to.send(&message{Method: "initialized", Params: raw(map[string]any{})})
		for _, d := range i.s.docs {
			if !d.page {
				i.to.send(&message{Method: "textDocument/didOpen", Params: raw(map[string]any{"textDocument": map[string]any{
					"uri": d.uri, "languageId": d.lang, "version": d.version, "text": d.content}})})
			}
		}
		for _, e := range i.early {
			i.to.send(e)
		}
		i.early = nil
	}}
	i.to.send(&message{ID: id, Method: "initialize", Params: i.hello.Params})
}

func keysOf[V any](m map[string]V) []string {
	var res []string
	for k := range m {
		res = append(res, k)
	}
	slices.Sort(res)
	return res
}
