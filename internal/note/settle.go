package note

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kavishsathia/needl/internal/anchor"
)

// Drafts and the commits they go to. docs/design.md says what should happen;
// this file does it.

// files reads files of commits, of stashes and of the working tree, once each.
type files struct {
	s       *Store
	known   map[string]*anchor.Text
	stashes []string
}

func (s *Store) files() *files { return &files{s: s, known: map[string]*anchor.Text{}} }

func (f *files) load(specs map[string]string) { // path by "commit:path"
	var need []string
	for spec := range specs {
		if _, ok := f.known[spec]; !ok {
			need = append(need, spec)
		}
	}
	objs, _ := f.s.Repo.Objects(need)
	for _, spec := range need {
		f.known[spec] = nil
		if b, ok := objs[spec]; ok {
			f.known[spec] = anchor.Parse(specs[spec], b)
		}
	}
}

func (f *files) at(commit, path string) *anchor.Text {
	if commit == "" {
		return nil
	}
	spec := commit + ":" + path
	if _, ok := f.known[spec]; !ok {
		f.load(map[string]string{spec: path})
	}
	return f.known[spec]
}

func (f *files) work(path string) *anchor.Text {
	spec := ":" + path
	if t, ok := f.known[spec]; ok {
		return t
	}
	var t *anchor.Text
	if b, err := os.ReadFile(filepath.Join(f.s.Repo.Root, filepath.FromSlash(path))); err == nil {
		t = anchor.Parse(path, b)
	}
	f.known[spec] = t
	return t
}

func fit(c *anchor.Code, t *anchor.Text) anchor.State {
	if t == nil {
		return anchor.Gone
	}
	return anchor.Locate(c, t).State
}

// entry is one line of a reflog, newest first.
type entry struct{ commit, message string }

func (s *Store) reflog(ref string) []entry {
	lines, err := s.Repo.Lines("log", "-g", "-n", "2000", "--format=%H %gs", ref, "--")
	if err != nil {
		return nil
	}
	res := make([]entry, 0, len(lines))
	for _, l := range lines {
		c, m, _ := strings.Cut(l, " ")
		res = append(res, entry{c, m})
	}
	return res
}

var arrived = regexp.MustCompile(`^(reset|checkout|branch|clone|fetch|update by push)|Fast-forward`)

// made lists the commits after base that were made on this branch, oldest
// first. Commits that arrived with a fast-forward were made somewhere else.
func (s *Store) made(ref, base, tip string) []string {
	args := []string{"rev-list", "--first-parent", "--reverse", tip}
	if base != "" {
		args = append(args, "^"+base)
	}
	all, err := s.Repo.Lines(args...)
	if err != nil {
		return []string{tip} // the base isn't here any more
	}
	log := s.reflog(ref)
	if len(log) == 0 {
		return all
	}
	here := map[string]bool{}
	for _, e := range log {
		if !arrived.MatchString(e.message) {
			here[e.commit] = true
		}
	}
	return slices.DeleteFunc(all, func(c string) bool { return !here[c] })
}

func (s *Store) branches() map[string]string {
	res := map[string]string{}
	refs, _ := s.Repo.Lines("for-each-ref", "--format=%(objectname) %(refname)", "refs/heads")
	for _, r := range refs {
		oid, name, _ := strings.Cut(r, " ")
		res[strings.TrimPrefix(name, "refs/heads/")] = oid
	}
	return res
}

var (
	renamed  = regexp.MustCompile(`^Branch: renamed refs/heads/(.+) to refs/heads/`)
	leftHead = regexp.MustCompile(`^checkout: moving from ([0-9a-f]{40,}) to (.+)$`)
)

