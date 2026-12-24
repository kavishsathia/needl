package note

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kavishsathia/needl/internal/anchor"
	"github.com/kavishsathia/needl/internal/git"
)

// Reasons why a note needs an answer.
const (
	IsChanged    = "changed"
	IsNearby     = "nearby"
	IsGone       = "gone"
	IsRests      = "rests"
	IsPicked     = "picked"
	IsQuestioned = "questioned"
	IsConflict   = "conflict"
)

// Reason is one thing that is not fine about a note.
type Reason struct {
	Kind string `json:"kind"`
	Says string `json:"says"`
	Note string `json:"note,omitempty"` // the other note, for IsRests
}

// Status is a note compared with the code as it is now.
type Status struct {
	*Note
	Path    string       // where its code is, or was
	Text    *anchor.Text // that file; nil if there is none
	Match   anchor.Match // where in the file
	Base    *anchor.Code // what it was compared with
	Reasons []Reason     // nothing if all is fine
}

// Is says whether a kind of reason is among the reasons.
func (s *Status) Is(kinds ...string) bool {
	return slices.ContainsFunc(s.Reasons, func(r Reason) bool { return slices.Contains(kinds, r.Kind) })
}

// Found says whether the note's lines are somewhere.
func (s *Status) Found() bool { return s.Text != nil && s.Match.State != anchor.Gone }

// Line is the first line of the code, from 1, as an editor counts it.
func (s *Status) Line() int {
	if s.Text == nil {
		return s.Base.Line
	}
	return s.Text.ShowLine(s.Match.From) + 1
}

// Where says where the code is, for people.
func (s *Status) Where() string {
	if s.Base == nil {
		return "idea"
	}
	if s.Text != nil {
		return Span(s.Text, s.Match.From, s.Match.To)
	}
	return fmt.Sprintf("%s:%d", s.Path, s.Base.Line)
}

// Span writes lines from..to of a text the way the command line takes them.
func Span(t *anchor.Text, from, to int) string {
	sep, base := ":", 0
	if n := t.CellAt(from); n > 0 {
		sep, base = fmt.Sprintf("#%d:", n), t.Cells[n-1].From
	}
	if to-from <= 1 {
		return fmt.Sprintf("%s%s%d", t.Path, sep, from-base+1)
	}
	return fmt.Sprintf("%s%s%d-%d", t.Path, sep, from-base+1, to-base)
}

// Tree is where the code is read from: the disk, or an editor with open files.
type Tree interface {
	Text(path string) *anchor.Text
	// Holding finds files that have some of these lines, by line.
	Holding(lines []string) map[string][]string
}

// Disk reads the working tree.
type Disk struct {
	Repo  *git.Repo
	known map[string]*anchor.Text
}

// NewDisk reads each file once.
func NewDisk(r *git.Repo) *Disk { return &Disk{r, map[string]*anchor.Text{}} }

func (d *Disk) Text(path string) *anchor.Text {
	if t, ok := d.known[path]; ok {
		return t
	}
	var t *anchor.Text
	if b, err := os.ReadFile(filepath.Join(d.Repo.Root, filepath.FromSlash(path))); err == nil {
		t = anchor.Parse(path, b)
	}
	d.known[path] = t
	return t
}

func (d *Disk) Holding(lines []string) map[string][]string {
	res := map[string][]string{}
	if len(lines) == 0 {
		return res
	}
	want := map[string]bool{}
	for _, l := range lines {
		want[l] = true
	}
	out, _ := d.Repo.Pipe([]byte(strings.Join(lines, "\n")+"\n"), "grep", "-z", "-I", "-F", "--untracked", "--full-name", "--no-color", "-f", "-",
		// Copies that JupyterLab makes of notebooks.
		"--", ":/", ":(top,exclude,glob)**/.virtual_documents/**", ":(top,exclude,glob)**/.ipynb_checkpoints/**")
	// "path NUL line newline", again and again
	for rest := string(out); rest != ""; {
		p, after, ok := strings.Cut(rest, "\x00")
		if !ok {
			break
		}
		var line string
		line, rest, _ = strings.Cut(after, "\n")
		line = strings.TrimSpace(line)
		if want[line] {
			if !slices.Contains(res[line], p) {
				res[line] = append(res[line], p)
			}
		} else if anchor.IsNotebook(p) {
			for l := range want {
				if strings.Contains(line, l) && !slices.Contains(res[l], p) {
					res[l] = append(res[l], p)
				}
			}
		}
	}
	return res
}

// Check compares all notes that aren't retired with the code.
func (b *Book) Check(t Tree) []*Status {
	var res, lost []*Status
	for _, n := range b.Order {
		if n.Retired != nil {
			continue
		}
		st := &Status{Note: n}
		if !n.Idea() {
			st.look(t)
			if !st.Found() {
				lost = append(lost, st)
			}
		}
		res = append(res, st)
	}
	search(t, lost)
	for _, st := range res {
		b.reasons(st)
	}
	return res
}

