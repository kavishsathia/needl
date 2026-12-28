package lsp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kavishsathia/needl/internal/note"
	"github.com/kavishsathia/needl/internal/page"
)

// What needl shows in a document, and what it does when somebody clicks.

var short = map[string]string{
	note.IsChanged:    "code changed",
	note.IsNearby:     "code nearby changed",
	note.IsGone:       "code is gone",
	note.IsRests:      "rests on something that changed",
	note.IsPicked:     "another choice was picked",
	note.IsQuestioned: "to be looked at again",
	note.IsConflict:   "two versions",
}

func severity(kind string) int {
	if kind == note.IsNearby || kind == note.IsQuestioned {
		return 3
	}
	return 2
}

func (s *server) at(d *doc, from, to int) []spot {
	var res []spot
	for _, sp := range d.spots() {
		if sp.from <= to && sp.to >= from {
			res = append(res, sp)
		}
	}
	return res
}

// ---- hover

func (s *server) hover(d *doc, line int) string {
	at := s.at(d, line, line)
	if len(at) == 0 {
		return ""
	}
	return d.ws.render(func(p *page.Pages) string {
		var parts []string
		for _, sp := range at {
			parts = append(parts, strings.TrimSpace(p.Note(sp.Status)))
		}
		return strings.Join(parts, "\n\n---\n\n")
	})
}

// ---- code lens

func (s *server) lenses(d *doc) []codeLens {
	res := []codeLens{}
	for _, sp := range d.spots() {
		title := sp.Note.Text.Title
		if sp.Note.Text.Decision != nil {
			title += " → " + sp.Choice
		}
		if len(sp.Reasons) > 0 {
			var ks []string
			for _, r := range sp.Reasons {
				if !slices.Contains(ks, short[r.Kind]) {
					ks = append(ks, short[r.Kind])
				}
			}
			title += " (" + strings.Join(ks, ", ") + ")"
		}
		res = append(res, codeLens{
			Range:   s.solid(d, sp.from),
			Command: lspCommand{title, "needl.page", []any{map[string]string{"id": sp.ID}}},
			Data:    ours,
		})
	}
	return res
}

var ours = map[string]any{"needl": true}

// ---- diagnostics

// solid is the text of a line without the space around it.
func (s *server) solid(d *doc, line int) span {
	l := d.line(line)
	text := strings.TrimLeft(l, " \t")
	from := width(l[:len(l)-len(text)], s.encoding)
	return span{position{line, from}, position{line, from + width(strings.TrimRight(text, " \t"), s.encoding)}}
}

func (s *server) diagnostics(d *doc) []diagnostic {
	res := []diagnostic{}
	for _, sp := range d.spots() {
		r := s.solid(d, sp.from)
		if len(sp.Reasons) == 0 {
			if s.hints {
				res = append(res, diagnostic{Range: r, Severity: 4, Code: "why", Source: "needl", Message: "Why: " + sp.Note.Text.Title, Data: map[string]any{"id": sp.ID}})
			}
			continue
		}
		g := diagnostic{Range: r, Severity: 4, Code: sp.Reasons[0].Kind, Source: "needl", Data: map[string]any{"id": sp.ID}}
		var says []string
		for _, x := range sp.Reasons {
			g.Severity = min(g.Severity, severity(x.Kind))
			says = append(says, x.Says)
			if t := d.ws.by[x.Note]; x.Note != "" && t != nil && s.canRelate {
				g.Related = append(g.Related, related{d.ws.where(t), t.Note.Text.Title})
			}
		}
		g.Message = "“" + sp.Note.Text.Title + "”: " + strings.Join(says, " ")
		if !sp.Is(note.IsChanged) || len(sp.edited) == 0 {
			res = append(res, g)
			continue
		}
		// Under each line that changed, and the whole message once.
		for i, l := range sp.edited[:min(len(sp.edited), 10)] {
			g.Range = s.solid(d, l)
			if i == 1 {
				g.Message, g.Related = "“"+sp.Note.Text.Title+"”: This line changed too.", nil
			}
			res = append(res, g)
		}
	}
	return res
}

