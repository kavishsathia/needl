# needl in your editor

Every editor needs the `needl` program on its PATH. Nothing here changes how your
language's own server works: hovers, definitions and errors stay as they are, and
the notes come on top.

What you see is the same everywhere: the title of a note above its lines, a
squiggle when the code under it changed, and the note itself with its links.

## VS Code

Also for editors made from it, such as Cursor, Positron and VSCodium. Build the
extension once, with [Node](https://nodejs.org) 22 or newer, and install it. In the
folder of needl:

    cd editors/vscode
    npm install
    npm run package
    code --install-extension needl.vsix

If your shell doesn't know `code`, install the file from VS Code instead: `Ctrl+Shift+P`
(Mac: `Cmd+Shift+P`), then `Extensions: Install from VSIX...`. If VS Code can't find
`needl`, give its full path in the setting `needl.path`.

| to | do |
|---|---|
| read a note | point at its line |
| follow it | click a link in the box |
| read the whole story | click the title above the line. It opens beside the code and stays there while you click from line to line |
| pick another alternative, say that it still holds, ask to look again | put the cursor on the line, `Ctrl+.` (Mac: `Cmd+.`) |
| see everything that is stale | the Problems panel, `Ctrl+Shift+M` |

![Code on the left, the story of its notes on the right](pictures/vscode-story.png)

## JupyterLab

JupyterLab 4.1 or newer. In the folder of needl, install this where JupyterLab is
installed, and start JupyterLab again:

    pip install ./editors/jupyterlab

It brings [jupyterlab-lsp](https://github.com/jupyter-lsp/jupyterlab-lsp). For
hovers and definitions of Python also install a Python server, for example
`pip install python-lsp-server`. JupyterLab talks to one server per language, so
needl starts that one itself and passes everything through. The notes work without
one too.

| to | do |
|---|---|
| read a note | click the title above its lines, or hold `Ctrl` and point at the line |
| follow it | click a link in it |
| pick another alternative, say that it still holds, ask to look again | the buttons under the note |
| read the whole story | the button `Read the whole story`. It opens beside the code and stays there while you click from line to line |
| see everything that is stale | right click in the code, `Show diagnostics panel` |

It works in notebooks and in files. JupyterLab must be started in the folder of the
repository or above it. After you switched to another branch, `File > Reload from
Disk` reads the open file again, as always in JupyterLab.

For some Python servers jupyterlab-lsp keeps a copy of open notebooks in a folder
`.virtual_documents`. Add that to `.gitignore`, like `.ipynb_checkpoints`.

![A note opened from its title above a cell](pictures/jupyterlab.png)

## Neovim

Neovim 0.12 or newer, no plugin. In `init.lua`:

```lua
vim.lsp.config('needl', { cmd = { 'needl', 'lsp' }, root_markers = { '.git' } })
vim.lsp.enable('needl')
vim.lsp.codelens.enable()
```

| to | do |
|---|---|
| read a note | `K` |
| follow it, pick another alternative, say that it still holds, ask to look again | `gra`, then the number |
| read the whole story | `grx` |
| go on from a line in the story to the code | `Ctrl-]`; `Ctrl-o` goes back |
| see everything that is stale | `:lua vim.diagnostic.setqflist()` |

`Ctrl-w d` shows the text of a squiggle. Neovim reads files again after you
switched branches when you come back to its window; `:checktime` does it right away.

![The median became a mean, and the note says so](pictures/neovim.png)

## Helix

In `languages.toml`, for each language that you use:

```toml
[language-server.needl]
command = "needl"
args = ["lsp"]

[[language]]
name = "python"
language-servers = ["pylsp", "needl"]
```

`Space k` reads a note (`Alt-n` turns the page if your language's server says
something too) and `Space a` has the rest. Helix has no line above the code for the
title, so there is a quiet hint instead.

## Emacs

With eglot, which talks to one server per language, needl starts the other one:

```elisp
(with-eval-after-load 'eglot
  (add-to-list 'eglot-server-programs
               '((python-mode python-ts-mode) . ("needl" "lsp" "--with" "pylsp"))))
```

The note is in the echo area and in `M-x eldoc`; `M-x eglot-code-actions` has the
rest.

## Zed

Zed starts only servers it knows, so let it start needl in place of one of them. This
follows Zed's documentation and hasn't been tried in Zed yet. If you do,
[say how it went](https://github.com/kavishsathia/needl/issues/new/choose). In
`settings.json`:

```json
{
  "languages": { "Python": { "language_servers": ["pylsp"] } },
  "lsp": {
    "pylsp": { "binary": { "path": "needl", "arguments": ["lsp", "--with", "pylsp"] } }
  }
}
```

## Any other editor

If it can start several servers for one file, add `needl lsp` for all files. If it
can't, put needl in front: `needl lsp --with "SERVER ARGS"`.

## Trying it out

`editors/test` drives Neovim, VS Code and JupyterLab by keys and mouse and checks
what is on the screen. `editors/test/run.py --help` says what it needs.
