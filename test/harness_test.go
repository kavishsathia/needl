// Package test runs the real needl command and the real git in temporary
// repositories, with an editor beside them that speaks LSP to `needl lsp`.
package test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "needl-test-")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "needl")
	if out, err := exec.Command("go", "build", "-o", binary, "..").CombinedOutput(); err != nil {
		panic(string(out))
	}
	// No maintenance, because it would still write while a test removes its folder.
	config := filepath.Join(dir, "gitconfig")
	os.WriteFile(config, []byte("[user]\n\tname = Ada\n\temail = ada@example.org\n[init]\n\tdefaultBranch = main\n[advice]\n\tdetachedHead = false\n[protocol \"file\"]\n\tallow = always\n[maintenance]\n\tauto = false\n"), 0o644)
	os.Setenv("GIT_CONFIG_GLOBAL", config)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("NEEDL_AGENT", "tester")
	os.Setenv("NEEDL", binary)                                            // for examples/build.sh
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH")) // for hooks
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		os.Unsetenv(v)
	}
	// Each test has a few processes of its own, so two at a time are enough.
	flag.Parse()
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "test.parallel" })
	if !given {
		flag.Set("test.parallel", "2")
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// repo is a working tree.
type repo struct {
	t      *testing.T
	dir    string
	editor *editor
	ids    map[string]string // by title
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir(), ids: map[string]string{}}
	r.git("init", "-q")
	return r
}

func (r *repo) run(name string, args ...string) (string, int) {
	r.t.Helper()
	out, errs, code := r.apart(name, args...)
	return out + errs, code
}

// apart keeps what goes to stdout and to stderr apart.
func (r *repo) apart(name string, args ...string) (string, string, int) {
	r.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true")
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	code := cmd.ProcessState.ExitCode()
	if err != nil && code < 0 {
		r.t.Fatalf("%s %v: %v", name, args, err)
	}
	return out.String(), errs.String(), code
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	out, code := r.run("git", args...)
	if code != 0 {
		r.t.Fatalf("git %s: exit code %d\n%s", strings.Join(args, " "), code, out)
	}
	return strings.TrimSpace(out)
}

// needl runs a needl command that has to succeed.
func (r *repo) needl(args ...string) string {
	r.t.Helper()
	out, code := r.run(binary, args...)
	if code != 0 {
		r.t.Fatalf("needl %s: exit code %d\n%s", strings.Join(args, " "), code, out)
	}
	return out
}

// refuses runs a needl command that has to fail and say these words.
func (r *repo) refuses(words string, args ...string) {
	r.t.Helper()
	out, code := r.run(binary, args...)
	if code != 2 || !strings.Contains(out, words) {
		r.t.Errorf("needl %s: exit code %d, want 2 and %q in\n%s", strings.Join(args, " "), code, words, out)
	}
}

func (r *repo) write(name, content string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) read(name string) string {
	b, err := os.ReadFile(filepath.Join(r.dir, name))
	if err != nil {
		return ""
	}
	return string(b)
}

func (r *repo) replace(name, old, new string) {
	r.t.Helper()
	s := r.read(name)
	if !strings.Contains(s, old) {
		r.t.Fatalf("%q is not in %s", old, name)
	}
	r.write(name, strings.Replace(s, old, new, 1))
}

func (r *repo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

const reason = "Because a reviewer of the first paper found that the opposite choice hides the effect we measure."

type noteJSON struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Why      string   `json:"why"`
	Draft    bool     `json:"draft"`
	RestsOn  []string `json:"rests_on"`
	UsedBy   []string `json:"used_by"`
	Decision *struct {
		Choice  string
		Options []struct{ Name, Because string }
	} `json:"decision"`
	Where *struct {
		Path     string
		Cell     int
		From, To int
		Gone     bool
	} `json:"where"`
	Reasons []struct{ Kind, Says, Note string } `json:"reasons"`
}

func (n noteJSON) kinds() string {
	var ks []string
	for _, r := range n.Reasons {
		ks = append(ks, r.Kind)
	}
	return strings.Join(ks, " ")
}

// add writes a note on the line that has some text; without a file it is an idea.
func (r *repo) add(title, file, at string, more ...string) string {
	r.t.Helper()
	args := []string{"idea", "--title", title, "--why", reason, "--json"}
	if file != "" {
		args = append([]string{"add", file, "--at", at}, args[1:]...)
	}
	return r.keep(append(args, more...))
}

func (r *repo) decide(title, file, at string, more ...string) string {
	r.t.Helper()
	return r.keep(append([]string{"decide", file, "--at", at, "--question", title, "--json",
		"--chose", "median: a few very old patients pull the mean up", "--instead", "mean: six years too high because of outliers",
		"--instead", "drop: loses a fifth of the test set"}, more...))
}

