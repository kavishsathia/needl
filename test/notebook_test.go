package test

import (
	"encoding/json"
	"strings"
	"testing"
)

type cell struct {
	id, kind string
	src      string
}

// notebook writes cells the way Jupyter saves them.
func notebook(cells []cell) string {
	var out []any
	for _, c := range cells {
		m := map[string]any{"id": c.id, "cell_type": c.kind, "metadata": map[string]any{}, "source": strings.SplitAfter(c.src, "\n")}
		if c.kind == "code" {
			m["outputs"], m["execution_count"] = []any{}, nil
		}
		out = append(out, m)
	}
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetIndent("", " ")
	e.SetEscapeHTML(false)
	e.Encode(map[string]any{"cells": out, "metadata": map[string]any{}, "nbformat": 4, "nbformat_minor": 5})
	return b.String()
}

func bench() []cell {
	return []cell{
		{"c0", "markdown", "# Benchmark"},
		{"c1", "code", "%matplotlib inline\nimport pandas as pd\nruns = pd.read_csv(\"runs.csv\")"},
		{"c2", "code", "ok = runs[runs.seconds < 600]\nmean = ok.score.mean()\nprint(mean)"},
		{"c3", "code", "ok.score.hist(bins=40)"},
	}
}

func TestNotebookOnDisk(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	cells := bench()
	r.write("bench.ipynb", notebook(cells))
	r.keep([]string{"add", "bench.ipynb#3:1", "--title", "A", "--why", reason, "--json"})
	r.add("B", "bench.ipynb", "bins=40")
	r.commit("one")
	if w := r.note("A").Where; w.Cell != 3 || w.From != 1 {
		t.Errorf("A is at %+v", w)
	}
	r.needs("fine")
	set := func(step string, change func([]cell) []cell, want ...string) {
		t.Helper()
		r.write("bench.ipynb", notebook(change(bench())))
		r.needs(step, want...)
	}
	set("outputs and other cells", func(c []cell) []cell { c[1].src += "\nruns.head()"; return c })
	set("a new cell above", func(c []cell) []cell { return append([]cell{{"new", "code", "x = 1"}}, c...) })
	if w := r.note("A").Where; w.Cell != 4 {
		t.Errorf("after a new cell A is at %+v", w)
	}
	set("cells moved", func(c []cell) []cell { c[2], c[3] = c[3], c[2]; return c })
	set("the rest of the cell", func(c []cell) []cell {
		c[2].src = strings.Replace(c[2].src, "mean()", "median()", 1)
		return c
	}, "A: nearby")
	set("the line", func(c []cell) []cell { c[2].src = strings.Replace(c[2].src, "600", "60", 1); return c }, "A: changed")
	// JupyterLab leaves copies around. The code isn't alive in them.
	r.write(".ipynb_checkpoints/bench-checkpoint.ipynb", notebook(bench()))
	r.write(".virtual_documents/bench.ipynb", bench()[2].src)
	set("the cell is deleted", func(c []cell) []cell { return append(c[:2], c[3]) }, "A: gone")
	r.refuses("cells 1 to 3", "add", "bench.ipynb#9", "--title", "x", "--why", reason)
	r.refuses("inside a cell", "add", "bench.ipynb:3", "--title", "x", "--why", reason)
	r.write("bench.ipynb", notebook(bench()))
	r.keep([]string{"add", "bench.ipynb#3", "--title", "whole cell", "--why", reason, "--json"})
	if w := r.note("whole cell").Where; w.From != 1 || w.To != 3 {
		t.Errorf("the whole cell is %+v", w)
	}
}

