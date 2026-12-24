package lsp

import (
	"encoding/json"
	"errors"
	"fmt"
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
		title := "Why: " + sp.Note.Text.Title
		if sp.Note.Text.Decision != nil {
			title = "Decided: " + sp.Choice + " · " + sp.Note.Text.Title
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
		p := position{Line: sp.from}
		res = append(res, codeLens{
			Range:   span{p, position{Line: sp.from, Character: width(d.line(sp.from), s.encoding)}},
			Command: lspCommand{title, "needl.page", []any{map[string]string{"id": sp.ID}}},
			Data:    ours,
		})
	}
	return res
}

var ours = map[string]any{"needl": true}

// ---- diagnostics

func (s *server) diagnostics(d *doc) []diagnostic {
	res := []diagnostic{}
	for _, sp := range d.spots() {
		first := d.line(sp.from)
		indent := first[:len(first)-len(strings.TrimLeft(first, " \t"))]
		to := sp.to
		if to-sp.from > 3 {
			to = sp.from
		}
		r := span{position{sp.from, width(indent, s.encoding)}, position{to, width(d.line(to), s.encoding)}}
		if r.End == r.Start {
			r.End.Character++
		}
		if len(sp.Reasons) == 0 {
			if s.hints {
				r.End = position{sp.from, width(first, s.encoding)}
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
		res = append(res, g)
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
	about := map[string][]json.RawMessage{}
	for _, raw := range diags {
		var g diagnostic
		if json.Unmarshal(raw, &g) == nil && g.Source == "needl" {
			if id, ok := g.Data["id"].(string); ok {
				about[id] = append(about[id], raw)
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
		if dec := n.Text.Decision; dec != nil {
			for _, o := range dec.Options {
				if o.Name != n.Choice || len(n.Choices) > 1 {
					add("Choose “"+o.Name+"” instead"+name, "needl.pick", map[string]string{"choice": o.Name})
				}
			}
		}
		for _, id := range n.Rests {
			if t := d.ws.by[id]; t != nil {
				add("Go to what it rests on: “"+t.Note.Text.Title+"”", "needl.follow", map[string]string{"id": id})
			}
		}
		for i, id := range n.UsedBy {
			if t := d.ws.by[id]; t != nil && i < 10 {
				add("Go to what uses it: “"+t.Note.Text.Title+"”", "needl.follow", map[string]string{"id": id})
			}
		}
		add("Read the story"+name, "needl.page", map[string]string{})
		if !sp.Is(note.IsQuestioned) {
			add("Ask the agent to look at this again"+name, "needl.question", map[string]string{})
		}
	}
	return res
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---- pages

// link gives the address of a note: its code, or its page if it has none.
func (ws *workspace) link(st *note.Status) string {
	if st.Found() {
		return fmt.Sprintf("%s#L%d", fileURI(filepath.Join(ws.face, filepath.FromSlash(st.Path))), st.Line())
	}
	return fileURI(ws.pageFile(st.ID))
}

func (ws *workspace) where(st *note.Status) location {
	if st.Found() {
		p := position{Line: st.Line() - 1}
		return location{fileURI(filepath.Join(ws.face, filepath.FromSlash(st.Path))), span{p, p}}
	}
	ws.writePage(st.ID)
	return location{URI: fileURI(ws.pageFile(st.ID))}
}

func (ws *workspace) pageFile(id string) string {
	return filepath.Join(ws.store.Repo.Dir, "needl", "pages", id+".md")
}

// render writes notes as markdown and makes sure that every page it links to is there.
func (ws *workspace) render(write func(*page.Pages) string) string {
	var need []string
	p := page.New(ws.book, ws.all, func(st *note.Status) string {
		if !st.Found() {
			need = append(need, st.ID)
		}
		return ws.link(st)
	})
	md := write(p)
	done := map[string]bool{}
	for len(need) > 0 {
		id := need[0]
		need = need[1:]
		if done[id] {
			continue
		}
		done[id] = true
		if err := ws.save(id, p.Story(id)); err != nil {
			ws.s.log("needl can't write a page: " + err.Error())
			break
		}
	}
	return md
}

func (ws *workspace) writePage(id string) error {
	if ws.by[id] == nil {
		return errors.New("that note isn't on this branch any more")
	}
	return ws.save(id, ws.render(func(p *page.Pages) string { return p.Story(id) }))
}

func (ws *workspace) save(id, md string) error {
	if old, err := os.ReadFile(ws.pageFile(id)); err == nil && string(old) == md {
		return nil
	}
	return note.WriteFile(ws.pageFile(id), []byte(md))
}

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
	for i, l := range strings.Split(d.content, "\n") {
		for _, m := range mdLink.FindAllStringSubmatchIndex(l, -1) {
			res = append(res, docLink{span{position{i, width(l[:m[0]], s.encoding)}, position{i, width(l[:m[1]], s.encoding)}}, l[m[2]:m[3]]})
		}
	}
	return res
}

// jump gives the target of the link at a position of a page.
func (s *server) jump(d *doc, p position) []location {
	for _, l := range s.links(d) {
		if l.Range.Start.Line == p.Line && l.Range.Start.Character <= p.Character && p.Character <= l.Range.End.Character {
			return []location{target(l.Target)}
		}
	}
	return []location{}
}

func target(uri string) location {
	base, frag, _ := strings.Cut(uri, "#")
	l := location{URI: base}
	if n := 0; frag != "" {
		if _, err := fmt.Sscanf(frag, "L%d", &n); err == nil {
			l.Range = span{position{Line: n - 1}, position{Line: n - 1}}
		}
	}
	return l
}

// linked gives the code of the notes that the notes on a line are linked to. In
// front of another server this is where "go to definition" leads if there is no
// definition.
func (s *server) linked(d *doc, line int) []location {
	res := []location{}
	for _, sp := range s.at(d, line, line) {
		for _, id := range append(slices.Clone(sp.Rests), sp.UsedBy...) {
			if t := d.ws.by[id]; t != nil {
				if l := d.ws.where(t); !slices.Contains(res, l) {
					res = append(res, l)
				}
			}
		}
	}
	return res
}

// ---- commands

var ownCommands = []string{"needl.follow", "needl.page", "needl.pick", "needl.confirm", "needl.question"}

func (s *server) execute(name string, args []json.RawMessage) error {
	var a struct{ ID, Choice string }
	if len(args) == 0 || json.Unmarshal(args[0], &a) != nil || a.ID == "" {
		return fmt.Errorf("%s needs {\"id\": ...}", name)
	}
	var ws *workspace
	for _, w := range s.roots {
		if w.by[a.ID] != nil {
			ws = w
		}
	}
	if ws == nil {
		return errors.New("that note isn't on this branch any more")
	}
	st := ws.by[a.ID]
	me := ws.store.WhoResearcher()
	var err error
	switch name {
	case "needl.follow":
		if st.Found() {
			s.show(ws.where(st))
			return nil
		}
		fallthrough
	case "needl.page":
		if err := ws.writePage(a.ID); err != nil {
			return err
		}
		s.show(location{URI: fileURI(ws.pageFile(a.ID))})
		return nil
	case "needl.pick":
		err = ws.book.Choose(me, st.Note, a.Choice, "")
	case "needl.confirm":
		err = ws.book.Confirm(me, st, "")
	case "needl.question":
		err = ws.book.Question(me, st.Note, "")
	default:
		return fmt.Errorf("there is no command %s", name)
	}
	if err != nil {
		return err
	}
	ws.load()
	s.publish(true)
	return nil
}

func (s *server) show(l location) {
	p := map[string]any{"uri": l.URI, "takeFocus": true}
	if l.Range != (span{}) {
		p["selection"] = l.Range
	}
	s.ask("window/showDocument", p, nil)
}
