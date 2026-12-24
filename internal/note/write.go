package note

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/kavishsathia/needl/internal/anchor"
)

// WhoAgent guesses which agent is running the command.
func WhoAgent() By {
	b := By{Role: Agent}
	switch {
	case os.Getenv("NEEDL_AGENT") != "":
		b.Name = os.Getenv("NEEDL_AGENT")
	case os.Getenv("CLAUDECODE") != "":
		b.Name = "Claude Code"
	case os.Getenv("CURSOR_AGENT") != "":
		b.Name = "Cursor"
	case os.Getenv("GEMINI_CLI") != "":
		b.Name = "Gemini CLI"
	case os.Getenv("CODEX_THREAD_ID") != "", os.Getenv("CODEX_SANDBOX") != "":
		b.Name = "Codex"
	}
	return b
}

// WhoResearcher is the person whose name git knows.
func (s *Store) WhoResearcher() By {
	name, _ := s.Repo.Run("config", "user.name")
	return By{Role: Researcher, Name: name}
}

// record writes events as drafts of the current branch, in one step.
func (b *Book) record(es ...*Event) error {
	f := &files{b.Store, map[string]*anchor.Text{}}
	var ds []*Draft
	for _, e := range es {
		e.V = version
		e.ID = randomID(10)
		e.Time = now()
		if n := b.Notes[e.Note]; n != nil {
			e.After = n.heads()
			// Later than what it follows, even if a clock was wrong.
			if l := n.Events[len(n.Events)-1].Time; e.Time <= l {
				if t, err := time.Parse(stamp, l); err == nil {
					e.Time = t.Add(time.Millisecond).UTC().Format(stamp)
				}
			}
		}
		d := &Draft{Branch: b.Head.Branch, Base: b.Head.Commit, Event: e}
		if d.Branch == "" {
			d.Worktree = b.Head.Worktree
		}
		if e.Code != nil {
			d.Fresh = fit(e.Code, f.at(b.Head.Commit, e.Code.Path)) != anchor.Same
		}
		ds = append(ds, d)
	}
	return b.Store.changeDrafts(func(old []*Draft) []*Draft { return append(old, ds...) })
}

func (b *Book) see(rests []string) map[string]string {
	if len(rests) == 0 {
		return nil
	}
	m := map[string]string{}
	for _, r := range rests {
		if t := b.Notes[r]; t != nil {
			m[r] = t.Says()
		}
	}
	return m
}

// Add writes a new note. code is nil for an idea.
func (b *Book) Add(by By, t *Text, code *anchor.Code) (string, error) {
	id := randomID(6)
	for b.Store.Knows(id) {
		id = randomID(6)
	}
	return id, b.record(&Event{Note: id, Kind: Added, By: by, Text: t, Code: code, Seen: b.see(t.Rests)})
}

// Knows says whether a note exists on any branch.
func (s *Store) Knows(id string) bool {
	for _, e := range s.events {
		if e.Note == id {
			return true
		}
	}
	return false
}

// Rewrite replaces what a note says. code is where its lines are now.
func (b *Book) Rewrite(by By, n *Note, t *Text, code *anchor.Code) error {
	e := &Event{Note: n.ID, Kind: Rewritten, By: by, Text: t, Code: code, Seen: b.see(t.Rests)}
	if d := t.Decision; d != nil && (d.Choice != n.Choice || len(n.Choices) > 1) {
		e.Choice = d.Choice
	}
	return b.record(e)
}

// Confirm says that a note still holds for the code as it is now.
func (b *Book) Confirm(by By, st *Status, because string) error {
	e, err := b.confirmation(by, st, because)
	if err != nil {
		return err
	}
	return b.record(e)
}

// ConfirmAll confirms several notes in one step.
func (b *Book) ConfirmAll(by By, sts []*Status, because string) error {
	var es []*Event
	for _, st := range sts {
		e, err := b.confirmation(by, st, because)
		if err != nil {
			return err
		}
		es = append(es, e)
	}
	return b.record(es...)
}

