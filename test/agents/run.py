#!/usr/bin/env python3
"""Do agents write whys, and can others use them? Three agents in a row, each new:

    python3 test/agents/run.py NEEDL FOLDER -- AGENT COMMAND

1. write.md   does a small study, and knows of needl only what `needl init` put
              into AGENTS.md
2. read.md    has only the repository and answers why things are as they are; a
              second one answers the same without the notes, to compare
3. change.md  changes the code under the notes

The agent command gets the prompt on stdin and runs in the repository, for example
`claude -p --permission-mode acceptEdits --allowedTools Bash` or `codex exec -`.
What the agents said and what the notes looked like after each step is in FOLDER.
Reading that is the check: nothing here gives marks.
"""
import os, shutil, subprocess, sys

here = os.path.dirname(os.path.abspath(__file__))
if "--" not in sys.argv or sys.argv.index("--") != 3:
    sys.exit(__doc__)
needl, folder, agent = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2]), sys.argv[4:]
os.makedirs(os.path.join(folder, "bin"))
shutil.copy(needl, os.path.join(folder, "bin", "needl"))
env = {k: v for k, v in os.environ.items() if not k.startswith(("CLAUDE", "CODEX", "NEEDL"))}
env.update(PATH=os.path.join(folder, "bin") + os.pathsep + os.environ["PATH"])
repo = os.path.join(folder, "study")


def sh(*args, cwd=repo):
    return subprocess.run(args, cwd=cwd, env=env, check=True, capture_output=True, text=True).stdout


def ask(prompt, name, cwd=repo):
    print(name, "...", flush=True)
    with open(os.path.join(here, prompt)) as f:
        r = subprocess.run(agent, cwd=cwd, env=env, stdin=f, capture_output=True, text=True, timeout=1800)
    keep(name + "-said.md", r.stdout)
    keep(name + "-log.txt", r.stderr)


def keep(name, text):
    with open(os.path.join(folder, name), "w") as f:
        f.write(text)


def notes(name):
    keep(name + "-notes.md", sh("needl", "story"))
    keep(name + "-backlog.md", subprocess.run(["needl", "backlog"], cwd=repo, env=env, capture_output=True, text=True).stdout)


os.makedirs(repo)
sh("git", "init", "-q", "-b", "main")
for key, value in ("user.name", "Ada"), ("user.email", "ada@example.org"):
    sh("git", "config", key, value)
sh(sys.executable, os.path.join(here, "make_data.py"), "readings.csv")
sh("needl", "init", "--yes")
sh("git", "add", "-A")
sh("git", "commit", "-q", "-m", "The data")

ask("write.md", "1-write")
notes("1-write")

bare = os.path.join(folder, "without")
sh("git", "clone", "-q", "--no-local", repo, bare, cwd=folder)  # a clone has no notes
sh("git", "rm", "-q", "AGENTS.md", cwd=bare)
sh("git", "-c", "user.name=Ada", "-c", "user.email=ada@example.org", "commit", "-q", "-m", "No notes", cwd=bare)
ask("read.md", "2-read")
ask("read.md", "2-read-without-notes", cwd=bare)

ask("change.md", "3-change")
notes("3-change")
print("read what is in", folder)
