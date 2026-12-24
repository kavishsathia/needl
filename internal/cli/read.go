package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/kavishsathia/needl/internal/anchor"
	"github.com/kavishsathia/needl/internal/note"
	"github.com/kavishsathia/needl/internal/page"
)

// record is a note as --json gives it.
type record struct {
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Why      string         `json:"why,omitempty"`
	Assumes  []string       `json:"assumes,omitempty"`
	Decision *note.Decision `json:"decision,omitempty"` // choice is what is chosen now
	RestsOn  []string       `json:"rests_on,omitempty"`
	UsedBy   []string       `json:"used_by,omitempty"`
	Where    *spot          `json:"where,omitempty"` // missing for an idea
	Draft    bool           `json:"draft,omitempty"`
	By       note.By        `json:"by"`
	Written  string         `json:"written"`
	Reasons  []note.Reason  `json:"reasons"` // why it needs an answer; empty if it doesn't
	Before   []string       `json:"before,omitempty"`
	Now      []string       `json:"now,omitempty"`
	Events   []*note.Event  `json:"events,omitempty"`
}

type spot struct {
	Path string `json:"path"`
	Cell int    `json:"cell,omitempty"`
	From int    `json:"from"`
	To   int    `json:"to"`
	Gone bool   `json:"gone,omitempty"`
}

func (c *command) record(s *note.Status) record {
	n := s.Note
	r := record{ID: n.ID, Title: n.Text.Title, Why: n.Text.Why, Assumes: n.Text.Assumes, RestsOn: n.Rests, UsedBy: n.UsedBy,
		Draft: n.Draft, By: n.Events[0].By, Written: n.Events[0].Time, Reasons: s.Reasons}
	if r.Reasons == nil {
		r.Reasons = []note.Reason{}
	}
	if d := n.Text.Decision; d != nil {
		now := *d
		now.Choice = n.Choice
		r.Decision = &now
	}
	if s.Base != nil {
		w := &spot{Path: s.Path, From: s.Base.Line, To: s.Base.Line + s.Base.To - s.Base.From - 1, Gone: !s.Found()}
		if s.Found() {
			base := 0
			if w.Cell = s.Text.CellAt(s.Match.From); w.Cell > 0 {
				base = s.Text.Cells[w.Cell-1].From
			}
			w.From, w.To = s.Match.From-base+1, s.Match.To-base
			if s.Is(note.IsChanged) {
				r.Before, r.Now = s.Base.Lines(), s.Text.Lines[s.Match.From:s.Match.To]
			}
		} else {
			r.Before = s.Base.Lines()
		}
		r.Where = w
	}
	return r
}

func (c *command) records(sts []*note.Status) []record {
	res := make([]record, 0, len(sts))
	for _, s := range sts {
		res = append(res, c.record(s))
	}
	return res
}

// under keeps the notes in a file or directory.
func (c *command) under(sts []*note.Status) ([]*note.Status, error) {
	if len(c.words) == 0 {
		return sts, nil
	}
	var dirs []string
	for _, w := range c.words {
		p, err := c.repoPath(w)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, p)
	}
	var res []*note.Status
	for _, s := range sts {
		if s.Base != nil && slices.ContainsFunc(dirs, func(d string) bool {
			return d == "." || s.Path == d || strings.HasPrefix(s.Path, d+"/")
		}) {
			res = append(res, s)
		}
	}
	return res, nil
}

func state(s *note.Status) string {
	var ks []string
	for _, r := range s.Reasons {
		if !slices.Contains(ks, r.Kind) {
			ks = append(ks, r.Kind)
		}
	}
	if len(ks) == 0 {
		return ""
	}
	return "  ! " + strings.Join(ks, ", ")
}

func (c *command) branch() string {
	switch h := c.book.Head; {
	case h.Branch != "":
		return h.Branch
	case h.Commit != "":
		return "detached at " + h.Commit[:8]
	}
	return "HEAD"
}

