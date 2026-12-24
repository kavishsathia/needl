package note

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kavishsathia/needl/internal/anchor"
)

// Git leaves the old commits, and their notes, behind when it rewrites history.
// This file finds the commits that took their place.

// Behind is a note whose code is on this branch while its commit isn't, and
// needl can't be sure that it belongs here.
type Behind struct {
	Note   string `json:"note"`
	Title  string `json:"title"`
	Commit string `json:"commit"`
	From   string `json:"from"` // a branch that has the commit, or the commit
}

// memory is needl/cache.json: what was compared already, by branch.
type memory map[string]*compared

type compared struct {
	Tip     string   `json:"tip"`
	Commits []string `json:"commits"` // left behind, and compared with everything up to Tip; with their number of events
	Behind  []Behind `json:"behind,omitempty"`
	Left    []string `json:"left,omitempty"` // notes that somebody chose to leave where they are
}

func (s *Store) memoryFile() string { return filepath.Join(s.Repo.Common, "needl", "cache.json") }

func (s *Store) remember() memory {
	m := memory{}
	if b, err := os.ReadFile(s.memoryFile()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (s *Store) memorize(change func(memory)) {
	m := s.remember()
	change(m)
	b, _ := json.Marshal(m)
	WriteFile(s.memoryFile(), b)
}

// WriteFile writes a file in one step, so that nobody reads half of it.
func WriteFile(name string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(name), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = t.Write(b)
	if e := t.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(t.Name(), name)
	}
	if err != nil {
		os.Remove(t.Name())
	}
	return err
}

func (h Head) key() string {
	if h.Branch != "" {
		return h.Branch
	}
	return "@" + h.Worktree
}

// follow copies notes from commits left behind to the commits that replaced
// them. It gives the notes it wasn't sure about, and how many notes are on
// commits that this repository doesn't have.
func (s *Store) follow(h Head, reach map[string]bool, f *files) (behind []Behind, missing int, err error) {
	l, err := s.read()
	if err != nil || h.Commit == "" {
		return nil, 0, err
	}
	have := map[string]bool{}
	for c, es := range l.commits {
		if reach[c] {
			for _, e := range es {
				have[e.ID] = true
			}
		}
	}
	var left []string
	for c, es := range l.commits {
		if !reach[c] && slices.ContainsFunc(es, func(e *Event) bool { return e.known() && !have[e.ID] }) {
			left = append(left, c)
		}
	}
	if len(left) == 0 {
		return nil, 0, nil
	}
	slices.Sort(left)
	mem := s.remember()[h.key()]
	if mem == nil {
		mem = &compared{}
	}
	left, missing = s.present(l, left, have)
	var fresh, old []string
	grown := mem.Tip != h.Commit && s.isAncestor(mem.Tip, h.Commit)
	for _, c := range left {
		if slices.Contains(mem.Commits, l.counted(c)) && (grown || mem.Tip == h.Commit) {
			old = append(old, c)
		} else {
			fresh = append(fresh, c)
		}
	}
	add := map[string][]*Event{}
	var found []Behind
	if len(fresh) > 0 {
		found = append(found, s.compare(l, h, fresh, "", have, f, add)...)
	}
	if len(old) > 0 && grown {
		found = append(found, s.compare(l, h, old, mem.Tip, have, f, add)...)
	}
	for _, b := range mem.Behind {
		if len(old) > 0 && slices.Contains(old, b.Commit) && !slices.Contains(found, b) {
			found = append(found, b)
		}
	}
	for c, es := range add {
		es = slices.DeleteFunc(es, func(e *Event) bool { return have[e.ID] })
		if add[c] = es; len(es) == 0 {
			delete(add, c)
		}
		for _, e := range es {
			have[e.ID] = true
		}
	}
	if err := s.attach(add); err != nil {
		return nil, missing, err
	}
	for c := range add {
		reach[c] = true
	}
	// What was copied isn't behind any more.
	found = slices.DeleteFunc(found, func(b Behind) bool {
		return !slices.ContainsFunc(l.commits[b.Commit], func(e *Event) bool { return e.Note == b.Note && !have[e.ID] })
	})
	if mem.Tip != h.Commit || len(fresh) > 0 || len(found) != len(mem.Behind) {
		for i, c := range left {
			left[i] = l.counted(c)
		}
		s.memorize(func(m memory) {
			m[h.key()] = &compared{Tip: h.Commit, Commits: left, Behind: found, Left: mem.Left}
		})
	}
	return slices.DeleteFunc(slices.Clone(found), func(b Behind) bool { return slices.Contains(mem.Left, b.Note) }), missing, nil
}

func (l *log) counted(c string) string { return fmt.Sprintf("%s:%d", c, len(l.commits[c])) }

// present drops the commits that this repository doesn't have and counts their notes.
func (s *Store) present(l *log, commits []string, have map[string]bool) ([]string, int) {
	out, err := s.Repo.Pipe([]byte(strings.Join(commits, "\n")+"\n"), "cat-file", "--batch-check=%(objecttype)")
	if err != nil {
		return commits, 0
	}
	lines := strings.Split(string(out), "\n")
	var res []string
	notes := map[string]bool{}
	for i, c := range commits {
		if i < len(lines) && lines[i] == "commit" {
			res = append(res, c)
			continue
		}
		for _, e := range l.commits[c] {
			if e.known() && !have[e.ID] {
				notes[e.Note] = true
			}
		}
	}
	return res, len(notes)
}

// change is what a commit did, file by file.
type change struct {
	commit string
	who    string            // author, author time and subject; a rebase keeps them
	files  map[string]string // the lines added and removed, by path
}

func (c *change) within(o *change) bool {
	if len(c.files) == 0 {
		return false
	}
	for p, h := range c.files {
		if o.files[p] != h {
			return false
		}
	}
	return true
}

var plainDiff = []string{"--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", "--full-index", "-U0", "-p"}

func (s *Store) changes(stdin []string, args ...string) []*change {
	a := append([]string{"log", "--format=%x01%H%x00%ae %at %s"}, plainDiff...)
	a = append(a, args...)
	var in []byte
	if stdin != nil {
		in = []byte(strings.Join(stdin, "\n") + "\n")
	}
	out, err := s.Repo.Pipe(in, a...)
	if err != nil {
		return nil
	}
	return parseChanges(string(out))
}

func parseChanges(out string) []*change {
	var res []*change
	var cur *change
	file, binary := "", false
	var body []string
	flush := func() {
		if cur != nil && file != "" {
			cur.files[file] = hash(body...)
		}
		file, binary, body = "", false, nil
	}
	index := ""
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "\x01"):
			flush()
			c, who, _ := strings.Cut(l[1:], "\x00")
			cur = &change{commit: c, who: who, files: map[string]string{}}
			res = append(res, cur)
		case strings.HasPrefix(l, "diff --git "):
			flush()
			if cur == nil { // a plain diff has no commit
				cur = &change{files: map[string]string{}}
				res = append(res, cur)
			}
			file = strings.TrimPrefix(l, "diff --git ")
		case file == "":
		case strings.HasPrefix(l, "index "):
			index = l
		case strings.HasPrefix(l, "Binary files"):
			binary = true
		case strings.HasPrefix(l, "+"), strings.HasPrefix(l, "-"), strings.HasPrefix(l, "new file"), strings.HasPrefix(l, "deleted file"):
			body = append(body, l)
		}
		if binary {
			body = append(body, index)
			binary = false
		}
	}
	flush()
	return res
}

