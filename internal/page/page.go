// Package page writes notes as markdown: one note for a hover, or the story
// around it.
package page

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/kavishsathia/needl/internal/note"
)

// Pages writes the notes of one book.
type Pages struct {
	Book *note.Book
	By   map[string]*note.Status
	// Link gives the address of a note, or "" to write its place as text.
	Link func(*note.Status) string
}

// New makes Pages from the notes as they were checked.
func New(b *note.Book, all []*note.Status, link func(*note.Status) string) *Pages {
	p := &Pages{b, map[string]*note.Status{}, link}
	for _, s := range all {
		p.By[s.ID] = s
	}
	return p
}

// Title writes a title on one line, safe inside markdown.
func Title(s string) string {
	return strings.NewReplacer("[", "\\[", "]", "\\]", "\n", " ").Replace(s)
}

func (p *Pages) ref(id string) string {
	s := p.By[id]
	if s == nil {
		if n := p.Book.Notes[id]; n != nil {
			return Title(n.Text.Title) + " (retired)"
		}
		return "`" + id + "` (not on this branch)"
	}
	if u := p.address(s); u != "" {
		return "[" + Title(s.Note.Text.Title) + "](" + u + ")"
	}
	return fmt.Sprintf("%s (%s, %s)", Title(s.Note.Text.Title), s.ID, s.Where())
}

func (p *Pages) address(s *note.Status) string {
	if p.Link == nil {
		return ""
	}
	return p.Link(s)
}

func (p *Pages) refs(ids []string) string {
	var res []string
	for _, id := range ids {
		res = append(res, p.ref(id))
	}
	return strings.Join(res, " · ")
}

// Date writes a time as a day.
func Date(t string) string {
	d, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return t
	}
	return d.Local().Format("2 Jan 2006")
}

// State writes the reasons why a note isn't fine, one per line.
func State(s *note.Status) string {
	var b strings.Builder
	for _, r := range s.Reasons {
		b.WriteString("*" + r.Says + "*  \n")
	}
	if b.Len() == 0 {
		return ""
	}
	return b.String() + "\n"
}

// Note writes a whole note, as the hover shows it.
func (p *Pages) Note(s *note.Status) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s**\n\n", Title(s.Note.Text.Title))
	b.WriteString(State(s))
	b.WriteString(p.body(s))
	return b.String()
}

func (p *Pages) body(s *note.Status) string {
	var b strings.Builder
	n := s.Note
	if len(n.Versions) > 1 {
		for i, e := range n.Versions {
			fmt.Fprintf(&b, "Version %d, %s, %s:\n\n", i+1, e.By, Date(e.Time))
			if e.Text.Title != n.Text.Title {
				fmt.Fprintf(&b, "**%s**\n\n", Title(e.Text.Title))
			}
			b.WriteString(text(e.Text, choiceOf(e, n), nil))
		}
	} else {
		b.WriteString(text(n.Text, n.Choice, n.Pick))
	}
	if len(n.Rests) > 0 {
		fmt.Fprintf(&b, "Rests on: %s\n\n", p.refs(n.Rests))
	}
	if len(n.UsedBy) > 0 {
		fmt.Fprintf(&b, "Used by: %s\n\n", p.refs(n.UsedBy))
	}
	b.WriteString(Credit(n) + "\n")
	return b.String()
}

func choiceOf(e *note.Event, n *note.Note) string {
	if e.Text.Decision != nil {
		return e.Text.Decision.Choice
	}
	return n.Choice
}

// Credit says who wrote a note, when, and who confirmed it last.
func Credit(n *note.Note) string {
	first := n.Events[0]
	s := fmt.Sprintf("%s, %s", first.By, Date(first.Time))
	last := first
	for _, e := range n.Events {
		if e.Kind == note.Rewritten || e.Kind == note.Confirmed {
			last = e
		}
	}
	if last != first {
		s += fmt.Sprintf(" · %s by %s, %s", last.Kind, last.By, Date(last.Time))
		if last.Kind == note.Confirmed && last.Because != "" {
			s += " (" + last.Because + ")"
		}
	}
	if n.Draft {
		s += " · not committed yet"
	}
	return s + " · `" + n.ID + "`"
}

