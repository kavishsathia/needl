# needl

Coding agents write a lot of research code now, and the reasons for it are gone when
their session ends. Why the median and not the mean? Why these folds? What did the
agent turn down, and what does the number in table 2 rest on?

needl keeps those reasons next to the lines, in the editor you already use.

![A decision about missing ages, shown above the line it is about](docs/needl.png)

- **Your agent writes the notes** while it writes the code: ideas the work rests on,
  decisions with what was turned down, and the why of single lines.
- **You read, follow and choose.** Go from a line to the idea behind it, and from
  there to all other code that rests on it. Pick another alternative, and your agent
  finds that in its backlog.
- **When code changes under a note, the note says so**, with a squiggle, until
  somebody has looked at it again.
- **Notes follow git.** They are stored in git notes, so each branch has its own, a
  merge joins them, and nothing is added to your files.

It works with files in any language, and with notebooks.

## Install

You need git and [Go](https://go.dev/dl/) 1.24 or newer.

    git clone https://github.com/kavishsathia/needl
    cd needl
    go build -o needl .

Put `needl` in a folder on your PATH. `sh build.sh` builds it for Linux, Macs and
Windows.

## Your first note, in one minute

In any git repository, pick a line that needs a reason:

    needl add src/load.py --at "fillna(" \
      --title "Median, because ages are skewed" \
      --why "A few patients over 100 pull the mean up by six years."

    needl list
    needl show src/load.py:41

`--at` finds the line by its text; `src/load.py:41` works too. Now change that line,
and ask what needs a second look:

    needl backlog

Usually you won't type any of this, because your agent does. Tell it once:

    needl init           says what it would add to your project, and changes nothing
    needl init --yes     adds it: a paragraph in AGENTS.md or CLAUDE.md, a commit
                         hook, and two git settings

From then on, talk to your agent as always. To have a reason of your own written down,
tell it to the agent. `needl guide` is what the agent reads.

To make sure that it answers for stale notes before it stops, let your agent's
end-of-turn hook run `needl backlog`, which fails while there are any. In Claude Code,
for example, in `.claude/settings.json`:

```json
{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "needl backlog >&2; [ $? -ne 1 ] || exit 2"}]}]}}
```

## In your editor

[docs/editors.md](docs/editors.md) has the few lines of setup for VS Code, JupyterLab,
Neovim, Helix, Emacs and Zed. Other editors work if they can start a language server:
the command is `needl lsp`. It runs beside the server of your language, or in front of
it if the editor allows only one.

## An example to look at

    sh examples/build.sh

makes a small study as a git repository of its own: how long do patients stay in
hospital, and does a linear model beat what the wards do by hand? It has a script, a
notebook, nine notes, and a branch on which one decision went the other way. The
patients are invented; the numbers in the notes were measured with its code.

## Branches, and other people

You see the notes that belong to the commits on your branch, and drafts for what you
haven't committed. That stays right through merging, amending, rebasing and
cherry-picking. After a squash merge with conflicts needl can't be sure which notes
still belong, so it asks: they are in `needl backlog`, and `needl bring` takes them
along.

Git doesn't push or fetch notes by itself. `needl sync` does both.

## How it stores things

Each commit has a git note under `refs/notes/needl` with one line of JSON for
everything that happened to a needl note: written, confirmed, rewritten, picked,
retired. You can read them without needl:

    git log --notes=needl

needl has no database, no daemon and no account, and sends nothing anywhere except to
your git remote when you run `needl sync`. To remove it all:

    git for-each-ref --format='delete %(refname)' refs/notes/needl refs/notes/needl-from refs/needl | git update-ref --stdin
    git push origin :refs/notes/needl       if you have run needl sync

and take out what `needl init` added, which it lists.

[docs/design.md](docs/design.md) says exactly how notes find their lines again, when
they count as stale, and what the language server speaks.

## Tests

    go test ./...                       real git, and a scripted editor beside it
    python3 test/size.py ./needl        20,000 commits and 2,000 notes
    python3 editors/test/run.py --help  the real editors
