package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The example builds, and has a different decision on each branch.
func TestExample(t *testing.T) {
	r := newRepo(t)
	os.Setenv("NEEDL", binary)
	defer os.Unsetenv("NEEDL")
	script, _ := filepath.Abs("../examples/build.sh")
	if out, code := r.run("sh", script, "study"); code != 0 {
		t.Fatalf("exit code %d:\n%s", code, out)
	}
	x := &repo{t: t, dir: filepath.Join(r.dir, "study"), ids: map[string]string{}}
	if n := len(x.notes()); n != 9 {
		t.Errorf("%d notes on main, want 9", n)
	}
	x.needs("nothing is stale on main")
	if out := x.needl("show", "evaluate.py", "--json"); !strings.Contains(out, `"choice": "mean absolute error"`) {
		t.Errorf("on main evaluate.py has\n%s", out)
	}
	x.git("checkout", "-q", "median-error")
	x.needs("nor on the branch")
	if out := x.needl("show", "evaluate.py", "--json"); !strings.Contains(out, `"choice": "median error"`) {
		t.Errorf("on the branch evaluate.py has\n%s", out)
	}
	x.replace("data.py", "median(known)", "mean(known)")
	x.needs("a change", "Missing ages get the median: changed")
}
