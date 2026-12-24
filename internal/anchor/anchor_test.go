package anchor

import (
	"strings"
	"testing"
)

const base = `import pandas as pd

SEED = 7
LIMIT = 100


def load(path, fill="median"):
    df = pd.read_csv(path)
    ages = df["age"]
    middle = ages.median()
    df["age"] = ages.fillna(middle)
    for col in df.columns:
        df[col] = df[col].clip(0, LIMIT)
        print(col)
    return df


def evaluate(model, df):
    x = df.drop(columns=["y"])
    y = df["y"]
    return model.score(x, y)
`

func lineOf(t *testing.T, s, want string) int {
	t.Helper()
	for i, l := range SplitLines(s) {
		if strings.Contains(l, want) {
			return i
		}
	}
	t.Fatalf("%q is not in the text", want)
	return 0
}

func TestLocate(t *testing.T) {
	fill := `df["age"] = ages.fillna(middle)`
	swap := func(old, new string) func(string) string {
		return func(s string) string {
			if !strings.Contains(s, old) {
				panic(old)
			}
			return strings.Replace(s, old, new, 1)
		}
	}
	tests := []struct {
		name  string
		about string
		edit  func(string) string
		state State
		at    string // what the line it finds has to contain
	}{
		{"nothing", fill, func(s string) string { return s }, Same, fill},
		{"the line", fill, swap("fillna(middle)", "fillna(0)"), Changed, "fillna(0)"},
		{"the line, completely", fill, swap(fill, "impute(df)"), Changed, "impute(df)"},
		{"the line above", fill, swap("ages.median()", "ages.mean()"), Nearby, fill},
		{"further away in the function", fill, swap("clip(0, LIMIT)", "clip(1, LIMIT)"), Nearby, fill},
		{"another function", fill, swap("model.score(x, y)", "model.score(y, x)"), Same, fill},
		{"lines above the function", fill, swap("SEED = 7", "SEED = 7\nA = 1\nB = 2\nC = 3"), Same, fill},
		{"a new line in the function", fill, swap("    middle", "    print(1)\n    middle"), Nearby, fill},
		{"blank lines", fill, swap("    middle", "\n\n    middle"), Same, fill},
		{"spaces", fill, swap(fill, `df["age"]=ages.fillna( middle )`), Same, "fillna( middle )"},
		{"indented with tabs", fill, func(s string) string { return strings.ReplaceAll(s, "    ", "\t") }, Same, fill},
		{"broken into lines", fill, swap("ages.fillna(middle)", "ages.fillna(\n        middle\n    )"), Same, "fillna("},
		{"the line is deleted", fill, swap("    "+fill+"\n", ""), Gone, ""},
		{"the function is deleted", fill, func(s string) string {
			return s[:strings.Index(s, "def load")] + s[strings.Index(s, "def evaluate"):]
		}, Gone, ""},
		{"the function moves down", fill, func(s string) string {
			a, b := strings.Index(s, "def load"), strings.Index(s, "def evaluate")
			return s[:a] + s[b:] + "\n\n" + s[a:b]
		}, Same, fill},
		{"the function becomes a method", fill, func(s string) string {
			a, b := strings.Index(s, "def load"), strings.Index(s, "def evaluate")
			return s[:a] + "class Data:\n    " + strings.ReplaceAll(strings.TrimSpace(s[a:b]), "\n", "\n    ") + "\n\n\n" + s[b:]
		}, Same, fill},
		{"out of the loop", "print(col)", swap("        print(col)", "    print(col)"), Changed, "print(col)"},
		{"into the loop", fill, swap("        print(col)", "    print(col)"), Nearby, fill},
		{"the line moves to another function", fill, func(s string) string {
			s = strings.Replace(s, "    "+fill+"\n", "", 1)
			return strings.Replace(s, "    y = df", "    "+fill+"\n    y = df", 1)
		}, Nearby, fill},
		{"beside a line outside of functions", "SEED = 7", swap("LIMIT = 100", "LIMIT = 50"), Nearby, "SEED = 7"},
		{"four lines away outside of functions", "import pandas", swap("def load(path", "def load(file"), Nearby, "import pandas"},
		{"a function further down", "SEED = 7", swap("return df", "return 1"), Same, "SEED = 7"},
		{"text in a string", `x = df.drop`, swap(`"y"]`, `"y "]`), Changed, `x = df.drop`},
		{"a new line at the end of the function", "return df", swap("return df", "return df\n    print(2)"), Nearby, "return df"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			old := NewText("load.py", base)
			at := lineOf(t, base, tt.about)
			c := Capture(old, at, at+1)
			now := NewText("load.py", tt.edit(base))
			m := Locate(c, now)
			if m.State != tt.state {
				t.Errorf("state %d, want %d (at %d-%d)", m.State, tt.state, m.From, m.To)
			}
			if tt.at != "" && !strings.Contains(now.Lines[m.From], tt.at) {
				t.Errorf("found %q, want %q", now.Lines[m.From], tt.at)
			}
		})
	}
}

