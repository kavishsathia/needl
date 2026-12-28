package test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func swap(old, new string) func(string) string {
	return func(s string) string {
		if !strings.Contains(s, old) {
			panic(old + " is not in the text")
		}
		return strings.Replace(s, old, new, 1)
	}
}

// What an edit does to a note on the line with fillna. The last word is the
// state that the editor and the backlog have to show; none means that all is fine.
var edits = []struct {
	name string
	edit func(string) string
	want string
}{
	{"the line itself", swap("ages.median()", "ages.mean()"), "changed"},
	{"the line, to something else entirely", swap(`df["age"] = ages.fillna(ages.median())`, "impute(df)"), "changed"},
	{"the line above", swap(`ages = df["age"]`, `ages = df["age"].clip(0, 100)`), "nearby"},
	{"the end of the function", swap("return df\n", "return df.copy()\n"), "nearby"},
	{"a new line right above", swap(`    df["age"] = ages`, "    print(ages)\n    df[\"age\"] = ages"), "nearby"},
	{"another function", swap("frac=0.2", "frac=0.3"), ""},
	{"new lines far above", swap("SEED = 7", "SEED = 7\nFOLDS = 5\nREPEATS = 3"), ""},
	{"the function moves to the end", func(s string) string {
		a, b := strings.Index(s, "def load"), strings.Index(s, "def split")
		return s[:a] + s[b:] + "\n\n" + s[a:b]
	}, ""},
	{"spaces inside the line", swap("ages.fillna(ages.median())", "ages.fillna( ages.median() )"), ""},
	{"blank lines around it", swap(`    df["age"] = ages`, "\n\n    df[\"age\"] = ages"), ""},
	{"the line goes into a condition", swap(`    df["age"] = ages`, "    if True:\n        df[\"age\"] = ages"), "nearby"},
	{"the line is deleted", swap("    df[\"age\"] = ages.fillna(ages.median())\n", ""), "gone"},
	{"the function is deleted", func(s string) string {
		return s[:strings.Index(s, "def load")] + s[strings.Index(s, "def split"):]
	}, "gone"},
}

func TestSquiggles(t *testing.T) {
	t.Parallel()
	for _, tt := range edits {
		t.Run(strings.ReplaceAll(tt.name, " ", "_"), func(t *testing.T) {
			r := start(t)
			e := r.editor
			var want []string
			if tt.want != "" {
				want = []string{"A: " + tt.want}
			}
			var got []string
			check := func(step string, want []string) {
				t.Helper()
				if !e.until(func() bool { got = e.squiggles(); return slices.Equal(got, want) }) {
					t.Errorf("%s: the editor squiggles %q, want %q", step, got, want)
				}
			}
			after := tt.edit(load)
			e.change("load.py", after)
			check("while typing", want)
			if b := r.backlog(); len(b) > 0 {
				t.Errorf("not saved yet, but the backlog has %q", b)
			}
			e.save("load.py")
			check("saved", want)
			r.needs("saved", want...)
			if tt.want != "gone" {
				at := e.lenses("load.py")[0].Range.Start.Line
				if l := strings.Split(after, "\n")[at]; !strings.Contains(l, "fillna") && !strings.Contains(l, "impute") {
					t.Errorf("the note is above %q", l)
				}
			}
			r.commit("a commit doesn't answer anything")
			r.needs("committed", want...)
			e.change("load.py", load)
			check("undone", nil)
			e.save("load.py")
			r.needs("undone")

			// The same without an editor; then one is opened.
			e.close()
			r.write("load.py", after)
			r.needs("no editor", want...)
			r.open("load.py", "model.py")
			r.needs("opened afterwards", want...)
			if tt.want == "changed" || tt.want == "nearby" {
				r.needl("confirm", r.ids["A"])
				r.needs("confirmed")
				r.write("load.py", load)
				r.needs("back to the old code, which was confirmed before but isn't now", want...)
			}
		})
	}
}

