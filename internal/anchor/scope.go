package anchor

import (
	"path"
	"regexp"
	"strings"
)

// Finding the function around a line without a parser: go up to lines that are
// indented less until one looks like the start of a function or class. That is
// enough to say what "nearby" means, and it works the same in every language.

var (
	keyword = regexp.MustCompile(`^\s*(?:(?:export|default|pub(?:\([^)]*\))?|static|async|unsafe|public|private|protected|final|abstract|override|inline|virtual|const|extern)\s+)*(def|class|func|function|fn|struct|impl|interface|trait|enum|module|macro|theorem|lemma|sub|proc)\b(?:\s*\([^)]*\))?\s*([\w.:]*)`)
	assign  = regexp.MustCompile(`^\s*(?:(?:export|const|let|var)\s+)*([\w.]+)\s*(?:<-|=)\s*(?:async\s+)?(?:function\b|\([^)]*\)\s*=>|\w+\s*=>)`)
	cLike   = regexp.MustCompile(`^\s*[\w<>:,*&\s\[\]~]*?\b([\w:~]+)\s*\([^;]*$`)
	control = regexp.MustCompile(`^\s*(?:\}\s*)?(?:if|for|while|switch|return|else|do|catch|case|using|new|throw|delete)\b`)
)

func header(p, line string) (string, bool) {
	if m := keyword.FindStringSubmatch(line); m != nil {
		if m[2] == "" && m[1] != "impl" && m[1] != "function" {
			return "", false
		}
		return strings.TrimSpace(m[1] + " " + strings.TrimRight(m[2], ".:")), true
	}
	if m := assign.FindStringSubmatch(line); m != nil {
		return "function " + m[1], true
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".c", ".cc", ".cpp", ".cxx", ".h", ".hpp", ".cu", ".java", ".cs", ".m", ".mm", ".metal", ".cl":
		if m := cLike.FindStringSubmatch(line); m != nil && !control.MatchString(line) {
			return "function " + m[1], true
		}
	}
	return "", false
}

func closes(line string) bool {
	t := strings.TrimSpace(line)
	return t != "" && strings.ContainsRune(")]}{", rune(t[0]))
}

func isEnd(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "}") || t == "end" || strings.HasPrefix(t, "end ") || strings.HasPrefix(t, "end;")
}

// span is a stretch of lines; to is after the last one.
type span struct{ from, to int }

// scopeOf finds the innermost function or class that has all of from..to.
func (t *Text) scopeOf(from, to int) (string, span, bool) {
	lo := 0
	hi := len(t.Lines)
	if c := t.CellAt(from); c > 0 {
		lo, hi = t.Cells[c-1].From, t.Cells[c-1].To
	}
	for from < to-1 && t.norm[from] == "" {
		from++
	}
	if from >= hi {
		return "", span{}, false
	}
	cur := indent(t.Lines[from])
	for i := from; i >= lo; i-- {
		l := t.Lines[i]
		w := indent(l)
		if i < from && (t.norm[i] == "" || closes(l) || w >= cur) {
			continue
		}
		cur = w
		if name, ok := header(t.Path, l); ok {
			s := span{i, t.endOf(i, hi)}
			for s.from > lo && indent(t.Lines[s.from-1]) == w && strings.HasPrefix(strings.TrimSpace(t.Lines[s.from-1]), "@") {
				s.from--
			}
			if s.to >= to {
				return name, s, true
			}
		}
		if w == 0 {
			break
		}
	}
	return "", span{}, false
}

func (t *Text) endOf(h, hi int) int {
	w := indent(t.Lines[h])
	end := h + 1
	for j := h + 1; j < hi; j++ {
		if t.norm[j] == "" {
			continue
		}
		if indent(t.Lines[j]) <= w {
			if isEnd(t.Lines[j]) {
				return j + 1
			}
			if !closes(t.Lines[j]) {
				break
			}
		}
		end = j + 1
	}
	return end
}
