#!/usr/bin/env python3
"""Checks needl inside real editors, by the keys and clicks a person would use.

    pip install -r editors/test/requirements.txt ./editors/jupyterlab
    python editors/test/run.py [nvim] [vscode] [jupyter] [--only PART] [--failed FOLDER]

`needl` has to be on the PATH. What else each editor needs:

  nvim      Neovim 0.12 or newer on the PATH, or NVIM=/path/to/nvim. For pictures of it
            also `npm install` in editors/test
  vscode    editors/vscode/needl.vsix (npm install && npm run package there), `code` on
            the PATH or VSCODE=/path/to/code, and a display. VSCODE_PYTHON_EXTENSIONS is
            a folder with extensions in it, among them ms-python.python
  jupyter   `playwright install chromium`, or CHROMIUM=/path/to/chrome

The language's own server runs at the same time everywhere.
"""
import argparse
import importlib
import re
import shutil
import sys
import tempfile
import time
import traceback
from pathlib import Path

import study as s
from study import Study

ALL = [s.RANDOM, s.ALONE, s.FILL, s.FIRST, s.PLOT, s.SEED, s.WIDER, s.BINS]
MIDDLE = 'middle = visits["age"].median()'
FILLED = 'visits["age"] = visits["age"].fillna(middle)'
FIRST_LINE = 'first = visits.drop_duplicates("patient")'
RNG = "rng = np.random.default_rng(seed)"