func TestMovedToAnotherFile(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("mv", "load.py", "data.py")
	r.needsOnly("renamed")
	if w := r.note("A").Where; w.Path != "data.py" || w.From != 9 {
		t.Errorf("A is at %+v", w)
	}
	r.replace("data.py", "ages.median()", "ages.mean()")
	r.needsOnly("renamed and changed", "A: changed")
	r.commit("renamed")
	r.needsOnly("committed", "A: changed")
	r.needl("confirm", r.ids["A"])
	r.needsOnly("confirmed")
	r.commit("confirmed")

	// The function goes to a file that has other code already.
	s := r.read("data.py")
	a, b := strings.Index(s, "def load"), strings.Index(s, "def split")
	r.write("data.py", s[:a]+s[b:])
	r.write("model.py", model+"\n\n"+s[a:b])
	r.needsOnly("moved")
	if w := r.note("A").Where; w.Path != "model.py" {
		t.Errorf("A is at %+v", w)
	}
	os.Remove(filepath.Join(r.dir, "model.py"))
	r.needsOnly("deleted", "A: gone")
	r.refuses("is gone", "confirm", r.ids["A"])
	r.refuses("is gone", "rewrite", r.ids["A"], "--title", "A2")
	r.needl("rewrite", r.ids["A"], "--on", "data.py", "--at", "df.sample")
	r.needsOnly("about other lines now")
}

func TestAnswers(t *testing.T) {
	t.Parallel()
	r := start(t)
	idea := r.add("random", "", "")
	b := r.add("B", "model.py", "Ridge(alpha", "--rests-on", idea)
	c := r.add("C", "model.py", "m.score", "--rests-on", b)
	r.needs("all fine")
	r.needl("rewrite", idea, "--why", "The clinic says that forms got lost in a flood, whoever they were about.")
	r.needs("what rests on it", "B: rests")
	r.needl("confirm", b)
	r.needs("B still holds, so C does")
	r.needl("rewrite", b, "--title", "B2")
	r.needs("C rests on B", "C: rests")
	r.needl("link", c, "--drop", b)
	r.needs("no link, no question")
	r.needl("link", c, "--rests-on", b)
	r.needs("linked to it as it is now")
	r.refuses("circle", "link", b, "--rests-on", c)

	r.needl("retire", idea, "--because", "a second look showed that it wasn't so")
	r.needs("retired", "B2: rests")
	if out := r.needl("list", "--retired"); !strings.Contains(out, "a second look") {
		t.Errorf("the retired idea is gone without a word:\n%s", out)
	}
	r.needl("link", b, "--drop", idea)
	r.needs("cut")

	r.needl("question", c, "is this the right score?")
	r.needs("a question", "C: questioned")
	r.commit("a commit doesn't answer it")
	r.needs("still", "C: questioned")
	r.needl("confirm", c)
	r.needs("answered")

	r.replace("model.py", "alpha=1.0", "alpha=2.0")
	r.needs("two at once", "B2: changed")
	r.needl("rewrite", b, "--why", "Two folds overfit with a weaker penalty, which showed in the second paper.")
	r.needs("rewriting answers it, and asks what rests on it", "C: rests")
	r.needl("confirm", c, b)
	r.needs("nothing")
}

func TestDecisions(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.needl("retire", r.ids["A"], "--because", "the decision says it better")
	id := r.decide("How to fill?", "load.py", "fillna")
	uses := r.add("uses it", "model.py", "m.score", "--rests-on", id)
	r.commit("decided")
	r.git("branch", "other")
	r.needs("decided")

	// The researcher picks in the editor.
	line := r.editor.lineOf("load.py", "fillna")
	r.editor.choose("load.py", line, "Pick: mean")
	r.needs("picked", "How to fill?: picked", "uses it: rests")
	if d := r.note("How to fill?").Decision; d.Choice != "mean" {
		t.Errorf("the choice is %q", d.Choice)
	}
	h := r.editor.hover("load.py", line)
	for _, want := range []string{"**mean** was picked by Ada", "**median**, chosen at first", "the code still does “median”"} {
		if !strings.Contains(h, want) {
			t.Errorf("no %q in the hover:\n%s", want, h)
		}
	}
	r.commit("picked")
	r.needs("committed", "How to fill?: picked", "uses it: rests")
	r.git("checkout", "-q", "other")
	r.needs("the other branch has the old choice")
	if d := r.note("How to fill?").Decision; d.Choice != "median" {
		t.Errorf("the choice on the other branch is %q", d.Choice)
	}
	r.git("checkout", "-q", "main")
	r.needs("and main the new one", "How to fill?: picked", "uses it: rests")

	// Back to what the code does: nothing is left to do.
	r.editor.choose("load.py", line, "Pick: median")
	r.needs("picked back")
	r.editor.choose("load.py", line, "Pick: mean")
	r.refuses("hasn't changed since", "confirm", id)
	r.replace("load.py", "ages.median()", "ages.mean()")
	r.needs("the agent changed the code", "How to fill?: changed picked", "uses it: rests")
	r.needl("rewrite", id, "--chose", "mean: the journal asks for means", "--instead", "median: not what the journal asks for")
	r.needl("confirm", uses)
	r.needs("done")
	if h := r.editor.hover("load.py", line); !strings.Contains(h, "**mean** was chosen: the journal asks") {
		t.Errorf("the hover says\n%s", h)
	}
	r.refuses("no alternative", "pick", id, "mode")
	r.refuses("already", "pick", id, "mean")
	r.refuses("not a decision", "pick", uses, "mean")
}

