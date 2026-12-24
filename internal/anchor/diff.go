package anchor

import "strings"

// common gives the length of the longest common part of old[i:] and now[j:].
func common(old, now []string) [][]int {
	lcs := make([][]int, len(old)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(now)+1)
	}
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(now) - 1; j >= 0; j-- {
			if old[i] == now[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	return lcs
}

// edited gives the lines of now that aren't in old. If lines are only missing it
// gives the line after them.
func edited(old, now []string) []int {
	lcs := common(old, now)
	var res []int
	gap := 0
	for i, j := 0, 0; i < len(old) || j < len(now); {
		switch {
		case i < len(old) && j < len(now) && old[i] == now[j]:
			i++
			j++
		case i < len(old) && (j == len(now) || lcs[i+1][j] >= lcs[i][j+1]):
			if old[i] != "" {
				gap = min(j, len(now)-1)
			}
			i++
		default:
			if now[j] != "" {
				res = append(res, j)
			}
			j++
		}
	}
	if len(res) == 0 {
		res = append(res, gap)
	}
	return res
}

// Diff writes the lines that differ, with one line around each change.
func Diff(old, now []string) string {
	lcs := common(old, now)
	var out []string
	i, j := 0, 0
	for i < len(old) || j < len(now) {
		switch {
		case i < len(old) && j < len(now) && old[i] == now[j]:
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
