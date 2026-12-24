package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// args are the words of a command line: names, and flags anywhere between them.
type args struct {
	words []string
	flags map[string][]string
}

func (a *args) has(f string) bool     { return len(a.flags[f]) > 0 }
func (a *args) all(f string) []string { return a.flags[f] }

func (a *args) get(f string) string {
	if v := a.flags[f]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

// parse reads the arguments of a command. Flags in values take a value; those in
// switches don't.
func parse(in []string, values, switches string) (*args, error) {
	a := &args{flags: map[string][]string{}}
	vs, ss := strings.Fields(values), strings.Fields(switches+" json")
	for i := 0; i < len(in); i++ {
		w := in[i]
		if w == "--" {
			a.words = append(a.words, in[i+1:]...)
			break
		}
		if !strings.HasPrefix(w, "--") {
			a.words = append(a.words, w)
			continue
		}
		name, val, set := strings.Cut(w[2:], "=")
		switch {
		case slices.Contains(ss, name):
			a.flags[name] = append(a.flags[name], "yes")
		case slices.Contains(vs, name):
			if !set {
				if i++; i >= len(in) {
					return nil, fmt.Errorf("--%s needs a value", name)
				}
				val = in[i]
			}
			if val == "-" {
				b, err := io.ReadAll(os.Stdin)
				if err != nil {
					return nil, err
				}
				val = string(b)
			}
			a.flags[name] = append(a.flags[name], strings.TrimSpace(val))
		default:
			known := "--" + strings.Join(append(vs, ss...), ", --")
			return nil, fmt.Errorf("there is no --%s here. This command has %s", name, known)
		}
	}
	return a, nil
}
