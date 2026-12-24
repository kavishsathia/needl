package test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const load = `import pandas as pd

SEED = 7


def load(path):
    df = pd.read_csv(path)
    ages = df["age"]
    df["age"] = ages.fillna(ages.median())
    return df


def split(df):
    test = df.sample(frac=0.2, random_state=SEED)
    train = df.drop(test.index)
    return train, test
`

const model = `from sklearn.linear_model import Ridge


def fit(train):
    x = train.drop(columns=["y"])
    m = Ridge(alpha=1.0)
    m.fit(x, train["y"])
    return m


def score(m, test):
    x = test.drop(columns=["y"])
    return m.score(x, test["y"])
`

// start is a repository with two files and one note in its first commit.
func start(t *testing.T) *repo {
	r := newRepo(t)
	r.write("load.py", load)
	r.write("model.py", model)
	r.add("A", "load.py", "fillna")
	r.commit("one")
	r.open("load.py", "model.py")
	return r
}

func TestBranches(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.sees("main", "A")

	r.git("checkout", "-q", "-b", "one")
	r.add("B", "load.py", "df.sample")
	r.sees("a draft on one", "A", "B")
	r.git("checkout", "-q", "main")
	r.sees("the draft stays on one", "A")
	r.git("checkout", "-q", "one")
	r.replace("load.py", "frac=0.2", "frac=0.3")
	r.commit("on one")
	r.needs("the commit doesn't clear it", "B: changed")
	r.needl("confirm", r.ids["B"])
	r.commit("confirmed")
	r.needs("confirmed")

	r.git("checkout", "-q", "-b", "two", "main")
	r.sees("two has nothing of one", "A")
	r.add("C", "model.py", "Ridge(alpha")
	r.commit("on two")
	r.sees("two", "A", "C")

	r.git("checkout", "-q", "-b", "deep", "one")
	r.add("D", "model.py", "m.score")
	r.commit("on deep")
	r.sees("a branch of a branch", "A", "B", "D")
	r.git("checkout", "-q", "one")
	r.sees("one again", "A", "B")
	r.git("checkout", "-q", "two")
	r.sees("two again", "A", "C")

	// A change to a note stays on its branch, like a new note.
	r.needl("rewrite", r.ids["A"], "--title", "A on two")
	r.sees("rewritten on two", "A on two", "C")
	r.commit("rewritten")
	r.git("checkout", "-q", "main")
	r.sees("not rewritten on main", "A")

	r.git("merge", "-q", "--no-edit", "deep")
	r.sees("main has deep and one", "A", "B", "D")
	r.git("merge", "-q", "--no-edit", "two")
	r.sees("main has all", "A on two", "B", "C", "D")
	r.needs("nothing is open after the merges")
	r.git("branch", "-D", "one", "two", "deep")
	r.sees("merged branches can go", "A on two", "B", "C", "D")
}

func TestDraftAndFastForward(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	r.replace("model.py", "alpha=1.0", "alpha=2.0")
	r.commit("feature")
	r.git("checkout", "-q", "main")
	r.add("main's idea", "", "")
	r.add("B", "load.py", "df.sample")
	r.git("merge", "-q", "--ff-only", "feature")
	r.sees("main went forward", "A", "*main's idea", "B")
	r.git("checkout", "-q", "feature")
	r.sees("a fast-forward doesn't give main's drafts to feature", "A")
	r.git("checkout", "-q", "main")
	r.commit("main")
	r.sees("committed on main", "A", "*main's idea", "B")
	r.git("checkout", "-q", "feature")
	r.sees("feature still has only its own", "A")
}

