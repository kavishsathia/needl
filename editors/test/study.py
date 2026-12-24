"""Makes a small research project with notes in it, as a git repository."""
import json
import os
import shutil
import subprocess
from pathlib import Path

LOAD = '''\
import pandas as pd


def load(path):
    """Read the visits, one row each."""
    visits = pd.read_csv(path)
    return visits


def clean(visits):
    """Fill the gaps in the ages."""
    middle = visits["age"].median()
    visits["age"] = visits["age"].fillna(middle)
    return visits
'''

SCORE = '''\
import numpy as np

from load import clean, load

ROUNDS = 1000


def interval(scores, seed=7):
    """How sure we are about the mean score."""
    rng = np.random.default_rng(seed)
    means = [rng.choice(scores, len(scores)).mean() for _ in range(ROUNDS)]
    return np.percentile(means, [2.5, 97.5])


def report(path):
    visits = clean(load(path))
    first = visits.drop_duplicates("patient")
    return interval(first["score"].to_numpy())
'''

CELLS = [
    ("markdown", "# Ages"),
    ("code", "%matplotlib inline\nfrom load import clean, load"),
    ("code", 'visits = load("visits.csv")\nages = visits["age"].dropna()\nages.hist(bins=20)'),
    ("code", 'after = clean(visits)["age"]\nafter.median() - ages.median()'),
]

# Titles, as they appear in the editors.
RANDOM = "Missing ages are random"
ALONE = "Patients don't influence each other"
FILL = "How to fill missing ages?"
FIRST = "Only the first visit counts"
PLOT = "The plot leaves the gaps out"
SEED = "One fixed seed"
WIDER = "More rounds for the paper"
BINS = "Twenty bins, one per five years"


class Study:
    def __init__(self, folder):
        self.path = Path(folder)
        shutil.rmtree(self.path, ignore_errors=True)
        self.path.mkdir(parents=True)
        self.clock = 0
        self.ids = {}
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Ada")
        self.git("config", "user.email", "ada@example.org")
        self.write("load.py", LOAD)
        self.write("score.py", SCORE)
        self.write("visits.csv", "patient,age,score\n1,34,0.6\n1,34,0.7\n2,,0.4\n3,91,0.9\n")
        self.write("ages.ipynb", notebook(CELLS))
        self.idea(RANDOM, "Whether an age was written down has nothing to do with the patient. If it "
                  "had, every way of filling the gaps would shift the result.")
        self.idea(ALONE, "The interval treats every row as a new observation.")
        self.needl("decide", "load.py", "--at", "middle = ", "--to", "fillna(middle)",
                   "--question", FILL, "--rests-on", self.ids[RANDOM],
                   "--chose", "median: a few very old patients pull the mean up",
                   "--instead", "mean: 1.8 years too high on this data",
                   "--instead", "drop the rows: loses a fifth of the patients", note=FILL)
        self.needl("add", "score.py", "--at", "drop_duplicates", "--title", FIRST,
                   "--rests-on", self.ids[ALONE],
                   "--why", "Visits of one patient are alike, so counting all of them makes the "
                   "interval too narrow.", note=FIRST)
        self.needl("add", "ages.ipynb#3", "--at", "dropna()", "--title", PLOT,
                   "--rests-on", self.ids[FILL],
                   "--why", "Filled ages would all fall into one bin and look like a real peak.", note=PLOT)
        self.commit("Compare the scores")

    # --- what an agent does ---

    def needl(self, *args, note=None, ok=(0,)):
        done = subprocess.run(["needl", *args], cwd=self.path, capture_output=True, text=True, env=self.env())
        if done.returncode not in ok:
            raise AssertionError(f"needl {' '.join(args)}\n{done.stdout}{done.stderr}")
        if note:
            found = json.loads(self.needl("list", "--json"))
            self.ids.update({n["title"]: n["id"] for n in found})
        return done.stdout

    def idea(self, title, why):
        self.needl("idea", "--title", title, "--why", why, note=title)

    def backlog(self):
        return self.needl("backlog", ok=(0, 1))

    # --- what anybody does ---

    def env(self):
        # Every commit is a minute after the one before.
        self.clock += 60
        when = f"{1767600000 + self.clock} +0800"
        name, mail = "Ada", "ada@example.org"
        return dict(os.environ, NEEDL_AGENT="claude", GIT_AUTHOR_NAME=name, GIT_AUTHOR_EMAIL=mail, GIT_COMMITTER_NAME=name,
                    GIT_COMMITTER_EMAIL=mail, GIT_AUTHOR_DATE=when, GIT_COMMITTER_DATE=when,
                    GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_SYSTEM=os.devnull)

    def git(self, *args):
        done = subprocess.run(["git", *args], cwd=self.path, capture_output=True, text=True, env=self.env())
        if done.returncode:
            raise AssertionError(f"git {' '.join(args)}\n{done.stdout}{done.stderr}")
        return done.stdout

    def commit(self, message):
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)

    def write(self, name, text):
        (self.path / name).write_text(text)

    def read(self, name):
        return (self.path / name).read_text()

    def change(self, name, old, new):
        text = self.read(name)
        assert old in text, f"{old!r} isn't in {name}"
        self.write(name, text.replace(old, new, 1))


def notebook(cells):
    def cell(kind, source):
        lines = source.splitlines(keepends=True)
        extra = {"execution_count": None, "outputs": []} if kind == "code" else {}
        return {"cell_type": kind, "id": f"c{abs(hash_of(source)) % 10**6}", "metadata": {}, "source": lines, **extra}

    python = {"kernelspec": {"name": "python3", "display_name": "Python 3", "language": "python"},
              "language_info": {"name": "python", "file_extension": ".py", "mimetype": "text/x-python"}}
    whole = {"cells": [cell(*c) for c in cells], "metadata": python, "nbformat": 4, "nbformat_minor": 5}
    return json.dumps(whole, indent=1) + "\n"


def hash_of(text):
    value = 0
    for ch in text:
        value = (value * 31 + ord(ch)) & 0xFFFFFFFF
    return value
