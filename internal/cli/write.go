package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kavishsathia/needl/internal/anchor"
	"github.com/kavishsathia/needl/internal/note"
)

func (c *command) noWords(max int, usage string) error {
	if len(c.words) > max {
		return fmt.Errorf("didn't expect %q. Put quotes around text with spaces\n\n%s", c.words[max], help[usage])
	}
	return nil
}

// rests turns --rests-on into ids. An idea that waits as a draft on another
// branch comes along, since somebody asked for it by name.
func (c *command) rests(flag string) ([]string, error) {
	var res []string
	for _, v := range c.all(flag) {
		for _, id := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
			s, err := c.find(id)
			if err != nil && c.book.Notes[id] == nil && c.store.Knows(id) {
				if _, err = c.book.Bring(id, false); err == nil {
					fmt.Fprintf(c.err, "%s was on another branch; it is on this one too now\n", id)
					if err = c.load(); err == nil {
						s, err = c.find(id)
					}
				}
			}
			if err != nil {
				return nil, err
			}
			if !slices.Contains(res, s.ID) {
				res = append(res, s.ID)
			}
		}
	}
	return res, nil
}

func nonEmpty(in []string) []string {
	return slices.DeleteFunc(slices.Clone(in), func(s string) bool { return strings.TrimSpace(s) == "" })
}

func checkTitle(t string) error {
	switch {
	case t == "":
		return errors.New("--title is missing. The reason in a few words, as a heading: \"Median, because ages are skewed\"")
	case strings.Contains(t, "\n"):
		return errors.New("--title has to be one line. The rest goes into --why")
	case len([]rune(t)) > 100:
		return fmt.Errorf("--title is %d characters long. Keep it under 100 and put the rest into --why", len([]rune(t)))
	}
	return nil
}

// where captures FILE:LINES from the words and --at and --to.
func (c *command) where(cmd string) (*anchor.Code, error) {
	if len(c.words) == 0 {
		if c.has("at") {
			return nil, errors.New("--at needs a file: needl " + cmd + " FILE --at \"...\"")
		}
		return nil, nil
	}
	if err := c.noWords(1, cmd); err != nil {
		return nil, err
	}
	return c.place(c.words[0], c.get("at"), c.get("to"))
}

func (c *command) add() error {
	code, err := c.where("add")
	if err != nil {
		return err
	}
	if code == nil {
		return fmt.Errorf("which lines is it about? For an idea that isn't about lines use `needl idea`\n\n%s", help["add"])
	}
	return c.write(code, &note.Text{})
}

func (c *command) idea() error {
	if err := c.noWords(0, "idea"); err != nil {
		return err
	}
	return c.write(nil, &note.Text{})
}

func (c *command) decide() error {
	code, err := c.where("decide")
	if err != nil {
		return err
	}
	d := &note.Decision{Question: c.get("question")}
	if d.Question == "" {
		return fmt.Errorf("--question is missing: what had to be decided?\n\n%s", help["decide"])
	}
	if len(c.all("chose")) != 1 {
		return errors.New("give one --chose \"NAME: why\"")
	}
	if len(nonEmpty(c.all("instead"))) == 0 {
		return errors.New("--instead is missing. A decision needs at least one alternative that you turned down, and why: --instead \"mean: pulled up by outliers\".\nIf there was none, it is a note: needl add")
	}
	if err := c.options(d, codeLines(code)); err != nil {
		return err
	}
	return c.write(code, &note.Text{Decision: d})
}

func codeLines(code *anchor.Code) []string {
	if code == nil {
		return nil
	}
	return code.Lines()
}