func (c *command) list() error {
	if err := c.load(); err != nil {
		return err
	}
	defer c.maybeOn()
	if c.has("elsewhere") {
		return c.elsewhere()
	}
	if c.has("retired") {
		return c.retired()
	}
	sts, err := c.under(c.sts)
	if err != nil {
		return err
	}
	sts = slices.DeleteFunc(slices.Clone(sts), func(s *note.Status) bool {
		return c.has("ideas") && !s.Idea() || c.has("decisions") && s.Note.Text.Decision == nil || c.has("stale") && len(s.Reasons) == 0
	})
	if c.has("json") {
		return c.json(c.records(sts))
	}
	open := len(note.Backlog(sts))
	c.printf("%s: %d %s", c.branch(), len(sts), some(len(sts), "note", "notes"))
	if open > 0 {
		c.printf(", %d %s an answer (needl backlog)", open, some(open, "needs", "need"))
	}
	c.printf("\n")
	line := func(place string, s *note.Status) {
		kind := ""
		if s.Note.Text.Decision != nil {
			kind = "  [" + s.Choice + "]"
		}
		if place != "" {
			place = fmt.Sprintf("%-9s ", place)
		}
		c.printf("  %s%s  %s%s%s\n", place, s.ID, s.Note.Text.Title, kind, state(s))
	}
	byPath := map[string][]*note.Status{}
	var paths []string
	for _, s := range sts {
		if s.Idea() {
			if len(byPath[""]) == 0 {
				c.printf("\nideas\n")
			}
			byPath[""] = append(byPath[""], s)
			line("", s)
			continue
		}
		if byPath[s.Path] == nil {
			paths = append(paths, s.Path)
		}
		byPath[s.Path] = append(byPath[s.Path], s)
	}
	slices.Sort(paths)
	for _, p := range paths {
		c.printf("\n%s\n", p)
		slices.SortStableFunc(byPath[p], func(a, b *note.Status) int { return a.Match.From - b.Match.From })
		for _, s := range byPath[p] {
			place := "gone"
			if s.Found() {
				place = strings.TrimPrefix(note.Span(s.Text, s.Match.From, s.Match.To), p)
			}
			line(place, s)
		}
	}
	c.hints()
	return nil
}

// maybeOn says that notes may be on a remote, since git doesn't bring them with a
// clone. With --json it goes to stderr, so that the output stays JSON.
func (c *command) maybeOn() {
	r := c.store.NeverAsked()
	if r == "" {
		return
	}
	to, name := c.out, ""
	if c.has("json") {
		to = c.err
	}
	if r != "origin" {
		name = " " + r
	}
	fmt.Fprintf(to, "notes may be on %s: needl sync%s\n", r, name)
}

// hints says what isn't shown, so that nothing vanishes silently.
func (c *command) hints() {
	b := c.book
	var lines []string
	from := map[string]int{}
	var order []string
	for _, x := range b.Behind {
		if from[x.From]++; from[x.From] == 1 {
			order = append(order, x.From)
		}
	}
	for _, f := range order {
		n := from[f]
		lines = append(lines, fmt.Sprintf("%d %s from %s %s code here, but not %s commit. Take along: needl bring %s. Or not: needl leave %s",
			n, some(n, "note", "notes"), f, some(n, "has its", "have their"), some(n, "its", "their"), f, f))
	}
	wait := map[string]int{}
	order = nil
	for _, d := range b.Waiting {
		k := "the branch " + d.Branch
		switch {
		case d.On(b.Head):
			k = "stashed code"
		case d.Branch == "":
			k = "a detached HEAD"
		}
		if wait[k]++; wait[k] == 1 {
			order = append(order, k)
		}
	}
	for _, k := range order {
		n := wait[k]
		lines = append(lines, fmt.Sprintf("%d %s with %s (needl list --elsewhere)", n, some(n, "draft waits", "drafts wait"), k))
	}
	if b.Missing > 0 {
		if b.Shallow {
			lines = append(lines, fmt.Sprintf("%d %s on commits that this shallow clone doesn't have. To see them: git fetch --unshallow", b.Missing, some(b.Missing, "note is", "notes are")))
		} else {
			lines = append(lines, fmt.Sprintf("%d %s on commits that aren't in this repository", b.Missing, some(b.Missing, "note is", "notes are")))
		}
	}
	if len(lines) > 0 {
		c.printf("\n%s\n", strings.Join(lines, "\n"))
	}
}

func (c *command) elsewhere() error {
	all := c.store.Elsewhere(c.book)
	if c.has("json") {
		return c.json(all)
	}
	if len(all) == 0 {
		c.printf("no other branch has notes that %s doesn't have\n", c.branch())
		return nil
	}
	c.printf("%d %s on this branch\n", len(all), some(len(all), "note isn't", "notes aren't"))
	at := ""
	for _, e := range all {
		if e.At != at {
			at = e.At
			c.printf("\n%s\n", at)
		}
		where := e.Where
		if where == "" {
			where = "idea"
		}
		c.printf("  %s  %s  (%s)\n", e.Note, e.Title, where)
	}
	c.printf("\nTake one along with `needl bring ID`\n")
	return nil
}

