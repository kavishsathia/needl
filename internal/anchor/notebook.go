package anchor

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"strings"
)

// IsNotebook says whether a path is a Jupyter notebook.
func IsNotebook(p string) bool { return strings.EqualFold(path.Ext(p), ".ipynb") }

// Parse reads a file as it is on disk. A notebook becomes the sources of its
// cells; Show then says on which line of the file each of those lines is.
func Parse(p string, content []byte) *Text {
	if IsNotebook(p) {
		if t, err := parseNotebook(p, content); err == nil {
			return t
		}
	}
	return NewText(p, string(content))
}

func parseNotebook(p string, content []byte) (*Text, error) {
	if !strings.HasPrefix(strings.TrimSpace(string(content[:min(len(content), 200)])), "{") {
		return nil, errors.New("not a notebook file")
	}
	var nb struct {
		Cells []struct {
			ID     string          `json:"id"`
			Type   string          `json:"cell_type"`
			Source json.RawMessage `json:"source"`
		} `json:"cells"`
	}
	if err := json.Unmarshal(content, &nb); err != nil {
		return nil, err
	}
	if nb.Cells == nil {
		return nil, errors.New("not a notebook file")
	}
	var lines []string
	var show []int
	cells := make([]Cell, 0, len(nb.Cells))
	seen, line := 0, 0 // how far we counted the lines of the file
	for i, c := range nb.Cells {
		if i > 0 {
			lines = append(lines, "")
			show = append(show, line)
		}
		var parts []string
		if json.Unmarshal(c.Source, &parts) != nil {
			var one string
			if err := json.Unmarshal(c.Source, &one); err != nil {
				return nil, err
			}
			parts = strings.SplitAfter(one, "\n")
		}
		cell := Cell{ID: c.ID, Code: c.Type == "code", From: len(lines)}
		// Find where the source is in the file, then each of its strings.
		if at := bytes.Index(content[seen:], c.Source); at >= 0 && len(c.Source) > 0 {
			line += bytes.Count(content[seen:seen+at], []byte("\n"))
			seen += at
		}
		src := strings.Join(parts, "")
		perLine := bytes.Count(c.Source, []byte("\n")) >= len(parts)
		for k, l := range SplitLines(src) {
			lines = append(lines, l)
			if perLine {
				show = append(show, line+k+1)
			} else {
				show = append(show, line)
			}
		}
		cell.To = len(lines)
		cells = append(cells, cell)
	}
	t := FromLines(p, lines)
	t.Cells, t.Show = cells, show
	return t, nil
}

// JoinCells makes the text of a notebook out of the buffers of its cells.
func JoinCells(p string, sources []string) *Text {
	var lines []string
	var cells []Cell
	for i, s := range sources {
		if i > 0 {
			lines = append(lines, "")
		}
		from := len(lines)
		lines = append(lines, SplitLines(s)...)
		cells = append(cells, Cell{Code: true, From: from, To: len(lines)})
	}
	t := FromLines(p, lines)
	t.Cells = cells
	return t
}