class Checks:
    def __init__(self, editor, study):
        self.e, self.study = editor, study
        self.count = 0

    def ok(self, what, got, want=True):
        """Say what was checked; compare what the screen shows with what it should show."""
        self.count += 1
        if got != want:
            raise AssertionError(f"{what}\n  want {want!r}\n  got  {got!r}")
        print(f"    ok  {what}")

    def titles(self, what, *want):
        want = set(want)
        self.e.wait(lambda: self.e.titles(ALL) == want)
        self.ok(what, self.e.titles(ALL), want)

    def squiggles(self, what, *want):
        """The squiggles of needl; the other server's are put aside by their lines."""
        want = set(want)

        def now():
            return {(sev, text) for sev, text in self.e.squiggles() if sev in ("warning", "information")
                    and not text.startswith(("import", "from", "after.median"))}

        self.e.wait(lambda: now() == want)
        self.ok(what, now(), want)

    def backlog(self, what, *want):
        """The agent's list says the same as the editor."""
        text = self.study.backlog()
        self.ok(what, {t for t in ALL if re.search(rf"^\S+ +.*{re.escape(t)}|^#.*{re.escape(t)}", text, re.M)}, set(want))

    # 5: beside the language's own server

    def together(self):
        e = self.e
        e.open("score.py")
        self.titles("titles are above the lines", s.FIRST)
        shown = e.wait(lambda: (t := e.hover("visits = clean(load(path))", "clean")) and "Fill the gaps" in t and t, 40)
        self.ok("the Python server's hover works", "Fill the gaps" in (shown or ""))
        note = e.read(FIRST_LINE)
        self.ok("the note can be read", "counting all of them" in note.replace("\n", " "))
        e.definition("visits = clean(load(path))", "clean")
        self.ok("the Python server's definition works", e.at(), ("load.py", "def clean(visits):"))

    # 3: from one note to the next

    def flow(self):
        e = self.e
        e.open("load.py")
        self.titles("a decision has its title too", s.FILL)
        note = e.read(MIDDLE)
        for part in ("a few very old patients", "loses a fifth", s.RANDOM):
            self.ok(f"the note shows {part!r}", part in " ".join(note.split()))
        if e.name == "Neovim":
            e.follow(MIDDLE, f"Rests on: {s.RANDOM}")
        else:
            e.follow(MIDDLE, s.RANDOM)
        page = " ".join((e.wait(e.page) or "").split())
        self.ok("up to the idea: its page opens", "nothing to do with the patient" in page)
        self.ok("the page leads to all that rests on it", s.FILL in page and s.PLOT in page)
        e.follow_page(s.FILL)
        self.ok("down from the page to the code", e.at(), ("load.py", MIDDLE))
        if e.name != "Neovim":
            e.follow_page(s.PLOT)
            self.ok("and to a cell of a notebook", e.at()[0], "ages.ipynb")
            self.titles("which has its title", s.PLOT)
        else:
            e.back()
            e.follow_page(s.PLOT)
            self.ok("and to a cell of a notebook, which is JSON here", e.at()[0], "ages.ipynb")

    # 2: squiggles and the backlog

    def stale(self):
        e, study = self.e, self.study
        e.open("load.py")
        self.squiggles("nothing is stale")
        e.type_after(FILLED, "  # rounded")
        self.squiggles("while typing: the line changed", ("warning", FILLED + "  # rounded"))
        for _ in range(12):
            if e.titles(ALL) and not any(text.startswith(FILLED) for _, text in e.squiggles()):
                break
            e.undo()
            time.sleep(0.4)
        self.squiggles("undone: nothing is stale")
        e.new_line_above("return visits", 'visits["old"] = 1')
        time.sleep(1.5)
        self.squiggles("a line in the function above: still nothing")
        e.new_line_above(MIDDLE, "visits = visits.copy()")
        e.wait(lambda: any(sev == "information" for sev, _ in e.squiggles()))
        near = {sev for sev, text in e.squiggles() if "visits" in text or "middle" in text}
        self.ok("a line nearby changed: a weaker squiggle", "information" in near and "warning" not in near)
        e.save()
        self.backlog("on write the backlog has it", s.FILL)
        e.choose(MIDDLE, "Still holds")
        self.squiggles("still holds: the squiggle goes")
        self.backlog("and the backlog is empty")

        study.change("load.py", "import pandas as pd\n", "import pandas as pd\n\nNAMES = 3\nMORE = 4\n")
        e.git_changed()
        self.titles("lines inserted far above: the title moves along", s.FILL)
        self.squiggles("and nothing is stale")

        study.needl("rewrite", study.ids[s.RANDOM], "--why", "Only true for patients seen at the ward.")
        e.wait(lambda: any(sev == "warning" for sev, _ in e.squiggles()))
        self.ok("the idea was rewritten: the code that rests on it is stale", any(
            sev == "warning" and "middle" in text for sev, text in e.squiggles()))
        e.choose(MIDDLE, "Look at this again")
        text = study.backlog()
        self.ok("look at this again: the agent's backlog says so", s.FILL in text and "again" in text)
        study.needl("confirm", study.ids[s.FILL])
        self.squiggles("the agent confirmed it: the squiggle goes")
        study.git("checkout", "-q", "load.py")
        e.git_changed()

    # 4: decisions

    def decide(self):
        e, study = self.e, self.study
        study.git("switch", "-q", "-c", "other")
        study.git("switch", "-q", "main")
        e.open("load.py")
        e.git_changed()
        self.titles("on main", s.FILL)
        e.choose(MIDDLE, "Pick: mean")
        e.wait(lambda: any(sev == "warning" for sev, _ in e.squiggles()))
        self.ok("picked the mean: the code is squiggled", any(sev == "warning" and "middle" in t for sev, t in e.squiggles()))
        text = study.backlog()
        self.ok("the agent's backlog says that the mean was picked", s.FILL in text and "mean" in text)
        study.git("commit", "-q", "--allow-empty", "-m", "Pick the mean")
        study.git("switch", "-q", "other")
        self.squiggles("on the other branch nobody picked anything")
        self.ok("and its backlog is empty", s.FILL not in study.backlog())
        study.git("switch", "-q", "main")
        e.wait(lambda: any(sev == "warning" for sev, _ in e.squiggles()))
        study.change("load.py", '.median()', '.mean()')
        study.needl("rewrite", study.ids[s.FILL], "--because", "the ward asked for the mean")
        e.git_changed()
        self.squiggles("the agent changed the code and said why: all is well")
        study.commit("Fill with the mean")

    # 1: branches, with the editor open

    def branches(self):
        e, study = self.e, self.study
        e.open("score.py")
        self.titles("on main", s.FIRST)
        study.git("switch", "-q", "-c", "seeds")
        study.needl("add", "score.py", "--at", "default_rng", "--title", s.SEED,
                    "--why", "Two runs have to give the same interval, or nobody can check the paper.", note=s.SEED)
        self.titles("a new note that isn't committed yet", s.FIRST, s.SEED)
        study.git("switch", "-q", "main")
        self.titles("main doesn't show it", s.FIRST)
        study.git("switch", "-q", "seeds")
        study.git("commit", "-q", "--allow-empty", "-m", "Say why the seed is fixed")
        self.titles("committed on its branch", s.FIRST, s.SEED)
        study.git("switch", "-q", "-c", "paper")
        study.change("score.py", "ROUNDS = 1000", "ROUNDS = 10000")
        study.needl("add", "score.py", "--at", "ROUNDS = 10000", "--title", s.WIDER,
                    "--why", "The last digit of the interval still moved with 1000 rounds.", note=s.WIDER)
        study.commit("More rounds")
        e.git_changed()
        self.titles("a branch of the branch shows all three", s.FIRST, s.SEED, s.WIDER)
        study.git("switch", "-q", "main")
        e.git_changed()
        self.titles("main still has one", s.FIRST)
        study.git("switch", "-q", "seeds")
        e.git_changed()
        self.titles("and seeds two", s.FIRST, s.SEED)
        study.git("switch", "-q", "main")
        study.git("merge", "-q", "--no-ff", "-m", "Merge seeds", "seeds")
        e.git_changed()
        self.titles("merged: main has it", s.FIRST, s.SEED)
        study.git("merge", "-q", "--squash", "paper")
        study.git("commit", "-q", "-m", "More rounds")
        study.git("branch", "-q", "-D", "paper")
        e.git_changed()
        self.titles("squashed, and the branch deleted: the note came along", s.FIRST, s.SEED, s.WIDER)

    # notebooks

    def notebook(self):
        e, study = self.e, self.study
        if e.name == "Neovim":
            return
        e.open("ages.ipynb")
        line = 'ages = visits["age"].dropna()'
        self.titles("a cell has its title", s.PLOT)
        self.ok("its note can be read", "one bin" in " ".join(e.read(line).split()))
        e.type_after(line, " / 1")
        self.squiggles("while typing in the cell", ("warning", line + " / 1"))
        e.save()
        self.backlog("on write the backlog has it", s.PLOT)
        e.choose(line, "Still holds")
        self.squiggles("still holds: the squiggle goes")


