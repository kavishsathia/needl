package test

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests stand in front of the real pylsp. PYLSP says where it is, if it
// isn't on the PATH.
func pylsp(t *testing.T) string {
	p := os.Getenv("PYLSP")
	if p == "" {
		p, _ = exec.LookPath("pylsp")
	}
	if p == "" {
		t.Skip("no pylsp; set PYLSP to run this")
	}
	return p
}

// child gives the process of the server behind needl.
func (e *editor) child() int {
	out, _ := exec.Command("pgrep", "-P", strconv.Itoa(e.cmd.Process.Pid)).Output()
	for _, f := range strings.Fields(string(out)) {
		pid, _ := strconv.Atoi(f)
		return pid
	}
	return 0
}

func startWith(t *testing.T) *repo {
	server := pylsp(t)
	r := newRepo(t)
	r.write("load.py", strings.Replace(load, "SEED = 7", "import os\n\nSEED = 7", 1)) // os isn't used: pyflakes complains
	r.write("model.py", model)
	r.add("A", "load.py", "fillna")
	idea := r.add("random", "", "")
	r.add("S", "load.py", "random_state=SEED", "--rests-on", r.ids["A"], "--rests-on", idea)
	r.commit("one")
	r.openWith([]string{"--with", "'" + server + "'"}, "load.py", "model.py")
	return r
}

func (e *editor) all(f string) (needl, theirs int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, d := range e.diags[e.uri(f)] {
		if d.Source == "needl" {
			needl++
		} else {
			theirs++
		}
	}
	return
}

func TestWithPylsp(t *testing.T) {
	t.Parallel()
	r := startWith(t)
	e := r.editor
	for _, c := range []string{"completionProvider", "renameProvider", "referencesProvider", "signatureHelpProvider"} {
		if e.caps[c] == nil {
			t.Errorf("pylsp's %s got lost", c)
		}
	}
	has := func(needl, theirs int) func() bool {
		return func() bool { a, b := e.all("load.py"); return a == needl && b == theirs }
	}
	if !e.until(has(0, 1)) {
		t.Errorf("pyflakes' warning is missing: %v", e.diags)
	}
	e.change("load.py", strings.Replace(e.docs["load.py"], "median()", "mean()", 1))
	if !e.until(has(1, 1)) {
		t.Errorf("not both kinds of diagnostics: %v", e.diags)
	}
	e.change("load.py", strings.Replace(e.docs["load.py"], "import os\n\n", "", 1))
	if !e.until(has(1, 0)) {
		t.Errorf("only needl's should be left: %v", e.diags)
	}

	// A hover of both, of one, of the other.
	at := func(line int, char int) string {
		m := e.ask("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": e.uri("load.py")}, "position": pos{line, char}})
		var h struct{ Contents struct{ Value string } }
		jsonInto(m.Result, &h)
		return h.Contents.Value
	}
	seed := e.lineOf("load.py", "random_state")
	h := at(seed, strings.Index("    test = df.sample(frac=0.2, random_state=SEED)", "SEED")+1)
	if !strings.Contains(h, "**S**") {
		t.Errorf("no note in the hover:\n%s", h)
	}
	if h := at(e.lineOf("load.py", "def load"), 5); !strings.Contains(h, "load(path)") {
		t.Errorf("pylsp's own hover is gone:\n%s", h)
	}
	r2 := e.ask("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": e.uri("load.py")}, "position": pos{e.lineOf("load.py", "return df"), 13}})
	if !strings.Contains(string(r2.Result), `"items"`) && !strings.Contains(string(r2.Result), `"label"`) {
		t.Errorf("no completions: %.300s", r2.Result)
	}

	// The definition of SEED is SEED; a word without one leads to linked notes.
	def := func(line, char int) string {
		return string(e.ask("textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": e.uri("load.py")}, "position": pos{line, char}}).Result)
	}
	if d := def(seed, 45); !strings.Contains(d, `"line":`+strconv.Itoa(e.lineOf("load.py", "SEED = 7"))) {
		t.Errorf("the definition of SEED is %s", d)
	}
	if d := def(seed, 10); !strings.Contains(d, `"line":`+strconv.Itoa(e.lineOf("load.py", "fillna"))) {
		t.Errorf("an equals sign leads to %s", d)
	}
	// Commands of both.
	e.choose("load.py", e.lineOf("load.py", "fillna"), "Still holds")
	if !e.until(has(0, 0)) {
		t.Errorf("still squiggles: %v", e.diags)
	}
}