// look finds the note's lines in its own file.
func (st *Status) look(t Tree) {
	for _, c := range st.Note.Code {
		text := t.Text(c.Path)
		m := anchor.Match{State: anchor.Gone}
		if text != nil {
			m = anchor.Locate(c, text)
		}
		if st.Base == nil || m.State < st.Match.State || st.Text == nil && text != nil {
			st.Base, st.Path, st.Text, st.Match = c, c.Path, text, m
		}
	}
}

// search looks for lines that are gone from their file in the other files.
func search(t Tree, lost []*Status) {
	if len(lost) == 0 {
		return
	}
	telling := func(c *anchor.Code) []string {
		var ls []string
		for i, l := range c.Block {
			l = strings.TrimSpace(l)
			if len(l) >= 8 && !slices.Contains(ls, l) && (len(ls) < 12 || i >= c.From && i < c.To) {
				ls = append(ls, l)
			}
		}
		slices.SortStableFunc(ls, func(a, b string) int { return len(b) - len(a) })
		return ls[:min(len(ls), 8)]
	}
	var all []string
	for _, st := range lost {
		all = append(all, telling(st.Base)...)
	}
	slices.Sort(all)
	at := t.Holding(slices.Compact(all))
	for _, st := range lost {
		votes := map[string]int{}
		for _, l := range telling(st.Base) {
			for _, p := range at[l] {
				if p != st.Base.Path {
					votes[p]++
				}
			}
		}
		ps := keys(votes)
		slices.SortStableFunc(ps, func(a, b string) int { return votes[b] - votes[a] })
		for _, p := range ps[:min(len(ps), 5)] {
			text := t.Text(p)
			if text == nil {
				continue
			}
			m := anchor.Locate(st.Base, text)
			need := 0.4
			if m.State == anchor.Changed {
				need = 0.6
			}
			if m.State != anchor.Gone && m.Score >= need && (!st.Found() || m.State < st.Match.State) {
				st.Path, st.Text, st.Match = p, text, m
			}
		}
	}
}

func (b *Book) reasons(st *Status) {
	n := st.Note
	say := func(kind, note, format string, a ...any) {
		st.Reasons = append(st.Reasons, Reason{kind, fmt.Sprintf(format, a...), note})
	}
	switch {
	case len(n.Versions) > 1:
		say(IsConflict, "", "Two branches rewrote this note differently.")
	case n.Torn:
		say(IsConflict, "", "One branch retired this note, another one rewrote it.")
	case len(n.Choices) > 1:
		var cs []string
		for _, e := range n.Choices {
			cs = append(cs, "“"+chosen(e)+"”")
		}
		say(IsConflict, "", "Two branches chose differently: %s.", strings.Join(cs, " and "))
	}
	if st.Base != nil {
		switch {
		case !st.Found():
			say(IsGone, "", "The code of this note is gone.")
		case st.Match.State == anchor.Changed:
			say(IsChanged, "", "The code changed since this was written.")
		case st.Match.State == anchor.Nearby:
			what := "The code around this"
			switch s := st.Base.Scope; {
			case s == "cell":
				what = "The rest of this cell"
			case s != "":
				what = "Code nearby, in `" + s + "`,"
			}
			say(IsNearby, "", "%s changed since this was written.", what)
		}
	}
	if n.Choice != n.Does && len(n.Choices) < 2 {
		who := "Somebody"
		if n.Pick != nil {
			who = n.Pick.By.String()
		}
		if st.Is(IsChanged) {
			say(IsPicked, "", "%s picked “%s” instead of “%s”.", who, n.Choice, n.Does)
		} else {
			say(IsPicked, "", "%s picked “%s”, but the code still does “%s”.", who, n.Choice, n.Does)
		}
	}
	for _, r := range n.Rests {
		t := b.Notes[r]
		switch {
		case t == nil:
			title := ""
			for _, e := range b.Store.events {
				if e.Note == r && e.Text != nil {
					title = " (“" + e.Text.Title + "”)"
				}
			}
			say(IsRests, r, "It rests on the note %s%s, which isn't on this branch.", r, title)
		case t.Retired != nil:
			say(IsRests, r, "It rests on “%s”, which was retired.", t.Text.Title)
		case len(n.seen[r]) > 0 && !slices.Contains(n.seen[r], t.Says()):
			what := "was rewritten"
			if d := t.Text.Decision; d != nil {
				for _, o := range d.Options {
					if slices.Contains(n.seen[r], t.Text.says(o.Name)) {
						what = fmt.Sprintf("is now decided differently: “%s” instead of “%s”", t.Choice, o.Name)
					}
				}
			}
			say(IsRests, r, "It rests on “%s”, which %s.", t.Text.Title, what)
		}
	}
	for _, q := range n.Questions {
		if q.Because != "" {
			say(IsQuestioned, "", "%s asks: %s", q.By, q.Because)
		} else {
			say(IsQuestioned, "", "%s wants this looked at again.", q.By)
		}
	}
}

// Backlog keeps the notes that need an answer.
func Backlog(all []*Status) []*Status {
	var res []*Status
	for _, s := range all {
		if len(s.Reasons) > 0 {
			res = append(res, s)
		}
	}
	return res
}