func TestSeveralLines(t *testing.T) {
	old := NewText("load.py", base)
	from := lineOf(t, base, "middle = ")
	c := Capture(old, from, from+2)
	now := NewText("load.py", strings.Replace(base, "    middle = ages.median()\n", "    middle = ages.median()\n    middle += 1\n", 1))
	m := Locate(c, now)
	if m.State != Changed || m.To-m.From != 3 {
		t.Errorf("a line between: state %d, lines %d-%d", m.State, m.From, m.To)
	}
	now = NewText("load.py", strings.Replace(base, "    middle = ages.median()\n", "", 1))
	m = Locate(c, now)
	if m.State != Changed || !strings.Contains(now.Lines[m.From], "fillna") || m.To-m.From != 1 {
		t.Errorf("one of two deleted: state %d, lines %d-%d", m.State, m.From, m.To)
	}
}

func TestScope(t *testing.T) {
	tests := []struct{ path, code, about, want string }{
		{"a.py", "@torch.no_grad()\ndef f(\n    a,\n    b,\n) -> int:\n    x = a\n\n    return x\n\ny = 1\n", "x = a", "def f"},
		{"a.py", "class A:\n    size = 1\n\n    def f(self):\n        return 1\n", "size", "class A"},
		{"a.py", "class A:\n    size = 1\n\n    def f(self):\n        return 1\n", "return", "def f"},
		{"a.r", "clean <- function(d) {\n  d <- d[1]\n  d\n}\nx <- 1\n", "d[1]", "function clean"},
		{"a.jl", "function fit(x)\n  y = x\n  y\nend\nz = 1\n", "y = x", "function fit"},
		{"a.c", "static int f(int a)\n{\n\tint b = a;\n\treturn b;\n}\nint z;\n", "int b", "function f"},
		{"a.cpp", "void A::run(int a) {\n  if (a) {\n    go();\n  }\n}\n", "go()", "function A::run"},
		{"a.ts", "export const f = async (a: number) => {\n  return a\n}\n", "return a", "function f"},
		{"a.go", "func (s *T) Run() error {\n\treturn nil\n}\n", "return", "func Run"},
		{"a.rs", "impl T {\n    pub fn new() -> T {\n        T {}\n    }\n}\n", "T {}", "fn new"},
		{"a.py", "x = 1\nfor i in x:\n    y = i\n", "y = i", ""},
	}
	for _, tt := range tests {
		x := NewText(tt.path, tt.code)
		at := lineOf(t, tt.code, tt.about)
		name, s, _ := x.scopeOf(at, at+1)
		if name != tt.want {
			t.Errorf("%s %q: scope %q, want %q", tt.path, tt.about, name, tt.want)
		}
		if tt.path == "a.py" && tt.want == "def f" && tt.about == "x = a" && (s.from != 0 || s.to != 8) {
			t.Errorf("def f is %v", s)
		}
		if tt.path == "a.c" && s.to != 5 {
			t.Errorf("f is %v", s)
		}
	}
}

func TestNotebook(t *testing.T) {
	nb := `{
 "cells": [
  {
   "cell_type": "markdown",
   "id": "aa",
   "metadata": {},
   "source": [
    "# Title"
   ]
  },
  {
   "cell_type": "code",
   "id": "bb",
   "metadata": {},
   "outputs": [],
   "source": [
    "%matplotlib inline\n",
    "x = load()\n",
    "x.mean()"
   ]
  }
 ],
 "nbformat": 4
}
`
	x := Parse("a.ipynb", []byte(nb))
	at := lineOf(t, strings.Join(x.Lines, "\n"), "x = load")
	if got := SplitLines(nb)[x.ShowLine(at)]; !strings.Contains(got, "x = load") {
		t.Errorf("line %d of the file is %q", x.ShowLine(at), got)
	}
	c := Capture(x, at, at+1)
	if c.Cell != "bb" || c.Scope != "cell" || len(c.Block) != 3 || c.Line != 2 {
		t.Errorf("%+v", c)
	}
	// The same notebook as JupyterLab shows it to a server.
	lab := NewText("a.ipynb", "import numpy\n\n\nget_ipython().run_line_magic(\"matplotlib\", \"inline\")\nx = load()\nx.mean()\n")
	if m := Locate(c, lab); m.State != Same || m.From != 4 {
		t.Errorf("in JupyterLab: %+v", m)
	}
	if m := Locate(c, NewText("a.ipynb", "x = load()\nx.median()\n")); m.State != Nearby {
		t.Errorf("nearby in JupyterLab: %+v", m)
	}
}
