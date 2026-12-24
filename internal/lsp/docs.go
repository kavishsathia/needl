package lsp

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kavishsathia/needl/internal/anchor"
	"github.com/kavishsathia/needl/internal/git"
	"github.com/kavishsathia/needl/internal/note"
)

// doc is an open document.
type doc struct {
	uri     string
	lang    string
	version int
	content string
	ws      *workspace // nil if it isn't in a git repository
	rel     string     // its path in the repository
	cell    bool       // one cell of a notebook, in editors that send them one by one
	page    bool       // one of needl's own pages
	order   int

	text   *anchor.Text // content, split; nil after a change
	shown  string       // the diagnostics that were sent last
	theirs []byte       // the diagnostics of the other server
}

func (d *doc) parsed() *anchor.Text {
	if d.text == nil {
		d.text = anchor.Parse(d.rel, []byte(d.content))
		if anchor.IsNotebook(d.rel) && len(d.text.Cells) == 0 && d.ws != nil {
			d.text = anchor.SplitCells(d.rel, d.content, d.ws.disk(d.rel))
		}
	}
	return d.text
}

// workspace is one repository with open documents.
type workspace struct {
	s     *server
	store *note.Store
	face  string // the top of the working tree as the client writes it
	book  *note.Book
	all   []*note.Status
	by    map[string]*note.Status
	stamp string
	err   string // what went wrong last, so that it is logged once

	files map[string]*onDisk
	held  map[string][]string // lines that were searched for, and the files that have them
}

type onDisk struct {
	time time.Time
	size int64
	text *anchor.Text
}

// openPath finds the repository of a file and its path in there.
func (s *server) openPath(p string) (*workspace, string) {
	// For servers that want notebooks on disk, such as pylsp, JupyterLab opens a
	// copy: ROOT/.virtual_documents/PATH.
	p = strings.Replace(p, filepath.FromSlash("/.virtual_documents/"), string(filepath.Separator), 1)
	dir := filepath.Dir(p)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, ""
	}
	ws, ok := s.dirs[real]
	if !ok {
		if r, err := git.Open(real); err == nil {
			root := r.Root
			if e, err := filepath.EvalSymlinks(root); err == nil {
				root = e
			}
			ws = s.roots[root]
			if ws == nil {
				ws = &workspace{s: s, store: note.NewStore(r), face: r.Root, files: map[string]*onDisk{}, held: map[string][]string{}, by: map[string]*note.Status{}}
				s.roots[root] = ws
			}
		}
		s.dirs[real] = ws
	}
	if ws == nil {
		return nil, ""
	}
	root := ws.store.Repo.Root
	if e, err := filepath.EvalSymlinks(root); err == nil {
		root = e
	}
	rel, err := filepath.Rel(root, filepath.Join(real, filepath.Base(p)))
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil, ""
	}
	if f, ok := strings.CutSuffix(p, string(filepath.Separator)+rel); ok {
		ws.face = f
	}
	return ws, filepath.ToSlash(rel)
}

// fingerprint changes when git moved: a commit, another branch, a new note.
func (ws *workspace) fingerprint() string {
	r := ws.store.Repo
	var b strings.Builder
	look := func(dir string, names ...string) {
		for _, n := range names {
			if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(n))); err == nil {
				b.WriteString(n + strconv.FormatInt(fi.ModTime().UnixNano(), 36) + "," + strconv.FormatInt(fi.Size(), 36) + ";")
			}
		}
	}
	look(r.Dir, "HEAD", "logs/HEAD", "rebase-merge", "rebase-apply", "reftable/tables.list")
	names := []string{"packed-refs", note.NotesRef, note.DraftsRef, note.NotesRef + "-from", "refs/stash", "reftable/tables.list", "needl/cache.json"}
	if ws.book != nil && ws.book.Head.Branch != "" {
		names = append(names, "refs/heads/"+ws.book.Head.Branch)
	}
	look(r.Common, names...)
	if ws.book != nil { // drafts wait for their code, and it may just have come back
		for _, d := range ws.book.Waiting {
			if d.Fresh && d.Event.Code != nil {
				look(r.Root, d.Event.Code.Path)
			}
		}
	}
	return b.String()
}

// load reads the notes again.
func (ws *workspace) load() {
	ws.stamp = ws.fingerprint()
	b, err := ws.store.Load()
	if err != nil {
		if err.Error() != ws.err {
			ws.err = err.Error()
			ws.s.log("needl can't read the notes: " + ws.err)
		}
		return
	}
	ws.err = ""
	ws.book = b
	clear(ws.held)
	ws.check()
}

