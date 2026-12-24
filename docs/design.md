# How needl works

needl keeps the why of your code in git notes and shows it next to the lines
through a language server. This page says exactly what is stored, when a note is
visible, how needl notices that code changed, and what the server speaks.

## Words

- **Note**: a title, the why, what it assumes, what it rests on, and usually the
  lines it is about. A note without lines is an **idea**. A note with a question
  and alternatives is a **decision**.
- **Event**: one thing that happened to a note. Notes are never edited in place;
  a note is what you get by reading its events in order.
- **Draft**: an event that has no commit yet.

## The store

`refs/notes/needl` is an ordinary git notes ref. The git note on a commit is one
event per line, as JSON:

```json
{"v":1,"id":"c4m8x2k7qd","note":"7k2m9q","kind":"added","time":"2026-01-05T09:12:44.120Z",
 "by":{"role":"agent","name":"claude"},
 "after":[],
 "text":{"title":"Median for missing ages","why":"...","assumes":["..."],"rests":["p3x8rt"],
         "decision":{"question":"...","options":[{"name":"median","because":"..."},{"name":"mean","because":"..."}],"choice":"median"}},
 "code":{"path":"src/load.py","line":41,"block":["def load(...):","..."],"from":6,"to":7,"scope":"def load"},
 "seen":{"p3x8rt":"5e1f0c2a"}}
```

| kind | means | carries |
|---|---|---|
| `added` | a new note | `text`, `code`, `seen` |
| `rewritten` | the note says something else now | `text`, `code`, `seen` |
| `confirmed` | somebody looked at the code as it is now and the note still holds | `code`, `seen`, `because` |
| `picked` | another alternative was chosen | `choice` |
| `questioned` | somebody wants the note looked at again | `because` |
| `linked` | rests on one more note, or one fewer | `rests` or `drops`, `seen` |
| `retired` | the note is no longer needed | `because` |

- `after` names the latest events of the same note that the writer could see. That
  gives the order of events without trusting clocks, and shows when two branches
  changed the same note without knowing of each other.
- `code` is what the note was compared with: the lines it is about (`from` to `to`
  inside `block`) and their surroundings.
- `seen` is what the notes it rests on said at that moment (a hash of each).
- `by.role` is `agent` or `researcher`. When an agent writes down what the
  researcher told it, the role is `researcher` and `by.via` names the agent.

One event per line means that git's own `cat_sort_uniq` merges two versions of a
git note without losing anything.

## Which notes you see

You see the events on commits reachable from `HEAD`, plus your drafts. So
branches separate by themselves, and a merge brings both sides together. This
holds for changes too: a note rewritten on one branch reads as before on another.

### Drafts

An event belongs to the commit that follows it, like the code it is about. Until
then it is in `refs/needl/drafts` (one blob, one line per draft: the event, the
branch, the commit `HEAD` was on). Only its own branch shows it.

Every needl command, and the server when git changes, first **settles** drafts:

- The event goes to the first new commit of its branch that has its lines. If
  only other files were committed, the note waits for its code.
- An idea, a pick or a link goes to the next commit made on the branch.
- No hook is needed. `needl init` offers one, so that it also happens when needl
  isn't run for a while.

Drafts about code that isn't committed go where that code goes:

- **`git checkout -b new`** with uncommitted code: the code comes along, so do its
  notes and the ideas they rest on.
- **`git stash`**: the code is put away, so are its drafts. They come back with
  `git stash pop`, on whichever branch that is.
- A draft about code that is already committed stays with the branch it was
  written on. `needl bring BRANCH` or `needl bring ID` takes it along.

### History that is rewritten

Git makes a new commit and leaves the old one, with its note, behind. needl
compares the commits left behind with the ones on your branch:

| what happened | what needl does |
|---|---|
| amend, rebase, cherry-pick, squash merge, with the same change | **the same change has the same notes**: they are copied to the new commit |
| amend or rebase where the change itself was edited | copied too: git's own log of the branch says which commit replaced which |
| a cherry-pick or squash with conflicts, so the change is different | not certain, so nothing is copied. `needl list` and `needl backlog` say which notes have their code here but not their commit, and `needl bring` takes them along or `needl leave` says that they don't belong here |
| `git reset --hard`, a deleted branch | the code is gone and so are its notes. `needl list --elsewhere` still finds them |
| revert | the note stays, because the commit does, and says that its code is gone |
| merge where both sides rewrote a note | both versions are shown, and it is in the backlog |

- **Detached HEAD**: drafts belong to that worktree's detached HEAD. A branch
  created from it takes them over. During a rebase, drafts belong to the branch
  being rebased.
- **Worktrees** share all notes; each shows those of its own `HEAD`.
- **Shallow clones** don't have the older commits, so needl can't tell whether
  their notes belong here. It says how many there are and how to get them.

### Other machines

Git neither pushes nor fetches notes unless asked. `needl sync` fetches the notes
ref, merges it with `cat_sort_uniq`, and pushes; if somebody else pushed in
between it starts over. Drafts stay on your machine, like uncommitted code.

After `needl init --git`, `git fetch` and `git pull` also bring notes, into
`refs/notes/needl-from/REMOTE`. needl reads those as well, so nothing has to be
merged before you see them. Sharing your own still takes `needl sync`.

## Finding the lines again

A note holds the text of its lines and their surroundings: the enclosing function
or class if it is at most 120 lines long, else three lines on each side. Line
numbers are only a hint. To find a note's lines, needl aligns that block with the
file as it is now, so it follows code that moves within the file. If the lines are
no longer in the file it looks for the block in the other files of the repo, which
covers renamed files and functions moved elsewhere.

In a notebook the block is the cell's source.

## When a note is stale

needl compares the text the note was last confirmed with to the text now: the open
buffer in an editor, the file otherwise. Nothing is stored about it, so the editor
and the backlog can't disagree, and an undo undoes it.

| state | when | in the editor |
|---|---|---|
| `changed` | its lines are different | warning on each line that changed |
| `nearby` | its lines are the same, their surroundings aren't | information, says so |
| `gone` | its lines aren't anywhere | warning where they used to be |
| `rests` | a note it rests on was rewritten, retired, picked differently, or isn't on this branch | warning, names the note |
| `picked` | another alternative was picked and the code still does the old thing | warning |
| `questioned` | somebody asked to look again | information |
| `conflict` | two branches rewrote it differently | warning, both versions in the hover |

Whitespace and blank lines don't count, with one exception: in Python a line that
moved to another depth has changed, because it does something else now.

Only an answer clears it: `needl confirm`, `needl rewrite` or `needl retire` (or
"still holds" in the editor). A commit doesn't.

## The server

`needl lsp` speaks LSP 3.17 over stdio. It works for any kind of file, beside the
language's own server.

| method | what it does |
|---|---|
| `textDocument/didOpen`, `didChange` (incremental), `didSave`, `didClose` | keeps the buffer; squiggles follow about 0.1 s after typing stops |
| `textDocument/hover` | the notes on that line, as markdown |
| `textDocument/codeLens` | the title above the first line of each note, what was chosen, and its state if it isn't fine: `Median for missing ages → median (code changed)`. Clicking runs `needl.page` |
| `textDocument/publishDiagnostics` | the states above. `source` is `needl`, `code` is the state, `data` is `{"id": ...}`. If the client has no code lens, also a quiet hint `Why: TITLE` for every note |
| `textDocument/codeAction` | kind `quickfix`, each with a `command`. In this order: `Still holds` if it is stale, `Rests on: TITLE`, `Used by: TITLE (place)`, `Pick: NAME (why it was turned down)`, `Look at this again`, `Read the whole story` |
| `workspace/executeCommand` | the commands below |
| `textDocument/definition`, `documentLink` | only in needl's own pages (see below), where they jump to the code |