// ---- code actions

func (s *server) actions(d *doc, r span, only []string, diags []json.RawMessage) []codeAction {
	res := []codeAction{}
	if len(only) > 0 && !slices.ContainsFunc(only, func(k string) bool { return k == "" || k == "quickfix" }) {
		return res
	}
	spots := s.at(d, r.Start.Line, r.End.Line)
	// Not every client gives back the data of a diagnostic, but all of them
	// keep its text.
	about := map[string][]json.RawMessage{}
	for _, raw := range diags {
		var g struct{ Source, Message string }
		if json.Unmarshal(raw, &g) != nil || g.Source != "needl" {
			continue
		}
		for _, sp := range spots {
			if strings.HasPrefix(g.Message, "“"+sp.Note.Text.Title+"”") {
				about[sp.ID] = append(about[sp.ID], raw)
			}
		}
	}
	for _, sp := range spots {
		n := sp.Note
		add := func(title, command string, arg map[string]string) {
			arg["id"] = cmpOr(arg["id"], n.ID)
			res = append(res, codeAction{Title: title, Kind: "quickfix", Diagnostics: about[n.ID], Command: lspCommand{title, command, []any{arg}}, Data: ours})
		}
		name := ""
		if len(spots) > 1 {
			name = ": “" + n.Text.Title + "”"
		}
		if len(sp.Reasons) > 0 && !sp.Is(note.IsGone, note.IsConflict) && !(sp.Is(note.IsPicked) && !sp.Is(note.IsChanged, note.IsNearby)) {
			add("Still holds"+name, "needl.confirm", map[string]string{})
		}
		for _, id := range n.Rests {
			if t := d.ws.by[id]; t != nil {
				add("Rests on: "+t.Note.Text.Title, "needl.follow", map[string]string{"id": id})
			}
		}
		for i, id := range n.UsedBy {
			if t := d.ws.by[id]; t != nil && i < 10 {
				add("Used by: "+t.Note.Text.Title+" ("+t.Where()+")", "needl.follow", map[string]string{"id": id})
			}
		}
		if dec := n.Text.Decision; dec != nil {
			for _, o := range dec.Options {
				if o.Name != n.Choice || len(n.Choices) > 1 {
					add("Pick: "+o.Name+" ("+clip(o.Because, 60)+")", "needl.pick", map[string]string{"choice": o.Name})
				}
			}
		}
		if !sp.Is(note.IsQuestioned) {
			add("Look at this again"+name, "needl.question", map[string]string{})
		}
		add("Read the whole story"+name, "needl.page", map[string]string{})
	}
	return res
}

func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimRight(string(r[:n-1]), " ,.;:") + "…"
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---- pages

// ownEditor says whether the client is one of needl's own extensions, which know
// that `#cell=3` means a cell of a notebook.
func (s *server) ownEditor() bool { return s.linkForm != "file" }

// where is the place of a note in the editor: its code, or its page if it has none.
func (ws *workspace) where(st *note.Status) location {
	if !st.Found() {
		return location{URI: fileURI(ws.pageFile(st.ID))}
	}
	uri := fileURI(filepath.Join(ws.face, filepath.FromSlash(st.Path)))
	from, to := st.Match.From, max(st.Match.To-1, st.Match.From)
	n := st.Text.CellAt(from)
	if n == 0 {
		return lines(uri, st.Text.ShowLine(from), st.Text.ShowLine(to), st.Text.Lines[to], ws.s.encoding)
	}
	cell := st.Text.Cells[n-1]
	last := st.Text.Lines[min(to, cell.To-1)]
	if ds := ws.cells(st.Path); len(ds) >= n {
		return lines(ds[n-1].uri, from-cell.From, min(to, cell.To-1)-cell.From, last, ws.s.encoding)
	}
	if ws.s.ownEditor() {
		return lines(fmt.Sprintf("%s#cell=%d", uri, n-1), from-cell.From, min(to, cell.To-1)-cell.From, last, ws.s.encoding)
	}
	at := st.Text.ShowLine(from)
	return lines(uri, at, at, "", ws.s.encoding)
}

