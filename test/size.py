#!/usr/bin/env python3
"""Measures needl on a big repository: 20,000 commits and 2,000 notes.

    python3 test/size.py path/to/needl [folder] [--commits 20000] [--notes 2000]

The folder is kept, so a second run only measures. Times are in milliseconds,
the middle and the worst of several runs.
"""
import argparse, json, os, random, statistics, subprocess, sys, tempfile, time

ap = argparse.ArgumentParser()
ap.add_argument("needl")
ap.add_argument("folder", nargs="?")
ap.add_argument("--commits", type=int, default=20000)
ap.add_argument("--notes", type=int, default=2000)
ap.add_argument("--files", type=int, default=400)
a = ap.parse_args()
needl = os.path.abspath(a.needl)
repo = a.folder or os.path.join(tempfile.mkdtemp(prefix="needl-size-"), "repo")
env = dict(os.environ, GIT_CONFIG_NOSYSTEM="1", GIT_AUTHOR_NAME="Ada", GIT_AUTHOR_EMAIL="ada@example.org",
           GIT_COMMITTER_NAME="Ada", GIT_COMMITTER_EMAIL="ada@example.org")


def git(*args, data=None):
    return subprocess.run(["git", *args], cwd=repo, env=env, input=data, check=True, capture_output=True).stdout.decode()


def source(i, version):
    out = [f"import numpy as np\n\nSEED_{i} = {i}\n\n"]
    for k in range(10):
        v = version if k == version % 10 else 0
        out.append(f"""
def step_{i}_{k}(rows, limit={k}):
    kept_{k} = [row for row in rows if row.score_{i} > {k * 7 + v}]
    middle_{k} = np.median([row.age for row in kept_{k}])
    for row in kept_{k}:
        row.age = row.age or middle_{k}
        row.weight = row.weight * {1 + v} / {i + 1}
    return kept_{k}[:limit]
""")
    return "".join(out)


def build():
    """Files, commits and notes in one stream, as needl itself writes them."""
    os.makedirs(repo)
    git("init", "-q", "-b", "main")
    rnd = random.Random(7)
    out = bytearray()

    def data(s):
        b = s.encode()
        out.extend(b"data %d\n%s\n" % (len(b), b))

    path = lambda i: f"src/part{i % 20}/module_{i}.py"
    versions = [0] * a.files
    t0 = 1_700_000_000
    notes, ideas = {}, []
    per = max(a.commits // a.notes, 1)
    n = 0
    for c in range(a.commits):
        i = c if c < a.files else rnd.randrange(a.files)
        if c >= a.files:
            versions[i] += 1
        out.extend(f"commit refs/heads/main\nmark :{c + 1}\ncommitter Ada <ada@example.org> {t0 + c * 600} +0000\n".encode())
        data(f"Commit {c}\n")
        out.extend(f"M 100644 inline {path(i)}\n".encode())
        data(source(i, versions[i]))
        if c >= a.files and (c - a.files) % per == 0 and n < a.notes:
            notes[c + 1] = (n, i, versions[i])
            n += 1
    stamp = lambda c: time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime(t0 + c * 600)) + ".000Z"
    out.extend(b"commit refs/notes/needl\ncommitter Ada <ada@example.org> 1800000000 +0000\n")
    data("Notes\n")
    for mark, (n, i, v) in notes.items():
        e = {"v": 1, "id": f"e{n:09d}", "note": f"n{n:05d}", "kind": "added", "time": stamp(mark),
             "by": {"role": "agent", "name": "agent"},
             "text": {"title": f"Reason number {n}", "why": "A long reason. " * 30}}
        if n % 20 == 0:
            ideas.append(e["note"])
        else:
            k = rnd.randrange(10)
            block = source(i, v).split("\n")
            at = next(j for j, l in enumerate(block) if l.startswith(f"def step_{i}_{k}("))
            # Written against the last version of the file, so that most are fine.
            block = source(i, versions[i]).split("\n") if n % 10 else block
            e["code"] = {"path": path(i), "line": at + 3, "block": block[at:at + 7], "from": 2, "to": 3, "scope": f"def step_{i}_{k}"}
            e["text"]["rests"] = [rnd.choice(ideas)]
        out.extend(f"N inline :{mark}\n".encode())
        data(json.dumps(e) + "\n")
    out.extend(b"done\n")
    git("fast-import", "--quiet", "--done", data=bytes(out))
    git("reset", "-q", "--hard", "main")