func TestTheOtherServerCrashes(t *testing.T) {
	t.Parallel()
	r := startWith(t)
	e := r.editor
	theirs := func() bool { _, n := e.all("load.py"); return n == 1 }
	if !e.until(theirs) {
		t.Fatal("pylsp isn't there")
	}
	first := e.child()
	syscall.Kill(first, syscall.SIGKILL)
	line := e.lineOf("load.py", "fillna")
	from := time.Now()
	if h := e.hover("load.py", line); !strings.Contains(h, "**A**") {
		t.Errorf("no hover after the crash:\n%s", h)
	}
	if d := time.Since(from); d > 3*time.Second {
		t.Errorf("the hover took %v", d)
	}
	e.change("load.py", strings.Replace(e.docs["load.py"], "median()", "mean()", 1))
	ok := false
	for end := time.Now().Add(20 * time.Second); !ok && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		a, b := e.all("load.py")
		ok = a == 1 && b == 1 && e.child() != first && e.child() != 0
	}
	if !ok {
		t.Errorf("pylsp didn't come back with the text as it is now: %v", e.diags)
	}
	m := e.ask("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": e.uri("load.py")}, "position": pos{e.lineOf("load.py", "def load"), 5}})
	if !strings.Contains(string(m.Result), "load(path)") {
		t.Errorf("its hover after the restart: %s", m.Result)
	}
}

func TestTheOtherServerKeepsCrashing(t *testing.T) {
	t.Parallel()
	r := startWith(t)
	e := r.editor
	from, last := time.Now(), 0
	for {
		// The one that was killed may be listed for a moment longer.
		pid := e.child()
		for end := time.Now().Add(6 * time.Second); (pid == 0 || pid == last) && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			pid = e.child()
		}
		if pid == 0 || pid == last {
			break
		}
		syscall.Kill(pid, syscall.SIGKILL)
		if last = pid; time.Since(from) > time.Minute {
			t.Fatal("needl starts it again and again")
		}
	}
	if e.child() != 0 {
		t.Error("needl still starts it")
	}
	r.replace("load.py", "median()", "mean()")
	r.needs("needl alone", "A: changed")
	m := e.ask("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": e.uri("load.py")}, "position": pos{1, 1}})
	if m.Error != nil || string(m.Result) != "null" {
		t.Errorf("a request for the other server gets %s", m.Result)
	}
}

func TestTheOtherServerIsSlow(t *testing.T) {
	t.Parallel()
	r := startWith(t)
	e := r.editor
	if !e.until(func() bool { _, n := e.all("load.py"); return n == 1 }) {
		t.Fatal("pylsp isn't there")
	}
	pid := e.child()
	syscall.Kill(pid, syscall.SIGSTOP)
	line := e.lineOf("load.py", "fillna")
	from := time.Now()
	if h := e.hover("load.py", line); !strings.Contains(h, "**A**") {
		t.Errorf("no hover:\n%s", h)
	}
	if d := time.Since(from); d > 3*time.Second {
		t.Errorf("the hover took %v", d)
	}
	r.replace("load.py", "median()", "mean()")
	r.needs("squiggles don't wait", "A: changed")
	syscall.Kill(pid, syscall.SIGCONT)
	if h := e.ask("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": e.uri("load.py")}, "position": pos{e.lineOf("load.py", "def load"), 5}}); !strings.Contains(string(h.Result), "load(path)") {
		t.Errorf("pylsp doesn't answer any more: %s", h.Result)
	}
}

func TestNoOtherServer(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write("load.py", load)
	r.add("A", "load.py", "fillna")
	r.openWith([]string{"--with", "there-is-no-such-server --flag"}, "load.py")
	r.sees("needl goes on without it", "A")
}
