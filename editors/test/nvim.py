"""Neovim, used the way a person uses it: only by keys, seen only on its screen."""
import os
import re
from pathlib import Path

from term import Term

SIGNS = {"E": "error", "W": "warning", "I": "information", "H": "hint"}


class Editor:
    name = "Neovim"

    def __init__(self, folder, home, setup, rows=44, cols=120):
        # The configuration is the one from docs/editors.md, plus a Python server.
        config = Path(home, "config", "nvim")
        config.mkdir(parents=True, exist_ok=True)
        python = """
vim.lsp.config('pylsp', { cmd = { 'pylsp' }, filetypes = { 'python' }, root_markers = { '.git' } })
vim.lsp.enable('pylsp')
"""
        (config / "init.lua").write_text(setup["lua"] + python)
        env = {f"XDG_{k}_HOME": str(Path(home, k.lower())) for k in ("CONFIG", "DATA", "STATE", "CACHE")}
        self.term = Term([os.environ.get("NVIM", "nvim"), "-n"], folder, env, rows, cols)
        self.term.pump(0.5)

    def close(self):
        self.term.close()

    def wait(self, look, seconds=15):
        import time

        end = time.time() + seconds
        while True:
            self.term.pump(0.1)
            found = look()
            if found or time.time() > end:
                return found

    # --- seeing ---

    def screen(self):
        return self.term.text()

    def lines(self):
        """The lines of the window, without the status line and what is below."""
        return self.term.text().split("\n")[: self.term.rows - 2]

    def titles(self, known):
        text = "\n".join(self.lines())
        return {t for t in known if t in text}

    def squiggles(self):
        found = set()
        for line in self.lines():
            m = re.match(r"([EWIH]) (.*\S)", line)
            if m:
                found.add((SIGNS[m[1]], m[2].strip()))
        return found

    def at(self):
        status = self.term.text().split("\n")[self.term.rows - 2]
        line = self.term.screen.display[self.term.screen.cursor.y]
        return Path(status.split()[0]).name, re.sub(r"^[EWIH ] ", "", line).strip()

    # --- moving ---

    def open(self, name):
        self.term.keys("Esc", f":e {name}", "Enter")
        self.term.pump(0.5)

    def go(self, text):
        self.term.keys("Esc", "gg", "/\\V" + text.replace("/", "\\/"), "Enter")

    # --- notes ---

    def read(self, text):
        """Put the cursor on a line and press K."""
        self.go(text)
        for _ in range(3):  # the servers may still be starting
            self.term.keys("K")
            if self.wait(lambda: re.search(r"\((agent|researcher)\)", self.term.text()), 3):
                break
        shown = self.term.text()
        self.term.keys("l", "h")  # moving closes it
        return shown

    def actions(self, text):
        self.go(text)
        self.term.keys("gra")
        self.wait(lambda: "Type number" in self.term.text(), 5)
        found = dict((m[2], m[1]) for m in re.finditer(r"^(\d+): (.*?) \[needl\]$", self.term.text(), re.M))
        return found

    def leave_menu(self):
        self.term.keys("q", "Enter")

    def choose(self, text, action):
        """Put the cursor on a line, press gra, and type the number of the action."""
        found = self.actions(text)
        number = next((n for title, n in found.items() if title.startswith(action)), None)
        assert number, f"{action!r} isn't in the menu:\n{self.term.text()}"
        self.term.keys(number, "Enter")
        self.term.pump(0.7)

    def follow(self, text, link):
        self.choose(text, link)

    def page(self):
        return self.term.text() if "/needl/pages/" in self.term.text() else ""

    def follow_page(self, link):
        """On a page: put the cursor on the link and press Ctrl-]."""
        self.go(link)
        self.term.keys("C-]")
        self.term.pump(0.7)

    def back(self):
        self.term.keys("C-o")
        self.term.pump(0.5)

    # --- the language's own server ---

    def hover(self, text, word):
        self.go(text)
        self.term.keys("0", "/\\V" + word, "Enter", "K")
        self.term.pump(1.5)
        shown = self.term.text()
        self.term.keys("l", "h")
        return shown

    def definition(self, text, word):
        self.go(text)
        self.term.keys("0", "/\\V" + word, "Enter", "C-]")
        self.term.pump(1.5)

    # --- changing code ---

    def type_after(self, text, more):
        self.go(text)
        self.term.keys("A", more, "Esc")

    def new_line_above(self, text, line):
        self.go(text)
        self.term.keys("O", line, "Esc")

    def undo(self):
        self.term.keys("u")

    def save(self):
        self.term.keys(":w", "Enter")
        self.term.pump(0.3)

    def git_changed(self):
        """Files may be different on disk now; :checktime reads them again."""
        self.term.keys("Esc", ":checktime", "Enter")
        self.term.pump(0.5)

    def picture(self, path):
        from draw import draw

        draw(self.term, path)
