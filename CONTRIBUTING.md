# Contributing to needl

Thank you for helping. Small fixes can go straight into a pull request. For anything
bigger, open an issue first, so that we agree on the idea before you spend time on it.

Everybody here follows the [code of conduct](CODE_OF_CONDUCT.md).

## Report a bug

[Open an issue](https://github.com/kavishsathia/needl/issues/new/choose) and pick the
bug report. What helps most is a way to see it happen again: the commands from
`git init` on, or a few lines of code with the note that goes wrong. Please don't paste
code or data that you may not share.

If the bug could harm somebody, don't open an issue. [SECURITY.md](SECURITY.md) says
what to do instead.

## Build it

You need git 2.31 or newer and Go 1.24 or newer. needl has no other dependencies.

```sh
git clone https://github.com/kavishsathia/needl
cd needl
go build -o needl .    # ./needl, from what is in this folder
sh build.sh            # dist/, for Linux, macOS and Windows
```

## Run the tests

```sh
go vet ./...
go test ./...
```

They run the real `needl` and the real git in temporary repositories, with a small
editor beside them that speaks to `needl lsp`. They take about a minute and leave your
own git settings alone. The ones in `test/with_test.go` put needl in front of a Python
language server and are skipped if you don't have it:

```sh
pip install "python-lsp-server[pyflakes]"
```

GitHub runs all of them on Linux and macOS for every pull request.

There are three more checks, which you only need if you work on that part:

| command | what it checks |
|---|---|
| `python3 editors/test/run.py --help` | needl inside the real Neovim, VS Code and JupyterLab, by keys and clicks |
| `python3 test/size.py ./needl` | the speed with 20,000 commits and 2,000 notes |
| `python3 test/agents/run.py` | whether coding agents write useful notes. You read the result yourself |

## Where things are

| folder | what is in it |
|---|---|
| `internal/cli` | the `needl` command, and `guide.md`, which agents read |
| `internal/note` | the notes in git: reading and writing them, which ones belong to this branch, which ones are stale |
| `internal/anchor` | finds the lines of a note again after the file changed |
| `internal/lsp` | the language server, and passing through to another one |
| `internal/page` | writes notes as markdown, for hovers and pages |
| `internal/git` | runs the `git` command |
| `editors` | the extensions for VS Code and JupyterLab, and the checks in real editors |
| `examples` | the study that `examples/build.sh` makes |
| `test` | the Go tests from the outside |

[docs/design.md](docs/design.md) describes the format of the notes and the rules for
branches and stale notes. If you change one of those, change that page too.

## Add an editor

Most editors need no code here, only a few lines of setup:

1. Let the editor start `needl lsp` for all files, beside the server of the language.
   If it allows only one server for a file, use `needl lsp --with "SERVER ARGS"`.
2. Try it with the example from `sh examples/build.sh ../needl-example`. Can you read a
   note? Can you follow its links and pick another alternative? If you change `median`
   to `mean` in `data.py`, does the line get a squiggle, and does it go away when you
   undo that?
3. Add a section to [docs/editors.md](docs/editors.md) with the setup and a table of
   the keys.

If the editor can run without anybody watching, you can also have it checked: add
`editors/test/NAME.py` with a class `Editor` like the one in `nvim.py`, and
`python3 editors/test/run.py NAME` runs the same steps in it as in the others.

An editor that can't show something by itself, such as titles above lines, needs a
small extension. Those in `editors/vscode` and `editors/jupyterlab` do only what is
missing there; everything else comes from the server.

## Pull requests

- One change at a time, with a test that fails without it.
- `gofmt` your Go code.
- needl has no dependencies in Go, and should stay that way.
- Messages, docs and comments are in plain words and short sentences.
- What you contribute is under the [MIT license](LICENSE), like the rest.