func (c *change) paths() []string {
	var res []string
	for f := range c.files {
		// "a/x b/x": both halves are the same because renames are off.
		if n := (len(f) - 1) / 2; n > 2 {
			res = append(res, strings.Trim(f[2:n], `"`))
		}
	}
	return res
}

// compare looks for the replacements of commits among those reachable from HEAD
// but not from since. It puts their events into add, and returns notes whose
// code is here although no commit fits.
func (s *Store) compare(l *log, h Head, left []string, since string, have map[string]bool, f *files, add map[string][]*Event) []Behind {
	copyTo := func(from, to string) {
		add[to] = append(add[to], l.commits[from]...)
	}
	open := map[string]bool{}
	for _, c := range left {
		open[c] = true
	}

	// The part of history that isn't on this branch.
	g := s.outside(h.Commit, left)

	// What git's own log says about replacements.
	replaced := map[string]string{}
	mine := map[string]bool{} // commits that this branch had before
	logs := [][]entry{s.reflog("HEAD")}
	if h.Branch != "" {
		logs = append(logs, s.reflog("refs/heads/"+h.Branch))
	}
	for i, log := range logs {
		for k, e := range log {
			if strings.HasPrefix(e.message, "commit (amend)") && k+1 < len(log) {
				replaced[log[k+1].commit] = e.commit
			}
			if i == len(logs)-1 {
				mine[e.commit] = true
			}
		}
	}
	for _, c := range g.order { // children before parents
		if mine[c] {
			for _, p := range g.parents[c] {
				mine[p] = true
			}
		}
	}
	for _, c := range left {
		to := c
		for range len(replaced) {
			n, ok := replaced[to]
			if !ok || to != c && s.isAncestor(to, h.Commit) {
				break
			}
			to = n
		}
		if to != c && s.isAncestor(to, h.Commit) {
			copyTo(c, to)
			delete(open, c)
		}
	}
	if len(open) == 0 {
		return nil
	}

	// The same change in another commit.
	rest := keys(open)
	olds := s.changes(rest, "--no-walk=unsorted", "--stdin", "--root")
	type stretch struct {
		*change
		has []string
	}
	var ranges []stretch
	for _, tip := range g.tips(open) {
		base, err := s.Repo.Run("merge-base", tip, h.Commit)
		if err != nil {
			continue
		}
		args := append([]string{"diff"}, plainDiff...)
		out, err := s.Repo.Pipe(nil, append(args, base, tip)...)
		if err != nil {
			continue
		}
		cs := parseChanges(string(out))
		if len(cs) == 0 {
			continue
		}
		cs[0].commit = tip
		ranges = append(ranges, stretch{cs[0], g.before(tip, open)})
	}
	paths := map[string]bool{}
	for _, c := range olds {
		for _, p := range c.paths() {
			paths[p] = true
		}
	}
	for _, r := range ranges {
		for _, p := range r.paths() {
			paths[p] = true
		}
	}
	args := []string{"-n", "5000", h.Commit}
	if since != "" {
		args = append(args, "^"+since)
	} else if base, err := s.Repo.Run(append([]string{"merge-base", "--octopus", h.Commit}, rest...)...); err == nil && base != "" {
		args = append(args, "^"+base)
	}
	if len(paths) > 0 && len(paths) <= 200 {
		args = append(args, "--")
		args = append(args, keys(paths)...)
	}
	news := s.changes(nil, append([]string{"--no-merges"}, args...)...)
	slices.Reverse(news) // oldest first
	byWho := map[string][]*change{}
	for _, n := range news {
		byWho[n.who] = append(byWho[n.who], n)
	}
	whole := map[string]bool{} // commits here that are one commit there, not a squash
	for _, o := range olds {
		for _, n := range news {
			if o.within(n) && !s.isAncestor(n.commit, o.commit) {
				copyTo(o.commit, n.commit)
				delete(open, o.commit)
				whole[n.commit] = whole[n.commit] || len(o.files) == len(n.files)
				break
			}
		}
		if open[o.commit] && mine[o.commit] {
			// A rebase that changed it on the way.
			if ns := byWho[o.who]; len(ns) == 1 && !s.isAncestor(ns[0].commit, o.commit) {
				copyTo(o.commit, ns[0].commit)
				delete(open, o.commit)
			}
		}
	}
	for _, r := range ranges {
		if !slices.ContainsFunc(r.has, func(c string) bool { return open[c] }) {
			continue
		}
		for _, n := range news {
			if r.within(n) && !whole[n.commit] && !s.isAncestor(n.commit, r.commit) {
				for _, c := range r.has {
					if open[c] {
						copyTo(c, n.commit)
						delete(open, c)
					}
				}
				break
			}
		}
	}
	if len(open) == 0 {
		return nil
	}
	return s.uncertain(l, h, keys(open), g, have, f)
}