func TestTheEditorButtons(t *testing.T) {
	t.Parallel()
	r := start(t)
	line := r.editor.lineOf("load.py", "fillna")
	r.editor.choose("load.py", line, "Look at this again")
	r.needs("asked", "A: questioned")
	r.editor.choose("load.py", line, "Still holds")
	r.needs("answered")
	r.replace("load.py", "median()", "mean()")
	r.needs("changed", "A: changed")
	for _, a := range r.editor.actions("load.py", line) {
		if len(a.Diagnostics) != 1 || a.Kind != "quickfix" {
			t.Errorf("action %q has kind %s and %d diagnostics", a.Title, a.Kind, len(a.Diagnostics))
		}
	}
	r.editor.choose("load.py", line, "Still holds")
	r.needs("still holds")
	if out := r.needl("show", r.ids["A"], "--history"); !strings.Contains(out, "confirmed by Ada") {
		t.Errorf("it doesn't say who confirmed it:\n%s", out)
	}
}

// Going from an idea to code, to another file, and back up.
func TestFlow(t *testing.T) {
	t.Parallel()
	r := start(t)
	e := r.editor
	idea := r.add("random", "", "")
	fill := r.decide("How to fill?", "load.py", "fillna", "--rests-on", idea)
	r.add("score", "model.py", "m.score", "--rests-on", fill)
	r.commit("a story")
	e.until(func() bool { return len(e.lenses("model.py")) == 1 })

	opened := func() (string, int) {
		t.Helper()
		var p struct {
			URI       string
			Selection rng
		}
		e.until(func() bool { e.mu.Lock(); defer e.mu.Unlock(); return len(e.shown) > 0 })
		e.mu.Lock()
		defer e.mu.Unlock()
		if len(e.shown) != 1 {
			t.Fatalf("%d documents were opened", len(e.shown))
		}
		if err := jsonInto(e.shown[0].Params, &p); err != nil {
			t.Fatal(err)
		}
		e.shown = nil
		return strings.TrimPrefix(p.URI, "file://"), p.Selection.Start.Line
	}
	// From the last file up to the decision, up to the idea.
	e.choose("model.py", e.lineOf("model.py", "m.score"), "Rests on: How to fill?")
	if f, l := opened(); f != filepath.Join(r.dir, "load.py") || l != e.lineOf("load.py", "fillna") {
		t.Errorf("went to %s:%d", f, l+1)
	}
	e.choose("load.py", e.lineOf("load.py", "fillna"), "Rests on: random")
	page, _ := opened()
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	for _, want := range []string{"# random\n", "\n## How to fill?\n", "\n### score\n", "](../../../load.py#L9)", "](../../../model.py#L13)", "m.score(x, test"} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in the page:\n%s", want, md)
		}
	}
	if strings.Count(md, "# random") != 1 {
		t.Errorf("its title is there twice:\n%s", md)
	}
	// In the page, "go to definition" follows the link on the line.
	rel, _ := filepath.Rel(r.dir, page)
	e.docs[rel] = md
	e.tell("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": e.uri(rel), "languageId": "markdown", "version": 1, "text": md}})
	m := e.ask("textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": e.uri(rel)}, "position": pos{e.lineOf(rel, "](../../../model.py#L13)"), 0}})
	var ls []struct {
		URI   string
		Range rng
	}
	jsonInto(m.Result, &ls)
	if len(ls) != 1 || ls[0].URI != e.uri("model.py") || ls[0].Range.Start.Line != 12 {
		t.Errorf("the page leads to %s", m.Result)
	}
	delete(e.docs, rel)
	// And down again.
	e.choose("load.py", e.lineOf("load.py", "fillna"), "Used by: score")
	if f, l := opened(); f != filepath.Join(r.dir, "model.py") || l != 12 {
		t.Errorf("went to %s:%d", f, l+1)
	}

	out := r.needl("story", fill)
	a, b2, c := strings.Index(out, "## random"), strings.Index(out, "### How to fill? (this note)"), strings.Index(out, "#### score")
	if a < 0 || b2 < a || c < b2 {
		t.Errorf("the story isn't in order:\n%s", out)
	}
}

