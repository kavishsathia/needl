// Package anchor ties a note to lines of a file by their text, finds those lines
// again after the file changed, and says what is different about them.
package anchor

import (
	"path"
	"regexp"
	"strings"
)

// Text is a file or an editor buffer, ready to be searched.
type Text struct {
	Path  string
	Lines []string

	// Notebooks only. A notebook is read as the sources of its cells one after
	// the other, with an empty line in between.
	Cells []Cell
	Show  []int // the line of the buffer that shows each line; nil if they are the same

	norm  []string // Lines without the whitespace that doesn't matter
	solid []int    // indices of the lines that aren't empty
	index map[string][]int
}

// Cell is one cell of a notebook and where its source is in Text.Lines.
type Cell struct {
	ID       string
	Code     bool
	From, To int // To is after the last line
}

// NewText splits a file into lines.
func NewText(p, content string) *Text {
	return FromLines(p, SplitLines(content))
}

// SplitLines splits text at any of the usual line ends. A last newline doesn't
// start another line.
func SplitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// FromLines makes a Text of lines that are already split.
func FromLines(p string, lines []string) *Text {
	t := &Text{Path: p, Lines: lines, norm: make([]string, len(lines)), index: map[string][]int{}}
	nb := IsNotebook(p)
	for i, l := range lines {
		if nb {
			l = magic(l)
		}
		n := normal(l)
		t.norm[i] = n
		if n != "" {
			t.solid = append(t.solid, i)
			t.index[n] = append(t.index[n], i)
		}
	}
	return t
}

var ipython = regexp.MustCompile(`^\s*get_ipython\(\)\.(run_line_magic|system|getoutput)\("((?:[^"\\]|\\.)*)"(?:, *"((?:[^"\\]|\\.)*)")?\)\s*$`)

var cellMagic = regexp.MustCompile(`^# START_CELL_MAGIC\("([^"]*)", "([^"]*)"\)`)

// JupyterLab shows `%matplotlib inline` to a language server as a call. This
// turns it back.
func magic(l string) string {
	if strings.HasPrefix(l, "# ") && strings.Contains(l, "_CELL_MAGIC") {
		if m := cellMagic.FindStringSubmatch(l); m != nil {
			return strings.TrimSpace("%%" + m[1] + " " + m[2])
		}
		if strings.TrimSpace(l) == "# END_CELL_MAGIC" {
			return ""
		}
	}
	if !strings.Contains(l, "get_ipython()") {
		return l
	}
	m := ipython.FindStringSubmatch(l)
	if m == nil {
		return l
	}
	plain := strings.NewReplacer(`\"`, `"`, `\\`, `\`)
	if m[1] == "run_line_magic" {
		return strings.TrimSpace("%" + plain.Replace(m[2]) + " " + plain.Replace(m[3]))
	}
	return "!" + plain.Replace(m[2])
}

// ShowLine gives the line of the buffer (from 0) for a line of the text.
func (t *Text) ShowLine(i int) int {
	if t.Show == nil {
		return i
	}
	if len(t.Show) == 0 {
		return 0
	}
	return t.Show[min(max(i, 0), len(t.Show)-1)]
}

// CellAt gives the number of the cell (from 1) that has a line, or 0.
func (t *Text) CellAt(i int) int {
	for k, c := range t.Cells {
		if i >= c.From && i < c.To {
			return k + 1
		}
	}
	return 0
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// normal drops whitespace that doesn't separate two words, and keeps strings as
// they are: `sep = ", "` equals `sep=", "` but not `sep=","`.
func normal(s string) string {
	s = strings.TrimSpace(s)
	if strings.IndexByte(s, ' ') < 0 && strings.IndexByte(s, '\t') < 0 {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case ' ', '\t':
			j := i
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			if j < len(s) && len(b) > 0 && isWord(b[len(b)-1]) && isWord(s[j]) {
				b = append(b, ' ')
			}
			i = j - 1
		case '"', '\'', '`':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) { // no closing quote: an apostrophe, or a string that goes on
				b = append(b, c)
				continue
			}
			b = append(b, s[i:j+1]...)
			i = j
		default:
			b = append(b, c)
		}
	}
	return string(b)
}

// Indentation carries meaning in these.
func byIndent(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".py", ".pyi", ".pyx", ".ipynb", ".yaml", ".yml", ".smk":
		return true
	}
	return false
}

func indent(s string) int {
	w := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			w++
		case '\t':
			w = (w/8 + 1) * 8
		default:
			return w
		}
	}
	return w
}

// depths gives how deep each line is nested, whatever width of indentation is
// used. Lines inside brackets or a long string have the depth of the line that
// opened them.
func depths(lines []string) []int {
	res := make([]int, len(lines))
	var stack []int
	d, open := 0, 0
	long := "" // the quotes of the long string we are in
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if open == 0 && long == "" && t != "" {
			w := indent(l)
			switch {
			case len(stack) == 0:
				stack = append(stack, w)
			case w > stack[len(stack)-1]:
				stack = append(stack, w)
				d++
			default:
				for len(stack) > 0 && w < stack[len(stack)-1] {
					stack = stack[:len(stack)-1]
					d--
				}
				if len(stack) == 0 || w > stack[len(stack)-1] {
					stack = append(stack, w)
					if len(stack) > 1 {
						d++
					}
				}
			}
		}
		res[i] = d
		for k := 0; k < len(l); k++ {
			if long != "" {
				if strings.HasPrefix(l[k:], long) {
					k += 2
					long = ""
				}
				continue
			}
			switch c := l[k]; c {
			case '#':
				k = len(l)
			case '(', '[', '{':
				open++
			case ')', ']', '}':
				open = max(open-1, 0)
			case '"', '\'':
				if q := strings.Repeat(string(c), 3); strings.HasPrefix(l[k:], q) {
					long = q
					k += 2
					continue
				}
				for k++; k < len(l) && l[k] != c; k++ {
					if l[k] == '\\' {
						k++
					}
				}
			}
		}
	}
	return res
}