func (r *repo) keep(args []string) string {
	r.t.Helper()
	var n noteJSON
	out, errs, code := r.apart(binary, args...)
	if code != 0 || !strings.HasPrefix(out, "{") {
		r.t.Fatalf("needl %q: exit code %d: %s%s", args, code, out, errs)
	}
	if err := json.Unmarshal([]byte(out), &n); err != nil {
		r.t.Fatalf("%v in %s", err, out)
	}
	r.ids[n.Title] = n.ID
	return n.ID
}

func (r *repo) notes() []noteJSON {
	r.t.Helper()
	var ns []noteJSON
	out, errs, code := r.apart(binary, "list", "--json")
	if err := json.Unmarshal([]byte(out), &ns); err != nil || code != 0 {
		r.t.Fatalf("exit code %d, %v in %s%s", code, err, out, errs)
	}
	return ns
}

func (r *repo) idea(title string) bool {
	return slices.ContainsFunc(r.notes(), func(n noteJSON) bool { return n.Title == title && n.Where == nil })
}

func (r *repo) note(title string) noteJSON {
	r.t.Helper()
	for _, n := range r.notes() {
		if n.Title == title {
			return n
		}
	}
	r.t.Fatalf("no note %q here", title)
	return noteJSON{}
}

// backlog gives what needs an answer, as "title: kinds", sorted, and checks the exit code.
func (r *repo) backlog() []string {
	r.t.Helper()
	out, _, code := r.apart(binary, "backlog", "--json")
	var b struct {
		Notes      []noteJSON                     `json:"notes"`
		LeftBehind []struct{ Title, From string } `json:"left_behind"`
	}
	if err := json.Unmarshal([]byte(out), &b); err != nil {
		r.t.Fatalf("%v in %s", err, out)
	}
	res := []string{}
	for _, n := range b.Notes {
		res = append(res, n.Title+": "+n.kinds())
	}
	for _, x := range b.LeftBehind {
		res = append(res, x.Title+": left behind on "+x.From)
	}
	if want := min(len(res), 1); code != want {
		r.t.Errorf("needl backlog has %d items and exit code %d", len(res), code)
	}
	slices.Sort(res)
	return res
}

// sees checks that exactly these notes are visible: on the command line, and in
// the editor if one is open. An editor doesn't show ideas, so they are written
// with a star in front.
func (r *repo) sees(step string, want ...string) {
	r.t.Helper()
	var all, code []string
	for _, w := range want {
		all = append(all, strings.TrimPrefix(w, "*"))
		if !strings.HasPrefix(w, "*") {
			code = append(code, w)
		}
	}
	slices.Sort(all)
	slices.Sort(code)
	got := []string{}
	for _, n := range r.notes() {
		got = append(got, n.Title)
	}
	slices.Sort(got)
	if !slices.Equal(got, all) {
		r.t.Errorf("%s: needl list has %q, want %q", step, got, all)
	}
	if r.editor == nil {
		return
	}
	r.editor.reload()
	var shown []string
	if !r.editor.until(func() bool {
		shown = r.editor.titles()
		return slices.Equal(shown, code)
	}) {
		r.t.Errorf("%s: the editor shows %q, want %q", step, shown, code)
	}
}

func (r *repo) needs(step string, want ...string) {
	r.t.Helper()
	if want == nil {
		want = []string{}
	}
	slices.Sort(want)
	if got := r.backlog(); !slices.Equal(got, want) {
		r.t.Errorf("%s: the backlog has %q, want %q", step, got, want)
	}
	if r.editor == nil {
		return
	}
	r.editor.reload()
	var code []string
	for _, w := range want {
		// A squiggle has the code of the first reason, and says all of them.
		if title, kinds, _ := strings.Cut(w, ": "); !strings.Contains(kinds, "left behind") && !r.idea(title) {
			first, _, _ := strings.Cut(kinds, " ")
			code = append(code, title+": "+first)
		}
	}
	var got []string
	if !r.editor.until(func() bool {
		got = r.editor.squiggles()
		return slices.Equal(got, code)
	}) {
		r.t.Errorf("%s: the editor squiggles %q, want %q", step, got, code)
	}
}

// editor is a client of `needl lsp`, as small as one can be.
type editor struct {
	t     *testing.T
	r     *repo
	cmd   *exec.Cmd
	in    io.WriteCloser
	args  []string
	mu    sync.Mutex
	write sync.Mutex
	next  int
	ans   map[string]chan rpc
	diags map[string][]diag
	shown []rpc // window/showDocument
	said  []string
	docs  map[string]string
	vers  int
	caps  map[string]any
}

