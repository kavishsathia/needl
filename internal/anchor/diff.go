package anchor

import "strings"

// Diff writes the lines that differ, with one line around each change.
func Diff(old, now []string) string {
	same := func(i, j int) bool { return old[i] == now[j] }
	lcs := make([][]int, len(old)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(now)+1)
	}
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(now) - 1; j >= 0; j-- {
			if same(i, j) {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(old) || j < len(now) {
		switch {
		case i < len(old) && j < len(now) && same(i, j):
			out = append(out, "  "+old[i])
			i++
			j++
		case i < len(old) && (j == len(now) || lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, "- "+old[i])
			i++
		default:
			out = append(out, "+ "+now[j])
			j++
		}
	}
	var b strings.Builder
	skipped := false
	for k, l := range out {
		near := false
		for d := max(k-1, 0); d <= min(k+1, len(out)-1); d++ {
			near = near || out[d][0] != ' '
		}
		if !near {
			skipped = true
			continue
		}
		if skipped && b.Len() > 0 {
			b.WriteString("  ...\n")
		}
		skipped = false
		b.WriteString(strings.TrimRight(l, " ") + "\n")
	}
	return b.String()
}