PARTS = ["together", "flow", "branches", "stale", "decide", "notebook"]


def main():
    words = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    words.add_argument("editors", nargs="*", metavar="nvim|vscode|jupyter")
    words.add_argument("--only", action="append", choices=PARTS)
    words.add_argument("--failed", help="where to put a picture of the editor when a check fails")
    chosen = words.parse_args()
    if not shutil.which("needl"):
        sys.exit("needl isn't on the PATH")
    docs = Path(__file__).parents[2] / "docs" / "editors.md"
    setup = dict(re.findall(r"^```(\w+)\n(.*?)^```", docs.read_text(), re.S | re.M))
    failed = 0
    for name in chosen.editors or ["nvim", "vscode", "jupyter"]:
        for part in chosen.only or PARTS:
            started = time.time()
            with tempfile.TemporaryDirectory(prefix="needl-", ignore_cleanup_errors=True) as home:
                print(f"{name}: {part}")
                Path(home, "home").mkdir()
                study = Study(Path(home, "study"))
                editor = importlib.import_module(name).Editor(study.path, Path(home, "home"), setup)
                checks = Checks(editor, study)
                try:
                    getattr(checks, part)()
                    print(f"  {checks.count} checks, {time.time() - started:.0f} s")
                except Exception:
                    failed += 1
                    traceback.print_exc(limit=-3)
                    print(f"  FAILED: {name}: {part}")
                    if chosen.failed:
                        editor.picture(Path(chosen.failed, f"{name}-{part}.png"))
                finally:
                    editor.close()
    print("all good" if not failed else f"{failed} failed")
    sys.exit(bool(failed))


if __name__ == "__main__":
    main()