func lines(uri string, from, to int, last, encoding string) location {
	return location{uri, span{position{Line: from}, position{to, width(last, encoding)}}}
}

// fragment gives the place as the end of a link: #L12, or #cell=3.
func (l location) fragment() string {
	if strings.Contains(l.URI, "#") {
		return ""
	}
	return fmt.Sprintf("#L%d", l.Range.Start.Line+1)
}

// pageFile names a page the way the client names files, so that the code its
// links lead to isn't opened a second time under another name.
func (ws *workspace) pageFile(id string) string {
	dir := ws.store.Repo.Dir
	if rel, err := filepath.Rel(ws.store.Repo.Root, dir); err == nil && filepath.IsLocal(rel) {
		dir = filepath.Join(ws.face, rel)
	}
	return filepath.Join(dir, "needl", "pages", id+".md")
}

// render writes notes as markdown with links in the form that the client can
// follow, and makes sure that every page they lead to is there.
func (ws *workspace) render(write func(*page.Pages) string) string {
	var need []string
	md := write(page.New(ws.book, ws.all, func(st *note.Status) string {
		command := "needl.follow"
		if !st.Found() {
			need = append(need, st.ID)
			command = "needl.page"
		}
		switch ws.s.linkForm {
		case "command":
			return "command:" + command + "?" + url.QueryEscape(`[{"id":"`+st.ID+`"}]`)
		case "hash":
			return "#" + command + ":" + st.ID
		}
		l := ws.where(st)
		if !st.Found() {
			return l.URI
		}
		return l.URI + l.fragment()
	}))
	ws.savePages(need)
	return md
}

// savePages writes pages to disk, and the pages that those link to. Their links
// are relative, which every markdown viewer understands.
func (ws *workspace) savePages(need []string) {
	done := map[string]bool{}
	for len(need) > 0 {
		id := need[0]
		need = need[1:]
		if done[id] || ws.by[id] == nil {
			continue
		}
		done[id] = true
		dir := filepath.Join(ws.store.Repo.Dir, "needl", "pages")
		md := page.New(ws.book, ws.all, func(st *note.Status) string {
			if !st.Found() {
				need = append(need, st.ID)
				return st.ID + ".md"
			}
			rel, err := filepath.Rel(dir, filepath.Join(ws.store.Repo.Root, filepath.FromSlash(st.Path)))
			if err != nil {
				return ""
			}
			u := (&url.URL{Path: filepath.ToSlash(rel)}).EscapedPath()
			u = strings.NewReplacer("(", "%28", ")", "%29").Replace(u)
			if n := st.Text.CellAt(st.Match.From); n > 0 && ws.s.ownEditor() {
				return fmt.Sprintf("%s#cell=%d", u, n-1)
			}
			return fmt.Sprintf("%s#L%d", u, st.Line())
		}).Story(id)
		if old, err := os.ReadFile(ws.pageFile(id)); err == nil && string(old) == md {
			continue
		}
		if err := note.WriteFile(ws.pageFile(id), []byte(md)); err != nil {
			ws.s.log("needl can't write a page: " + err.Error())
			return
		}
	}
}

func (ws *workspace) savePage(id string) { ws.savePages([]string{id}) }

var mdLink = regexp.MustCompile(`\[(?:[^\]\\]|\\.)*\]\(([^)\s]+)\)`)

type docLink struct {
	Range  span   `json:"range"`
	Target string `json:"target"`
}

func (s *server) links(d *doc) []docLink {
	res := []docLink{}
	if !d.page {
		return res
	}
	base, _ := url.Parse(d.uri)
	for i, l := range strings.Split(d.content, "\n") {
		for _, m := range mdLink.FindAllStringSubmatchIndex(l, -1) {
			to := l[m[2]:m[3]]
			if u, err := url.Parse(to); err == nil && base != nil {
				to = base.ResolveReference(u).String()
			}
			res = append(res, docLink{span{position{i, width(l[:m[0]], s.encoding)}, position{i, width(l[:m[1]], s.encoding)}}, to})
		}
	}
	return res
}

