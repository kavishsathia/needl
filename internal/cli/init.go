package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kavishsathia/needl/internal/note"
)

const (
	open  = "<!-- needl -->"
	shut  = "<!-- /needl -->"
	about = open + `
## Why the code is the way it is

This project keeps the reasons behind its code in needl, next to the lines.
Run ` + "`needl guide`" + ` once before you work on code here, and follow it: read the notes
on code before you change it, write down ideas, decisions and whys while you
write code, and leave ` + "`needl backlog`" + ` empty before you say that you are done.
` + shut + "\n"
	hookLine = "command -v needl >/dev/null 2>&1 && needl settle >/dev/null 2>&1 || true"
)

// step is one thing that init can do.
type step struct {
	flag, says string
	do         func() error // nil if there is nothing to do
}

func (c *command) init() error {
	steps := append(c.agentFiles(), c.hook())
	steps = append(steps, c.settings()...)
	some := c.has("agent-file") || c.has("hook") || c.has("git")
	todo := 0
	for _, s := range steps {
		switch {
		case s.do == nil:
			c.printf("  %s\n", s.says)
		case c.has("yes") || c.has(s.flag):
			if err := s.do(); err != nil {
				return err
			}
			c.printf("done: %s\n", s.says)
		default:
			todo++
			c.printf("would: %s  (--%s)\n", s.says, s.flag)
		}
	}
	if todo > 0 && !some {
		c.printf("\nNothing was changed. `needl init --yes` does all of it, the flags do one each.\n")
	}
	return nil
}

// Claude Code reads AGENTS.md only if there is no CLAUDE.md, or if that imports it.
var imports = regexp.MustCompile(`@\S*AGENTS\.md`)

// agentFiles are the files that need the paragraph so that every agent sees it once.
func (c *command) agentFiles() []step {
	root := c.store.Repo.Root
	agents, errA := os.Stat(filepath.Join(root, "AGENTS.md"))
	var res []step
	for _, name := range []string{"CLAUDE.md", ".claude/CLAUDE.md"} {
		file := filepath.Join(root, filepath.FromSlash(name))
		text, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if i, err := os.Stat(file); errA == nil && (imports.Match(text) || err == nil && os.SameFile(i, agents)) {
			continue
		}
		res = append(res, paragraph(file, name))
		break
	}
	if errA == nil || len(res) == 0 {
		res = append(res, paragraph(filepath.Join(root, "AGENTS.md"), "AGENTS.md"))
	}
	return res
}

func paragraph(file, name string) step {
	old, err := os.ReadFile(file)
	verb := "add a paragraph about needl to " + name
	if err != nil {
		verb = "make " + name + " with a paragraph about needl"
	}
	text := string(old)
	if a, b := strings.Index(text, open), strings.Index(text, shut); a >= 0 && b > a {
		if text[a:b]+shut+"\n" == about {
			return step{flag: "agent-file", says: name + " tells agents to use needl"}
		}
		return step{"agent-file", "bring the paragraph about needl in " + name + " up to date", func() error {
			return os.WriteFile(file, []byte(text[:a]+strings.TrimSuffix(about, "\n")+text[b+len(shut):]), 0o644)
		}}
	}
	return step{"agent-file", verb, func() error {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" {
			text += "\n"
		}
		return os.WriteFile(file, []byte(text+about), 0o644)
	}}
}

func (c *command) hook() step {
	r := c.store.Repo
	file, err := r.Run("rev-parse", "--path-format=absolute", "--git-path", "hooks/post-commit")
	if err != nil {
		return step{flag: "hook", says: "can't find git's hooks"}
	}
	short := file
	if rel, err := filepath.Rel(r.Root, file); err == nil && !strings.HasPrefix(rel, "..") {
		short = rel
	}
	old, err := os.ReadFile(file)
	text := string(old)
	switch {
	case strings.Contains(text, "needl settle"):
		return step{flag: "hook", says: "the post-commit hook runs needl"}
	case err != nil:
		return step{"hook", "make " + short + ", which gives drafts to a new commit right away", func() error {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return err
			}
			return os.WriteFile(file, []byte("#!/bin/sh\n"+hookLine+"\n"), 0o755)
		}}
	}
	first, _, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(first, "#!") || !strings.Contains(first, "sh") {
		return step{flag: "hook", says: short + " isn't a shell script. To run needl after a commit, make it call `needl settle`"}
	}
	return step{"hook", "add a line to " + short + ", which gives drafts to a new commit right away", func() error {
		// Right after the first line, because a hook may end with an exit.
		return os.WriteFile(file, []byte(first+"\n"+hookLine+"\n"+strings.TrimPrefix(text, first+"\n")), 0o755)
	}}
}

func (c *command) settings() []step {
	r := c.store.Repo
	var res []step
	rewrite, _ := r.Lines("config", "--get-all", "notes.rewriteRef")
	if slices.Contains(rewrite, note.NotesRef) || slices.Contains(rewrite, "refs/notes/*") {
		res = append(res, step{flag: "git", says: "git keeps the notes when it rewrites commits"})
	} else {
		res = append(res, step{"git", "set notes.rewriteRef, so that git itself keeps the notes when it amends or rebases", func() error {
			_, err := r.Run("config", "--local", "--add", "notes.rewriteRef", note.NotesRef)
			return err
		}})
	}
	remotes, _ := r.Lines("remote")
	for _, remote := range remotes {
		key := "remote." + remote + ".fetch"
		// With stars, because git fetch fails if a ref without one isn't there.
		spec := "+" + note.NotesRef + "*:" + note.NotesRef + "-from/" + remote + "*"
		have, _ := r.Lines("config", "--get-all", key)
		if slices.Contains(have, spec) {
			res = append(res, step{flag: "git", says: "git fetch " + remote + " brings notes"})
			continue
		}
		res = append(res, step{"git", fmt.Sprintf("set %s, so that git fetch and git pull bring notes too", key), func() error {
			_, err := r.Run("config", "--local", "--add", key, spec)
			return err
		}})
	}
	return res
}
