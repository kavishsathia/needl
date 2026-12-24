package anchor

import (
	"slices"
	"strings"
)

// Code is what a note was compared with when it was written or confirmed.
type Code struct {
	Path string `json:"path"`
	Line int    `json:"line"` // the first line of the note then, from 1; only a hint
	// Block holds the note's lines and what is around them. The note is about
	// Block[From:To].
	Block []string `json:"block"`
	From  int      `json:"from"`
	To    int      `json:"to"`
	// Scope says what the block is: the name of the enclosing function or class,
	// "cell" for a whole notebook cell, or nothing for a few lines on each side.
	Scope string `json:"scope,omitempty"`
	Cell  string `json:"cell,omitempty"` // the id of the notebook cell
}

const (
	around   = 3   // lines on each side that count as nearby
	maxBlock = 120 // a longer function is not "nearby" any more
)

// Lines gives the lines the note is about.
func (c *Code) Lines() []string { return c.Block[c.From:c.To] }

// Capture remembers the lines from..to (to after the last) of a text.
func Capture(t *Text, from, to int) *Code {
	for from < to-1 && strings.TrimSpace(t.Lines[from]) == "" {
		from++
	}
	for to > from+1 && strings.TrimSpace(t.Lines[to-1]) == "" {
		to--
	}
	c := &Code{Path: t.Path, Line: from + 1}
	b, name := t.surroundings(from, to)
	if n := t.CellAt(from); n > 0 {
		c.Cell = t.Cells[n-1].ID
		c.Line = from - t.Cells[n-1].From + 1
	}
	c.Scope = name
	c.Block = slices.Clone(t.Lines[b.from:b.to])
	c.From, c.To = from-b.from, to-b.from
	return c
}

func (t *Text) surroundings(from, to int) (span, string) {
	if n := t.CellAt(from); n > 0 {
		if c := t.Cells[n-1]; c.To >= to && c.To-c.From <= maxBlock {
			return span{c.From, c.To}, "cell"
		}
	}
	if name, s, ok := t.scopeOf(from, to); ok && s.to-s.from <= maxBlock {
		return s, name
	}
	return t.beside(from, to), ""
}

// beside gives from..to with a few lines that aren't empty on each side.
func (t *Text) beside(from, to int) span {
	lo, hi := 0, len(t.Lines)
	if n := t.CellAt(from); n > 0 {
		lo, hi = t.Cells[n-1].From, t.Cells[n-1].To
	}
	s := span{from, to}
	for n, i := 0, from-1; i >= lo && n < around; i-- {
		if t.norm[i] != "" {
			s.from = i
			n++
		}
	}
	for n, i := 0, to; i < hi && n < around; i++ {
		if t.norm[i] != "" {
			s.to = i + 1
			n++
		}
	}
	return s
}

// State says how the code of a note compares with the text now.
type State int

const (
	Same    State = iota
	Nearby        // the lines are the same, what is around them isn't
	Changed       // the lines are different
	Gone          // the lines aren't in this text
)

// Match is where the lines of a note are in a text.
type Match struct {
	State    State
	From, To int     // the note's lines; To is after the last. Where they were, if they are gone.
	Around   [2]int  // the surroundings, the same way
	Score    float64 // how much of the block was found, from 0 to 1
	Edited   []int   // which of the note's lines are new, if it changed
}

// weight says how much a line tells about where we are.
func weight(n string) float64 {
	words := 0
	for i := 0; i < len(n); i++ {
		if isWord(n[i]) {
			words++
		}
	}
	switch {
	case words == 0:
		return 0.2
	case words < 6:
		return 0.6
	}
	return 1
}

