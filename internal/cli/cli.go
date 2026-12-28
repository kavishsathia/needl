// Package cli is the needl command, the way an agent uses it.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/kavishsathia/needl/internal/git"
	"github.com/kavishsathia/needl/internal/lsp"
	"github.com/kavishsathia/needl/internal/note"
)

const usage = `needl keeps the why of your code next to the code, in git notes.

Write
  needl add FILE:LINES --title "..." --why "..."      why the code is this way
  needl idea --title "..." --why "..."                an idea that code will rest on
  needl decide FILE:LINES --question "..." --chose "NAME: why" --instead "NAME: why not"
  needl link ID --rests-on ID                         connect two notes

Read
  needl list [PATH]          the notes on this branch
  needl show ID|FILE:LINE    one note, or the notes on a line
  needl story [ID]           from an idea down to all code that rests on it

Answer, after code changed
  needl backlog              the notes that need an answer; exit code 1 if there are any
  needl confirm ID...        it still holds
  needl rewrite ID ...       it says something else now
  needl retire ID --because "..."
  needl pick ID "NAME"       choose another alternative of a decision
  needl question ID "..."    ask for a note to be looked at again

Move
  needl sync [REMOTE]        exchange notes with a remote; git doesn't by itself
  needl bring BRANCH|ID      take notes along that belong to another branch
  needl leave BRANCH|ID      stop asking about notes that were left there

Set up
  needl guide                how an agent should use all this. Agents: read it first
  needl init                 what needl would add to this project
  needl lsp                  the language server, for editors

` + "`needl COMMAND --help`" + ` says more about one command. --json works everywhere.
`

