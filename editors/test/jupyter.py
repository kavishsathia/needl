"""JupyterLab in a browser, used the way a person uses it: by mouse and keys, seen only as it is drawn."""
import os
import re
import socket
import subprocess
import sys
import time
from pathlib import Path

from playwright.sync_api import Error, sync_playwright


class Editor:
    name = "JupyterLab"

    def __init__(self, folder, home, setup, size=(1280, 800)):
        # The extension is installed with pip, as docs/editors.md says; nothing else is set up.
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        # The programs that pip put beside this Python: jupyter, pylsp.
        bin = str(Path(sys.prefix, "bin"))
        env = dict(os.environ, HOME=str(home), IPYTHONDIR=str(Path(home, "ipython")),
                   JUPYTER_CONFIG_DIR=str(Path(home, "config")), JUPYTER_DATA_DIR=str(Path(home, "data")),
                   JUPYTER_RUNTIME_DIR=str(Path(home, "runtime")),
                   PATH=os.pathsep.join([bin, os.environ["PATH"]]))
        choices = Path(home, "config", "labconfig", "default_setting_overrides.json")
        choices.parent.mkdir(parents=True)
        choices.write_text('{"@jupyterlab/apputils-extension:notification": {"fetchNews": "false"}}')
        self.log = Path(home, "jupyter.log")
        self.process = subprocess.Popen(
            [str(Path(bin, "jupyter-lab")), "--no-browser", f"--port={port}", "--IdentityProvider.token=",
             "--LabApp.check_for_updates_class=jupyterlab.NeverCheckForUpdate"],
            cwd=folder, env=env, stdout=open(self.log, "w"), stderr=subprocess.STDOUT)
        self.playwright = sync_playwright().start()
        self.browser = self.playwright.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        self.window = self.browser.new_page(viewport={"width": size[0], "height": size[1]})
        end = time.time() + 40
        while True:
            try:
                self.window.goto(f"http://127.0.0.1:{port}/lab")
                break
            except Error:
                if time.time() > end:
                    raise
                time.sleep(0.4)
        self.window.wait_for_selector(".jp-DirListing-item", timeout=60000)

    def close(self):
        self.browser.close()
        self.playwright.stop()
        self.process.terminate()
        try:
            self.process.wait(15)
        except subprocess.TimeoutExpired:
            self.process.kill()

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

    # --- seeing ---

    def shown(self, what):
        return self.window.locator(f".jp-MainAreaWidget:not(.lm-mod-hidden) {what}")

    def titles(self, known):
        shown = " | ".join(self.shown(".needl-title").all_inner_texts())
        return {t for t in known if t in shown}

    def squiggles(self):
        found = self.window.evaluate(
            """() => {
              const out = [];
              for (const [name, severity] of [['error', 'error'], ['warning', 'warning'], ['info', 'information'], ['hint', 'hint']])
                for (const mark of document.querySelectorAll('.jp-MainAreaWidget:not(.lm-mod-hidden) .cm-lintRange-' + name))
                  out.push([severity, mark.closest('.cm-line').innerText]);
              return out;
            }"""
        )
        return {(severity, text.strip()) for severity, text in found}

    def at(self):
        name = self.window.locator(".lm-TabBar-tab.jp-mod-current .lm-TabBar-tabLabel").first.inner_text()
        text = self.window.evaluate(
            """() => {
              const at = getSelection().anchorNode;
              const line = at && (at.nodeType === 1 ? at : at.parentNode).closest('.cm-line');
              return line ? line.innerText : '';
            }"""
        )
        return name, text.strip()

    # --- moving ---

    def open(self, name):
        tab = self.window.locator(".lm-TabBar-tab .lm-TabBar-tabLabel", has_text=re.compile(f"^{re.escape(name)}$"))
        if tab.count():
            tab.first.click()
        else:
            self.window.locator(".jp-DirListing-item", has_text=name).first.dblclick()
        self.shown(".cm-content").first.wait_for(timeout=30000)
        time.sleep(1)

    def line(self, text):
        return self.shown(".cm-line").filter(has_text=text).first

    def go(self, text):
        box = self.line(text).bounding_box()
        self.key("Escape")
        self.window.mouse.click(box["x"] + box["width"] - 4, box["y"] + box["height"] / 2)
        self.key("End")

    # --- notes ---

    def card(self, text):
        """Click the title above a line."""
        self.key("Escape")
        y = self.line(text).bounding_box()["y"]
        titles = [(t, t.bounding_box()) for t in self.shown(".needl-title").all()]
        above = [(y - b["y"], n) for n, (t, b) in enumerate(titles) if b and b["y"] < y + 2]
        assert above, f"no title above {text!r}"
        titles[min(above)[1]][0].click()
        self.window.locator(".needl-card .needl-text").wait_for(timeout=5000)
        self.wait(lambda: self.window.locator(".needl-button").count(), 5)

    def read(self, text):
        self.card(text)
        shown = self.window.locator(".needl-card").inner_text()
        self.key("Escape")
        return shown

    def actions(self, text):
        self.card(text)
        return self.window.locator(".needl-button").all_inner_texts()

    def leave_menu(self):
        self.key("Escape")

    def choose(self, text, action):
        found = self.actions(text)
        n = next((i for i, title in enumerate(found) if title.startswith(action)), None)
        assert n is not None, f"{action!r} isn't on the card: {found}"
        self.window.locator(".needl-button").nth(n).click()
        time.sleep(1.2)
        self.key("Escape")

    def follow(self, text, link):
        self.card(text)
        self.window.locator(".needl-card a", has_text=link).first.click()
        time.sleep(2)

    def page(self):
        found = self.shown(".needl-page")
        return found.first.inner_text() if found.count() else ""

    def follow_page(self, link):
        self.shown(".needl-page a").filter(has_text=link).first.click()
        time.sleep(2)

    # --- the language's own server ---

    def spot(self, text, word):
        """Where a word is on the screen."""
        return self.window.evaluate(
            """([text, word]) => {
              for (const line of document.querySelectorAll('.jp-MainAreaWidget:not(.lm-mod-hidden) .cm-line')) {
                if (!line.innerText.includes(text)) continue;
                const walk = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
                while (walk.nextNode()) {
                  const n = walk.currentNode.data.indexOf(word);
                  if (n < 0) continue;
                  const range = document.createRange();
                  range.setStart(walk.currentNode, n);
                  range.setEnd(walk.currentNode, n + word.length);
                  const { x, y, width, height } = range.getBoundingClientRect();
                  return [x + width / 2, y + height / 2];
                }
              }
            }""",
            [text, word],
        )

    def hover(self, text, word):
        """Hold Ctrl and point at a word."""
        self.key("Escape")
        self.window.mouse.move(640, 5)
        self.window.keyboard.down("Control")
        spot = self.spot(text, word)
        for nudge in (0, 2, -2, 1):  # it looks when the mouse moves
            self.window.mouse.move(spot[0] + nudge, spot[1])
            if self.wait(self.window.locator(".lsp-hover").count, 2):
                break
        self.window.keyboard.up("Control")
        time.sleep(0.3)
        found = self.window.locator(".lsp-hover")
        return found.first.inner_text() if found.count() else ""

    def definition(self, text, word):
        self.window.mouse.click(*self.spot(text, word))  # it jumps from the cursor
        self.window.mouse.click(*self.spot(text, word), button="right")
        self.window.locator(".lm-Menu-itemLabel", has_text="Jump to definition").click()
        time.sleep(2)

    # --- changing code ---

    def type_after(self, text, more):
        self.go(text)
        self.window.keyboard.type(more, delay=15)

    def new_line_above(self, text, line):
        self.go(text)
        self.key("Home")  # to the first letter; a second time would go before the indentation
        self.window.keyboard.type(line, delay=15)
        self.key("Enter")

    def undo(self):
        self.key("Control+z")

    def save(self):
        self.key("Control+s")
        time.sleep(1)

    def git_changed(self):
        """JupyterLab reads a file again when told to: File > Reload from Disk."""
        self.window.locator(".lm-MenuBar-itemLabel", has_text=re.compile("^File$")).click()
        entry = self.window.locator(".lm-Menu-item", has_text="from Disk")
        if entry.count() and "lm-mod-disabled" not in entry.first.get_attribute("class"):
            entry.first.click()
            time.sleep(0.5)
            button = self.window.locator(".jp-Dialog button.jp-mod-accept")
            if button.count():
                button.click()
        else:
            self.key("Escape", "Escape")
        time.sleep(1.5)

    def picture(self, path):
        self.window.screenshot(path=str(path))