// A page that is open is written again when something in it changes.
func TestOpenPageStaysFresh(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.editor.choose("load.py", 8, "Read the whole story")
	page := filepath.Join(r.dir, ".git", "needl", "pages", r.ids["A"]+".md")
	rel, _ := filepath.Rel(r.dir, page)
	r.editor.openFile(rel)
	r.needl("rewrite", r.ids["A"], "--title", "A changed")
	if !r.editor.until(func() bool { b, _ := os.ReadFile(page); return strings.Contains(string(b), "# A changed") }) {
		t.Error("the page is old")
	}
	delete(r.editor.docs, rel)
}

func TestSpeedOfSquiggles(t *testing.T) { // on its own, because it measures
	r := start(t)
	e := r.editor
	from := time.Now()
	e.change("load.py", strings.Replace(load, "median()", "mean()", 1))
	for len(e.squiggles()) == 0 && time.Since(from) < 4*time.Second {
		time.Sleep(5 * time.Millisecond)
	}
	limit := 500 * time.Millisecond
	if os.Getenv("CI") != "" { // a shared machine, with other work beside this
		limit = 2 * time.Second
	}
	if d := time.Since(from); d > limit {
		t.Errorf("the squiggle came after %v", d)
	}
}

// Only the lines that changed are underlined, from their first letter on.
func TestWhereItSquiggles(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write("load.py", load)
	r.keep([]string{"add", "load.py:7-10", "--title", "A", "--why", reason, "--json"})
	r.commit("one")
	e := r.open("load.py")
	ranges := func() []rng {
		e.mu.Lock()
		defer e.mu.Unlock()
		var res []rng
		for _, d := range e.diags[e.uri("load.py")] {
			res = append(res, d.Range)
		}
		return res
	}
	e.change("load.py", strings.Replace(load, "median()", "mean()", 1))
	want := []rng{{pos{8, 4}, pos{8, 40}}}
	if !e.until(func() bool { return slices.Equal(ranges(), want) }) {
		t.Errorf("one line: %v, want %v", ranges(), want)
	}
	e.change("load.py", strings.Replace(e.docs["load.py"], "return df\n", "return df[1:]  \n", 1))
	want = append(want, rng{pos{9, 4}, pos{9, 17}})
	if !e.until(func() bool { return slices.Equal(ranges(), want) }) {
		t.Errorf("two lines: %v, want %v", ranges(), want)
	}
	if l := e.lenses("load.py")[0].Range; l != (rng{pos{6, 4}, pos{6, 26}}) {
		t.Errorf("the lens is at %v", l)
	}
}

// One editor has the same file open in two worktrees. A click counts where it was made.
func TestClickInOneOfTwoWorktrees(t *testing.T) {
	t.Parallel()
	r := start(t)
	other := filepath.Join(filepath.Dir(r.dir), "side")
	r.git("worktree", "add", "-q", "-b", "side", other)
	defer os.RemoveAll(other)
	side := &repo{t: t, dir: other, ids: r.ids}
	files := []string{"load.py", "../side/load.py"}
	e := r.open(files...)
	old := "median()"
	for _, now := range []string{"mean()", "max()", "min()", "sum()"} {
		for i, w := range []*repo{r, side} {
			w.replace("load.py", old, now)
			e.change(files[i], w.read("load.py"))
		}
		old = now
		e.choose(files[1], e.lineOf(files[1], "fillna"), "Still holds")
		if have := side.backlog(); len(have) > 0 {
			t.Errorf("%s: the worktree still has %q", now, have)
		}
		if have := r.backlog(); len(have) != 1 {
			t.Errorf("%s: the main one has %q", now, have)
		}
	}
}

// The editor may know the folder by another name, as with /tmp on a Mac.
func TestFolderBehindALink(t *testing.T) {
	t.Parallel()
	r := start(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(r.dir, link); err != nil {
		t.Fatal(err)
	}
	r.editor.close()
	r.dir = link
	e := r.open("load.py")
	e.choose("load.py", 8, "Read the whole story")
	page := filepath.Join(link, ".git", "needl", "pages", r.ids["A"]+".md")
	if want := "file://" + page; len(e.shown) != 1 || !strings.Contains(string(e.shown[0].Params), want) {
		t.Errorf("the page isn't at %s: %v", want, e.shown)
	}
	e.openFile(filepath.Join(".git", "needl", "pages", r.ids["A"]+".md"))
	r.needl("rewrite", r.ids["A"], "--title", "A changed")
	if !e.until(func() bool { b, _ := os.ReadFile(page); return strings.Contains(string(b), "# A changed") }) {
		t.Error("the page is old")
	}
}