// adopt gives drafts to the current branch if it is their branch under a new
// name, or if it was created from the detached HEAD they were written on.
func (s *Store) adopt(h Head, heads map[string]string, ds []*Draft) bool {
	if h.Branch == "" || h.Rebasing {
		return false
	}
	var log []entry
	was := map[string]bool{}
	fromDetached := ""
	loaded := false
	changed := false
	for i, d := range ds {
		if d.On(h) || d.Branch != "" && heads[d.Branch] != "" || d.Branch == "" && d.Worktree != h.Worktree {
			continue
		}
		if !loaded {
			loaded = true
			log = s.reflog("refs/heads/" + h.Branch)
			for _, e := range log {
				if m := renamed.FindStringSubmatch(e.message); m != nil {
					was[m[1]] = true
				}
			}
			for _, e := range s.reflog("HEAD") {
				m := leftHead.FindStringSubmatch(e.message)
				if m == nil {
					continue
				}
				if m[2] == h.Branch && len(log) > 0 && log[len(log)-1].commit == m[1] && strings.HasPrefix(log[len(log)-1].message, "branch: Created") {
					fromDetached = m[1]
				}
				break
			}
		}
		take := was[d.Branch]
		if d.Branch == "" && fromDetached != "" {
			take = d.Base == fromDetached || s.isAncestor(d.Base, fromDetached)
		}
		if take {
			c := *d
			c.Branch, c.Worktree = h.Branch, ""
			ds[i] = &c
			changed = true
		}
	}
	return changed
}

func (s *Store) isAncestor(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	_, err := s.Repo.Run("merge-base", "--is-ancestor", a, b)
	return err == nil
}

// settle gives every draft whose commit exists by now to that commit.
func (s *Store) settle(h Head, f *files) error {
	l, err := s.read()
	if err != nil || len(l.draft) == 0 {
		return err
	}
	ds := slices.Clone(l.draft)
	heads := map[string]string{}
	if slices.ContainsFunc(ds, func(d *Draft) bool { return !d.On(h) }) {
		heads = s.branches()
	}
	adopted := s.adopt(h, heads, ds)

	land := map[*Draft]string{}
	keep := map[*Draft]bool{} // landed, but others on its branch still rest on it
	groups := map[string][]*Draft{}
	var order []string
	for _, d := range ds {
		k := d.Branch + "\x00" + d.Worktree
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], d)
	}
	for _, k := range order {
		g := groups[k]
		here := g[0].On(h)
		tip, ref := heads[g[0].Branch], "refs/heads/"+g[0].Branch
		if here {
			tip = h.Commit
			if h.Branch == "" || h.Rebasing {
				ref = "HEAD"
			}
		}
		if tip != "" && (g[0].Branch != "" || here) {
			s.home(g, ref, tip, here, f, land)
		}
		if !here && h.Commit != "" {
			s.carry(g, h.Commit, f, land, keep)
		}
	}
	if len(land) == 0 && !adopted {
		return nil
	}
	add := map[string][]*Event{}
	gone := map[string]bool{}
	renamedTo := map[string]*Draft{}
	for _, d := range ds {
		if c := land[d]; c != "" {
			add[c] = append(add[c], d.Event)
			gone[d.Event.ID] = !keep[d]
		}
		renamedTo[d.Event.ID] = d
	}
	if err := s.attach(add); err != nil {
		return err
	}
	return s.changeDrafts(func(now []*Draft) []*Draft {
		var rest []*Draft
		for _, d := range now {
			if gone[d.Event.ID] {
				continue
			}
			if n := renamedTo[d.Event.ID]; n != nil {
				d = n
			}
			rest = append(rest, d)
		}
		return rest
	})
}