// Locate finds the lines of a note in a text.
func Locate(c *Code, t *Text) Match {
	b := FromLines(c.Path, c.Block)
	if len(b.solid) == 0 || c.To <= c.From {
		return Match{State: Gone}
	}
	guess := c.Line - 1
	if c.Cell != "" {
		for _, cell := range t.Cells {
			if cell.ID == c.Cell {
				guess = cell.From + c.Line - 1
			}
		}
	}
	// Nothing moved: by far the usual case.
	if off := guess - c.From; off >= 0 && off+len(c.Block) <= len(t.Lines) && slices.Equal(b.norm, t.norm[off:off+len(b.norm)]) {
		m := Match{From: guess, To: guess + c.To - c.From, Score: 1}
		m.State = m.compare(c, b, t)
		return m
	}
	m, ok := align(c, b, t, guess)
	if ok {
		m.State = m.compare(c, b, t)
		return m
	}
	// The lines may have been moved out of what was around them.
	if at := t.only(b, c.From, c.To); at >= 0 {
		m.From, m.To = at, at+c.To-c.From
		for m.To < len(t.Lines) && t.countSolid(m.From, m.To) < b.countSolid(c.From, c.To) {
			m.To++
		}
		m.State = max(m.compare(c, b, t), Nearby)
		return m
	}
	m.State = Gone
	m.From = min(max(m.From, 0), max(len(t.Lines)-1, 0))
	m.To = min(m.From+1, len(t.Lines))
	return m
}

func (t *Text) countSolid(from, to int) int {
	n := 0
	for i := from; i < to; i++ {
		if t.norm[i] != "" {
			n++
		}
	}
	return n
}