func TestUncommittedCodeTakesItsNotesAlong(t *testing.T) {
	t.Parallel()
	r := start(t)
	idea := r.add("small data", "", "")
	alone := r.add("unrelated idea", "", "")
	_ = alone
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0", "--rests-on", idea)
	r.add("on old code", "load.py", "df.sample")
	r.sees("drafts on main", "A", "B", "*small data", "*unrelated idea", "on old code")

	r.git("checkout", "-q", "-b", "feature")
	r.sees("B's code came along", "A", "B", "*small data")
	r.git("checkout", "-q", "main")
	r.sees("and back", "A", "B", "*small data", "*unrelated idea", "on old code")
	r.git("checkout", "-q", "feature")
	r.commit("B's code")
	r.sees("committed on feature", "A", "B", "*small data")
	r.needs("nothing open on feature")
	r.git("checkout", "-q", "main")
	r.sees("main keeps what isn't about B's code", "A", "*unrelated idea", "on old code")
	r.commit("main")
	r.git("checkout", "-q", "feature")
	r.sees("feature after a commit on main", "A", "B", "*small data")
}

func TestStash(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0")
	r.replace("load.py", "median()", "mean()")
	r.needs("A's code changed", "A: changed")
	r.needl("confirm", r.ids["A"])
	r.needs("confirmed")
	r.git("stash", "-q")
	r.sees("stashed", "A")
	r.needs("A is as it was before")
	out := r.needl("list")
	if !strings.Contains(out, "2 drafts wait with stashed code") {
		t.Errorf("list doesn't mention the stash:\n%s", out)
	}
	r.replace("load.py", "SEED = 7", "SEED = 8")
	r.commit("something else")
	r.sees("still stashed after a commit", "A")
	r.git("stash", "pop", "-q")
	r.sees("popped", "A", "B")
	r.needs("popped, all confirmed")
	r.git("stash", "-q")
	r.git("checkout", "-q", "-b", "other")
	r.git("stash", "pop", "-q")
	r.sees("popped on another branch", "A", "B")
	r.commit("the stashed code")
	r.sees("committed there", "A", "B")
	r.git("checkout", "-q", "main")
	r.sees("main without it", "A")
	r.needs("main without it")

	// A new file that was stashed.
	r.write("plot.py", "def plot(x):\n    return hist(x, bins=40)\n")
	r.add("C", "plot.py", "bins=40")
	r.git("stash", "-q", "-u")
	r.sees("a new file is stashed", "A")
	r.git("stash", "apply", "-q")
	r.editor.openFile("plot.py")
	r.sees("applied, and the stash is still there", "A", "C")
	r.replace("plot.py", "bins=40", "bins=50")
	r.needs("edited after that", "C: changed")
}

func TestPartialCommit(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0")
	r.replace("load.py", "SEED = 7", "SEED = 8")
	r.add("C", "load.py", "SEED = 8")
	r.git("add", "load.py")
	r.git("commit", "-q", "-m", "only load.py")
	first := r.git("rev-parse", "HEAD")
	r.sees("half committed", "A", "B", "C")
	r.commit("the rest")
	r.sees("all committed", "A", "B", "C")
	r.git("checkout", "-q", first)
	r.sees("B belongs to the second commit", "A", "C")
}

func TestAmend(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0")
	r.add("idea", "", "")
	r.commit("two")
	r.sees("committed", "A", "B", "*idea")
	r.git("commit", "-q", "--amend", "-m", "another message")
	r.sees("a new message", "A", "B", "*idea")
	r.replace("model.py", "alpha=3.0", "alpha=4.0")
	r.git("commit", "-q", "-a", "--amend", "--no-edit")
	r.sees("a new change", "A", "B", "*idea")
	r.needs("which B has to follow", "B: changed")
	r.needl("confirm", r.ids["B"])
	r.git("commit", "-q", "--allow-empty", "--amend", "-m", "three")
	r.git("commit", "-q", "--allow-empty", "--amend", "-m", "four")
	r.sees("twice without needl in between", "A", "B", "*idea")
	r.needs("and the draft confirmation found its commit")
}