func keys[V any](m map[string]V) []string {
	res := make([]string, 0, len(m))
	for k := range m {
		res = append(res, k)
	}
	slices.Sort(res)
	return res
}

// graph is the history that HEAD can't reach.
type graph struct {
	order   []string // children before parents
	parents map[string][]string
	named   map[string]string // branches by their tip
	pointed map[string]bool   // commits that a branch or a reflog points to
}

func (s *Store) outside(head string, extra []string) *graph {
	g := &graph{parents: map[string][]string{}, named: map[string]string{}, pointed: map[string]bool{}}
	in := strings.Join(extra, "\n") + "\n"
	if head != "" {
		in += "^" + head + "\n"
	}
	out, err := s.Repo.Pipe([]byte(in), "rev-list", "--topo-order", "--parents", "-n", "20000", "--branches", "--remotes", "--reflog", "--stdin")
	if err != nil {
		out, _ = s.Repo.Pipe([]byte(in), "rev-list", "--topo-order", "--parents", "-n", "20000", "--stdin")
	}
	for _, l := range strings.Split(string(out), "\n") {
		if fs := strings.Fields(l); len(fs) > 0 {
			g.order = append(g.order, fs[0])
			g.parents[fs[0]] = fs[1:]
		}
	}
	refs, _ := s.Repo.Lines("for-each-ref", "--format=%(objectname) %(refname:short)", "refs/remotes", "refs/heads")
	for _, r := range refs {
		oid, name, _ := strings.Cut(r, " ")
		if g.parents[oid] != nil {
			g.named[oid] = name
			g.pointed[oid] = true
		}
	}
	for _, e := range s.reflog("HEAD") {
		if g.parents[e.commit] != nil {
			g.pointed[e.commit] = true
		}
	}
	return g
}

