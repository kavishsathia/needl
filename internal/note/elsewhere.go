package note

import (
	"fmt"
	"slices"
	"strings"
)

// Away is a note that isn't on the current branch.
type Away struct {
	Note  string `json:"note"`
	Title string `json:"title"`
	Where string `json:"where,omitempty"`
	At    string `json:"at"` // the branch, stash or commit that has it
}

// Elsewhere lists the notes that this branch doesn't show, by where they are.
func (s *Store) Elsewhere(b *Book) []Away {
	res := []Away{}
	seen := map[string]bool{}
	put := func(e *Event, at string) {
		if !e.known() || e.Text == nil || b.Notes[e.Note] != nil || seen[e.Note+at] {
			return
		}
		seen[e.Note+at] = true
		a := Away{Note: e.Note, Title: e.Text.Title, At: at}
		if e.Code != nil {
			a.Where = fmt.Sprintf("%s:%d", e.Code.Path, e.Code.Line)
		}
		res = append(res, a)
	}
	for _, d := range b.Waiting {
		switch {
		case d.On(b.Head):
			put(d.Event, "with stashed code")
		case d.Branch == "":
			put(d.Event, "draft on a detached HEAD at "+d.Base[:min(len(d.Base), 8)])
		default:
			put(d.Event, "draft on "+d.Branch)
		}
	}
	var left []string
	for c, es := range s.log.commits {
		if slices.ContainsFunc(es, func(e *Event) bool { return e.known() && b.Notes[e.Note] == nil }) {
			left = append(left, c)
		}
	}
	slices.Sort(left)
	left, _ = s.present(s.log, left, nil)
	g := s.outside(b.Head.Commit, left)
	for _, c := range left {
		if g.parents[c] == nil {
			continue
		}
		at := g.from(c)
		if strings.HasPrefix(c, at) {
			at = "commit " + at + ", on no branch"
		}
		for _, e := range s.log.commits[c] {
			put(e, at)
		}
	}
	slices.SortStableFunc(res, func(x, y Away) int { return strings.Compare(x.At, y.At) })
	return res
}