type rpc struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type pos struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type rng struct {
	Start pos `json:"start"`
	End   pos `json:"end"`
}

type diag struct {
	Range    rng    `json:"range"`
	Severity int    `json:"severity"`
	Code     any    `json:"code"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

// open starts an editor with these files.
func (r *repo) open(files ...string) *editor {
	return r.openWith(nil, files...)
}

func (r *repo) openWith(args []string, files ...string) *editor {
	r.t.Helper()
	e := &editor{t: r.t, r: r, args: args, ans: map[string]chan rpc{}, diags: map[string][]diag{}, docs: map[string]string{}}
	e.cmd = exec.Command(binary, append([]string{"lsp"}, args...)...)
	e.cmd.Dir = r.dir
	e.cmd.Stderr = os.Stderr
	e.in, _ = e.cmd.StdinPipe()
	out, _ := e.cmd.StdoutPipe()
	if err := e.cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	go e.listen(bufio.NewReader(out))
	res := e.ask("initialize", map[string]any{"processId": nil, "rootUri": "file://" + r.dir, "capabilities": map[string]any{
		"textDocument": map[string]any{"codeLens": map[string]any{}, "publishDiagnostics": map[string]any{"relatedInformation": true}, "definition": map[string]any{"dynamicRegistration": true},
			"hover": map[string]any{"contentFormat": []string{"markdown"}}},
		"workspace": map[string]any{"codeLens": map[string]any{"refreshSupport": true}},
		"window":    map[string]any{"showDocument": map[string]any{"support": true}},
	}})
	var init struct{ Capabilities map[string]any }
	json.Unmarshal(res.Result, &init)
	e.caps = init.Capabilities
	e.tell("initialized", map[string]any{})
	for _, f := range files {
		e.openFile(f)
	}
	r.editor = e
	r.t.Cleanup(e.close)
	return e
}

func (e *editor) close() {
	if e.in == nil {
		return
	}
	e.ask("shutdown", nil)
	e.tell("exit", nil)
	e.in.Close()
	e.in = nil
	done := make(chan error, 1)
	go func() { done <- e.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			e.t.Errorf("needl lsp: %v", err)
		}
	case <-time.After(5 * time.Second):
		e.t.Error("needl lsp doesn't stop")
		e.cmd.Process.Kill()
	}
	if e.r.editor == e {
		e.r.editor = nil
	}
}

func (e *editor) uri(file string) string { return "file://" + filepath.Join(e.r.dir, file) }

func (e *editor) openFile(f string) {
	e.docs[f] = e.r.read(f)
	e.vers++
	e.tell("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": e.uri(f), "languageId": "python", "version": e.vers, "text": e.docs[f]}})
}

func (e *editor) listen(r *bufio.Reader) {
	for {
		size := 0
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if l = strings.TrimSpace(l); l == "" {
				break
			}
			if v, ok := strings.CutPrefix(l, "Content-Length: "); ok {
				size, _ = strconv.Atoi(v)
			}
		}
		b := make([]byte, size)
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		var m rpc
		if err := json.Unmarshal(b, &m); err != nil {
			e.t.Errorf("not JSON: %s", b)
			return
		}
		e.mu.Lock()
		switch {
		case m.Method == "":
			if c := e.ans[string(m.ID)]; c != nil {
				c <- m
			}
		case m.Method == "textDocument/publishDiagnostics":
			var p struct {
				URI         string
				Diagnostics []diag
			}
			json.Unmarshal(m.Params, &p)
			e.diags[p.URI] = p.Diagnostics
		case m.Method == "window/logMessage" || m.Method == "window/showMessage" || m.Method == "window/showMessageRequest":
			e.said = append(e.said, string(m.Params))
		case len(m.ID) > 0:
			if m.Method == "window/showDocument" {
				e.shown = append(e.shown, m)
			}
			go e.send(rpc{ID: m.ID, Result: json.RawMessage(`{"success":true}`)})
		}
		e.mu.Unlock()
	}
}

func (e *editor) send(m rpc) {
	m.JSONRPC = "2.0"
	b, _ := json.Marshal(m)
	e.write.Lock()
	defer e.write.Unlock()
	if e.in != nil {
		fmt.Fprintf(e.in, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
}

func (e *editor) tell(method string, params any) {
	b, _ := json.Marshal(params)
	e.send(rpc{Method: method, Params: b})
}

func (e *editor) ask(method string, params any) rpc {
	e.t.Helper()
	b, _ := json.Marshal(params)
	e.mu.Lock()
	e.next++
	id := strconv.Itoa(e.next)
	c := make(chan rpc, 1)
	e.ans[id] = c
	e.mu.Unlock()
	e.send(rpc{ID: json.RawMessage(id), Method: method, Params: b})
	select {
	case m := <-c:
		return m
	case <-time.After(20 * time.Second):
		e.t.Fatalf("no answer to %s", method)
	}
	return rpc{}
}

// until waits for something to come true.
func (e *editor) until(f func() bool) bool {
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return true
		}
	}
	return f()
}

// change puts new text into the buffer, as one edit of the part that differs.
func (e *editor) change(f, text string) {
	old := e.docs[f]
	if old == text {
		return
	}
	a := 0
	for a < len(old) && a < len(text) && old[a] == text[a] {
		a++
	}
	z := 0
	for z < len(old)-a && z < len(text)-a && old[len(old)-1-z] == text[len(text)-1-z] {
		z++
	}
	at := func(i int) pos {
		return pos{strings.Count(old[:i], "\n"), i - strings.LastIndex(old[:i], "\n") - 1}
	}
	e.docs[f] = text
	e.vers++
	e.tell("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": e.uri(f), "version": e.vers},
		"contentChanges": []any{map[string]any{"range": rng{at(a), at(len(old) - z)}, "text": text[a : len(text)-z]}}})
}

// reload reads files that changed on disk again, as editors do.
func (e *editor) reload() {
	for f := range e.docs {
		e.change(f, e.r.read(f))
	}
}

func (e *editor) save(f string) {
	e.r.write(f, e.docs[f])
	e.tell("textDocument/didSave", map[string]any{"textDocument": map[string]any{"uri": e.uri(f)}, "text": e.docs[f]})
}

type lens struct {
	Range   rng `json:"range"`
	Command struct {
		Title     string
		Command   string
		Arguments []map[string]string
	} `json:"command"`
}

func (e *editor) lenses(f string) []lens {
	var ls []lens
	m := e.ask("textDocument/codeLens", map[string]any{"textDocument": map[string]any{"uri": e.uri(f)}})
	json.Unmarshal(m.Result, &ls)
	return ls
}

func bare(title string) string {
	title, _, _ = strings.Cut(title, " → ")
	title, _, _ = strings.Cut(title, " (")
	return title
}

// titles gives the notes that the lenses show, in all open files.
func (e *editor) titles() []string {
	var res []string
	for f := range e.docs {
		for _, l := range e.lenses(f) {
			res = append(res, bare(l.Command.Title))
		}
	}
	slices.Sort(res)
	return res
}

// squiggles gives the diagnostics as "title: first kind".
func (e *editor) squiggles() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var res []string
	for f := range e.docs {
		for _, d := range e.diags[e.uri(f)] {
			if d.Source == "needl" && !strings.HasSuffix(d.Message, "changed too.") {
				t := strings.TrimPrefix(d.Message, "“")
				t, _, _ = strings.Cut(t, "”")
				res = append(res, fmt.Sprintf("%s: %v", t, d.Code))
			}
		}
	}
	slices.Sort(res)
	return res
}

func (e *editor) hover(f string, line int) string {
	m := e.ask("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": e.uri(f)}, "position": pos{line, 5}})
	var h struct {
		Contents struct{ Kind, Value string }
	}
	json.Unmarshal(m.Result, &h)
	return h.Contents.Value
}

type action struct {
	Title       string
	Kind        string
	Diagnostics []diag
	Command     struct {
		Command   string
		Arguments []map[string]string
	}
}

func (e *editor) actions(f string, line int) []action {
	p := pos{line, 0}
	e.mu.Lock()
	ds := e.diags[e.uri(f)]
	e.mu.Unlock()
	m := e.ask("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": e.uri(f)}, "range": rng{p, p}, "context": map[string]any{"diagnostics": ds}})
	var as []action
	json.Unmarshal(m.Result, &as)
	return as
}

// choose runs the code action whose title starts with some words.
func (e *editor) choose(f string, line int, title string) rpc {
	e.t.Helper()
	var have []string
	for _, a := range e.actions(f, line) {
		if strings.HasPrefix(a.Title, title) {
			m := e.ask("workspace/executeCommand", map[string]any{"command": a.Command.Command, "arguments": a.Command.Arguments})
			if m.Error != nil {
				e.t.Errorf("%s: %s", title, m.Error.Message)
			}
			return m
		}
		have = append(have, a.Title)
	}
	e.t.Fatalf("no action %q on line %d of %s, only %q", title, line+1, f, have)
	return rpc{}
}

func (e *editor) lineOf(f, text string) int {
	e.t.Helper()
	i := strings.Index(e.docs[f], text)
	if i < 0 {
		e.t.Fatalf("%q is not in %s", text, f)
	}
	return strings.Count(e.docs[f][:i], "\n")
}

func jsonInto(b json.RawMessage, v any) error { return json.Unmarshal(b, v) }
