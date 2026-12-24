package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/kavishsathia/needl/internal/anchor"
)

var placeForm = regexp.MustCompile(`^(.+?)(?:#(\d+))?(?::(\d+)(?:-(\d+))?)?$`)

// repoPath turns a path as typed into one from the top of the repository.
func (c *command) repoPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		abs = filepath.Join(r, filepath.Base(abs))
	}
	root := c.store.Repo.Root
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside of this repository", p)
	}
	return filepath.ToSlash(rel), nil
}

// place reads FILE:LINE, FILE:FIRST-LAST, NOTEBOOK#CELL, NOTEBOOK#CELL:LINE, or a
// FILE with --at (and --to) text, and captures the code there.
func (c *command) place(where, at, to string) (*anchor.Code, error) {
	m := placeForm.FindStringSubmatch(where)
	if m == nil {
		return nil, fmt.Errorf("%q is not a place. Write FILE:LINE or FILE:FIRST-LAST", where)
	}
	file := m[1]
	if _, err := os.Stat(file); err != nil {
		if _, err := os.Stat(where); err == nil { // a colon in the name of the file
			file, m = where, []string{"", where, "", "", ""}
		} else {
			return nil, fmt.Errorf("there is no file %s", file)
		}
	}
	p, err := c.repoPath(file)
	if err != nil {
		return nil, err
	}
	t := c.disk.Text(p)
	if t == nil {
		return nil, fmt.Errorf("can't read %s", file)
	}
	if len(t.Lines) == 0 {
		return nil, fmt.Errorf("%s is empty", file)
	}
	lo, hi := 0, len(t.Lines)
	in := file
	if m[2] != "" {
		n, _ := strconv.Atoi(m[2])
		if len(t.Cells) == 0 {
			return nil, fmt.Errorf("%s is not a notebook, so it has no cell %d. Write %s:LINE", file, n, file)
		}
		if n < 1 || n > len(t.Cells) {
			return nil, fmt.Errorf("%s has cells 1 to %d, counting every kind of cell from the top", file, len(t.Cells))
		}
		lo, hi = t.Cells[n-1].From, t.Cells[n-1].To
		in = fmt.Sprintf("cell %d of %s", n, file)
		if lo == hi {
			return nil, fmt.Errorf("%s is empty", in)
		}
	} else if len(t.Cells) > 0 && m[3] != "" {
		return nil, fmt.Errorf("lines of a notebook are counted inside a cell. Write %s#CELL:LINE, or find the line by its text: %s --at \"...\"", file, file)
	}
	from, end := lo, hi
	switch {
	case at != "":
		if from, err = findText(t, lo, hi, at, in); err != nil {
			return nil, err
		}
		end = from + 1
		if to != "" {
			last, err := findText(t, from, hi, to, in+" after that line")
			if err != nil {
				return nil, err
			}
			end = last + 1
		}
	case m[3] != "":
		a, _ := strconv.Atoi(m[3])
		b := a
		if m[4] != "" {
			b, _ = strconv.Atoi(m[4])
		}
		if a < 1 || b < a || lo+b > hi {
			return nil, fmt.Errorf("%s has lines 1 to %d", in, hi-lo)
		}
		from, end = lo+a-1, lo+b
	case m[2] == "":
		return nil, fmt.Errorf("which lines of %s? Write %s:LINE, %s:FIRST-LAST, or find a line by its text: %s --at \"...\"", file, file, file, file)
	}
	solid := false
	for _, l := range t.Lines[from:end] {
		solid = solid || strings.TrimSpace(l) != ""
	}
	if !solid {
		return nil, fmt.Errorf("line %d of %s is empty. Point at the code the note is about", from-lo+1, in)
	}
	return anchor.Capture(t, from, end), nil
}

func findText(t *anchor.Text, lo, hi int, want, in string) (int, error) {
	var hits []int
	for i := lo; i < hi; i++ {
		if strings.Contains(t.Lines[i], want) {
			hits = append(hits, i)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return 0, fmt.Errorf("no line of %s has the text %q", in, want)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d lines of %s have the text %q. Use a longer piece of the line, or its number:", len(hits), in, want)
	for _, h := range hits[:min(len(hits), 8)] {
		base, cell := 0, ""
		if n := t.CellAt(h); n > 0 {
			base, cell = t.Cells[n-1].From, fmt.Sprintf("cell %d, ", n)
		}
		fmt.Fprintf(&b, "\n  %sline %d: %s", cell, h-base+1, strings.TrimSpace(t.Lines[h]))
	}
	return 0, fmt.Errorf("%s", b.String())
}
