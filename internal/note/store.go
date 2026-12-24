package note

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kavishsathia/needl/internal/git"
)

const (
	NotesRef  = "refs/notes/needl"
	DraftsRef = "refs/needl/drafts"
)

// Store is where the notes of a repository are.
type Store struct {
	Repo *git.Repo

	blobs  map[string][]*Event // parsed notes by their object, which never changes
	events map[string]*Event   // every event known here, on any branch
	joined map[string]bool     // notes of remotes that were taken in already
	log    *log
}

// NewStore opens the notes of a repository.
func NewStore(r *git.Repo) *Store {
	return &Store{Repo: r, blobs: map[string][]*Event{}, joined: map[string]bool{}}
}

// Draft is an event without a commit.
type Draft struct {
	Branch   string `json:"branch,omitempty"`   // empty on a detached HEAD
	Worktree string `json:"worktree,omitempty"` // which detached HEAD
	Base     string `json:"base,omitempty"`     // the commit HEAD was on
	Fresh    bool   `json:"fresh,omitempty"`    // its code wasn't committed yet
	Event    *Event `json:"event"`
}

// UnmarshalJSON keeps the event's own line, so that it reaches its commit as it
// was written.
func (d *Draft) UnmarshalJSON(b []byte) error {
	type plain Draft
	var p struct {
		plain
		Event json.RawMessage `json:"event"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*d = Draft(p.plain)
	if es := parseEvents(p.Event); len(es) == 1 {
		d.Event = es[0]
	} else {
		return fmt.Errorf("a draft without an event")
	}
	return nil
}

// log is everything in the two refs.
type log struct {
	notes, drafts string              // where the refs were
	commits       map[string][]*Event // by commit
	draft         []*Draft
}

func (s *Store) read() (*log, error) {
	l := &log{commits: map[string][]*Event{}}
	refs, err := s.Repo.Lines("for-each-ref", "--format=%(objectname) %(refname)", NotesRef, DraftsRef)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		oid, name, _ := strings.Cut(r, " ")
		switch name {
		case NotesRef:
			l.notes = oid
		case DraftsRef:
			l.drafts = oid
		}
	}
	if s.log != nil && s.log.notes == l.notes && s.log.drafts == l.drafts {
		return s.log, nil
	}
	if l.notes != "" {
		if s.log != nil && s.log.notes == l.notes {
			l.commits = s.log.commits
		} else if err := s.readNotes(l); err != nil {
			return nil, err
		}
	}
	if l.drafts != "" {
		b, err := s.Repo.Pipe(nil, "cat-file", "blob", l.drafts)
		if err != nil {
			return nil, err
		}
		l.draft = parseDrafts(b)
	}
	s.log = l
	s.events = map[string]*Event{}
	for _, es := range l.commits {
		for _, e := range es {
			s.events[e.ID] = e
		}
	}
	for _, d := range l.draft {
		s.events[d.Event.ID] = d.Event
	}
	return l, nil
}

func (s *Store) readNotes(l *log) error {
	out, err := s.Repo.Pipe(nil, "ls-tree", "-r", "-z", l.notes)
	if err != nil {
		return err
	}
	at := map[string][]string{} // commits by the object of their note
	var need []string
	for _, line := range strings.Split(string(out), "\x00") {
		meta, path, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		commit := strings.ReplaceAll(path, "/", "")
		if !ok || len(f) != 3 || f[1] != "blob" || len(commit) < 40 {
			continue
		}
		if _, ok := s.blobs[f[2]]; !ok && at[f[2]] == nil {
			need = append(need, f[2])
		}
		at[f[2]] = append(at[f[2]], commit)
	}
	objs, err := s.Repo.Objects(need)
	if err != nil {
		return err
	}
	// Reading the JSON is most of the work when there are thousands of notes.
	parsed := make([][]*Event, len(need))
	var wg sync.WaitGroup
	const workers = 4
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < len(need); i += workers {
				parsed[i] = parseEvents(objs[need[i]])
			}
		}()
	}
	wg.Wait()
	for i, oid := range need {
		s.blobs[oid] = parsed[i]
	}
	for oid, commits := range at {
		for _, c := range commits {
			l.commits[c] = s.blobs[oid]
		}
	}
	return nil
}

func parseDrafts(b []byte) []*Draft {
	var res []*Draft
	for _, line := range strings.Split(string(b), "\n") {
		d := &Draft{}
		if line != "" && json.Unmarshal([]byte(line), d) == nil {
			res = append(res, d)
		}
	}
	return res
}

const tries = 40

func pause(i int) { time.Sleep(time.Duration(5+i*5) * time.Millisecond) }

// changeDrafts replaces the drafts. If another needl was faster it starts again
// from what that one left.
func (s *Store) changeDrafts(change func([]*Draft) []*Draft) error {
	zero := strings.Repeat("0", 40)
	var last error
	for i := range tries {
		l, err := s.read()
		if err != nil {
			return err
		}
		ds := change(slices.Clone(l.draft))
		old := l.drafts
		if len(ds) == 0 {
			if old == "" {
				return nil
			}
			_, last = s.Repo.Run("update-ref", "-d", DraftsRef, old)
		} else {
			var b strings.Builder
			for _, d := range ds {
				ev := d.Event.line()
				j, _ := json.Marshal(struct {
					*Draft
					Event json.RawMessage `json:"event"`
				}{d, json.RawMessage(ev)})
				b.Write(j)
				b.WriteByte('\n')
			}
			oid, err := s.Repo.Pipe([]byte(b.String()), "hash-object", "-w", "--stdin")
			if err != nil {
				return err
			}
			new := strings.TrimSpace(string(oid))
			if new == old {
				return nil
			}
			if old == "" {
				old = zero[:min(len(new), 40)] + strings.Repeat("0", len(new)-min(len(new), 40))
			}
			_, last = s.Repo.Run("update-ref", DraftsRef, new, old)
		}
		if last == nil {
			return nil
		}
		pause(i)
	}
	return last
}

// attach adds events to the git notes of commits, all in one step.
func (s *Store) attach(add map[string][]*Event) error {
	if len(add) == 0 {
		return nil
	}
	who, err := s.Repo.Run("var", "GIT_COMMITTER_IDENT")
	if err != nil {
		// No name set up in git. The events have their own authors.
		who = fmt.Sprintf("needl <needl> %d +0000", time.Now().Unix())
	}
	var last error
	for i := range tries {
		l, err := s.read()
		if err != nil {
			return err
		}
		var b strings.Builder
		data := func(s string) { fmt.Fprintf(&b, "data %d\n%s\n", len(s), s) }
		fmt.Fprintf(&b, "commit %s\ncommitter %s\n", NotesRef, who)
		data("Notes added by needl\n")
		if l.notes != "" {
			fmt.Fprintf(&b, "from %s\n", l.notes)
		}
		changed := false
		for c, es := range add {
			var lines []string
			for _, e := range l.commits[c] {
				lines = append(lines, e.line())
			}
			n := len(lines)
			for _, e := range es {
				if !slices.Contains(lines, e.line()) {
					lines = append(lines, e.line())
				}
			}
			if len(lines) == n {
				continue
			}
			changed = true
			slices.Sort(lines) // as git's cat_sort_uniq would
			fmt.Fprintf(&b, "N inline %s\n", c)
			data(strings.Join(lines, "\n") + "\n")
		}
		if !changed {
			return nil
		}
		// fast-import refuses to move the ref if somebody else did meanwhile.
		if _, last = s.Repo.Pipe([]byte(b.String()), "fast-import", "--quiet", "--date-format=raw"); last == nil {
			return nil
		}
		pause(i)
	}
	return last
}

// Head is where the working tree is.
type Head struct {
	Commit   string // empty before the first commit
	Branch   string // empty when detached
	Worktree string // the name of an extra worktree
	Rebasing bool
}

func (s *Store) head() Head {
	h := Head{Commit: s.Repo.Resolve("HEAD^{commit}")}
	if s.Repo.Dir != s.Repo.Common {
		h.Worktree = filepath.Base(s.Repo.Dir)
	}
	ref, err := s.Repo.Run("symbolic-ref", "--quiet", "HEAD")
	if err == nil {
		h.Branch = strings.TrimPrefix(ref, "refs/heads/")
		return h
	}
	// git detaches HEAD while it rebases; the work is still on that branch.
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if b, err := os.ReadFile(filepath.Join(s.Repo.Dir, d, "head-name")); err == nil {
			if name, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "refs/heads/"); ok {
				h.Branch = name
				h.Rebasing = true
			}
		}
	}
	return h
}

// On says whether a draft was written where HEAD is now.
func (d *Draft) On(h Head) bool {
	if h.Branch != "" {
		return d.Branch == h.Branch
	}
	return d.Branch == "" && d.Worktree == h.Worktree
}