func TestRebase(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0")
	r.commit("b")
	r.replace("load.py", "frac=0.2", "frac=0.3")
	r.add("C", "load.py", "frac=0.3")
	r.add("idea", "", "")
	r.commit("c")
	r.git("checkout", "-q", "main")
	r.replace("load.py", "SEED = 7", "SEED = 8")
	r.add("M", "load.py", "SEED = 8")
	r.commit("m")
	r.git("checkout", "-q", "feature")
	r.sees("before", "A", "B", "C", "*idea")
	r.git("rebase", "-q", "main")
	r.sees("rebased", "A", "B", "C", "*idea", "M")
	r.git("checkout", "-q", "main")
	r.sees("main is untouched", "A", "M")

	// With a conflict, so that the commit isn't the same change any more.
	r.git("checkout", "-q", "main")
	r.replace("model.py", "alpha=1.0", "alpha=9.0")
	r.commit("conflict")
	r.git("checkout", "-q", "feature")
	if _, code := r.run("git", "rebase", "main"); code == 0 {
		t.Fatal("no conflict")
	}
	r.write("model.py", strings.Replace(model, "alpha=1.0", "alpha=5.0", 1))
	r.git("add", "-A")
	r.git("rebase", "--continue")
	r.sees("rebased with a conflict", "A", "B", "C", "*idea", "M")
	r.needs("whose code B has to follow", "B: changed")

	// Two commits into one, by git's own fixup.
	r.replace("model.py", "alpha=5.0", "alpha=6.0")
	r.needl("rewrite", r.ids["B"], "--title", "B6")
	r.git("commit", "-q", "-a", "-m", "fixup! b")
	r.sees("a fixup to come", "A", "B6", "C", "*idea", "M")
	r.git("rebase", "-q", "-i", "--autosquash", "main")
	if n := r.git("rev-list", "--count", "main..HEAD"); n != "2" {
		t.Fatalf("%s commits", n)
	}
	out := r.needl("list")
	if strings.Contains(out, "B6") {
		r.sees("fixed up", "A", "B6", "C", "*idea", "M")
	} else {
		if !strings.Contains(out, "needl bring") {
			t.Errorf("the fixup lost a note silently:\n%s", out)
		}
	}
}

func TestDraftDuringRebase(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.commit("b")
	r.git("checkout", "-q", "main")
	r.replace("model.py", "alpha=1.0", "alpha=9.0")
	r.commit("m")
	r.git("checkout", "-q", "feature")
	r.run("git", "rebase", "main")
	r.write("model.py", strings.Replace(model, "alpha=1.0", "alpha=5.0", 1))
	r.add("why five", "model.py", "alpha=5.0")
	r.git("add", "-A")
	r.git("rebase", "--continue")
	r.sees("a note written while git was rebasing", "A", "why five")
	r.git("checkout", "-q", "main")
	r.sees("main", "A")
}

func TestCherryPick(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	idea := r.add("small data", "", "")
	r.commit("an idea")
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0", "--rests-on", idea)
	b := r.commit("b")
	r.replace("load.py", "frac=0.2", "frac=0.3")
	r.add("C", "load.py", "frac=0.3")
	c := r.commit("c")
	r.git("checkout", "-q", "main")
	r.git("cherry-pick", b)
	r.sees("B came with its commit, its idea didn't", "A", "B")
	r.needs("which the backlog says", "B: rests")
	r.needl("bring", idea)
	r.sees("brought", "A", "B", "*small data")
	r.needs("brought")

	r.replace("load.py", "frac=0.2", "frac=0.25")
	r.commit("conflict")
	r.run("git", "cherry-pick", c)
	r.write("load.py", strings.Replace(load, "frac=0.2,", "frac=0.3,", 1))
	r.replace("load.py", "SEED = 7", "SEED = 11")
	r.git("add", "-A")
	r.git("cherry-pick", "--continue")
	r.sees("the pick had a conflict", "A", "B", "*small data")
	r.needs("so needl asks", "C: left behind on feature")
	r.needl("bring", "feature")
	r.sees("brought", "A", "B", "C", "*small data")
	r.needs("brought")
}