// jump gives the target of the link at a position of a page, or else of the
// first link after it on that line, or before.
func (s *server) jump(d *doc, p position) []location {
	var best *docLink
	for _, l := range s.links(d) {
		if l.Range.Start.Line == p.Line && (best == nil || best.Range.End.Character < p.Character) {
			best = &l
		}
	}
	if best == nil {
		return []location{}
	}
	base, frag, _ := strings.Cut(best.Target, "#")
	l := location{URI: base}
	if n := 0; frag != "" {
		if _, err := fmt.Sscanf(frag, "L%d", &n); err == nil {
			l.Range = span{position{Line: n - 1}, position{Line: n - 1}}
		} else {
			l.URI = best.Target
		}
	}
	return []location{l}
}

// linked gives the code of the notes that the notes on a line are linked to. In
// front of another server this is where "go to definition" leads if there is no
// definition.
func (s *server) linked(d *doc, line int) []location {
	res := []location{}
	for _, sp := range s.at(d, line, line) {
		for _, id := range append(slices.Clone(sp.Rests), sp.UsedBy...) {
			if t := d.ws.by[id]; t != nil {
				if !t.Found() {
					d.ws.savePage(id)
				}
				if l := d.ws.where(t); !slices.Contains(res, l) {
					res = append(res, l)
				}
			}
		}
	}
	return res
}

// ---- commands

var ownCommands = []string{"needl.follow", "needl.page", "needl.show", "needl.pick", "needl.confirm", "needl.question"}

// opened is what a command gives back besides opening it, for clients that can't
// be told to open something.
type opened struct {
	URI       string `json:"uri,omitempty"`
	Selection *span  `json:"selection,omitempty"`
	Text      string `json:"text,omitempty"` // the markdown of a page or a note
}

func (s *server) execute(name string, args []json.RawMessage) (any, error) {
	var a struct{ ID, Choice string }
	if len(args) == 0 || json.Unmarshal(args[0], &a) != nil || a.ID == "" {
		return nil, fmt.Errorf("%s needs {\"id\": ...}", name)
	}
	ws := s.last
	if ws == nil || ws.by[a.ID] == nil {
		ws = nil
		for _, w := range s.roots {
			if w.by[a.ID] != nil {
				ws = w
			}
		}
	}
	if ws == nil {
		return nil, errors.New("that note isn't on this branch any more")
	}
	st := ws.by[a.ID]
	me := ws.store.WhoResearcher()
	var err error
	switch name {
	case "needl.follow":
		if st.Found() {
			return s.show(ws.where(st), ""), nil
		}
		fallthrough
	case "needl.page":
		ws.savePage(a.ID)
		return s.show(location{URI: fileURI(ws.pageFile(a.ID))}, ws.render(func(p *page.Pages) string { return p.Story(a.ID) })), nil
	case "needl.show":
		return opened{Text: ws.render(func(p *page.Pages) string { return p.Note(st) })}, nil
	case "needl.pick":
		err = ws.book.Choose(me, st.Note, a.Choice, "")
	case "needl.confirm":
		err = ws.book.Confirm(me, st, "")
	case "needl.question":
		err = ws.book.Question(me, st.Note, "")
	default:
		return nil, fmt.Errorf("there is no command %s", name)
	}
	if err != nil {
		return nil, err
	}
	ws.load()
	s.publish(true)
	return nil, nil
}

// show asks the client to open a place. Some clients do it without having said
// so, and others never answer, so needl neither checks nor waits.
func (s *server) show(l location, text string) opened {
	p := map[string]any{"uri": l.URI, "takeFocus": true}
	o := opened{URI: l.URI, Text: text}
	if text == "" {
		p["selection"] = l.Range
		o.Selection = &l.Range
	}
	s.ask("window/showDocument", p, nil)
	return o
}