// only finds the note's lines when they are in the text exactly once and say
// enough to be sure that they are the same ones.
func (t *Text) only(b *Text, from, to int) int {
	var want []string
	w := 0.0
	size := 0
	for i := from; i < to; i++ {
		if b.norm[i] != "" {
			want = append(want, b.norm[i])
			w += weight(b.norm[i])
			size += len(b.norm[i])
		}
	}
	if len(want) == 0 || w < 1 || size < 12 {
		return -1
	}
	found := -1
	for _, i := range t.index[want[0]] {
		k, j := 0, i
		for ; j < len(t.norm) && k < len(want); j++ {
			if t.norm[j] == "" {
				continue
			}
			if t.norm[j] != want[k] {
				break
			}
			k++
		}
		if k == len(want) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

// align lays the block over the part of the text that it fits best, line by
// line, and reads off where the note's lines went.
func align(c *Code, b, t *Text, guess int) (Match, bool) {
	var m Match
	m.From = min(max(guess, 0), max(len(t.Lines)-1, 0))

	// Every line of the block votes for how far it moved.
	type vote struct {
		off int
		w   float64
	}
	var votes []vote
	total := 0.0
	for _, i := range b.solid {
		w := weight(b.norm[i])
		if i >= c.From && i < c.To {
			w *= 2
		}
		total += w
		at := t.index[b.norm[i]]
		if len(at) > 200 {
			continue
		}
		for _, j := range at {
			votes = append(votes, vote{j - i, w / (1 + float64(len(at)-1)/4)})
		}
	}
	if len(votes) == 0 {
		return m, false
	}
	slices.SortFunc(votes, func(x, y vote) int { return x.off - y.off })
	slack := 8 + len(c.Block)/2
	best, bestAt, sum, lo := 0.0, 0, 0.0, 0
	for hi := range votes {
		sum += votes[hi].w
		for votes[hi].off-votes[lo].off > slack {
			sum -= votes[lo].w
			lo++
		}
		mid := (votes[hi].off + votes[lo].off) / 2
		dist := func(x int) int { return max(x-(guess-c.From), guess-c.From-x) }
		if sum > best+1e-9 || sum > best-1e-9 && dist(mid) < dist(bestAt) {
			best, bestAt = sum, mid
		}
	}
	from := max(bestAt-slack, 0)
	to := min(bestAt+len(c.Block)+slack, len(t.Lines))

	// Then the best way to pair the lines, both in order.
	var rows, cols []int
	for _, i := range b.solid {
		rows = append(rows, i)
	}
	for j := from; j < to; j++ {
		if t.norm[j] != "" {
			cols = append(cols, j)
		}
	}
	R, C := len(rows), len(cols)
	if C == 0 {
		return m, false
	}
	own := func(i int) bool { return i >= c.From && i < c.To }
	fuzzy := b.countSolid(c.From, c.To) <= 12
	sim := make([]float64, R*C)
	score := make([]float64, (R+1)*(C+1))
	at := func(r, k int) *float64 { return &score[r*(C+1)+k] }
	for r := R - 1; r >= 0; r-- {
		bl := b.norm[rows[r]]
		w := weight(bl)
		for k := C - 1; k >= 0; k-- {
			tl := t.norm[cols[k]]
			s := 0.0
			if bl == tl {
				s = w * 2
				if r+1 < R && k+1 < C && b.norm[rows[r+1]] == t.norm[cols[k+1]] {
					s += 0.05 // prefer lines that stay together
				}
			} else if fuzzy && own(rows[r]) {
				if like := similar(bl, tl); like >= 0.5 {
					s = w * like
				}
			}
			sim[r*C+k] = s
			v := max(*at(r+1, k), *at(r, k+1))
			if s > 0 {
				v = max(v, s+*at(r+1, k+1))
			}
			*at(r, k) = v
		}
	}
	pair := make([]int, len(c.Block)) // line of the text for each line of the block
	for i := range pair {
		pair[i] = -1
	}
	got := 0.0
	for r, k := 0, 0; r < R && k < C; {
		s := sim[r*C+k]
		switch {
		case s > 0 && *at(r, k) == s+*at(r+1, k+1):
			pair[rows[r]] = cols[k]
			if b.norm[rows[r]] == t.norm[cols[k]] {
				w := weight(b.norm[rows[r]])
				if own(rows[r]) {
					w *= 2
				}
				got += w
			}
			r++
			k++
		case *at(r, k) == *at(r+1, k):
			r++
		default:
			k++
		}
	}
	m.Score = got / total

	// The neighbours that were found fence off the place of the note's lines.
	lower, upper := -1, -1
	for i := c.From - 1; i >= 0 && lower < 0; i-- {
		lower = pair[i]
	}
	for i := c.To; i < len(pair) && upper < 0; i++ {
		upper = pair[i]
	}
	first, last := -1, -1
	firstOwn, lastOwn := false, false // were the outermost lines themselves found
	seen := false
	for i := c.From; i < c.To; i++ {
		if b.norm[i] == "" {
			continue
		}
		lastOwn = pair[i] >= 0
		if pair[i] >= 0 {
			if first < 0 {
				first = pair[i]
				firstOwn = !seen
			}
			last = pair[i]
		}
		seen = true
	}
	if first >= 0 {
		m.From, m.To = first, last+1
		if !firstOwn && lower >= 0 {
			m.From = min(t.nextSolid(lower+1), first)
		}
		if !lastOwn && upper >= 0 {
			m.To = max(t.prevSolid(upper-1)+1, last+1)
		}
		// One line may have been broken into several.
		if lower >= 0 && upper > lower+1 && sameJoined(solidOf(b, c.From, c.To), solidOf(t, lower+1, upper)) {
			m.From, m.To = t.nextSolid(lower+1), t.prevSolid(upper-1)+1
		}
		return m, true
	}
	if lower < 0 && upper < 0 {
		return m, false
	}
	n := c.To - c.From
	switch {
	case lower < 0:
		lower = max(upper-n-1, -1)
	case upper < 0:
		upper = min(lower+n+1, len(t.Lines))
	}
	m.From, m.To = t.nextSolid(lower+1), t.prevSolid(upper-1)+1
	if m.From >= m.To {
		m.From = min(lower+1, max(len(t.Lines)-1, 0))
		m.To = m.From
		return m, false
	}
	m.To = min(m.To, m.From+n+around)
	return m, true
}

func (t *Text) nextSolid(i int) int {
	for i < len(t.norm) && t.norm[i] == "" {
		i++
	}
	return i
}

func (t *Text) prevSolid(i int) int {
	for i >= 0 && t.norm[i] == "" {
		i--
	}
	return i
}

// similar compares two lines by the pairs of letters they share, from 0 to 1.
func similar(a, b string) float64 {
	if len(a) < 2 || len(b) < 2 || len(a) > 6*len(b) || len(b) > 6*len(a) {
		return 0
	}
	var seen [1 << 10]int16
	h := func(s string, i int) int { return (int(s[i])*31 + int(s[i+1])) & (1<<10 - 1) }
	for i := 0; i+1 < len(a); i++ {
		seen[h(a, i)]++
	}
	n := 0
	for i := 0; i+1 < len(b); i++ {
		if k := h(b, i); seen[k] > 0 {
			seen[k]--
			n++
		}
	}
	return 2 * float64(n) / float64(len(a)+len(b)-2)
}

// compare says what is different at the place that was found.
func (m *Match) compare(c *Code, b, t *Text) State {
	var now span
	mode := c.Scope
	switch {
	case mode == "":
		now = t.beside(m.From, m.To)
	case mode == "cell":
		if n := t.CellAt(m.From); n > 0 {
			now = span{t.Cells[n-1].From, t.Cells[n-1].To}
		} else { // an editor that shows the notebook as one text
			now = span{max(m.From-c.From, 0), min(m.To+len(c.Block)-c.To, len(t.Lines))}
			if s := (span{m.From, m.To}); b.countSolid(0, len(b.norm)) == b.countSolid(c.From, c.To) {
				now = s
			}
		}
	default:
		if _, s, ok := t.scopeOf(m.From, m.To); ok {
			now = s
		} else {
			now = t.beside(m.From, m.To)
		}
	}
	m.Around = [2]int{now.from, now.to}
	own, ownNow := solidOf(b, c.From, c.To), solidOf(t, m.From, m.To)
	all, allNow := solidOf(b, 0, len(b.norm)), solidOf(t, now.from, now.to)
	if !slices.Equal(own, ownNow) && !sameJoined(own, ownNow) {
		m.Edited = edited(b.norm[c.From:c.To], t.norm[m.From:m.To])
		for i := range m.Edited {
			m.Edited[i] += m.From
		}
		return Changed
	}
	if !slices.Equal(all, allNow) {
		if sameJoined(all, allNow) {
			return Same
		}
		return Nearby
	}
	if byIndent(t.Path) {
		return depthChange(c, b, t, m, now)
	}
	return Same
}

func solidOf(t *Text, from, to int) []string {
	var res []string
	for _, n := range t.norm[from:to] {
		if n != "" {
			res = append(res, n)
		}
	}
	return res
}

// The same words broken into lines differently.
func sameJoined(a, b []string) bool {
	if len(a) == len(b) {
		return false
	}
	return normal(strings.Join(a, " ")) == normal(strings.Join(b, " "))
}

// The same lines, but one of them may have moved out of a loop.
func depthChange(c *Code, b, t *Text, m *Match, now span) State {
	da, db := depths(c.Block), depths(t.Lines[now.from:now.to])
	var diffs, rows []int
	k := 0
	for i := range c.Block {
		if b.norm[i] == "" {
			continue
		}
		for t.norm[now.from+k] == "" {
			k++
		}
		diffs = append(diffs, db[k]-da[i])
		rows = append(rows, i)
		k++
	}
	count := map[int]int{}
	usual := diffs[0]
	for _, d := range diffs {
		count[d]++
		if count[d] > count[usual] {
			usual = d
		}
	}
	res := Same
	for n, d := range diffs {
		if d == usual {
			continue
		}
		if rows[n] >= c.From && rows[n] < c.To {
			m.Edited = append(m.Edited, m.From+rows[n]-c.From)
			res = Changed
		}
		res = max(res, Nearby)
	}
	return res
}