func TestLeave(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0")
	r.commit("b")
	r.git("checkout", "-q", "main")
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.replace("model.py", "Ridge\n", "Ridge  # linear\n")
	r.replace("model.py", `["y"])`+"\n    return m\n", `["y"])  # fit`+"\n    return m\n")
	r.commit("the same line by hand")
	if got := r.backlog(); len(got) == 1 {
		r.needl("leave", "feature")
		r.needs("left there")
	}
	r.sees("main", "A")
}

func TestSquash(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	idea := r.add("small data", "", "")
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0", "--rests-on", idea)
	r.commit("b")
	r.replace("model.py", "alpha=3.0", "alpha=4.0")
	r.needl("rewrite", r.ids["B"], "--title", "B4")
	r.replace("load.py", "frac=0.2", "frac=0.3")
	r.commit("c")
	r.write("notes.txt", "nothing about code\n")
	r.commit("the last commit has no note")
	r.git("checkout", "-q", "main")
	r.replace("load.py", "SEED = 7", "SEED = 8")
	r.commit("main went on")
	r.sees("before", "A")
	r.git("merge", "-q", "--squash", "feature")
	r.git("commit", "-q", "-m", "Everything about alpha (#12)")
	r.git("branch", "-D", "feature")
	r.replace("model.py", "x, test", "x , test")
	r.commit("and further")
	r.sees("squashed, and the branch is gone", "A", "B4", "*small data")
	r.needs("squashed")
	r.git("checkout", "-q", "-b", "later", "HEAD~2")
	r.sees("before the squash there is nothing of it", "A")
}

func TestSquashWithConflict(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	idea := r.add("small data", "", "")
	r.replace("model.py", "alpha=1.0", "alpha=3.0")
	r.add("B", "model.py", "alpha=3.0", "--rests-on", idea)
	r.replace("load.py", "SEED = 7", "SEED = 70")
	r.add("S", "load.py", "SEED = 70")
	r.commit("b")
	r.git("checkout", "-q", "main")
	r.replace("load.py", "SEED = 7", "SEED = 8")
	r.commit("m")
	r.run("git", "merge", "--squash", "feature")
	r.write("load.py", strings.Replace(load, "SEED = 7", "SEED = 9", 1))
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "squashed by hand")
	r.sees("not certain", "A")
	r.needs("so it asks", "B: left behind on feature")
	out := r.needl("bring", "feature")
	if !strings.Contains(out, "small data") {
		t.Errorf("bring left the idea there:\n%s", out)
	}
	r.sees("brought", "A", "B", "*small data", "S")
	r.needs("S has other code now", "S: changed")
	r.git("checkout", "-q", "-b", "x", "main~1")
	r.sees("before the squash", "A")
}

func TestRevertAndReset(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.replace("model.py", "return m.score(x, test[\"y\"])", "return m.score(x, test[\"y\"], robust=True)")
	r.add("B", "model.py", "robust=True")
	r.commit("b")
	r.write("extra.py", "def bootstrap(x):\n    return [sample(x) for _ in range(1000)]\n")
	r.add("X", "extra.py", "range(1000)")
	r.commit("x")
	r.editor.openFile("extra.py")
	r.git("revert", "--no-edit", "HEAD")
	r.needs("reverted, and the editor has no file for X", "X: gone")
	delete(r.editor.docs, "extra.py")
	r.git("reset", "-q", "--hard", "HEAD~2")
	r.sees("reset to b", "A", "B")
	r.git("reset", "-q", "--hard", "HEAD~1")
	r.sees("b is gone with its note", "A")
	out := r.needl("list", "--elsewhere")
	if !strings.Contains(out, r.ids["B"]) || !strings.Contains(out, "on no branch") {
		t.Errorf("elsewhere doesn't have B:\n%s", out)
	}
	r.git("reset", "-q", "--hard", "HEAD@{1}")
	r.sees("and back", "A", "B")

	// The same code in a new commit.
	r.git("reset", "-q", "--soft", "HEAD~1")
	r.git("commit", "-q", "-m", "b again")
	r.sees("reset --soft and committed again", "A", "B")
	r.needs("nothing open")
}

