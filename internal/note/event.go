// Package note keeps notes in git: it reads and writes their events, decides
// which of them belong to the current branch, and compares them with the code.
package note

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/kavishsathia/needl/internal/anchor"
)

// The kinds of events.
const (
	Added      = "added"
	Rewritten  = "rewritten"
	Confirmed  = "confirmed"
	Picked     = "picked"
	Questioned = "questioned"
	Linked     = "linked"
	Retired    = "retired"
)

// The two authors of notes.
const (
	Agent      = "agent"
	Researcher = "researcher"
)

const version = 1

// Event is one thing that happened to a note.
type Event struct {
	V    int    `json:"v"`
	ID   string `json:"id"`
	Note string `json:"note"`
	Kind string `json:"kind"`
	Time string `json:"time"`
	By   By     `json:"by"`
	// After has the latest events of this note that the writer could see.
	After   []string          `json:"after,omitempty"`
	Text    *Text             `json:"text,omitempty"`
	Code    *anchor.Code      `json:"code,omitempty"`
	Choice  string            `json:"choice,omitempty"` // of a pick, or of a rewrite that also chose differently
	Because string            `json:"because,omitempty"`
	Rests   []string          `json:"rests,omitempty"`
	Drops   []string          `json:"drops,omitempty"`
	Seen    map[string]string `json:"seen,omitempty"` // what the notes it rests on said then

	raw string // the line as it was read, to write it back unchanged
}

// By says who.
type By struct {
	Role string `json:"role"`
	Name string `json:"name,omitempty"`
	Via  string `json:"via,omitempty"` // the agent that wrote it down for the researcher
}

func (b By) String() string {
	name := b.Name
	switch {
	case name == "":
		name = "the " + b.Role
	case b.Role == Agent && !strings.EqualFold(name, "agent"):
		name += " (agent)"
	}
	if b.Via != "" {
		name += ", written down by " + b.Via
	}
	return name
}

// Text is what a note says.
type Text struct {
	Title    string    `json:"title"`
	Why      string    `json:"why"`
	Assumes  []string  `json:"assumes,omitempty"`
	Rests    []string  `json:"rests,omitempty"`
	Decision *Decision `json:"decision,omitempty"`
}

// Decision is a choice that could have gone another way.
type Decision struct {
	Question string   `json:"question"`
	Options  []Option `json:"options"`
	Choice   string   `json:"choice"`
}

// Option is one alternative. Because says why it was chosen, or why not.
type Option struct {
	Name    string `json:"name"`
	Because string `json:"because"`
}

func (d *Decision) option(name string) *Option {
	for i := range d.Options {
		if strings.EqualFold(d.Options[i].Name, name) {
			return &d.Options[i]
		}
	}
	return nil
}

func randomID(n int) string {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

const stamp = "2006-01-02T15:04:05.000Z"

func now() string { return time.Now().UTC().Format(stamp) }

func (e *Event) line() string {
	if e.raw == "" {
		b, err := json.Marshal(e)
		if err != nil {
			panic(err) // only strings and numbers in there
		}
		e.raw = string(b)
	}
	return e.raw
}

func parseEvents(b []byte) []*Event {
	var res []*Event
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		e := &Event{raw: l}
		if json.Unmarshal([]byte(l), e) != nil {
			e = &Event{raw: l} // not ours; kept when the note is written again
		}
		if c := e.Code; c != nil && (c.From < 0 || c.To > len(c.Block) || c.From >= c.To) {
			e.Code = nil
		}
		res = append(res, e)
	}
	return res
}

func (e *Event) known() bool { return e.V == version && e.Note != "" && e.ID != "" }

func hash(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:4])
}

// says is a fingerprint of what a text says, with the alternative that is
// chosen now. Links aren't part of it.
func (t *Text) says(choice string) string {
	p := []string{t.Title, t.Why}
	p = append(p, t.Assumes...)
	if d := t.Decision; d != nil {
		p = append(p, "?", d.Question, choice)
		for _, o := range d.Options {
			p = append(p, o.Name, o.Because)
		}
	}
	return hash(p...)
}

func sortEvents(es []*Event) {
	slices.SortStableFunc(es, func(a, b *Event) int {
		if c := strings.Compare(a.Time, b.Time); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}
