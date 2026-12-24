package note

import (
	"slices"
	"strings"

	"github.com/kavishsathia/needl/internal/anchor"
)

// Note is what its events add up to on this branch.
type Note struct {
	ID        string
	Text      *Text    // as it reads now; the latest version if there are several
	Versions  []*Event // more than one if two branches rewrote it differently
	Choice    string   // the alternative that is chosen now
	Choices   []*Event // more than one if two branches chose differently
	Pick      *Event   // who picked it, if it isn't the writer's own choice
	Does      string   // the alternative that the code was last said to follow
	Rests     []string // the notes it rests on
	UsedBy    []string // the notes that rest on it
	Code      []*anchor.Code
	Questions []*Event
	Retired   *Event
	Torn      bool     // one branch retired it, another one rewrote it
	Events    []*Event // oldest first
	Draft     bool     // some of it has no commit yet

	seen map[string][]string
}

// Idea says whether the note has no code.
func (n *Note) Idea() bool { return len(n.Code) == 0 }

// Says is a fingerprint of what the note says now.
func (n *Note) Says() string {
	if n.Retired != nil {
		return "retired"
	}
	return n.Text.says(n.Choice)
}

// Conflict says whether two branches changed the note in ways that don't fit.
func (n *Note) Conflict() bool { return len(n.Versions) > 1 || len(n.Choices) > 1 || n.Torn }

// Book is all notes as this working tree should show them.
type Book struct {
	Store   *Store
	Head    Head
	Notes   map[string]*Note
	Order   []*Note  // ideas and all, oldest first
	Behind  []Behind // notes whose code came here without them
	Missing int      // notes on commits that this repository doesn't have
	Waiting []*Draft // drafts that belong to another branch, or to a stash
	Shallow bool
}