// needsOnly is needs without the editor.
func (r *repo) needsOnly(step string, want ...string) {
	r.t.Helper()
	e := r.editor
	r.editor = nil
	r.needs(step, want...)
	r.editor = e
}

func TestBothSidesRewrote(t *testing.T) {
	t.Parallel()
	r := start(t)
	dec := r.decide("How to fill?", "load.py", "fillna")
	r.commit("decided")
	r.git("checkout", "-q", "-b", "feature")
	r.needl("rewrite", r.ids["A"], "--title", "A1", "--why", "Feature branch says that the reviewers wanted medians for every skewed column.")
	r.commit("a1")
	r.git("checkout", "-q", "main")
	r.needl("rewrite", r.ids["A"], "--title", "A2", "--why", "Main branch says that the hospital asked for medians in their own guideline.")
	r.commit("a2")
	r.git("merge", "-q", "--no-edit", "feature")
	r.needs("two versions", "A2: conflict")
	out := r.needl("show", r.ids["A"])
	if !strings.Contains(out, "reviewers wanted") || !strings.Contains(out, "hospital asked") {
		t.Errorf("not both versions:\n%s", out)
	}
	if h := r.editor.hover("load.py", r.editor.lineOf("load.py", "fillna")); !strings.Contains(h, "reviewers wanted") || !strings.Contains(h, "hospital asked") {
		t.Errorf("the hover hasn't both versions:\n%s", h)
	}
	r.refuses("differently", "confirm", r.ids["A"])
	r.needl("rewrite", r.ids["A"], "--take", "1")
	r.needs("one was taken")
	r.commit("resolved")
	r.sees("resolved", "A1", "How to fill?")

	// The same with picks, and with a note that one side retired.
	r.git("checkout", "-q", "feature")
	r.git("merge", "-q", "--ff-only", "main")
	r.needl("pick", dec, "mean")
	r.needl("retire", r.ids["A"], "--because", "the column was dropped")
	r.commit("f")
	r.git("checkout", "-q", "main")
	r.needl("pick", dec, "drop")
	r.needl("rewrite", r.ids["A"], "--title", "A3")
	r.commit("m")
	r.git("merge", "-q", "--no-edit", "feature")
	r.needs("both conflicts", "A3: conflict", "How to fill?: conflict")
	r.needl("pick", dec, "drop")
	r.needl("retire", r.ids["A"], "--because", "the column was dropped after all")
	r.needs("the pick is still to be done", "How to fill?: picked")
}

func TestSameRewriteOnBothSides(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	r.replace("load.py", "median()", "mean()")
	r.needl("confirm", r.ids["A"])
	r.commit("f")
	r.git("checkout", "-q", "main")
	r.replace("model.py", "alpha=1.0", "alpha=2.0")
	r.commit("m")
	r.git("merge", "-q", "--no-edit", "feature")
	r.needs("confirmed on the side that changed it")
}

