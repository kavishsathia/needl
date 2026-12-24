package note

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Synced says how many events went each way.
type Synced struct {
	Got    int `json:"got"`
	Sent   int `json:"sent"`
	Drafts int `json:"drafts"`
}

// Remote notes are kept beside our own until they are joined.
func remoteRef(remote string) string { return NotesRef + "-from/" + remote }

func (s *Store) count(l *log) map[string]bool {
	ids := map[string]bool{}
	for _, es := range l.commits {
		for _, e := range es {
			ids[e.ID] = true
		}
	}
	return ids
}

// Sync joins the notes here with those of a remote, both ways.
func (s *Store) Sync(remote string) (*Synced, error) {
	r := s.Repo
	if _, err := r.Run("remote", "get-url", remote); err != nil {
		return nil, fmt.Errorf("there is no remote %q. `git remote -v` lists them", remote)
	}
	l, err := s.read()
	if err != nil {
		return nil, err
	}
	before := s.count(l)
	res := &Synced{Drafts: len(l.draft)}
	theirs := map[string]bool{}
	var last error
	for i := range 10 {
		tip, err := s.fetch(remote)
		if err != nil {
			return nil, err
		}
		if tip != "" {
			t := &log{notes: tip, commits: map[string][]*Event{}}
			if err := s.readNotes(t); err != nil {
				return nil, err
			}
			theirs = s.count(t)
			if err := s.join(tip); err != nil {
				return nil, err
			}
		}
		if l, err = s.read(); err != nil {
			return nil, err
		}
		if l.notes == "" || l.notes == tip {
			break // nothing to send
		}
		if _, last = r.Run("push", "--quiet", "--no-verify", remote, l.notes+":"+NotesRef); last == nil {
			r.Run("update-ref", remoteRef(remote), l.notes)
			break
		}
		if !strings.Contains(last.Error(), "rejected") && !strings.Contains(last.Error(), "failed to push") && !strings.Contains(last.Error(), "lock") {
			return nil, last
		}
		pause(i * 4)
	}
	if last != nil {
		return nil, last
	}
	s.asked(remote)
	after := s.count(l)
	for id := range after {
		if !before[id] {
			res.Got++
		}
		if !theirs[id] {
			res.Sent++
		}
	}
	return res, nil
}

// needl/asked.json remembers which remotes were asked for notes, with a hash of
// the address, because a remote without notes leaves no ref behind.
func (s *Store) askedFile() string { return filepath.Join(s.Repo.Common, "needl", "asked.json") }

func (s *Store) address(remote string) string {
	url, _ := s.Repo.Run("remote", "get-url", remote)
	return hash(url)
}

func (s *Store) whomAsked() map[string]string {
	all := map[string]string{}
	if b, err := os.ReadFile(s.askedFile()); err == nil {
		json.Unmarshal(b, &all)
	}
	return all
}

func (s *Store) asked(remote string) {
	all := s.whomAsked()
	if a := s.address(remote); all[remote] != a {
		all[remote] = a
		b, _ := json.Marshal(all)
		WriteFile(s.askedFile(), b)
	}
}

// NeverAsked gives a remote that may have notes nobody here knows of: this
// repository has none, and it was never asked. It doesn't use the network.
func (s *Store) NeverAsked() string {
	if s.Repo.Resolve(NotesRef) != "" {
		return ""
	}
	remotes, _ := s.Repo.Lines("remote")
	if i := slices.Index(remotes, "origin"); i > 0 {
		remotes[0], remotes[i] = remotes[i], remotes[0]
	}
	all := s.whomAsked()
	for _, r := range remotes {
		if all[r] != s.address(r) {
			return r
		}
	}
	return ""
}

func (s *Store) fetch(remote string) (string, error) {
	out, err := s.Repo.Run("ls-remote", remote, NotesRef)
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", nil
	}
	if _, err := s.Repo.Run("fetch", "--quiet", "--no-tags", "--no-write-fetch-head", remote, "+"+NotesRef+":"+remoteRef(remote)); err != nil {
		return "", err
	}
	return s.Repo.Resolve(remoteRef(remote)), nil
}

// join merges other notes into ours, the way `git notes merge` does. It works on
// a ref of its own and moves ours in one step, so that nothing written meanwhile
// is lost.
func (s *Store) join(tip string) error {
	r := s.Repo
	var last error
	for i := range tries {
		ours := r.Resolve(NotesRef)
		if s.isAncestor(tip, ours) {
			return nil
		}
		if ours == "" {
			_, last = r.Run("update-ref", NotesRef, tip, strings.Repeat("0", len(tip)))
		} else {
			tmp := NotesRef + "-join-" + randomID(8)
			if _, err := r.Run("update-ref", tmp, ours); err != nil {
				return err
			}
			_, err := r.Run("notes", "--ref", tmp, "merge", "--quiet", "--strategy=cat_sort_uniq", tip)
			if err == nil {
				_, last = r.Run("update-ref", NotesRef, r.Resolve(tmp), ours)
			}
			r.Run("update-ref", "-d", tmp)
			if err != nil {
				return err
			}
		}
		if last == nil {
			return nil
		}
		pause(i)
	}
	return last
}

// joinFetched takes in notes that a plain `git fetch` brought, if the remote is
// set up that way.
func (s *Store) joinFetched() error {
	refs, err := s.Repo.Lines("for-each-ref", "--format=%(objectname)", NotesRef+"-from/")
	if err != nil {
		return err
	}
	for _, tip := range refs {
		if s.joined[tip] {
			continue
		}
		if err := s.join(tip); err != nil {
			return err
		}
		s.joined[tip] = true
	}
	return nil
}