// home finds the commits for the drafts of one branch.
func (s *Store) home(g []*Draft, ref, tip string, here bool, f *files, land map[*Draft]string) {
	type stretch struct {
		made []string
		pos  map[string]int
	}
	known := map[string]*stretch{}
	since := func(base string) *stretch {
		if st := known[base]; st != nil {
			return st
		}
		st := &stretch{made: s.made(ref, base, tip), pos: map[string]int{}}
		args := []string{"rev-list", "--topo-order", "--reverse", tip}
		if base != "" {
			args = append(args, "^"+base)
		}
		all, _ := s.Repo.Lines(args...)
		for i, c := range all {
			st.pos[c] = i
		}
		known[base] = st
		return st
	}
	waits := map[string]bool{} // notes with an event that has no commit yet
	last := map[string]string{}
	for _, d := range g {
		if d.Base == tip || waits[d.Event.Note] {
			waits[d.Event.Note] = true
			continue
		}
		st := since(d.Base)
		c := ""
		if d.Fresh && d.Event.Code != nil {
			c = s.withCode(d, tip, here, st.made, f)
		} else if len(st.made) > 0 {
			c = st.made[0]
		}
		if c == "" {
			waits[d.Event.Note] = true
			continue
		}
		if p := last[d.Event.Note]; p != "" && st.pos[p] > st.pos[c] {
			c = p // never before an earlier event of the same note
		}
		last[d.Event.Note] = c
		land[d] = c
	}
	follow(g, land)
}

// follow lands the notes that landed notes rest on, if they were still waiting.
func follow(g []*Draft, land map[*Draft]string) {
	for again := true; again; {
		again = false
		for _, d := range g {
			c := land[d]
			if c == "" || d.Event.Text == nil && len(d.Event.Rests) == 0 {
				continue
			}
			rests := d.Event.Rests
			if d.Event.Text != nil {
				rests = d.Event.Text.Rests
			}
			for _, o := range g {
				if land[o] == "" && !o.Fresh && slices.Contains(rests, o.Event.Note) {
					land[o] = c
					again = true
				}
			}
		}
	}
}

// withCode finds the commit that brought the code of a draft.
func (s *Store) withCode(d *Draft, tip string, here bool, made []string, f *files) string {
	c := d.Event.Code
	args := []string{"rev-list", "--topo-order", "--reverse", tip}
	if d.Base != "" {
		args = append(args, "^"+d.Base)
	}
	touched, err := s.Repo.Lines(append(args, "--", c.Path)...)
	if err != nil {
		return tip
	}
	if at := firstWith(c, touched, f); at != "" {
		return at
	}
	if !here || s.stashed(d, tip, f) {
		return ""
	}
	inWork := f.work(c.Path)
	switch {
	case fit(c, inWork) <= anchor.Nearby:
		return "" // still not committed
	case inWork == nil && f.at(tip, c.Path) == nil && len(made) > 0:
		return made[0] // the file was renamed or deleted before it was committed
	case len(touched) > 0:
		return touched[0] // the lines were changed again before they were committed
	}
	return ""
}

func firstWith(c *anchor.Code, commits []string, f *files) string {
	specs := map[string]string{}
	for _, t := range commits {
		specs[t+":"+c.Path] = c.Path
	}
	f.load(specs)
	for _, want := range []anchor.State{anchor.Same, anchor.Nearby} {
		for _, t := range commits {
			if fit(c, f.at(t, c.Path)) <= want {
				return t
			}
		}
	}
	return ""
}

// carry lands drafts of another branch whose code was committed on this one.
func (s *Store) carry(g []*Draft, tip string, f *files, land map[*Draft]string, keep map[*Draft]bool) {
	mine := map[*Draft]string{}
	for _, d := range g {
		if land[d] != "" || !d.Fresh || d.Event.Code == nil || d.Base == tip {
			continue
		}
		args := []string{"rev-list", "--topo-order", "--reverse", tip}
		if d.Base != "" {
			args = append(args, "^"+d.Base)
		}
		touched, err := s.Repo.Lines(append(args, "--", d.Event.Code.Path)...)
		if err != nil {
			continue
		}
		if c := firstWith(d.Event.Code, touched, f); c != "" {
			mine[d] = c
		}
	}
	if len(mine) == 0 {
		return
	}
	along(g, mine)
	for d, c := range mine {
		if land[d] != "" {
			continue
		}
		land[d] = c
		if d.Event.Code == nil || !d.Fresh {
			for _, o := range g {
				if land[o] == "" && mine[o] == "" && o.Event.Text != nil && slices.Contains(o.Event.Text.Rests, d.Event.Note) {
					keep[d] = true
				}
			}
		}
	}
}

