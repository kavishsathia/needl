<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <img src="assets/logo.svg" alt="needl" width="320">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/kavishsathia/needl/actions/workflows/tests.yml"><img src="https://github.com/kavishsathia/needl/actions/workflows/tests.yml/badge.svg?branch=main" alt="Tests"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-e5484d" alt="License: MIT"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.24%2B-00add8?logo=go&logoColor=white" alt="Go 1.24 or newer"></a>
  <a href="docs/editors.md"><img src="https://img.shields.io/badge/editors-VS%20Code%20%C2%B7%20JupyterLab%20%C2%B7%20Neovim%20%C2%B7%20Helix%20%C2%B7%20Emacs-1f2328" alt="Editors: VS Code, JupyterLab, Neovim, Helix, Emacs"></a>
</p>

<p align="center"><b>Keeps the reasons behind your code next to its lines, in the editor you already use.</b></p>

![A decision about missing ages, shown above the line it is about](docs/needl.png)

Coding agents write a lot of research code now, and the reasons for it are gone when
their session ends. Why the median and not the mean? Why these folds? What did the
agent turn down, and what does the number in table 2 rest on? needl keeps the answers
on the lines they are about.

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

You need git 2.31 or newer and [Go](https://go.dev/dl/) 1.24 or newer.

```sh
git clone https://github.com/kavishsathia/needl
cd needl
go install .
```

This puts `needl` into Go's folder for programs. Check that your shell finds it:

```sh
needl version
```

If it doesn't, add that folder to your PATH, and put the same line into `~/.zshrc` or
`~/.bashrc` so that it stays:

```sh
export PATH="$PATH:$(go env GOPATH)/bin"
```

Only want the command, without the example and the editor extensions? One line does it:
`go install github.com/kavishsathia/needl@latest`.

## Your first note, in one minute

Make a small repository to try it in:

```sh
mkdir ../first-note
cd ../first-note
git init
cat > ages.py <<'END'
from statistics import mean, median

ages = [34, 38, 41, 104]
print(median(ages))
END
```

Say why it is the median:

```sh
needl add ages.py --at "median(ages)" \
  --title "Median, because one patient is 104" \
  --why "The mean is 54, and three of the four patients are 41 or younger."
```

`--at` finds the line by its text; `ages.py:4` works too. Read it again:

```sh
needl show ages.py:4
```

It says that an agent wrote this, because usually one does. Add `--researcher` to a
command to put your own name on it.

Now change `median(ages)` to `mean(ages)` in `ages.py`, and ask what needs a second
look:

```sh
needl backlog
```

It shows the note with the line as it was and as it is now:

```
1 note needs an answer on main. Read the why and the code, then answer each one.

1. hzm72d  Median, because one patient is 104  (ages.py:4)
   The code changed since this was written.
   Why, as written:
     The mean is 54, and three of the four patients are 41 or younger.
   The code then (-) and now (+):
       ages = [34, 38, 41, 104]
     - print(median(ages))
     + print(mean(ages))
   Then one of:
     needl confirm hzm72d                  the why still holds, word for word
     needl rewrite hzm72d --why "..."      the code is right and has another reason now
     needl retire hzm72d --because "..."   nobody needs it any more
```

Set up [your editor](#in-your-editor), and you see the same there while you type.

## Let your agent write them

Usually you won't type any of this, because your agent does. Tell it once, in your own
project:

```sh
needl init          # says what it would add to your project, and changes nothing
needl init --yes    # adds it
```

It adds a paragraph to `AGENTS.md` or `CLAUDE.md`, a commit hook, and a few git settings.

From then on, talk to your agent as always. To have a reason of your own written down,
tell it to the agent. What the agent reads about needl is in `needl guide`.

To make sure that it answers for stale notes before it stops, let your agent's
end-of-turn hook run `needl backlog`, which fails while there are any. In Claude Code,
for example, in `.claude/settings.json`:

```json
{"hooks": {"Stop": [{"hooks": [{
  "type": "command",
  "command": "needl backlog >&2; [ $? -ne 1 ] || exit 2"
}]}]}}
```

## An example to look at

In the folder that you cloned:

```sh
sh examples/build.sh ../needl-example
```

makes a small study as a git repository of its own: how long do patients stay in
hospital, and does a linear model beat what the wards do by hand? It has a script, a
notebook, nine notes, and a branch on which one decision went the other way. The
patients are invented; the numbers in the notes were measured with its code.

## In your editor

| editor | what you set up |
|---|---|
| [VS Code](docs/editors.md#vs-code), Cursor, Positron, VSCodium | the extension in this repository |
| [JupyterLab](docs/editors.md#jupyterlab) | the extension in this repository |
| [Neovim](docs/editors.md#neovim) | three lines in `init.lua` |
| [Helix](docs/editors.md#helix) | a few lines in `languages.toml` |
| [Emacs](docs/editors.md#emacs) | a few lines for eglot |

[Other editors](docs/editors.md#any-other-editor) work if they can start a language
server: the command is `needl lsp`. It runs beside the server of your language, or in
front of it if the editor allows only one.

![Code on the left, the story of its notes on the right](docs/pictures/vscode-story.png)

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

```sh
git log --notes=needl
```

needl has no database, no daemon and no account, and sends nothing anywhere except to
your git remote when you run `needl sync`. [docs/design.md](docs/design.md) says
exactly how notes find their lines again, when they count as stale, and what the
language server speaks.

To remove all notes from a repository:

```sh
git for-each-ref --format='delete %(refname)' \
  refs/notes/needl refs/notes/needl-from refs/needl | git update-ref --stdin
git push origin :refs/notes/needl    # only if you have run needl sync
```

and take out what `needl init` added, which it lists.

## Contributing

Bug reports, ideas and pull requests are welcome.
[CONTRIBUTING.md](CONTRIBUTING.md) says how to build needl, run its tests and add an
editor. If you try needl in your lab, please say what worked and what got in the way: [open
an issue](https://github.com/kavishsathia/needl/issues/new/choose).

If needl is part of work you publish, [CITATION.cff](CITATION.cff) has what to cite.

## License

[MIT](LICENSE)
