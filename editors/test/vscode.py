"""VS Code, used the way a person uses it: by mouse and keys, seen only as it is drawn."""
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import time
from pathlib import Path

from playwright.sync_api import Error, sync_playwright

SETTINGS = {
    "workbench.startupEditor": "none",
    "workbench.secondarySideBar.defaultVisibility": "hidden",
    "workbench.colorTheme": "Default Light Modern",
    "security.workspace.trust.enabled": False,
    "telemetry.telemetryLevel": "off",
    "update.mode": "none",
    "extensions.autoUpdate": False,
    "extensions.ignoreRecommendations": True,
    "chat.disableAIFeatures": True,
    "git.openRepositoryInParentFolders": "never",
    "editor.minimap.enabled": False,
    "python.experiments.enabled": False,
    "window.titleBarStyle": "custom",
}
HERE = Path(__file__).parent


def program():
    """The VS Code program itself: `code` is a script that starts it."""
    code = Path(os.environ.get("VSCODE") or shutil.which("code") or "code").resolve()
    for name in ("code", "../code", "../../MacOS/Electron"):
        found = (code.parent / name).resolve()
        if found.is_file() and found != code and not found.read_bytes()[:2] == b"#!":
            return str(code), str(found)
    return str(code), str(code)


class Editor:
    name = "VS Code"

    def __init__(self, folder, home, setup, settings=None, size=(1280, 800)):
        script, binary = program()
        user, extensions = Path(home, "user"), Path(home, "extensions")
        (user / "User").mkdir(parents=True, exist_ok=True)
        python = os.environ.get("VSCODE_PYTHON_EXTENSIONS")  # a folder with ms-python.python in it
        if python:
            shutil.copytree(python, extensions, symlinks=True)
        env = dict(os.environ, HOME=str(home))
        flags = ["--no-sandbox", f"--user-data-dir={user}", f"--extensions-dir={extensions}"]
        subprocess.run([script, *flags, "--install-extension", str(HERE.parent / "vscode" / "needl.vsix")],
                       check=True, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=120)
        chosen = {**SETTINGS, "python.defaultInterpreterPath": sys.executable, **(settings or {})}
        (user / "User" / "settings.json").write_text(json.dumps(chosen))
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        self.process = subprocess.Popen(
            [binary, *flags, "--disable-gpu", f"--remote-debugging-port={port}", "--skip-release-notes",
             "--disable-updates", f"--window-size={size[0]},{size[1]}", str(folder)],
            env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        self.playwright = sync_playwright().start()
        self.window = None
        end = time.time() + 60
        while not self.window and time.time() < end:
            try:
                self.browser = self.playwright.chromium.connect_over_cdp(f"http://127.0.0.1:{port}")
                pages = [p for c in self.browser.contexts for p in c.pages]
                self.window = next((p for p in pages if "workbench" in p.url), None)
            except Error:
                pass
            time.sleep(0.3)
        self.window.wait_for_selector(".monaco-workbench", timeout=60000)
        time.sleep(4)

    def close(self):
        try:
            self.browser.close()
        except Error:
            pass
        self.playwright.stop()
        self.process.kill()
        self.process.wait()

    def wait(self, look, seconds=15):
        end = time.time() + seconds
        while True:
            found = look()
            if found or time.time() > end:
                return found
            time.sleep(0.1)

    def key(self, *keys):
        for k in keys:
            self.window.keyboard.press(k)

    def type(self, text):
        self.window.keyboard.type(text, delay=15)

    # --- seeing ---

    def titles(self, known):
        shown = " | ".join(plain(t) for t in self.window.locator(".codelens-decoration").all_inner_texts())
        return {t for t in known if t in shown}

    def squiggles(self):
        found = self.window.evaluate(
            """() => {
              const out = [];
              for (const editor of document.querySelectorAll('.monaco-editor')) {
                const lines = [...editor.querySelectorAll('.view-line')].map((l) => [l.getBoundingClientRect(), l.innerText]);
                for (const [name, severity] of [['error', 'error'], ['warning', 'warning'], ['info', 'information'], ['hint', 'hint']])
                  for (const mark of editor.querySelectorAll('.squiggly-' + name)) {
                    const at = mark.getBoundingClientRect();
                    const line = lines.find(([l]) => at.top + 2 >= l.top && at.top + 2 < l.bottom);
                    if (line) out.push([severity, line[1]]);
                  }
              }
              return out;
            }"""
        )
        return {(severity, plain(text)) for severity, text in found}

    def at(self):
        name = plain(self.window.locator(".editor-group-container.active .tab.active .label-name").first.inner_text())
        text = self.wait(lambda: self.window.evaluate(
            """() => {
              const cursor = document.querySelector('.monaco-editor.focused .cursors-layer .cursor');
              const editor = cursor && cursor.closest('.monaco-editor');
              if (!editor) return '';
              const top = cursor.getBoundingClientRect().top + 2;
              for (const l of editor.querySelectorAll('.view-line')) {
                const at = l.getBoundingClientRect();
                if (top >= at.top && top < at.bottom) return l.innerText;
              }
              return '';
            }"""
        ), 4)
        return name, plain(text)

    # --- moving ---

    def open(self, name):
        tab = self.window.locator(".editor-group-container.active .tab.active .label-name", has_text=name)
        for _ in range(4):  # the list of files may not be there yet
            self.key("Escape", "Control+p")
            self.type(name)
            time.sleep(0.6)
            self.key("Enter")
            if self.wait(tab.count, 4):
                time.sleep(0.7)
                return
        raise AssertionError(f"{name} doesn't open")

    def line(self, text):
        # What is drawn has no-break spaces in place of spaces.
        pattern = re.compile(re.escape(text).replace(r"\ ", r"\s"))
        return self.window.locator(".monaco-editor .view-line").filter(has_text=pattern).first

    def go(self, text):
        """Click behind the end of a line."""
        self.key("Escape")
        box = self.line(text).locator("> span").bounding_box()
        self.window.mouse.click(box["x"] + box["width"] + 2, box["y"] + box["height"] / 2)

    # --- notes ---

    def point(self, text, word=None):
        self.window.mouse.move(700, 5)
        time.sleep(0.4)
        spans = self.line(text).locator("span span")
        target = spans.filter(has_text=word).first if word else spans.nth(min(2, spans.count() - 1))
        target.hover()
        hover = self.window.locator(".monaco-hover:visible .hover-row")
        self.wait(lambda: hover.count() and "Loading" not in self.hover_text(), 6)
        time.sleep(0.6)

    def hover_text(self):
        return plain("\n".join(self.window.locator(".monaco-hover:visible").all_inner_texts()))

    def read(self, text):
        """Point at a line and wait for the box."""
        self.point(text)
        return self.hover_text()

    def actions(self, text):
        rows = self.window.locator(".action-widget .monaco-list-row.action")
        for _ in range(4):  # it waits for every server, and Python's takes a while to start
            self.go(text)
            time.sleep(0.5)
            self.key("Control+.")
            if self.wait(rows.count, 5):
                break
        return [plain(t) for t in rows.all_inner_texts()]

    def leave_menu(self):
        self.key("Escape")

    def choose(self, text, action):
        """Put the cursor on a line, press Ctrl+. and click the action."""
        found = self.actions(text)
        n = next((i for i, title in enumerate(found) if title.startswith(action)), None)
        assert n is not None, f"{action!r} isn't in the menu: {found}"
        self.window.locator(".action-widget .monaco-list-row.action").nth(n).click()
        time.sleep(1)

    def follow(self, text, link):
        """Point at a line and click a link in the box."""
        self.point(text)
        self.window.locator(".monaco-hover:visible a", has_text=link).first.click()
        time.sleep(1.5)

    def frame(self):
        for frame in self.window.frames:
            try:
                if frame.locator("body a[href^='#needl']").count() or frame.locator("body h1").count():
                    return frame
            except Error:
                pass

    def page(self):
        frame = self.frame()
        return plain(frame.locator("body").inner_text()) if frame else ""

    def follow_page(self, link):
        self.frame().locator("a", has_text=link).first.click()
        time.sleep(1.5)

    def back(self):
        self.key("Control+Alt+Minus")
        time.sleep(0.7)

    # --- the language's own server ---

    def hover(self, text, word):
        self.point(text, word)
        return self.hover_text()

    def definition(self, text, word):
        self.key("Escape")
        self.line(text).locator("span span").filter(has_text=word).first.click()
        before = self.at()
        self.key("F12")
        self.wait(lambda: self.at() != before, 20)  # the Python server may still be starting

    # --- changing code ---

    def type_after(self, text, more):
        self.go(text)
        self.type(more)

    def new_line_above(self, text, line):
        self.go(text)
        self.key("Control+Shift+Enter")
        self.type(line)

    def undo(self):
        self.key("Control+z")

    def save(self):
        self.key("Control+s")
        time.sleep(0.4)

    def git_changed(self):
        time.sleep(1.5)  # it reads the files again by itself

    def picture(self, path, height=None):
        clip = height and {"x": 0, "y": 0, "width": self.window.evaluate("innerWidth"), "height": height}
        self.window.screenshot(path=str(path), clip=clip)


def plain(text):
    return re.sub(r"[\u00a0\u00b7]", " ", text).replace("\u200c", "").replace("\u200b", "").strip()