func TestWorktreesAndDetached(t *testing.T) {
	t.Parallel()
	r := start(t)
	other := filepath.Join(t.TempDir(), "wt")
	r.git("worktree", "add", "-q", "-b", "feature", other)
	w := &repo{t: t, dir: other, ids: r.ids}
	w.open("load.py", "model.py")
	w.add("W", "load.py", "df.sample")
	w.sees("in the worktree", "A", "W")
	r.sees("not in the main one", "A")
	w.replace("model.py", "alpha=1.0", "alpha=2.0")
	w.add("fresh", "model.py", "alpha=2.0")
	r.replace("model.py", "alpha=1.0", "alpha=2.0")
	r.sees("the same edit here doesn't bring a note from a branch that is in use", "A")
	r.git("checkout", "-q", "model.py")
	w.commit("w")
	w.sees("committed there", "A", "W", "fresh")
	r.sees("still not here", "A")

	// Detached.
	r.git("checkout", "-q", "--detach")
	r.add("loose", "load.py", "df.drop")
	r.sees("a draft on a detached HEAD", "A", "loose")
	w.sees("isn't in the other worktree", "A", "W", "fresh")
	r.git("checkout", "-q", "main")
	r.sees("nor on main", "A")
	r.git("checkout", "-q", "--detach", "main")
	r.sees("but is there again", "A", "loose")
	r.git("switch", "-q", "-c", "kept")
	r.sees("a branch from here keeps it", "A", "loose")
	r.commit("kept")
	r.git("checkout", "-q", "main")
	r.sees("main is as it was", "A")

	r.git("checkout", "-q", "--detach")
	r.add("loose too", "load.py", "train = ")
	r.commit("on no branch")
	r.sees("committed on a detached HEAD", "A", "loose too")
	r.git("checkout", "-q", "main")
	r.sees("main again", "A")
}

func TestRenamedAndDeletedBranch(t *testing.T) {
	t.Parallel()
	r := start(t)
	r.git("checkout", "-q", "-b", "feature")
	r.add("B", "load.py", "df.sample")
	r.git("branch", "-m", "better")
	r.sees("renamed", "A", "B")
	r.git("checkout", "-q", "main")
	r.sees("main", "A")
	r.git("branch", "-D", "better")
	out := r.needl("list", "--elsewhere")
	if !strings.Contains(out, "draft on better") {
		t.Errorf("the draft of a deleted branch vanished:\n%s", out)
	}
	r.needl("bring", r.ids["B"])
	r.sees("brought", "A", "B")
}

func TestLinkBringsADraftIdeaAlong(t *testing.T) {
	t.Parallel()
	r := start(t)
	idea := r.add("an idea from main", "", "")
	r.git("checkout", "-q", "-b", "feature")
	r.sees("a new branch at the same commit", "A")
	r.add("B", "load.py", "df.sample", "--rests-on", idea)
	r.sees("asked for by name", "A", "B", "*an idea from main")
	r.needs("nothing open")
}

func TestBeforeTheFirstCommit(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write("load.py", load)
	r.add("idea", "", "")
	r.add("A", "load.py", "fillna")
	r.open("load.py")
	r.sees("no commit yet", "A", "*idea")
	r.commit("one")
	r.sees("first commit", "A", "*idea")
	r.git("checkout", "-q", "-b", "x")
	r.sees("on a branch of it", "A", "*idea")
}