// options puts --chose and --instead into a decision.
func (c *command) options(d *note.Decision, code []string) error {
	put := func(flag, v string) (string, error) {
		name, why, ok := strings.Cut(v, ": ")
		if !ok {
			if name, why, ok = strings.Cut(v, ":"); strings.HasSuffix(name, "00") {
				ok = false // it is a time: "readings from 00:00 on"
			}
		}
		name, why = strings.TrimSpace(name), strings.TrimSpace(why)
		if !ok || name == "" || strings.Contains(name, "\n") {
			return "", fmt.Errorf("--%s needs a name and a reason with a colon between them: --%s \"median: a few very old patients pull the mean up\"", flag, flag)
		}
		if len([]rune(name)) > 80 {
			return "", fmt.Errorf("--%s: %q is long for a name. The researcher picks an alternative by its name, so give it a few words and put the rest after the colon", flag, name)
		}
		if len(words(why)) < 3 {
			return "", fmt.Errorf("--%s %q doesn't say why. The researcher should be able to judge the choice from the reasons alone", flag, v)
		}
		for i, o := range d.Options {
			if strings.EqualFold(o.Name, name) {
				d.Options[i].Because = why
				return o.Name, nil
			}
		}
		d.Options = append(d.Options, note.Option{Name: name, Because: why})
		return name, nil
	}
	if v := c.get("chose"); v != "" {
		name, err := put("chose", v)
		if err != nil {
			return err
		}
		d.Choice = name
	}
	for _, v := range nonEmpty(c.all("instead")) {
		name, err := put("instead", v)
		if err != nil {
			return err
		}
		if name == d.Choice {
			return fmt.Errorf("%q is both chosen and turned down", name)
		}
	}
	return nil
}

// write checks and stores a new note.
func (c *command) write(code *anchor.Code, t *note.Text) error {
	t.Title, t.Why = c.get("title"), c.get("why")
	if t.Decision != nil && t.Title == "" {
		t.Title = t.Decision.Question
	}
	if err := checkTitle(t.Title); err != nil {
		return err
	}
	if t.Decision == nil || t.Why != "" {
		if err := checkWhy("--why", t.Why, t.Title, codeLines(code)); err != nil {
			return err
		}
	}
	if err := c.load(); err != nil {
		return err
	}
	var err error
	if t.Rests, err = c.rests("rests-on"); err != nil {
		return err
	}
	t.Assumes = nonEmpty(c.all("assumes"))
	id, err := c.book.Add(c.by(), t, code)
	if err != nil {
		return err
	}
	if code != nil {
		if out, _ := c.store.Repo.Run("check-ignore", "--", code.Path); out != "" {
			fmt.Fprintf(c.err, "git ignores %s, so this note will never get a commit and stays on this machine\n", code.Path)
		}
	}
	return c.done(id, "added")
}

// done says what happened to a note.
func (c *command) done(id, what string) error {
	if err := c.load(); err != nil {
		return err
	}
	if c.has("json") {
		if s, err := c.find(id); err == nil {
			return c.json(c.record(s))
		}
		return c.json(map[string]string{"id": id, "state": what})
	}
	s, err := c.find(id)
	if err != nil { // retired
		c.printf("%s %s\n", what, id)
		return nil
	}
	c.printf("%s %s  %s  (%s)\n", what, id, s.Note.Text.Title, s.Where())
	for _, r := range s.Reasons {
		c.printf("  still open: %s\n", r.Says)
	}
	return nil
}

func (c *command) one(cmd string) (*note.Status, error) {
	if len(c.words) == 0 {
		return nil, fmt.Errorf("which note?\n\n%s", help[cmd])
	}
	if err := c.load(); err != nil {
		return nil, err
	}
	return c.find(c.words[0])
}

func (c *command) confirm() error {
	if len(c.words) == 0 {
		return fmt.Errorf("which note?\n\n%s", help["confirm"])
	}
	if err := c.load(); err != nil {
		return err
	}
	var sts []*note.Status
	for _, id := range c.words {
		s, err := c.find(id)
		if err != nil {
			return err
		}
		if !slices.Contains(sts, s) {
			sts = append(sts, s)
		}
	}
	if err := c.book.ConfirmAll(c.by(), sts, c.get("because")); err != nil {
		return err
	}
	for _, s := range sts {
		if err := c.done(s.ID, "confirmed"); err != nil {
			return err
		}
	}
	return nil
}