// The three ways in which editors show a notebook to a language server.
func TestNotebookInEditors(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) *repo {
		r := newRepo(t)
		r.write("bench.ipynb", notebook(bench()))
		r.add("A", "bench.ipynb", "seconds < 600")
		r.add("B", "bench.ipynb", "bins=40", "--rests-on", r.ids["A"])
		r.commit("one")
		return r
	}
	open := func(r *repo, uri, text string) {
		r.editor.tell("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "python", "version": 1, "text": text}})
	}
	lenses := func(r *repo, uri string) []lens {
		var ls []lens
		jsonInto(r.editor.ask("textDocument/codeLens", map[string]any{"textDocument": map[string]any{"uri": uri}}).Result, &ls)
		return ls
	}
	replace := func(r *repo, uri, text string) {
		r.editor.tell("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2}, "contentChanges": []any{map[string]any{"text": text}}})
	}
	diags := func(r *repo, uri string) []diag {
		r.editor.mu.Lock()
		defer r.editor.mu.Unlock()
		return r.editor.diags[uri]
	}

	jupyter := func(t *testing.T, name string) { // one text, without the markdown cell
		r := setup(t)
		e := r.openWith([]string{"--links", "hash"})
		uri := e.uri(name)
		text := "\n\n\nget_ipython().run_line_magic(\"matplotlib\", \" inline\")\nimport pandas as pd\nruns = pd.read_csv(\"runs.csv\")\n\n\nok = runs[runs.seconds < 600]\nmean = ok.score.mean()\nprint(mean)\n\n\nok.score.hist(bins=40)\n"
		open(r, uri, text)
		ls := lenses(r, uri)
		if len(ls) != 2 || ls[0].Range.Start.Line != 8 || ls[1].Range.Start.Line != 13 {
			t.Errorf("lenses %+v", ls)
		}
		if h := e.hover(name, 13); !strings.Contains(h, "](#needl.follow:"+r.ids["A"]+")") {
			t.Errorf("the hover has other links:\n%s", h)
		}
		if ds := diags(r, uri); len(ds) != 0 {
			t.Errorf("squiggles in an unchanged notebook: %+v", ds)
		}
		m := e.ask("workspace/executeCommand", map[string]any{"command": "needl.follow", "arguments": []any{map[string]string{"id": r.ids["A"]}}})
		if s := string(m.Result); !strings.Contains(s, "bench.ipynb#cell=2") || !strings.Contains(s, `"line":0`) {
			t.Errorf("follow gives %s", s)
		}
		replace(r, uri, strings.Replace(text, "mean = ok", "print(1)\nmean = ok", 1))
		if !e.until(func() bool {
			ds := diags(r, uri)
			return len(ds) == 1 && ds[0].Code == "nearby" && ds[0].Range.Start.Line == 8
		}) {
			t.Errorf("a new line in the cell: %+v", diags(r, uri))
		}
		replace(r, uri, strings.Replace(text, "< 600", "< 60", 1))
		if !e.until(func() bool { ds := diags(r, uri); return len(ds) == 1 && ds[0].Code == "changed" }) {
			t.Errorf("another line in the cell: %+v", diags(r, uri))
		}
	}
	t.Run("JupyterLab", func(t *testing.T) { jupyter(t, "bench.ipynb") })
	// How it opens a notebook for a server that wants files on disk, like pylsp.
	t.Run("JupyterLabCopy", func(t *testing.T) { jupyter(t, ".virtual_documents/bench.ipynb") })
	t.Run("VSCode", func(t *testing.T) { // each cell on its own
		r := setup(t)
		e := r.openWith([]string{"--links", "command"})
		var uris []string
		for i, c := range bench() {
			uri := "vscode-notebook-cell:" + r.dir + "/bench.ipynb#W" + string(rune('0'+i)) + "sZmlsZQ%3D%3D"
			uris = append(uris, uri)
			open(r, uri, c.src)
		}
		if ls := lenses(r, uris[2]); len(ls) != 1 || ls[0].Range.Start.Line != 0 || bare(ls[0].Command.Title) != "A" {
			t.Errorf("lenses of the cell %+v", ls)
		}
		if ls := lenses(r, uris[1]); len(ls) != 0 {
			t.Errorf("lenses in another cell %+v", ls)
		}
		replace(r, uris[2], strings.Replace(bench()[2].src, "mean()", "median()", 1))
		if !e.until(func() bool { ds := diags(r, uris[2]); return len(ds) == 1 && ds[0].Code == "nearby" }) {
			t.Errorf("nearby in the cell: %+v", diags(r, uris[2]))
		}
		m := e.ask("workspace/executeCommand", map[string]any{"command": "needl.follow", "arguments": []any{map[string]string{"id": r.ids["B"]}}})
		if s := string(m.Result); !strings.Contains(s, "vscode-notebook-cell:") || !strings.Contains(s, "#W3") {
			t.Errorf("follow gives %s", s)
		}
	})
	t.Run("Neovim", func(t *testing.T) { // the file as it is on disk
		r := setup(t)
		e := r.open("bench.ipynb")
		ls := e.lenses("bench.ipynb")
		if len(ls) != 2 {
			t.Fatalf("lenses %+v", ls)
		}
		if l := strings.Split(r.read("bench.ipynb"), "\n")[ls[0].Range.Start.Line]; !strings.Contains(l, "seconds < 600") {
			t.Errorf("the lens is above %q", l)
		}
	})
}
