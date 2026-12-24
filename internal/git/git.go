// Package git runs the git command. needl reads and writes everything through it.
package git

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Repo is one working tree of a repository.
type Repo struct {
	Root   string // the working tree
	Dir    string // its git directory; each worktree has its own
	Common string // the git directory that all worktrees share
}

// ErrNoRepo means that a directory isn't inside a git working tree.
var ErrNoRepo = errors.New("not inside a git repository; run `git init` first")

// Open finds the repository that dir is in.
func Open(dir string) (*Repo, error) {
	r := &Repo{Root: dir}
	out, err := r.Run("rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	if err != nil {
		return nil, ErrNoRepo
	}
	f := strings.Split(out, "\n")
	if len(f) < 3 {
		return nil, ErrNoRepo
	}
	return &Repo{Root: filepath.FromSlash(f[0]), Dir: filepath.FromSlash(f[1]), Common: filepath.FromSlash(f[2])}, nil
}

// A hook runs with variables that point git at one index or directory. needl
// finds the repository by itself, so it leaves them out.
func environ() []string {
	var env []string
	for _, kv := range os.Environ() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_PREFIX", "GIT_COMMON_DIR", "GIT_NOTES_REF", "GIT_REFLOG_ACTION":
		default:
			env = append(env, kv)
		}
	}
	return append(env, "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")
}

// Error is a git command that failed, with what it said.
type Error struct {
	Args   []string
	Stderr string
	Code   int
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = fmt.Sprintf("exit code %d", e.Code)
	}
	return "git " + e.Args[0] + ": " + msg
}

func (r *Repo) command(args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-c", "core.quotePath=false"}, args...)...)
	cmd.Dir = r.Root
	cmd.Env = environ()
	return cmd
}

// Pipe runs git with stdin and gives back its output as it is.
func (r *Repo) Pipe(stdin []byte, args ...string) ([]byte, error) {
	cmd := r.command(args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return out.Bytes(), &Error{args, errb.String(), ee.ExitCode()}
		}
		return nil, fmt.Errorf("cannot run git: %w", err)
	}
	return out.Bytes(), nil
}

// Run runs git and gives back its output without the last newline.
func (r *Repo) Run(args ...string) (string, error) {
	out, err := r.Pipe(nil, args...)
	return strings.TrimRight(string(out), "\r\n"), err
}

// Lines runs git and splits its output; no output is no lines.
func (r *Repo) Lines(args ...string) ([]string, error) {
	out, err := r.Run(args...)
	if out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), err
}

// Resolve gives the object a revision names, or "" if there is none.
func (r *Repo) Resolve(rev string) string {
	out, err := r.Run("rev-parse", "--verify", "--quiet", "--end-of-options", rev)
	if err != nil {
		return ""
	}
	return out
}

// Objects reads many objects at once. Missing ones are left out.
func (r *Repo) Objects(specs []string) (map[string][]byte, error) {
	res := make(map[string][]byte, len(specs))
	if len(specs) == 0 {
		return res, nil
	}
	cmd := r.command("cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(specs, "\n") + "\n")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("cannot run git: %w", err)
	}
	rd := bufio.NewReaderSize(out, 1<<16)
	for _, spec := range specs {
		head, err := rd.ReadString('\n')
		if err != nil {
			break
		}
		f := strings.Fields(head)
		// "<oid> <type> <size>" for an object, "<spec> missing" otherwise.
		if len(f) < 3 || strings.HasSuffix(strings.TrimSpace(head), " missing") || strings.HasSuffix(strings.TrimSpace(head), " ambiguous") {
			continue
		}
		n, err := strconv.Atoi(f[len(f)-1])
		if err != nil {
			continue
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(rd, buf); err != nil {
			break
		}
		rd.Discard(1)
		if f[len(f)-2] != "tree" {
			res[spec] = buf
		}
	}
	io.Copy(io.Discard, rd)
	return res, cmd.Wait()
}