func (b *Book) confirmation(by By, st *Status, because string) (*Event, error) {
	switch {
	case st.Is(IsConflict):
		return nil, fmt.Errorf("two branches changed %s (“%s”) differently, so there is no single note to confirm.\nRead both with `needl show %s`, then write the one that is right: `needl rewrite %s --take 1`, or --take 2, or new words with --why", st.ID, st.Note.Text.Title, st.ID, st.ID)
	case st.Is(IsGone):
		return nil, fmt.Errorf("the code of %s (“%s”) is gone, so it can't be confirmed.\nIf the reason went with it: needl retire %s --because \"...\"\nIf it applies to other lines now: needl rewrite %s --on FILE:LINE", st.ID, st.Note.Text.Title, st.ID, st.ID)
	case st.Is(IsPicked) && !st.Is(IsChanged, IsNearby) && because == "":
		return nil, fmt.Errorf("“%s” was picked for %s (“%s”), but its code hasn't changed since.\nChange the code first, then say why the new choice is right: needl rewrite %s --because \"...\"\nIf the code already does it: needl confirm %s --because \"...\"", st.Choice, st.ID, st.Note.Text.Title, st.ID, st.ID)
	}
	for _, r := range st.Rests {
		if t := b.Notes[r]; t == nil {
			return nil, fmt.Errorf("%s rests on %s, which isn't on this branch.\nTake it along with `needl bring %s`, or cut the link with `needl link %s --drop %s`", st.ID, r, r, st.ID, r)
		}
	}
	e := &Event{Note: st.ID, Kind: Confirmed, By: by, Because: because, Seen: b.see(st.Rests)}
	if st.Base != nil {
		e.Code = anchor.Capture(st.Text, st.Match.From, st.Match.To)
	}
	return e, nil
}

// Choose picks another alternative of a decision.
func (b *Book) Choose(by By, n *Note, name, because string) error {
	if n.Text.Decision == nil {
		return fmt.Errorf("%s (“%s”) is not a decision, so there is nothing to pick", n.ID, n.Text.Title)
	}
	o := n.Text.Decision.option(name)
	if o == nil {
		var names []string
		for _, o := range n.Text.Decision.Options {
			names = append(names, fmt.Sprintf("%q", o.Name))
		}
		return fmt.Errorf("%s has no alternative %q. It has %s", n.ID, name, strings.Join(names, ", "))
	}
	if o.Name == n.Choice && len(n.Choices) < 2 {
		return fmt.Errorf("“%s” is already what %s chooses", o.Name, n.ID)
	}
	return b.record(&Event{Note: n.ID, Kind: Picked, By: by, Choice: o.Name, Because: because})
}

// Question asks for a note to be looked at again.
func (b *Book) Question(by By, n *Note, what string) error {
	return b.record(&Event{Note: n.ID, Kind: Questioned, By: by, Because: what})
}

// Retire ends a note.
func (b *Book) Retire(by By, n *Note, because string) error {
	return b.record(&Event{Note: n.ID, Kind: Retired, By: by, Because: because})
}

// Link makes a note rest on others, or not any more.
func (b *Book) Link(by By, n *Note, rests, drops []string) error {
	for _, r := range rests {
		if b.reaches(r, n.ID, map[string]bool{}) {
			return fmt.Errorf("%s already rests on %s, so the link would go in a circle", r, n.ID)
		}
	}
	return b.record(&Event{Note: n.ID, Kind: Linked, By: by, Rests: rests, Drops: drops, Seen: b.see(rests)})
}

func (b *Book) reaches(from, to string, seen map[string]bool) bool {
	if from == to {
		return true
	}
	if n := b.Notes[from]; n != nil && !seen[from] {
		seen[from] = true
		return slices.ContainsFunc(n.Rests, func(r string) bool { return b.reaches(r, to, seen) })
	}
	return false
}

// Brought says what Bring did.
type Brought struct {
	Notes []string // taken along
	Left  []string // not taken, because their code isn't here
}

