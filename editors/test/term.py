"""A terminal to run a program in and press keys, with its screen as text."""
import fcntl
import os
import pty
import select
import signal
import struct
import termios
import time

import pyte

KEYS = {
    "Enter": "\r", "Esc": "\x1b", "Tab": "\t", "Space": " ",
    "Up": "\x1b[A", "Down": "\x1b[B", "Right": "\x1b[C", "Left": "\x1b[D",
}


class Term:
    def __init__(self, argv, cwd, env=None, rows=36, cols=110):
        self.rows, self.cols = rows, cols
        self.screen = pyte.Screen(cols, rows)
        self.stream = pyte.ByteStream(self.screen)
        self.raw = b""  # everything the program wrote, to draw it again later
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.chdir(cwd)
            e = dict(os.environ, TERM="xterm-256color", COLORTERM="truecolor")
            e.update(env or {})
            os.execvpe(argv[0], argv, e)
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))

    def pump(self, seconds=0.05):
        end = time.time() + seconds
        while True:
            left = end - time.time()
            r, _, _ = select.select([self.fd], [], [], max(0, left))
            if not r:
                return
            try:
                data = os.read(self.fd, 65536)
            except OSError:
                return
            if not data:
                return
            self.raw += data
            # Programs ask the terminal who it is; answer the way xterm does.
            if b"\x1b[6n" in data:
                os.write(self.fd, b"\x1b[%d;%dR" % (self.screen.cursor.y + 1, self.screen.cursor.x + 1))
            if b"\x1b[c" in data:
                os.write(self.fd, b"\x1b[?1;2c")
            self.stream.feed(data)

    def keys(self, *keys):
        """Press keys one by one: "Enter", "C-o", or text that is typed."""
        for k in keys:
            if k in KEYS:
                seq = KEYS[k]
            elif len(k) == 3 and k.startswith("C-"):
                seq = chr(ord(k[2].upper()) - 64)
            else:
                for ch in k:
                    os.write(self.fd, ch.encode())
                    self.pump(0.01)
                continue
            os.write(self.fd, seq.encode())
            self.pump(0.05)

    def text(self):
        return "\n".join(line.rstrip() for line in self.screen.display)

    def wait(self, what, seconds=10, gone=False):
        """Wait until the text is on the screen (or has left it)."""
        end = time.time() + seconds
        while time.time() < end:
            self.pump(0.05)
            if (what in self.text()) != gone:
                return self.text()
        word = "still on" if gone else "not on"
        raise AssertionError(f"{what!r} {word} the screen after {seconds}s:\n{self.text()}")

    def close(self):
        try:
            os.kill(self.pid, signal.SIGKILL)
            os.waitpid(self.pid, 0)
            os.close(self.fd)
        except OSError:
            pass