if not os.path.exists(repo):
    print(f"building {a.commits} commits with {a.notes} notes in {repo} ...")
    build()
print(f"{git('rev-list', '--count', 'HEAD').strip()} commits, {len(git('notes', '--ref', 'needl', 'list').splitlines())} notes")


def show(what, times):
    print(f"  {what:44s} {statistics.median(times):7.0f}  {max(times):7.0f}")


def cli(*args, runs=7):
    times = []
    for _ in range(runs):
        t = time.perf_counter()
        subprocess.run([needl, *args], cwd=repo, env=env, capture_output=True)
        times.append((time.perf_counter() - t) * 1000)
    return times


print(f"  {'':44s} {'middle':>7s}  {'worst':>7s}  ms")
t = time.perf_counter()
first = subprocess.run([needl, "list", "--json"], cwd=repo, env=env, capture_output=True).stdout
show("needl list, the first time", [(time.perf_counter() - t) * 1000])
show("needl list", cli("list"))
show("needl backlog", cli("backlog"))
show("needl story (all of it)", cli("story"))


class Editor:
    def __init__(self):
        self.p = subprocess.Popen([needl, "lsp"], cwd=repo, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        self.n = 0
        self.ask("initialize", {"capabilities": {"textDocument": {"codeLens": {}}}})
        self.tell("initialized", {})

    def send(self, m):
        b = json.dumps({"jsonrpc": "2.0", **m}).encode()
        self.p.stdin.write(b"Content-Length: %d\r\n\r\n%s" % (len(b), b))
        self.p.stdin.flush()

    def tell(self, method, params):
        self.send({"method": method, "params": params})

    def read(self):
        size = 0
        while (line := self.p.stdout.readline().strip()):
            size = int(line.split(b":")[1])
        return json.loads(self.p.stdout.read(size))

    def ask(self, method, params):
        self.n += 1
        self.send({"id": self.n, "method": method, "params": params})
        while (m := self.read()).get("id") != self.n:
            pass
        return m.get("result")

    def until(self, method):
        while (m := self.read()).get("method") != method:
            pass
        return m["params"]


notes = [x for x in json.loads(first) if x.get("where") and not x["where"].get("gone")]
fine = next(x for x in notes if not x["reasons"])
file, line = fine["where"]["path"], fine["where"]["from"] - 1
text = open(os.path.join(repo, file)).read()
uri = "file://" + os.path.join(os.path.realpath(repo), file)
doc = {"uri": uri}
e = Editor()
t = time.perf_counter()
e.tell("textDocument/didOpen", {"textDocument": {"uri": uri, "languageId": "python", "version": 1, "text": text}})
got = e.ask("textDocument/codeLens", {"textDocument": doc})
show("editor: open the first file, lenses are there", [(time.perf_counter() - t) * 1000])
times = []
for _ in range(50):
    t = time.perf_counter()
    h = e.ask("textDocument/hover", {"textDocument": doc, "position": {"line": line, "character": 6}})
    times.append((time.perf_counter() - t) * 1000)
assert fine["title"] in h["contents"]["value"]
show("editor: hover", times)
times = []
lines = text.split("\n")
for i in range(20):
    new = lines[:]
    if i % 2 == 0:
        new[line] += "  + 1"
    t = time.perf_counter()
    e.tell("textDocument/didChange", {"textDocument": {**doc, "version": i + 2}, "contentChanges": [{"text": "\n".join(new)}]})
    e.until("textDocument/publishDiagnostics")
    times.append((time.perf_counter() - t) * 1000)
show("editor: from a key to its squiggle", times)
subprocess.run(["git", "commit", "-q", "--allow-empty", "-m", "x"], cwd=repo, env=env, check=True)
times = []
for i in range(5):
    subprocess.run(["git", "commit", "-q", "--allow-empty", "-m", "x"], cwd=repo, env=env, check=True)
    t = time.perf_counter()
    e.ask("textDocument/hover", {"textDocument": doc, "position": {"line": line, "character": 6}})
    times.append((time.perf_counter() - t) * 1000)
show("editor: hover right after a commit", times)
e.ask("shutdown", None)
e.tell("exit", None)
e.p.stdin.close()
e.p.wait(5)