// Bring takes notes along that belong to another branch, commit or stash. what
// is a branch, any revision, or the id of a note. With all it also takes notes
// whose code isn't here.
func (b *Book) Bring(what string, all bool) (*Brought, error) {
	s := b.Store
	l, err := s.read()
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, n := range b.Notes {
		for _, e := range n.Events {
			have[e.ID] = true
		}
	}
	var es []*Event
	take := func(e *Event) {
		if e.known() && !have[e.ID] && !slices.Contains(es, e) {
			es = append(es, e)
		}
	}
	id := ""
	if s.Knows(what) {
		id = what
		for _, e := range s.events {
			if e.Note == id {
				take(e)
			}
		}
		if len(es) == 0 {
			return nil, fmt.Errorf("%s is already here", id)
		}
	} else {
		detached := what == "HEAD" || what == "detached"
		for _, d := range l.draft {
			if d.Branch == what && what != "" || detached && d.Branch == "" {
				take(d.Event)
			}
		}
		if tip := s.Repo.Resolve(what + "^{commit}"); tip != "" {
			there, err := s.reachable(Head{Commit: tip})
			if err != nil {
				return nil, err
			}
			for c, ces := range l.commits {
				if there[c] {
					for _, e := range ces {
						take(e)
					}
				}
			}
		} else if len(es) == 0 {
			return nil, fmt.Errorf("%q is neither a note nor a branch. `needl list --elsewhere` shows the notes that aren't on this branch", what)
		}
	}
	// What they rest on comes too.
	for i := 0; i < len(es); i++ {
		var rests []string
		if es[i].Text != nil {
			rests = es[i].Text.Rests
		}
		for _, r := range append(slices.Clone(rests), es[i].Rests...) {
			if b.Notes[r] == nil {
				for _, e := range s.events {
					if e.Note == r {
						take(e)
					}
				}
			}
		}
	}
	sortEvents(es)

	f := &files{s, map[string]*anchor.Text{}}
	res := &Brought{}
	byNote := map[string][]*Event{}
	var order []string
	for _, e := range es {
		if byNote[e.Note] == nil {
			order = append(order, e.Note)
		}
		byNote[e.Note] = append(byNote[e.Note], e)
	}
	here := func(es []*Event) bool {
		coded := false
		for _, e := range es {
			if e.Code == nil {
				continue
			}
			coded = true
			if t := f.work(e.Code.Path); t != nil {
				if m := anchor.Locate(e.Code, t); m.State <= anchor.Nearby || m.State == anchor.Changed && m.Score >= 0.4 {
					return true
				}
			}
		}
		return !coded
	}
	add := map[string][]*Event{}
	var ds []*Draft
	for _, n := range order {
		if !all && n != id && !here(byNote[n]) {
			res.Left = append(res.Left, n)
			continue
		}
		res.Notes = append(res.Notes, n)
		for _, e := range byNote[n] {
			// The commit that brought the code here is the one it belongs to.
			c := ""
			if e.Code != nil && b.Head.Commit != "" {
				if touched, err := s.Repo.Lines("rev-list", "--topo-order", "--reverse", "-n", "500", b.Head.Commit, "--", e.Code.Path); err == nil {
					c = firstWith(e.Code, touched, f)
				}
			}
			if c != "" && s.fresh(c, e) {
				add[c] = append(add[c], e)
				continue
			}
			d := &Draft{Branch: b.Head.Branch, Base: b.Head.Commit, Event: e}
			if d.Branch == "" {
				d.Worktree = b.Head.Worktree
			}
			ds = append(ds, d)
		}
	}
	// Ideas go where the first note that needs them went.
	home := ""
	for c := range add {
		if home == "" || s.isAncestor(c, home) {
			home = c
		}
	}
	if home != "" {
		for _, d := range ds {
			add[home] = append(add[home], d.Event)
		}
		ds = nil
	}
	if len(res.Notes) == 0 {
		return res, nil
	}
	if err := s.attach(add); err != nil {
		return nil, err
	}
	moved := map[string]bool{}
	for _, d := range ds {
		moved[d.Event.ID] = true
	}
	for _, es := range add {
		for _, e := range es {
			moved[e.ID] = true
		}
	}
	return res, s.changeDrafts(func(old []*Draft) []*Draft {
		old = slices.DeleteFunc(old, func(d *Draft) bool { return moved[d.Event.ID] })
		return append(old, ds...)
	})
}

// fresh says whether a commit is new compared with the one an event is on, so
// that putting the event there doesn't show it on branches it doesn't belong to.
func (s *Store) fresh(c string, e *Event) bool {
	l := s.log
	for at, es := range l.commits {
		if slices.ContainsFunc(es, func(o *Event) bool { return o.ID == e.ID }) {
			if s.isAncestor(c, at) {
				return false
			}
		}
	}
	return true
}

// Leave stops needl from asking about notes that were left behind.
func (b *Book) Leave(what string) (int, error) {
	n := 0
	var ids []string
	for _, x := range b.Behind {
		if x.Note == what || x.From == what {
			ids = append(ids, x.Note)
			n++
		}
	}
	if n == 0 {
		return 0, errors.New("nothing in the backlog came from " + what)
	}
	b.Store.memorize(func(m memory) {
		if c := m[b.Head.key()]; c != nil {
			c.Left = append(c.Left, ids...)
		}
	})
	return n, nil
}

// Settle moves drafts to the commits that have been made since.
func (s *Store) Settle() error {
	return s.settle(s.head(), &files{s, map[string]*anchor.Text{}})
}