func (c *command) rewrite() error {
	s, err := c.one("rewrite")
	if err != nil {
		return err
	}
	if err := c.noWords(1, "rewrite"); err != nil {
		return err
	}
	if len(c.flags) == 0 {
		return fmt.Errorf("what should it say now?\n\n%s", help["rewrite"])
	}
	n := s.Note
	old, choice := n.Text, n.Choice
	if v := c.get("take"); v != "" {
		if v != "1" && v != "2" || int(v[0]-'0') > len(n.Versions) || len(n.Versions) < 2 {
			return fmt.Errorf("--take picks one of the versions that `needl show %s` lists, and it has %d", n.ID, len(n.Versions))
		}
		old = n.Versions[v[0]-'1'].Text
		if old.Decision != nil {
			choice = old.Decision.Choice
		}
	}
	t := *old
	t.Assumes = slices.Clone(old.Assumes)
	t.Rests = slices.Clone(n.Rests)

	var code *anchor.Code
	if c.has("on") || c.has("at") {
		where := c.get("on")
		if where == "" {
			where = s.Path
		}
		if code, err = c.place(where, c.get("at"), c.get("to")); err != nil {
			return err
		}
	} else if s.Base != nil {
		if !s.Found() {
			return fmt.Errorf("the code of %s is gone. Say which lines it is about now with --on FILE:LINES, or retire it", n.ID)
		}
		code = anchor.Capture(s.Text, s.Match.From, s.Match.To)
	}

	if c.has("title") {
		t.Title = c.get("title")
	}
	if err := checkTitle(t.Title); err != nil {
		return err
	}
	if c.has("why") {
		t.Why = c.get("why")
		if t.Decision == nil || t.Why != "" {
			if err := checkWhy("--why", t.Why, t.Title, codeLines(code)); err != nil {
				return err
			}
		}
	}
	if c.has("assumes") {
		t.Assumes = nonEmpty(c.all("assumes"))
	}
	if c.has("rests-on") {
		if t.Rests, err = c.rests("rests-on"); err != nil {
			return err
		}
		if slices.Contains(t.Rests, n.ID) {
			return errors.New("a note can't rest on itself")
		}
	}
	if c.has("question") || c.has("chose") || c.has("instead") || c.has("because") {
		d := &note.Decision{Question: t.Title}
		if old.Decision != nil {
			d.Question = old.Decision.Question
			d.Options = slices.Clone(old.Decision.Options)
			d.Choice = choice
		}
		if q := c.get("question"); q != "" {
			d.Question = q
		}
		if err := c.options(d, codeLines(code)); err != nil {
			return err
		}
		if d.Choice == "" || len(d.Options) < 2 {
			return errors.New("a decision needs --chose \"NAME: why\" and --instead \"NAME: why not\"")
		}
		if b := c.get("because"); b != "" {
			if len(words(b)) < 3 {
				return fmt.Errorf("--because %q doesn't say why", b)
			}
			for i := range d.Options {
				if d.Options[i].Name == d.Choice {
					d.Options[i].Because = b
				}
			}
		}
		// What was chosen before was explained as a choice. Unless there are new
		// words for it, say that these are the old ones.
		if o := old.Decision; o != nil && o.Choice != d.Choice {
			for i := range d.Options {
				for _, was := range o.Options {
					if was.Name == o.Choice && d.Options[i] == was {
						d.Options[i].Because = "chosen at first: " + was.Because
					}
				}
			}
		}
		t.Decision = d
	} else if t.Decision != nil {
		d := *t.Decision
		d.Choice = choice
		t.Decision = &d
	}
	if err := c.book.Rewrite(c.by(), n, &t, code); err != nil {
		return err
	}
	return c.done(n.ID, "rewritten")
}

func (c *command) retire() error {
	s, err := c.one("retire")
	if err != nil {
		return err
	}
	if len(words(c.get("because"))) < 2 {
		return fmt.Errorf("say why nobody needs %s (“%s”) any more: --because \"...\"", s.ID, s.Note.Text.Title)
	}
	for _, id := range c.words {
		s, err := c.find(id)
		if err != nil {
			return err
		}
		if err := c.book.Retire(c.by(), s.Note, c.get("because")); err != nil {
			return err
		}
		if len(s.UsedBy) > 0 && !c.has("json") {
			c.printf("%d %s on it and %s in the backlog now\n", len(s.UsedBy), some(len(s.UsedBy), "note rests", "notes rest"), some(len(s.UsedBy), "is", "are"))
		}
		if err := c.done(s.ID, "retired"); err != nil {
			return err
		}
	}
	return nil
}