func (ws *workspace) check() {
	if ws.book == nil {
		return
	}
	ws.all = ws.book.Check(&view{ws, map[string]*anchor.Text{}})
	clear(ws.by)
	for _, st := range ws.all {
		ws.by[st.ID] = st
	}
}

// view is the working tree with the open documents laid over it.
type view struct {
	ws    *workspace
	known map[string]*anchor.Text
}

func (v *view) Text(path string) *anchor.Text {
	if t, ok := v.known[path]; ok {
		return t
	}
	t := v.ws.open(path)
	if t == nil {
		t = v.ws.disk(path)
	}
	v.known[path] = t
	return t
}

func (v *view) Holding(lines []string) map[string][]string {
	ws := v.ws
	var ask []string
	for _, l := range lines {
		if _, ok := ws.held[l]; !ok {
			ask = append(ask, l)
			ws.held[l] = nil
		}
	}
	if len(ask) > 0 {
		for l, ps := range note.NewDisk(ws.store.Repo).Holding(ask) {
			ws.held[l] = ps
		}
	}
	res := map[string][]string{}
	for _, l := range lines {
		res[l] = slices.Clone(ws.held[l])
	}
	for _, d := range ws.s.docs {
		if d.ws != ws || d.page {
			continue
		}
		for _, l := range lines {
			if strings.Contains(d.content, l) && !slices.Contains(res[l], d.rel) {
				res[l] = append(res[l], d.rel)
			}
		}
	}
	return res
}

func (ws *workspace) disk(path string) *anchor.Text {
	name := filepath.Join(ws.store.Repo.Root, filepath.FromSlash(path))
	fi, err := os.Stat(name)
	if err != nil {
		delete(ws.files, path)
		return nil
	}
	if f := ws.files[path]; f != nil && f.time.Equal(fi.ModTime()) && f.size == fi.Size() {
		return f.text
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return nil
	}
	f := &onDisk{fi.ModTime(), fi.Size(), anchor.Parse(path, b)}
	ws.files[path] = f
	return f.text
}

// open gives the text of an open document, or of a notebook whose cells are open.
func (ws *workspace) open(path string) *anchor.Text {
	for _, d := range ws.s.docs {
		if d.ws == ws && d.rel == path && !d.cell {
			return d.parsed()
		}
	}
	cells := ws.cells(path)
	if len(cells) == 0 {
		return nil
	}
	var src []string
	for _, d := range cells {
		src = append(src, d.content)
	}
	return anchor.JoinCells(path, src)
}

var cellHandle = regexp.MustCompile(`#[A-Z](\d+)`)

func (ws *workspace) cells(path string) []*doc {
	if !anchor.IsNotebook(path) {
		return nil
	}
	var res []*doc
	for _, d := range ws.s.docs {
		if d.ws == ws && d.rel == path && d.cell {
			res = append(res, d)
		}
	}
	slices.SortFunc(res, func(a, b *doc) int { return cmp.Compare(a.order, b.order) })
	return res
}

// spot is where a note is in an open document.
type spot struct {
	*note.Status
	from, to int   // lines of the document; to is the last one
	edited   []int // the lines that changed
}

// spots gives the notes that a document shows, from top to bottom.
func (d *doc) spots() []spot {
	if d.ws == nil || d.page {
		return nil
	}
	cell := -1
	if d.cell {
		cell = slices.Index(d.ws.cells(d.rel), d)
	}
	var res []spot
	for _, st := range d.ws.all {
		if st.Path != d.rel || st.Base == nil || st.Text == nil {
			continue
		}
		from, last := st.Match.From, max(st.Match.To-1, st.Match.From)
		if d.cell {
			if cell >= len(st.Text.Cells) || cell < 0 {
				continue
			}
			c := st.Text.Cells[cell]
			if from < c.From || from >= max(c.To, c.From+1) {
				continue
			}
			sp := spot{Status: st, from: from - c.From, to: max(min(last, c.To-1)-c.From, 0)}
			for _, e := range st.Match.Edited {
				sp.edited = append(sp.edited, e-c.From)
			}
			res = append(res, sp)
			continue
		}
		sp := spot{Status: st, from: st.Text.ShowLine(from), to: st.Text.ShowLine(last)}
		for _, e := range st.Match.Edited {
			sp.edited = append(sp.edited, st.Text.ShowLine(e))
		}
		res = append(res, sp)
	}
	slices.SortStableFunc(res, func(a, b spot) int { return cmp.Compare(a.from, b.from) })
	return res
}

func (d *doc) line(i int) string {
	text := d.content
	for range i {
		n := strings.IndexByte(text, '\n')
		if n < 0 {
			return ""
		}
		text = text[n+1:]
	}
	if n := strings.IndexByte(text, '\n'); n >= 0 {
		text = text[:n]
	}
	return strings.TrimSuffix(text, "\r")
}