func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?:;)`") {
		s += "."
	}
	return s
}

func text(t *note.Text, choice string, pick *note.Event) string {
	var b strings.Builder
	d := t.Decision
	if d != nil && !strings.EqualFold(strings.TrimSpace(d.Question), strings.TrimSpace(t.Title)) {
		fmt.Fprintf(&b, "%s\n\n", d.Question)
	}
	if w := strings.TrimSpace(t.Why); w != "" {
		b.WriteString(w + "\n\n")
	}
	if d != nil {
		var others []note.Option
		for _, o := range d.Options {
			if o.Name != choice {
				others = append(others, o)
				continue
			}
			if pick != nil && choice != d.Choice {
				fmt.Fprintf(&b, "**%s** was picked by %s, %s.", o.Name, pick.By, Date(pick.Time))
				if pick.Because != "" {
					b.WriteString(" " + sentence(pick.Because))
				}
				fmt.Fprintf(&b, " It had been turned down: %s\n\n", sentence(o.Because))
			} else {
				fmt.Fprintf(&b, "**%s** was chosen: %s\n\n", o.Name, sentence(o.Because))
			}
		}
		b.WriteString("Turned down:\n")
		for _, o := range others {
			if pick != nil && o.Name == d.Choice {
				fmt.Fprintf(&b, "- **%s**, chosen at first: %s\n", o.Name, sentence(o.Because))
			} else {
				fmt.Fprintf(&b, "- **%s**: %s\n", o.Name, sentence(o.Because))
			}
		}
		b.WriteString("\n")
	}
	switch len(t.Assumes) {
	case 0:
	case 1:
		fmt.Fprintf(&b, "Assumes: %s\n\n", t.Assumes[0])
	default:
		b.WriteString("Assumes:\n")
		for _, a := range t.Assumes {
			fmt.Fprintf(&b, "- %s\n", a)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Story writes the notes around one: from the ideas it goes back to, down to
// everything that rests on it. Without an id it writes all of them.
func (p *Pages) Story(id string) string {
	var b strings.Builder
	var roots []string
	near := map[string]bool{} // written in full
	top := false
	if id == "" {
		b.WriteString("# The story of this code\n\n")
		for _, n := range p.Book.Order {
			if p.By[n.ID] == nil {
				continue
			}
			near[n.ID] = true
			if len(p.above(n.ID)) == 0 {
				roots = append(roots, n.ID)
			}
		}
		slices.SortStableFunc(roots, func(x, y string) int { return p.rank(x) - p.rank(y) })
	} else {
		var up func(string)
		up = func(x string) {
			if near[x] {
				return
			}
			near[x] = true
			a := p.above(x)
			if len(a) == 0 {
				roots = append(roots, x)
			}
			for _, r := range a {
				up(r)
			}
		}
		up(id)
		var down func(string)
		down = func(x string) {
			for _, u := range p.By[x].UsedBy {
				if p.By[u] != nil && !near[u] {
					near[u] = true
					down(u)
				}
			}
		}
		down(id)
		if top = len(roots) == 1 && roots[0] == id; !top {
			fmt.Fprintf(&b, "# %s\n\n", Title(p.By[id].Note.Text.Title))
			b.WriteString("The story this note is part of, from the idea down to the code.\n\n")
		}
	}
	first := 2 // a story that starts with this note needs no other heading
	if top {
		first = 1
	}
	done := map[string]bool{}
	var write func(x string, depth int)
	write = func(x string, depth int) {
		s := p.By[x]
		if done[x] {
			return
		}
		done[x] = true
		if !near[x] {
			fmt.Fprintf(&b, "%s- %s\n\n", "", p.ref(x))
		} else {
			mark := ""
			if x == id && !top {
				mark = " (this note)"
			}
			fmt.Fprintf(&b, "%s %s%s\n\n", strings.Repeat("#", min(depth+first, 6)), Title(s.Note.Text.Title), mark)
			if !s.Idea() {
				if u := p.address(s); u != "" {
					fmt.Fprintf(&b, "[%s](%s)\n\n", s.Where(), u)
				} else {
					fmt.Fprintf(&b, "%s\n\n", s.Where())
				}
			}
			b.WriteString(State(s))
			b.WriteString(excerpt(s))
			b.WriteString(p.body(s))
			b.WriteString("\n")
		}
		// Notes written in full first, then the ones that are only named.
		for _, full := range []bool{true, false} {
			for _, u := range s.UsedBy {
				if p.By[u] != nil && near[u] == full && (full || near[x]) {
					write(u, depth+1)
				}
			}
		}
	}
	for _, r := range roots {
		write(r, 0)
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func (p *Pages) above(id string) []string {
	var res []string
	for _, r := range p.By[id].Rests {
		if p.By[r] != nil {
			res = append(res, r)
		}
	}
	return res
}

// Ideas with something resting on them come first, notes on their own last.
func (p *Pages) rank(id string) int {
	s := p.By[id]
	switch {
	case s.Idea() && len(s.UsedBy) > 0:
		return 0
	case len(s.UsedBy) > 0:
		return 1
	case s.Idea():
		return 2
	}
	return 3
}

func excerpt(s *note.Status) string {
	if !s.Found() {
		return ""
	}
	ls := s.Text.Lines[s.Match.From:s.Match.To]
	more := ""
	if len(ls) > 8 {
		ls, more = ls[:8], "…\n"
	}
	cut := -1
	for _, l := range ls {
		if t := strings.TrimLeft(l, " \t"); t != "" && (cut < 0 || len(l)-len(t) < cut) {
			cut = len(l) - len(t)
		}
	}
	var b strings.Builder
	lang := strings.TrimPrefix(path.Ext(s.Path), ".")
	switch lang {
	case "py", "ipynb":
		lang = "python"
	}
	b.WriteString("```" + lang + "\n")
	for _, l := range ls {
		b.WriteString(l[min(max(cut, 0), len(l)):] + "\n")
	}
	b.WriteString(more + "```\n\n")
	return b.String()
}