func (c *command) retired() error {
	type gone struct {
		ID      string  `json:"id"`
		Title   string  `json:"title"`
		Because string  `json:"because"`
		By      note.By `json:"by"`
		Time    string  `json:"time"`
	}
	res := []gone{}
	for _, n := range c.book.Order {
		if e := n.Retired; e != nil {
			res = append(res, gone{n.ID, n.Text.Title, e.Because, e.By, e.Time})
		}
	}
	if c.has("json") {
		return c.json(res)
	}
	c.printf("%d retired\n", len(res))
	for _, r := range res {
		c.printf("  %s  %s: %s (%s, %s)\n", r.ID, r.Title, r.Because, r.By, page.Date(r.Time))
	}
	return nil
}

func (c *command) pages() *page.Pages { return page.New(c.book, c.sts, nil) }

func (c *command) show() error {
	if len(c.words) == 0 {
		return fmt.Errorf("which note?\n\n%s", help["show"])
	}
	if err := c.load(); err != nil {
		return err
	}
	var sts []*note.Status
	for _, w := range c.words {
		if n := c.book.Notes[w]; n != nil && n.Retired != nil {
			c.printf("%s  %s\nretired by %s, %s: %s\n", n.ID, n.Text.Title, n.Retired.By, page.Date(n.Retired.Time), n.Retired.Because)
			if c.has("history") {
				c.history(n)
			}
			return nil
		}
		if s, err := c.find(w); err == nil {
			sts = append(sts, s)
			continue
		} else if !strings.ContainsAny(w, "./:#\\") {
			return err
		}
		m := placeForm.FindStringSubmatch(w)
		p, err := c.repoPath(m[1])
		if err != nil {
			return err
		}
		cell, _ := strconv.Atoi(m[2])
		from, _ := strconv.Atoi(m[3])
		to, _ := strconv.Atoi(m[4])
		if to == 0 {
			to = from
		}
		n := 0
		for _, s := range c.sts {
			if s.Base == nil || s.Path != p {
				continue
			}
			if s.Found() {
				k, base := s.Text.CellAt(s.Match.From), 0
				if k > 0 {
					base = s.Text.Cells[k-1].From
				}
				if cell > 0 && k != cell || from > 0 && (s.Match.From-base+1 > to || s.Match.To-base < from) {
					continue
				}
			} else if from > 0 {
				continue
			}
			sts = append(sts, s)
			n++
		}
		if n == 0 {
			c.printf("no notes on %s\n", w)
		}
	}
	if c.has("json") {
		rs := c.records(sts)
		if c.has("history") {
			for i := range rs {
				rs[i].Events = sts[i].Events
			}
		}
		return c.json(rs)
	}
	p := c.pages()
	for i, s := range sts {
		if i > 0 {
			c.printf("\n---\n\n")
		}
		if s.Base != nil {
			c.printf("%s\n\n", s.Where())
		}
		c.printf("%s", p.Note(s))
		if c.has("history") {
			c.history(s.Note)
		}
	}
	return nil
}

func (c *command) history(n *note.Note) {
	c.printf("\nWhat happened to it:\n")
	for _, e := range n.Events {
		c.printf("- %s %s by %s", page.Date(e.Time), e.Kind, e.By)
		if e.Kind == note.Picked {
			c.printf(": %s", e.Choice)
		}
		if e.Because != "" {
			c.printf(": %s", e.Because)
		}
		if e.Kind == note.Rewritten {
			c.printf(": %s. %s", e.Text.Title, e.Text.Why)
		}
		c.printf("\n")
	}
}

func (c *command) story() error {
	if err := c.load(); err != nil {
		return err
	}
	defer c.maybeOn()
	id := ""
	if len(c.words) > 0 {
		s, err := c.find(c.words[0])
		if err != nil {
			return err
		}
		id = s.ID
	}
	md := c.pages().Story(id)
	if c.has("json") {
		return c.json(map[string]string{"markdown": md})
	}
	if id == "" && len(c.sts) == 0 {
		c.printf("there are no notes on %s yet. `needl guide` says how to write one\n", c.branch())
		return nil
	}
	c.printf("%s", md)
	return nil
}

