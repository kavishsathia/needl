#!/usr/bin/env python3
"""Takes the pictures in docs, of the example in each editor.

    python editors/test/pictures.py [nvim] [vscode] [jupyter]

Needs what run.py needs.
"""
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
OUT = REPO / "docs" / "pictures"
STUDY = Path(tempfile.gettempdir(), "stay")
AGE = "middle = "
METRIC = "errors.append(mean("
GOAL = "A linear model is enough"


def nvim(e):
    e.open("data.py")
    e.wait(lambda: e.titles(["Ages that are missing"]))
    e.term.pump(2)
    e.term.keys(":%s/median/mean/", "Enter", ":noh", "Enter")
    e.wait(e.squiggles)
    e.go(AGE)
    e.term.keys(":noh", "Enter", "K")
    e.wait(lambda: "Turned down" in e.screen())
    e.term.pump(1)
    e.picture(OUT / "neovim.png")


def vscode(e):
    e.open("data.py")
    e.wait(lambda: e.titles(["Ages that are missing"]))
    time.sleep(3)
    e.key("Control+b")  # without the list of files
    e.window.mouse.move(500, 400)
    e.window.mouse.wheel(0, 76)  # leaves no room above the line, so the box opens below it
    e.point(AGE)
    e.picture(OUT.parent / "needl.png", height=540)
    e.key("Escape")
    e.window.mouse.move(700, 5)
    e.open("evaluate.py")
    e.wait(lambda: e.titles(["Errors are counted"]))
    e.follow(METRIC, GOAL)
    e.wait(e.page)
    e.window.mouse.move(700, 5)
    e.go("return mean(errors)")
    time.sleep(1)
    e.picture(OUT / "vscode-story.png")


def jupyter(e):
    e.open("bench.ipynb")
    e.wait(lambda: e.titles(["This loop"]), 30)
    time.sleep(2)
    e.card("rest = [r for r")
    time.sleep(0.5)
    e.picture(OUT / "jupyterlab.png")


def main():
    names = sys.argv[1:] or ["nvim", "vscode", "jupyter"]
    setup = dict(re.findall(r"^```(\w+)\n(.*?)^```", (REPO / "docs" / "editors.md").read_text(), re.S | re.M))
    OUT.mkdir(exist_ok=True)
    os.environ.update(GIT_CONFIG_GLOBAL=os.devnull)
    sizes = {"nvim": {"rows": 44, "cols": 110}, "jupyter": {"size": (1280, 760)}}
    for name in names:
        shutil.rmtree(STUDY, ignore_errors=True)
        subprocess.run(["sh", str(REPO / "examples" / "build.sh"), str(STUDY)], check=True, stdout=subprocess.DEVNULL)
        with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as home:
            editor = __import__(name).Editor(STUDY, home, setup, **sizes.get(name, {}))
            try:
                globals()[name](editor)
            except Exception:
                editor.picture(Path(tempfile.gettempdir(), f"{name}-failed.png"))
                raise
            finally:
                editor.close()
    shutil.rmtree(STUDY, ignore_errors=True)


main()