// along adds the drafts that go with those that are carried: other events of the
// same notes, and the ideas they rest on.
func along[T any](g []*Draft, taken map[*Draft]T) {
	for again := true; again; {
		again = false
		want := map[string]T{}
		for _, d := range g {
			v, ok := taken[d]
			if !ok {
				continue
			}
			if _, ok := want[d.Event.Note]; !ok {
				want[d.Event.Note] = v
			}
			if d.Event.Text != nil {
				for _, r := range d.Event.Text.Rests {
					want[r] = v
				}
			}
		}
		for _, d := range g {
			if _, ok := taken[d]; ok || d.Fresh {
				continue
			}
			if v, ok := want[d.Event.Note]; ok {
				taken[d] = v
				again = true
			}
		}
	}
}

// visible picks the drafts that the working tree should show, and lists those
// that wait elsewhere.
func (s *Store) visible(h Head, ds []*Draft, f *files) (show, wait []*Draft) {
	others := map[string][]*Draft{}
	var order []string
	for _, d := range ds {
		switch {
		case !d.On(h):
			if others[d.Branch] == nil {
				order = append(order, d.Branch)
			}
			others[d.Branch] = append(others[d.Branch], d)
		case s.stashed(d, h.Commit, f):
			wait = append(wait, d)
		default:
			show = append(show, d)
		}
	}
	if len(others) == 0 {
		return show, wait
	}
	busy := map[string]bool{} // branches that another worktree is on
	if out, err := s.Repo.Lines("worktree", "list", "--porcelain"); err == nil {
		for _, l := range out {
			if b, ok := strings.CutPrefix(l, "branch refs/heads/"); ok && b != h.Branch {
				busy[b] = true
			}
		}
	}
	for _, b := range order {
		g := others[b]
		taken := map[*Draft]bool{}
		for _, d := range g {
			c := d.Event.Code
			if busy[b] || !d.Fresh || c == nil {
				continue
			}
			if fit(c, f.work(c.Path)) <= anchor.Nearby && fit(c, f.at(h.Commit, c.Path)) > anchor.Nearby {
				taken[d] = true
			}
		}
		along(g, taken)
		for _, d := range g {
			if taken[d] {
				show = append(show, d)
			} else {
				wait = append(wait, d)
			}
		}
	}
	return show, wait
}

// stashed says whether the code of a draft was put away with git stash: a stash
// has it, and the working tree is like the commit where it would be.
func (s *Store) stashed(d *Draft, head string, f *files) bool {
	c := d.Event.Code
	if !d.Fresh || c == nil || fit(c, f.work(c.Path)) == anchor.Same {
		return false
	}
	if f.stashes == nil {
		f.stashes, _ = s.Repo.Lines("log", "-g", "--format=%H", "refs/stash", "--")
		f.stashes = append(f.stashes, "")
	}
	for _, st := range f.stashes[:len(f.stashes)-1] {
		// The third parent of a stash has the files that git didn't know.
		if fit(c, f.at(st, c.Path)) == anchor.Same || fit(c, f.at(st+"^3", c.Path)) == anchor.Same {
			return alike(c, f.work(c.Path), f.at(head, c.Path))
		}
	}
	return false
}

// alike says whether two versions of a file are the same where the code would be.
func alike(c *anchor.Code, a, b *anchor.Text) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	x, y := anchor.Locate(c, a), anchor.Locate(c, b)
	return x.State == y.State && slices.Equal(a.Lines[x.From:x.To], b.Lines[y.From:y.To]) &&
		slices.Equal(a.Lines[x.Around[0]:x.Around[1]], b.Lines[y.Around[0]:y.Around[1]])
}