func TestSync(t *testing.T) {
	t.Parallel()
	r := start(t)
	hub := filepath.Join(t.TempDir(), "hub.git")
	r.git("init", "-q", "--bare", hub)
	r.git("remote", "add", "origin", hub)
	r.git("push", "-q", "-u", "origin", "main")
	r.needl("sync")

	o := &repo{t: t, dir: filepath.Join(t.TempDir(), "clone"), ids: r.ids}
	r.git("clone", "-q", hub, o.dir)
	o.sees("a clone has no notes yet")
	o.needl("sync")
	o.open("load.py", "model.py")
	o.sees("synced", "A")

	// Both write, also on the same commit.
	r.add("R", "load.py", "df.sample")
	r.commit("r")
	o.add("O", "model.py", "m.score")
	o.commit("o")
	r.git("push", "-q")
	r.needl("sync")
	o.git("pull", "-q", "--no-rebase", "--no-edit")
	o.git("push", "-q")
	out := o.needl("sync")
	if !strings.Contains(out, "1 new from origin, 1 sent") {
		t.Errorf("sync says %q", out)
	}
	o.sees("the clone has both", "A", "R", "O")
	r.git("pull", "-q")
	r.needl("sync")
	r.sees("so does the first", "A", "R", "O")
	if out := r.needl("sync"); !strings.Contains(out, "already in step") {
		t.Errorf("sync says %q", out)
	}

	// Events on the very same commit from both sides.
	r.needl("rewrite", r.ids["A"], "--title", "A by r")
	o.needl("rewrite", r.ids["A"], "--title", "A by o")
	r.commit("r2")
	r.git("push", "-q")
	r.needl("sync")
	o.commit("o2")
	o.git("pull", "-q", "--no-rebase", "--no-edit")
	o.git("push", "-q")
	o.needl("sync")
	o.needs("rewritten in both clones", "A by o: conflict")
	r.git("pull", "-q")
	r.needl("sync")
	r.needs("in both", "A by o: conflict")

	// Drafts stay.
	r.add("draft", "load.py", "df.drop")
	if out := r.needl("sync"); !strings.Contains(out, "1 draft stays here") {
		t.Errorf("sync says %q", out)
	}
	r.refuses("no remote", "sync", "nowhere")

	// A shallow clone says what it can't see.
	s := &repo{t: t, dir: filepath.Join(t.TempDir(), "shallow"), ids: r.ids}
	r.git("clone", "-q", "--depth", "1", "file://"+hub, s.dir)
	s.needl("sync")
	if out := s.needl("list"); !strings.Contains(out, "shallow clone") {
		t.Errorf("a shallow clone says nothing:\n%s", out)
	}
	s.git("fetch", "-q", "--unshallow")
	s.sees("all of it", "A by o", "R", "O")
}

// git clone doesn't bring notes. needl says so until a remote was asked.
func TestNotesMayBeOnARemote(t *testing.T) {
	t.Parallel()
	r := start(t)
	hub := filepath.Join(t.TempDir(), "hub.git")
	r.git("init", "-q", "--bare", hub)
	r.git("remote", "add", "origin", hub)
	r.git("push", "-q", "-u", "origin", "main")
	clone := func(name string) *repo {
		c := &repo{t: t, dir: filepath.Join(t.TempDir(), name), ids: map[string]string{}}
		r.git("clone", "-q", hub, c.dir)
		return c
	}
	reads := [][]string{{"list"}, {"list", "--elsewhere"}, {"backlog"}, {"story"}}
	hint := func(c *repo, step, want string) {
		t.Helper()
		for _, args := range reads {
			out, code := c.run(binary, args...)
			if n := strings.Count(out, "notes may be on"); code != 0 || n > 1 || (n == 1) != (want != "") || !strings.Contains(out, want) {
				t.Errorf("%s: needl %v has exit code %d and says\n%swant %q", step, args, code, out, want)
			}
		}
	}
	const origin = "notes may be on origin: needl sync\n"
	hint(r, "notes here, and never synced", "")

	// The remote has none.
	c := clone("none")
	hint(c, "a new clone", origin)
	if out, errs, _ := c.apart(binary, "list", "--json"); out != "[]\n" || errs != origin {
		t.Errorf("list --json says %q, and on stderr %q", out, errs)
	}
	e := c.open("load.py")
	c.sees("nothing in the editor", []string{}...)
	if ls := e.lenses("load.py"); len(ls) > 0 || len(e.squiggles()) > 0 || len(e.shown) > 0 || len(e.said) > 0 {
		t.Errorf("the editor nags: %v %v %v %q", ls, e.squiggles(), e.shown, e.said)
	}
	c.git("remote", "rename", "origin", "lab")
	hint(c, "another name", "notes may be on lab: needl sync lab\n")
	c.git("remote", "rename", "lab", "origin")
	if out := c.needl("sync"); !strings.Contains(out, "already in step") {
		t.Errorf("sync says %s", out)
	}
	hint(c, "asked, and there was nothing", "")
	other := filepath.Join(t.TempDir(), "other")
	c.git("worktree", "add", "-q", "-b", "other", other)
	hint(&repo{t: t, dir: other}, "asked from another worktree", "")
	c.git("remote", "set-url", "origin", hub+"/")
	hint(c, "the remote is somewhere else now", origin)

	// The remote has some.
	r.needl("sync")
	c = clone("some")
	hint(c, "a new clone", origin)
	c.git("remote", "set-url", "origin", hub+"-gone")
	if _, code := c.run(binary, "sync"); code != 2 {
		t.Errorf("sync with a remote that is gone has exit code %d", code)
	}
	hint(c, "a sync that failed", origin)
	c.git("remote", "set-url", "origin", hub)
	c.needl("sync")
	hint(c, "they are here", "")
	c.sees("they are here", "A")

	// No remote, nothing to say.
	n := newRepo(t)
	hint(n, "no remote", "")
}