// Load settles what can be settled and reads the notes of the current branch.
func (s *Store) Load() (*Book, error) {
	if err := s.joinFetched(); err != nil {
		return nil, err
	}
	h := s.head()
	f := s.files()
	if err := s.settle(h, f); err != nil {
		return nil, err
	}
	l, err := s.read()
	if err != nil {
		return nil, err
	}
	reach, err := s.reachable(l, h.Commit, h.key())
	if err != nil {
		return nil, err
	}
	b := &Book{Store: s, Head: h, Notes: map[string]*Note{}}
	if b.Behind, b.Missing, err = s.follow(h, reach, f); err != nil {
		return nil, err
	}
	if b.Missing > 0 {
		out, _ := s.Repo.Run("rev-parse", "--is-shallow-repository")
		b.Shallow = out == "true"
	}
	if l, err = s.read(); err != nil {
		return nil, err
	}
	byNote := map[string][]*Event{}
	seen := map[string]bool{}
	put := func(e *Event) {
		if e.known() && !seen[e.ID] {
			seen[e.ID] = true
			byNote[e.Note] = append(byNote[e.Note], e)
		}
	}
	for c, es := range l.commits {
		if reach[c] {
			for _, e := range es {
				put(e)
			}
		}
	}
	var show []*Draft
	show, b.Waiting = s.visible(h, l.draft, f)
	draft := map[string]bool{}
	for _, d := range show {
		if !seen[d.Event.ID] {
			draft[d.Event.Note] = true
		}
		put(d.Event)
	}
	for id, es := range byNote {
		if n := s.fold(id, es); n != nil {
			n.Draft = draft[id]
			b.Notes[id] = n
			b.Order = append(b.Order, n)
		}
	}
	slices.SortFunc(b.Order, func(x, y *Note) int {
		if c := strings.Compare(x.Events[0].Time, y.Events[0].Time); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	for _, n := range b.Order {
		for _, r := range n.Rests {
			if t := b.Notes[r]; t != nil && n.Retired == nil {
				t.UsedBy = append(t.UsedBy, n.ID)
			}
		}
	}
	return b, nil
}

// fold adds up the events of one note. Events know which ones came before them,
// so this doesn't depend on clocks, or on the order of commits.
func (s *Store) fold(id string, es []*Event) *Note {
	sortEvents(es)
	n := &Note{ID: id, Events: es, seen: map[string][]string{}}
	past := map[string]map[string]bool{}
	var before func(e *Event) map[string]bool
	before = func(e *Event) map[string]bool {
		if p, ok := past[e.ID]; ok {
			return p
		}
		p := map[string]bool{}
		past[e.ID] = p
		for _, a := range e.After {
			p[a] = true
			if o := s.events[a]; o != nil {
				for k := range before(o) {
					p[k] = true
				}
				continue
			}
			// An event we never saw. Whatever is older was known to it.
			for _, o := range es {
				if o.Time < e.Time {
					p[o.ID] = true
				}
			}
		}
		return p
	}
	// latest gives the events of a kind that no other one of that kind follows.
	latest := func(es []*Event, is func(*Event) bool) []*Event {
		var of, res []*Event
		for _, e := range es {
			if is(e) {
				of = append(of, e)
			}
		}
		for _, e := range of {
			if !slices.ContainsFunc(of, func(o *Event) bool { return before(o)[e.ID] }) {
				res = append(res, e)
			}
		}
		return res
	}
	text := func(e *Event) bool { return e.Text != nil }

	n.Versions = latest(es, text)
	if len(n.Versions) == 0 {
		return nil // the note itself isn't on this branch
	}
	main := n.Versions[len(n.Versions)-1]
	n.Text = main.Text
	n.Versions = slices.DeleteFunc(n.Versions, func(e *Event) bool {
		return e != main && e.Text.says("") == main.Text.says("")
	})

	for _, e := range latest(es, func(e *Event) bool { return e.Text != nil || e.Kind == Retired }) {
		if e.Kind == Retired {
			n.Retired = e
		} else {
			n.Torn = true
		}
	}
	if n.Torn = n.Torn && n.Retired != nil; n.Torn {
		n.Retired = nil
	}

	if d := n.Text.Decision; d != nil {
		chooses := func(e *Event) bool {
			c := chosen(e)
			return c != "" && d.option(c) != nil
		}
		choice := func(es []*Event) []*Event {
			res := latest(es, chooses)
			return slices.DeleteFunc(slices.Clone(res), func(e *Event) bool {
				l := res[len(res)-1]
				return e != l && strings.EqualFold(chosen(e), chosen(l))
			})
		}
		n.Choice = d.Choice
		n.Does = d.Choice
		if n.Choices = choice(es); len(n.Choices) > 0 {
			l := n.Choices[len(n.Choices)-1]
			n.Choice = d.option(chosen(l)).Name
			if l.Kind == Picked {
				n.Pick = l
			}
		}
		if bs := latest(es, compares); len(bs) > 0 {
			b := bs[len(bs)-1]
			known := before(b)
			if c := choice(slices.DeleteFunc(slices.Clone(es), func(e *Event) bool { return e != b && !known[e.ID] })); len(c) > 0 {
				n.Does = d.option(chosen(c[len(c)-1])).Name
			}
		}
	}

	for _, e := range latest(es, compares) {
		if e.Code != nil {
			n.Code = append(n.Code, e.Code)
		}
	}
	slices.Reverse(n.Code) // the latest first

	n.Rests = slices.Clone(n.Text.Rests)
	for _, e := range es {
		if e.Kind != Linked || before(main)[e.ID] {
			continue
		}
		for _, r := range e.Rests {
			if !slices.Contains(n.Rests, r) {
				n.Rests = append(n.Rests, r)
			}
		}
		n.Rests = slices.DeleteFunc(n.Rests, func(r string) bool { return slices.Contains(e.Drops, r) })
	}
	for _, r := range n.Rests {
		for _, e := range latest(es, func(e *Event) bool { return e.Seen[r] != "" }) {
			n.seen[r] = append(n.seen[r], e.Seen[r])
		}
	}

	answers := latest(es, func(e *Event) bool { return compares(e) || e.Kind == Retired })
	for _, e := range es {
		if e.Kind == Questioned && !slices.ContainsFunc(answers, func(a *Event) bool { return before(a)[e.ID] }) {
			n.Questions = append(n.Questions, e)
		}
	}
	return n
}

// compares says whether an event looked at the code as it was then.
func compares(e *Event) bool { return e.Kind == Added || e.Kind == Rewritten || e.Kind == Confirmed }

// chosen gives the alternative that an event decided for, or "".
func chosen(e *Event) string {
	if e.Kind == Added && e.Text != nil && e.Text.Decision != nil {
		return e.Text.Decision.Choice
	}
	return e.Choice
}

// heads gives the ids of the latest events of a note.
func (n *Note) heads() []string {
	followed := map[string]bool{}
	for _, e := range n.Events {
		for _, a := range e.After {
			followed[a] = true
		}
	}
	var res []string
	for _, e := range n.Events {
		if !followed[e.ID] {
			res = append(res, e.ID)
		}
	}
	return res
}