var help = map[string]string{
	"add": `needl add FILE:LINES --title "..." --why "..." [--assumes "..."]... [--rests-on ID]...

Writes down why these lines are the way they are.

  FILE:LINES     src/load.py:41, src/load.py:41-44, bench.ipynb#3 (third cell), bench.ipynb#3:2-4
                 or find the line by its text: src/load.py --at "fillna(" [--to "return df"]
  --title        the reason in a few words, as a heading: "Median, because ages are skewed"
  --why          which idea or fact made you write it this way, and what would go wrong or come
                 out differently otherwise. Markdown, as long as it needs. "-" reads it from stdin
  --assumes      something that has to be true for this to be right. Repeat it for more
  --rests-on     the note this one follows from, often an idea. Repeat it for more
  --researcher   the researcher told you this; it is recorded as theirs
`,
	"idea": `needl idea --title "..." --why "..." [--assumes "..."]... [--rests-on ID]...

Writes down an idea that isn't about particular lines: an assumption, a claim, what the experiment
is meant to show. Code and decisions then rest on it with --rests-on.

  --researcher   the researcher told you this; it is recorded as theirs
`,
	"decide": `needl decide FILE:LINES --question "..." --chose "NAME: why" --instead "NAME: why not" [--instead ...]

Writes down a choice that could have gone another way. Go on with your choice; the researcher can
pick another one later, and it then shows up in the backlog.

  --question     what had to be decided: "How to fill missing ages?"
  --chose        what you chose, and why: "median: a few very old patients pull the mean up"
  --instead      each alternative, and why you turned it down. Repeat it for more
  --title        a heading, if the question isn't one
  --why          background that is needed to judge the choice
  --assumes, --rests-on, --researcher, --at, --to   as for needl add
Leave FILE:LINES out if the decision isn't about particular lines.
`,
	"link": `needl link ID --rests-on ID [--drop ID]

Says that a note follows from another one, or no longer does.
`,
	"list": `needl list [PATH] [--ideas] [--decisions] [--stale] [--retired] [--elsewhere] [--json]

The notes on this branch. --elsewhere lists the ones that are on other branches only.
`,
	"show": `needl show ID | FILE:LINE [--history] [--json]

One note in full, or every note on a line or file. --history lists everything that happened to it.
`,
	"story": `needl story [ID] [--json]

The notes around one, in reading order: from the ideas it goes back to, down to all code that rests
on it. Without an ID, all notes.
`,
	"backlog": `needl backlog [PATH] [--json]

The notes that need an answer, with the code before and now. A note needs one if its code changed,
code nearby changed, a note it rests on changed, somebody picked another alternative or asked to look
again, or two branches changed it differently. Exit code 1 if there are any, 0 if not.
`,
	"confirm": `needl confirm ID... [--because "..."]

The note still holds for the code as it is now. Read both before you say so.
`,
	"rewrite": `needl rewrite ID [--title "..."] [--why "..."] [--on FILE:LINES] [...]

Replaces what you give and keeps the rest. It also counts as confirmed for the code as it is now.

  --on           the lines it is about now, if they aren't the same any more. --at and --to work too
  --assumes, --rests-on   replace all of them; give each one again. "" for none
  --question, --chose, --instead   for a decision. Alternatives that you don't name stay as they are
  --because      for a decision: why the current choice is right
  --researcher   the researcher told you this; it is recorded as theirs
  --take 1|2     if two branches wrote two versions: start from this one
`,
	"retire": `needl retire ID --because "..."

The note isn't needed any more. It stays in the history.
`,
	"pick": `needl pick ID "NAME" [--because "..."] [--researcher]

Chooses another alternative of a decision, for example because the researcher told you so. The note
stays in the backlog until the code follows and the note says why.
`,
	"question": `needl question ID ["what is unclear"] [--researcher]

Puts a note in the backlog so that somebody looks at it again.
`,
	"sync": `needl sync [REMOTE]

Fetches the notes of a remote (origin by default), joins them with yours and pushes the result.
Drafts stay here until you commit.
`,
	"bring": `needl bring BRANCH|COMMIT|ID [--all]

Takes notes along that belong to another branch: after a squash merge, or for an idea that you need
here. Notes whose code isn't here stay where they are, unless you name them or say --all.
`,
	"leave": `needl leave BRANCH|ID

Notes that a squash or cherry-pick left behind are in the backlog until you take them along with
needl bring, or say with this command that they don't belong here.
`,
	"init": `needl init [--yes] [--agent-file] [--hook] [--git]

Says what needl would add to this project and changes nothing. Then do all of it with --yes, or only
some of it:
  --agent-file   a paragraph in AGENTS.md or CLAUDE.md that tells coding agents to use needl
  --hook         a post-commit hook that moves drafts to the new commit right away
  --git          git settings: keep notes when git rewrites commits, fetch them with git fetch
`,
	"lsp": `needl lsp [--with "SERVER ARGS"]

The language server, on stdin and stdout. Editors start it; docs/editors.md says how.
  --with         start this server too and pass everything through, for editors that talk to only one
                 server per language: needl lsp --with "pylsp"
  --links        how links in hovers are written: file (default), or command or hash for editors with
                 a needl extension
`,
	"guide":   "needl guide\n\nHow a coding agent should use needl.\n",
	"settle":  "needl settle\n\nMoves drafts to the commits made since. Every other command does this too; the hook runs it.\n",
	"version": "needl version\n",
}

// Version is set by build.sh. Without it, Go knows which commit it built.
var Version = "dev"

func init() {
	if b, ok := debug.ReadBuildInfo(); ok && Version == "dev" && b.Main.Version != "" && b.Main.Version != "(devel)" {
		Version = b.Main.Version
	}
}

type command struct {
	*args
	store *note.Store
	disk  *note.Disk
	out   io.Writer
	err   io.Writer
	book  *note.Book
	sts   []*note.Status
}

// exit is an exit code without a message.
type exit int

func (e exit) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

// Main runs a command line and gives its exit code: 0, 1 if the backlog has
// something, 2 if the command couldn't be done.
func Main(argv []string) int {
	err := run(argv, os.Stdout, os.Stderr)
	var code exit
	switch {
	case err == nil:
		return 0
	case errors.As(err, &code):
		return int(code)
	}
	fmt.Fprintln(os.Stderr, "needl:", err)
	return 2
}

const text = "title why assumes rests-on at to"