func some(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

func (c *command) pick() error {
	s, err := c.one("pick")
	if err != nil {
		return err
	}
	if len(c.words) < 2 {
		return fmt.Errorf("which alternative?\n\n%s", help["pick"])
	}
	if err := c.book.Choose(c.by(), s.Note, strings.Join(c.words[1:], " "), c.get("because")); err != nil {
		return err
	}
	return c.done(s.ID, "picked")
}

func (c *command) question() error {
	s, err := c.one("question")
	if err != nil {
		return err
	}
	if err := c.book.Question(c.by(), s.Note, strings.Join(c.words[1:], " ")); err != nil {
		return err
	}
	return c.done(s.ID, "questioned")
}

func (c *command) link() error {
	s, err := c.one("link")
	if err != nil {
		return err
	}
	if err := c.noWords(1, "link"); err != nil {
		return err
	}
	rests, err := c.rests("rests-on")
	if err != nil {
		return err
	}
	if s, err = c.find(s.ID); err != nil {
		return err
	}
	var drops []string
	for _, d := range c.all("drop") {
		if !slices.Contains(s.Rests, d) {
			return fmt.Errorf("%s doesn't rest on %s", s.ID, d)
		}
		drops = append(drops, d)
	}
	if len(rests)+len(drops) == 0 {
		return fmt.Errorf("link it to what?\n\n%s", help["link"])
	}
	if err := c.book.Link(c.by(), s.Note, rests, drops); err != nil {
		return err
	}
	return c.done(s.ID, "linked")
}

func (c *command) bring() error {
	if len(c.words) != 1 {
		return fmt.Errorf("bring what?\n\n%s", help["bring"])
	}
	if err := c.load(); err != nil {
		return err
	}
	res, err := c.book.Bring(c.words[0], c.has("all"))
	if err != nil {
		return err
	}
	if c.has("json") {
		return c.json(res)
	}
	if err := c.load(); err != nil {
		return err
	}
	for _, id := range res.Notes {
		if s, err := c.find(id); err == nil {
			c.printf("brought %s  %s  (%s)\n", id, s.Note.Text.Title, s.Where())
		}
	}
	if len(res.Notes) == 0 {
		c.printf("nothing to bring from %s\n", c.words[0])
	}
	if n := len(res.Left); n > 0 {
		c.printf("%d %s there, because %s code isn't here: %s\nTake one along by its id, or all of them with --all\n",
			n, some(n, "note stays", "notes stay"), some(n, "its", "their"), strings.Join(res.Left, " "))
	}
	return nil
}

func (c *command) leave() error {
	if len(c.words) != 1 {
		return fmt.Errorf("leave what?\n\n%s", help["leave"])
	}
	if err := c.load(); err != nil {
		return err
	}
	n, err := c.book.Leave(c.words[0])
	if err != nil {
		return err
	}
	c.printf("%d %s there\n", n, some(n, "note stays", "notes stay"))
	return nil
}

func (c *command) sync() error {
	remote := "origin"
	if len(c.words) > 0 {
		remote = c.words[0]
	}
	if err := c.store.Settle(); err != nil {
		return err
	}
	res, err := c.store.Sync(remote)
	if err != nil {
		return err
	}
	if err := c.load(); err != nil {
		return err
	}
	if c.has("json") {
		return c.json(res)
	}
	switch {
	case res.Got == 0 && res.Sent == 0:
		c.printf("already in step with %s\n", remote)
	default:
		c.printf("%d new from %s, %d sent\n", res.Got, remote, res.Sent)
	}
	if res.Drafts > 0 {
		c.printf("%d %s until your next commit\n", res.Drafts, some(res.Drafts, "draft stays here", "drafts stay here"))
	}
	return nil
}