// before lists which of the wanted commits are tip or an ancestor of it.
func (g *graph) before(tip string, want map[string]bool) []string {
	var res []string
	seen := map[string]bool{tip: true}
	for todo := []string{tip}; len(todo) > 0; {
		c := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if want[c] {
			res = append(res, c)
		}
		for _, p := range g.parents[c] {
			if g.parents[p] != nil && !seen[p] {
				seen[p] = true
				todo = append(todo, p)
			}
		}
	}
	return res
}

// tips gives the commits that could have been squashed as a whole: whatever a
// branch or a reflog points to, if it has one of the open commits.
func (g *graph) tips(open map[string]bool) []string {
	var res []string
	for _, c := range g.order {
		if (g.pointed[c] || open[c]) && len(res) < 60 && len(g.before(c, open)) > 0 {
			res = append(res, c)
		}
	}
	return res
}

// from names where a commit is: the branch that has it, or its own id.
func (g *graph) from(c string) string {
	for _, tip := range g.order {
		if n := g.named[tip]; n != "" && len(g.before(tip, map[string]bool{c: true})) > 0 {
			return n
		}
	}
	return c[:min(len(c), 10)]
}

// uncertain finds notes on commits that nothing here replaces, whose code came
// here all the same: it is in HEAD and wasn't where the two histories parted.
func (s *Store) uncertain(l *log, h Head, open []string, g *graph, have map[string]bool, f *files) []Behind {
	var res []Behind
	seen := map[string]bool{}
	parted := map[string][]string{}
	specs := map[string]string{}
	for _, c := range open {
		done := map[string]bool{c: true}
		for todo := []string{c}; len(todo) > 0; {
			x := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			for _, p := range g.parents[x] {
				if done[p] {
					continue
				}
				done[p] = true
				if g.parents[p] == nil {
					parted[c] = append(parted[c], p)
				} else {
					todo = append(todo, p)
				}
			}
		}
		for _, e := range l.commits[c] {
			if e.Code != nil {
				specs[h.Commit+":"+e.Code.Path] = e.Code.Path
				for _, p := range parted[c] {
					specs[p+":"+e.Code.Path] = e.Code.Path
				}
			}
		}
	}
	f.load(specs)
	for _, c := range open {
		for _, e := range l.commits[c] {
			if !e.known() || e.Code == nil || have[e.ID] || seen[e.Note] {
				continue
			}
			if fit(e.Code, f.at(h.Commit, e.Code.Path)) > anchor.Nearby {
				continue
			}
			if slices.ContainsFunc(parted[c], func(p string) bool {
				return fit(e.Code, f.at(p, e.Code.Path)) <= anchor.Nearby
			}) {
				continue
			}
			seen[e.Note] = true
			title := ""
			for _, o := range s.events {
				if o.Note == e.Note && o.Text != nil {
					title = o.Text.Title
				}
			}
			res = append(res, Behind{Note: e.Note, Title: title, Commit: c, From: g.from(c)})
		}
	}
	return res
}