Commands take one object as argument:

| command | argument | effect |
|---|---|---|
| `needl.show` | `{"id"}` | returns the note as in a hover, `{"text"}`, and opens nothing |
| `needl.follow` | `{"id"}` | opens the lines of that note, or its page if it is an idea |
| `needl.page` | `{"id"}` | opens the page of that note: the whole story it is part of |
| `needl.pick` | `{"id","choice"}` | picks an alternative |
| `needl.confirm` | `{"id"}` | the note still holds |
| `needl.question` | `{"id"}` | puts it in the agent's backlog |

`follow` and `page` also return where they went, `{"uri", "selection", "text"}`
(`text` only for a page), for clients that can't show a document when the server
asks for it.

What the server sends on its own: `publishDiagnostics`, `workspace/codeLens/refresh`
if the client has it, and `window/showDocument` when a command opens something. It
never opens a popup by itself. When git changes underneath (a commit, another
branch, a note written by an agent) it notices within about half a second.

`initializationOptions`: `{"hints": true}` turns the quiet hints on whatever the
client says about code lenses, `false` turns them off. `{"links": ...}`, or the
flag `--links`, sets what links in a hover look like, because editors differ in
what they follow:

| | link | for |
|---|---|---|
| `file` | `file:///repo/src/eval.py#L12` | most editors |
| `command` | `command:needl.follow?...` | VS Code |
| `hash` | `#needl.follow:ID` | JupyterLab, where the extension follows it |

A place in a notebook is `#cell=N`, counted from 0, except with `file`, where it is
the line in the notebook's JSON.

### The hover

```markdown
**Median for missing ages**

*Changed since this was written.*

The why, as it was written.

**median** was chosen: skewed by a few very old patients, so the mean is too high.

Turned down:
- **mean**: pulled up by outliers
- **drop the rows**: loses 18% of the test set

Assumes: ages are missing at random

Rests on: [Missing values are random](file:///repo/.git/needl/pages/p3x8rt.md)

Used by: [Same fill for the test set](file:///repo/src/eval.py#L12)

claude, 5 Jan 2026 · `7k2m9q`
```

Links to code are `file:` links with `#L12`. Links to ideas go to their page.

### Pages

A page is a markdown document with a note and the story around it: from the idea
it goes back to, down to all code that rests on it, with links to the lines. Pages
are written to `needl/pages/` inside the git directory when something links to
them, never to the working tree. Their links are relative, so they also work in a
markdown preview. They can be deleted at any time.

### In front of another server

Some editors talk to only one server per language. There, run

    needl lsp --with "pylsp"

needl starts that server and passes everything through in both directions. Hovers,
code lenses, code actions and diagnostics of both are joined. Definitions come from
the other server; only where it finds none, on a line with a note, does needl
answer with the code of the linked notes. If the other server is slow, needl
answers with what it has. If it crashes, needl starts it again and opens the
documents again; if it keeps crashing, needl goes on alone.

## Files

Nothing is written to the working tree. Inside the git directory: the two refs, the
pages, `needl/cache.json`, which remembers which commits left behind were already
compared, and `needl/reach.json`, which remembers which commits with notes a branch
reaches. `needl/asked.json` remembers which remotes `needl sync` has asked, so that
needl can say "notes may be on origin" in a new clone and stop once it knows. All of
these can be deleted at any time.

## Speed

`python3 test/size.py path/to/needl` builds a repository with 20,000 commits and
2,000 notes and measures there. On a small cloud machine with a few cores:

| | usual | worst |
|---|---|---|
| `needl list`, `needl backlog` | 0.2 s | 0.3 s |
| a hover | 6 ms | 13 ms |
| from a key to its squiggle, with 0.1 s of waiting for the next key | 0.15 s | 0.18 s |
| opening the first file | 0.3 s | |