var commands = map[string]struct {
	values, switches string
	run              func(*command) error
}{
	"add":      {text, "researcher", (*command).add},
	"idea":     {"title why assumes rests-on", "researcher", (*command).idea},
	"decide":   {text + " question chose instead", "researcher", (*command).decide},
	"link":     {"rests-on drop", "", (*command).link},
	"list":     {"", "ideas decisions stale retired elsewhere", (*command).list},
	"show":     {"", "history", (*command).show},
	"story":    {"", "", (*command).story},
	"backlog":  {"", "", (*command).backlog},
	"confirm":  {"because", "researcher", (*command).confirm},
	"rewrite":  {text + " on question chose instead because take", "researcher", (*command).rewrite},
	"retire":   {"because", "researcher", (*command).retire},
	"pick":     {"because", "researcher", (*command).pick},
	"question": {"", "researcher", (*command).question},
	"sync":     {"", "", (*command).sync},
	"bring":    {"", "all", (*command).bring},
	"leave":    {"", "", (*command).leave},
	"init":     {"", "yes agent-file hook git", (*command).init},
	"settle":   {"", "", func(c *command) error { return c.store.Settle() }},
}

func run(argv []string, out, errw io.Writer) error {
	if len(argv) == 0 {
		fmt.Fprint(out, usage)
		return nil
	}
	name, rest := argv[0], argv[1:]
	for _, w := range rest {
		if w == "--help" || w == "-h" {
			name, rest = "help", argv[:1]
			break
		}
	}
	switch name {
	case "help", "--help", "-h":
		if len(rest) > 0 && help[rest[0]] != "" {
			fmt.Fprint(out, help[rest[0]])
		} else {
			fmt.Fprint(out, usage)
		}
		return nil
	case "guide":
		fmt.Fprint(out, Guide)
		return nil
	case "version", "--version":
		fmt.Fprintln(out, "needl", Version)
		return nil
	case "lsp":
		a, err := parse(rest, "with links", "stdio")
		if err != nil {
			return err
		}
		if l := a.get("links"); l != "" && l != "file" && l != "command" && l != "hash" {
			return fmt.Errorf("--links is file, command or hash, not %q", l)
		}
		return lsp.Serve(os.Stdin, os.Stdout, lsp.Options{With: a.get("with"), Links: a.get("links"), Version: Version})
	}
	cmd, ok := commands[name]
	if !ok {
		return fmt.Errorf("there is no command %q. `needl help` lists them", name)
	}
	a, err := parse(rest, cmd.values, cmd.switches)
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	repo, err := git.Open(dir)
	if err != nil {
		return err
	}
	return cmd.run(&command{args: a, store: note.NewStore(repo), disk: note.NewDisk(repo), out: out, err: errw})
}

// load reads the notes and compares them with the code.
func (c *command) load() error {
	b, err := c.store.Load()
	if err != nil {
		return err
	}
	c.book = b
	c.sts = b.Check(c.disk)
	return nil
}

func (c *command) by() note.By {
	by := note.WhoAgent()
	if c.has("researcher") {
		r := c.store.WhoResearcher()
		r.Via = by.Name
		if r.Via == "" {
			r.Via = "an agent"
		}
		return r
	}
	return by
}

func (c *command) printf(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }

func (c *command) json(v any) error {
	e := json.NewEncoder(c.out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

// find gives the note an id stands for. The start of an id is enough.
func (c *command) find(id string) (*note.Status, error) {
	var hits []*note.Status
	for _, s := range c.sts {
		if s.ID == id {
			return s, nil
		}
		if len(id) >= 3 && strings.HasPrefix(s.ID, id) {
			hits = append(hits, s)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		if n := c.book.Notes[id]; n != nil {
			return nil, fmt.Errorf("%s (“%s”) was retired", id, n.Text.Title)
		}
		if c.store.Knows(id) {
			return nil, fmt.Errorf("%s isn't on this branch. `needl bring %s` takes it along", id, id)
		}
		return nil, fmt.Errorf("there is no note %s. `needl list` shows the ids", id)
	}
	return nil, fmt.Errorf("%s could be %s or %s. Write more of it", id, hits[0].ID, hits[1].ID)
}