func setOf(l []string) map[string]bool {
	m := make(map[string]bool, len(l))
	for _, x := range l {
		m[x] = true
	}
	return m
}

// known is what needl/reach.json remembers about a branch: which commits with
// notes its tip can reach. Walking all of history takes git a while.
type known struct {
	Tip string   `json:"tip"`
	In  []string `json:"in"`
	Out []string `json:"out"`
}

// reachable gives the commits with notes that a commit can reach. If name isn't
// empty, the answer is remembered under it.
func (s *Store) reachable(l *log, commit, name string) (map[string]bool, error) {
	res := map[string]bool{}
	if commit == "" || len(l.commits) == 0 {
		return res, nil
	}
	file := filepath.Join(s.Repo.Common, "needl", "reach.json")
	all := map[string]known{}
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &all)
	}
	if _, err := os.Stat(filepath.Join(s.Repo.Common, "shallow")); err == nil {
		clear(all) // more history may come in below the tip
		name = ""
	}
	k := all[name]
	for _, o := range all {
		if o.Tip == commit {
			k = o
		}
	}
	walk := true
	if k.Tip != "" && s.isAncestor(k.Tip, commit) {
		in, out := setOf(k.In), setOf(k.Out)
		if k.Tip != commit {
			since, err := s.Repo.Lines("rev-list", k.Tip+".."+commit)
			if err != nil {
				return nil, fmt.Errorf("reading the history: %w", err)
			}
			for _, c := range since {
				in[c] = true
			}
		}
		var fresh []string // notes that weren't there last time, perhaps on old commits
		for c := range l.commits {
			switch {
			case in[c]:
				res[c] = true
			case !out[c]:
				fresh = append(fresh, c)
			}
		}
		if walk = len(fresh) > 5; !walk {
			for _, c := range fresh {
				if s.isAncestor(c, commit) {
					res[c] = true
				}
			}
		}
	}
	if walk {
		out, err := s.Repo.Pipe(nil, "rev-list", commit)
		if err != nil {
			return nil, fmt.Errorf("reading the history: %w", err)
		}
		for _, c := range strings.Split(string(out), "\n") {
			if l.commits[c] != nil {
				res[c] = true
			}
		}
	}
	n := known{Tip: commit, In: keys(res)}
	for c := range l.commits {
		if !res[c] {
			n.Out = append(n.Out, c)
		}
	}
	slices.Sort(n.Out)
	if old := all[name]; name != "" && (old.Tip != commit || len(old.In)+len(old.Out) != len(l.commits)) {
		if len(all) > 40 {
			clear(all)
		}
		all[name] = n
		b, _ := json.Marshal(all)
		WriteFile(file, b)
	}
	return res, nil
}