func (c *command) backlog() error {
	if err := c.load(); err != nil {
		return err
	}
	defer c.maybeOn()
	sts, err := c.under(c.sts)
	if err != nil {
		return err
	}
	sts = note.Backlog(sts)
	n := len(sts) + len(c.book.Behind)
	if c.has("json") {
		type item struct {
			record
			Diff string `json:"diff,omitempty"`
		}
		items := []item{}
		for _, s := range sts {
			items = append(items, item{c.record(s), diff(s)})
		}
		behind := c.book.Behind
		if behind == nil {
			behind = []note.Behind{}
		}
		if err := c.json(map[string]any{"notes": items, "left_behind": behind}); err != nil {
			return err
		}
	} else {
		if n == 0 {
			c.printf("nothing needs an answer on %s\n", c.branch())
		} else {
			c.printf("%d %s an answer on %s. Read the why and the code, then answer each one.\n", n, some(n, "note needs", "notes need"), c.branch())
		}
		for i, s := range sts {
			c.printf("\n%d. %s  %s  (%s)\n", i+1, s.ID, s.Note.Text.Title, s.Where())
			c.item(s)
		}
		if len(c.book.Behind) > 0 {
			c.printf("\nA squash, cherry-pick or rebase brought their code here without them:\n")
			for _, x := range c.book.Behind {
				c.printf("  %s  %s  (from %s)\n", x.Note, x.Title, x.From)
			}
			f := c.book.Behind[0].From
			c.printf("  needl bring %s   take them along\n  needl leave %s   they don't belong here\n", f, f)
		}
	}
	if n > 0 {
		return exit(1)
	}
	return nil
}

func indented(s, by string) string {
	ls := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := range ls {
		if ls[i] != "" {
			ls[i] = by + ls[i]
		}
	}
	return strings.Join(ls, "\n") + "\n"
}

func (c *command) item(s *note.Status) {
	n := s.Note
	for _, r := range s.Reasons {
		c.printf("   %s\n", r.Says)
	}
	if n.Text.Why != "" {
		c.printf("   Why, as written:\n%s", indented(n.Text.Why, "     "))
	}
	if d := n.Text.Decision; d != nil {
		c.printf("   Decided: %s\n", d.Question)
		for _, o := range d.Options {
			mark := " "
			if o.Name == n.Choice {
				mark = "*"
			}
			c.printf("     %s %s: %s\n", mark, o.Name, o.Because)
		}
	}
	for _, a := range n.Text.Assumes {
		c.printf("   Assumes: %s\n", a)
	}
	if d := diff(s); d != "" {
		c.printf("   The code then (-) and now (+):\n%s", indented(d, "     "))
	}
	for _, r := range s.Reasons {
		if r.Kind == note.IsRests && c.book.Notes[r.Note] != nil {
			c.printf("   Read what it rests on: needl show %s --history\n", r.Note)
		}
	}
	c.printf("   Then one of:\n")
	id := n.ID
	switch {
	case s.Is(note.IsConflict) && len(n.Versions) > 1:
		c.printf("     needl show %s                     both versions\n", id)
		c.printf("     needl rewrite %s --take 1         or --take 2, or new words with --why\n", id)
	case s.Is(note.IsConflict) && len(n.Choices) > 1:
		c.printf("     needl pick %s \"NAME\"              the one that is right\n", id)
	case s.Is(note.IsConflict):
		c.printf("     needl rewrite %s --why \"...\"      if it is still needed\n", id)
		c.printf("     needl retire %s --because \"...\"   if not\n", id)
	case s.Is(note.IsPicked):
		c.printf("     change the code to “%s”, then\n", n.Choice)
		c.printf("     needl rewrite %s --chose \"%s: why it is right\" --instead \"%s: why not any more\"\n", id, n.Choice, n.Does)
	case s.Is(note.IsGone):
		c.printf("     needl retire %s --because \"...\"   the reason went with the code\n", id)
		c.printf("     needl rewrite %s --on FILE:LINES  it is about other lines now\n", id)
	default:
		missing := ""
		for _, r := range s.Reasons {
			if r.Kind == note.IsRests && c.book.Notes[r.Note] == nil {
				missing = r.Note
			}
		}
		if missing != "" {
			c.printf("     needl bring %s                    take it along\n", missing)
			c.printf("     needl link %s --drop %s       it doesn't rest on that here\n", id, missing)
			return
		}
		c.printf("     needl confirm %s                  the why still holds, word for word\n", id)
		if n.Text.Decision != nil {
			c.printf("     needl rewrite %s --chose \"NAME: why\"   something else was chosen, or for another reason\n", id)
		} else {
			c.printf("     needl rewrite %s --why \"...\"      the code is right and has another reason now\n", id)
		}
		c.printf("     needl retire %s --because \"...\"   nobody needs it any more\n", id)
	}
}

// diff shows how the code of a note changed, with a line around each change.
func diff(s *note.Status) string {
	if s.Base == nil || !s.Is(note.IsChanged, note.IsNearby, note.IsGone) {
		return ""
	}
	old := s.Base.Block
	var now []string
	if s.Found() {
		now = s.Text.Lines[min(s.Match.Around[0], s.Match.From):max(s.Match.Around[1], s.Match.To)]
	} else {
		old = s.Base.Lines()
	}
	return anchor.Diff(old, now)
}
