package test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInit(t *testing.T) {
	r := start(t)
	hub := filepath.Join(t.TempDir(), "hub.git")
	r.git("init", "-q", "--bare", hub)
	r.git("remote", "add", "origin", hub)
	before := r.git("config", "--local", "--list")
	out := r.needl("init")
	if strings.Count(out, "would: ") != 4 || !strings.Contains(out, "Nothing was changed") {
		t.Errorf("init says\n%s", out)
	}
	if r.read("AGENTS.md") != "" || r.git("config", "--local", "--list") != before || r.git("status", "--short") != "" {
		t.Error("init changed something without being told to")
	}
	r.write("CLAUDE.md", "# Rules\n\nBe kind.")
	hook := filepath.Join(r.dir, ".git", "hooks", "post-commit")
	os.WriteFile(hook, []byte("#!/bin/sh\necho mine > hook.txt\nexit 0\n"), 0o755)
	r.needl("init", "--yes")
	if s := r.read("CLAUDE.md"); !strings.HasPrefix(s, "# Rules\n\nBe kind.\n\n<!-- needl -->") || r.read("AGENTS.md") != "" {
		t.Errorf("CLAUDE.md is\n%s", s)
	}
	if out := r.needl("init"); strings.Contains(out, "would") {
		t.Errorf("a second init still wants to\n%s", out)
	}
	r.git("fetch", "-q") // there is nothing yet, and that is fine

	// The hook settles by itself, and the old hook still runs.
	os.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	r.add("B", "load.py", "df.sample")
	r.commit("with a hook")
	if n := r.git("notes", "--ref", "needl", "show", "HEAD"); !strings.Contains(n, `"title":"B"`) {
		t.Errorf("the commit has %q", n)
	}
	if r.read("hook.txt") != "mine\n" {
		t.Error("the old hook doesn't run any more")
	}
	// git copies the notes itself.
	r.git("commit", "-q", "--amend", "-m", "amended")
	if n := r.git("notes", "--ref", "needl", "show", "HEAD"); !strings.Contains(n, `"title":"B"`) {
		t.Errorf("after amending the commit has %q", n)
	}
	r.git("push", "-q", "-u", "origin", "main")
	r.needl("sync")

	// In another clone with these settings, git pull is enough.
	o := &repo{t: t, dir: filepath.Join(t.TempDir(), "o"), ids: r.ids}
	r.git("clone", "-q", hub, o.dir)
	o.needl("init", "--git")
	o.git("fetch", "-q")
	o.sees("after a plain fetch", "A", "B")
	r.add("C", "load.py", "df.drop")
	r.commit("c")
	r.git("push", "-q")
	r.needl("sync")
	o.git("pull", "-q")
	o.sees("after a plain pull", "A", "B", "C")
}

func TestWhatIsRefused(t *testing.T) {
	r := start(t)
	add := func(why string) []string {
		return []string{"add", "load.py", "--at", "fillna", "--title", "Median", "--why", why}
	}
	r.refuses("--why is missing", "add", "load.py", "--at", "fillna", "--title", "Median")
	r.refuses("--title is missing", "add", "load.py", "--at", "fillna", "--why", reason)
	r.refuses("too short", add("because ages are skewed")...)
	r.refuses("what the code does", add("Fills the missing ages in df with the median of the ages.")...)
	r.refuses("what the code does", add("This line calls fillna on ages and sets the age column of df to the result.")...)
	r.refuses("2 lines of load.py have the text", "add", "load.py", "--at", "ages", "--title", "x", "--why", reason)
	r.refuses("no line", "add", "load.py", "--at", "nothing like it", "--title", "x", "--why", reason)
	r.refuses("lines 1 to 16", "add", "load.py:99", "--title", "x", "--why", reason)
	r.refuses("is empty. Point", "add", "load.py:2", "--title", "x", "--why", reason)
	r.refuses("there is no file", "add", "nope.py:1", "--title", "x", "--why", reason)
	r.refuses("outside", "add", "/etc/passwd:1", "--title", "x", "--why", reason)
	r.refuses("which lines", "add", "load.py", "--title", "x", "--why", reason)
	r.refuses("--instead is missing", "decide", "load.py:9", "--question", "q?", "--chose", "a: it is what the field uses")
	r.refuses("needs a name and a reason", "decide", "load.py:9", "--question", "q?", "--chose", "Use readings from 00:00 to 18:00 since later ones come too late", "--instead", "b: it is slower by far")
	r.refuses("long for a name", "decide", "load.py:9", "--question", "q?", "--chose", "Use the mean of all readings of the same station on the same day because this is what gardeners look at: yes it is", "--instead", "b: it is slower by far")
	r.refuses("doesn't say why", "decide", "load.py:9", "--question", "q?", "--chose", "a: better", "--instead", "b: it is slower by far")
	r.refuses("no --wyh", "add", "load.py:9", "--wyh", "x")
	r.refuses("no command", "ad")
	r.refuses("no note zzz", "show", "zzzzzz")
	r.refuses("nobody needs", "retire", r.ids["A"])
	r.refuses("Put quotes", "add", "load.py:9", "fills", "ages")
	r.sees("none of that left a trace", "A")

	n := &repo{t: t, dir: t.TempDir()}
	n.refuses("git init", "list")
}

// Claude Code doesn't read AGENTS.md if there is a CLAUDE.md that doesn't import it.
func TestInitReachesEveryAgent(t *testing.T) {
	for _, x := range []struct {
		have map[string]string
		want []string
	}{
		{nil, []string{"AGENTS.md"}},
		{map[string]string{"AGENTS.md": "a\n"}, []string{"AGENTS.md"}},
		{map[string]string{"CLAUDE.md": "c\n"}, []string{"CLAUDE.md"}},
		{map[string]string{"AGENTS.md": "a\n", "CLAUDE.md": "c\n"}, []string{"AGENTS.md", "CLAUDE.md"}},
		{map[string]string{"AGENTS.md": "a\n", ".claude/CLAUDE.md": "c\n"}, []string{"AGENTS.md", ".claude/CLAUDE.md"}},
		{map[string]string{"AGENTS.md": "a\n", "CLAUDE.md": "@AGENTS.md\n"}, []string{"AGENTS.md"}},
	} {
		r := newRepo(t)
		for name, text := range x.have {
			r.write(name, text)
		}
		r.needl("init", "--agent-file")
		r.needl("init", "--agent-file")
		for _, name := range []string{"AGENTS.md", "CLAUDE.md", ".claude/CLAUDE.md"} {
			want := 0
			if slices.Contains(x.want, name) {
				want = 1
			}
			if n := strings.Count(r.read(name), "<!-- needl -->"); n != want {
				t.Errorf("with %q, %s has the paragraph %d times, want %d", x.have, name, n, want)
			}
		}
	}
}