func TestSyncAtTheSameTime(t *testing.T) {
	t.Parallel()
	r := start(t)
	hub := filepath.Join(t.TempDir(), "hub.git")
	r.git("init", "-q", "--bare", hub)
	r.git("remote", "add", "origin", hub)
	r.git("push", "-q", "-u", "origin", "main")
	r.needl("sync")
	var clones []*repo
	var wg sync.WaitGroup
	for i := range 4 {
		c := &repo{t: t, dir: filepath.Join(t.TempDir(), "clone"), ids: map[string]string{}}
		r.git("clone", "-q", hub, c.dir)
		c.git("checkout", "-q", "-b", fmt.Sprint("b", i))
		clones = append(clones, c)
	}
	for i, c := range clones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.add(fmt.Sprint("C", i), "load.py", "df.sample")
			c.commit(fmt.Sprint("c", i))
			c.git("push", "-q", "origin", "HEAD")
			c.needl("sync")
		}()
	}
	wg.Wait()
	r.needl("sync")
	r.git("fetch", "-q")
	for i := range clones {
		r.git("checkout", "-q", "--detach", fmt.Sprint("origin/b", i))
		r.sees("everything arrived", "A", fmt.Sprint("C", i))
	}
}

func TestManyWritersAtOnce(t *testing.T) {
	t.Parallel()
	r := start(t)
	var wg sync.WaitGroup
	want := []string{"A"}
	for i := range 12 {
		want = append(want, fmt.Sprintf("*W%d", i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.run(binary, "idea", "--title", fmt.Sprint("W", i), "--why", reason)
		}()
	}
	wg.Wait()
	r.sees("twelve agents at once", want...)
	r.commit("all")
	wg.Add(6)
	for range 6 {
		go func() {
			defer wg.Done()
			r.run(binary, "list")
		}()
	}
	wg.Wait()
	r.sees("settled by several at once", want...)
	if out := r.git("notes", "--ref", "needl", "show", "HEAD"); strings.Count(out, "\n")+1 != 12 {
		t.Errorf("the commit has %d events", strings.Count(out, "\n")+1)
	}
}

func TestSubfolderAndOddNames(t *testing.T) {
	t.Parallel()
	r := start(t)
	name := "sub dir/träin (1).py"
	r.write(name, "def go():\n    return run(steps=100)\n")
	sub := &repo{t: t, dir: filepath.Join(r.dir, "sub dir"), ids: map[string]string{}}
	sub.add("odd", "träin (1).py", "steps=100")
	r.commit("odd")
	r.editor.openFile(name)
	r.sees("a name with spaces", "A", "odd")
	if out := sub.needl("list", "träin (1).py"); !strings.Contains(out, "odd") || strings.Contains(out, " A") {
		t.Errorf("list of one file:\n%s", out)
	}
	if err := os.Rename(filepath.Join(r.dir, name), filepath.Join(r.dir, "sub dir", "b.py")); err != nil {
		t.Fatal(err)
	}
	r.needsOnly("renamed")
}
