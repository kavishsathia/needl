"""Draws what a terminal showed, with a real terminal emulator (npm install in this folder)."""
import base64
import os
from pathlib import Path

from playwright.sync_api import sync_playwright

XTERM = Path(__file__).parent / "node_modules" / "@xterm" / "xterm"
COLOURS = "{background: '#14161b', foreground: '#e0e2ea', cursor: '#e0e2ea', selectionBackground: '#4f5258'}"


def draw(term, path):
    data = base64.b64encode(term.raw).decode()
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        page = browser.new_page(device_scale_factor=2, viewport={"width": 1600, "height": 1400})
        page.set_content("<body style='margin:0;background:#14161b'><div id=t style='padding:10px;width:max-content'></div>")
        page.add_style_tag(path=str(XTERM / "css" / "xterm.css"))
        page.add_script_tag(path=str(XTERM / "lib" / "xterm.js"))
        page.evaluate(
            f"""async (data) => {{
              const t = new Terminal({{rows: {term.rows}, cols: {term.cols}, theme: {COLOURS}, fontSize: 14,
                                        fontFamily: 'DejaVu Sans Mono, Menlo, monospace', allowProposedApi: true}});
              t.open(document.getElementById('t'));
              await new Promise((done) => t.write(Uint8Array.from(atob(data), (c) => c.charCodeAt(0)), done));
              t.focus();
              await new Promise((done) => setTimeout(done, 300));
            }}""",
            data,
        )
        page.locator("#t").screenshot(path=str(path))
        browser.close()
