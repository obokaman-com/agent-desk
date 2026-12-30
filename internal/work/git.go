package work

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

// Hooks and fsmonitor are programs that the repo, or an agent, could point git at: they are never run.
var safe = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}

// Trees can be big and computers slow: git must never be killed halfway.
const gitTimeout = 2 * time.Minute

// order is something to ask git, by the name that its error says.
type order struct {
	name string
	args []string
	dir  string
	env  []string
}

// In the repo of the owner.
func inRepo(r config.Repo, args ...string) order {
	return order{name: args[0], args: slices.Concat([]string{"-C", r.Path}, safe, args)}
}

// In what git keeps of a worktree, which its agent cannot write: nothing of the worktree is read.
func inGitDir(gitDir string, args ...string) order {
	return order{name: args[0], args: slices.Concat([]string{"--git-dir", gitDir}, safe, []string{"--no-optional-locks"}, args)}
}

// In a worktree. The attributes, which can name programs too, are those of the base, and never of files that the agent can write.
func inWorktree(m Workspace, base string, args ...string) order {
	flags := slices.Concat([]string{"--git-dir", m.GitDir, "--work-tree", m.Dir}, safe, []string{"--attr-source=" + base, "--no-optional-locks"})
	return order{name: args[0], args: append(flags, args...), dir: m.Dir}
}

// git runs an order. The codes in ok, besides 0, are answers and not errors.
func (w *Workspaces) git(o order, ok ...int) (host.Result, error) {
	r, err := w.run(host.Command{Name: "git", Args: o.args, Dir: o.dir, Env: o.env, Timeout: gitTimeout})
	if err == nil && r.Code != 0 && !slices.Contains(ok, r.Code) {
		err = fmt.Errorf(`"git %s" failed (code %d): %s`, o.name, r.Code, r.Said())
	}
	return r, err
}

// What git answers in one line.
func line(r host.Result, err error) (string, error) { return text.Trim(r.Stdout), err }

// What git answers in a list, with -z.
func list(r host.Result, err error) ([]string, error) {
	return slices.DeleteFunc(strings.Split(r.Stdout, "\x00"), func(s string) bool { return s == "" }), err
}

// The branch that is trusted, as the clone keeps it: every attempt starts from it.
func mainOf(r config.Repo) string { return "origin/" + r.Base }

func onGitHub(branch string) string { return "refs/remotes/origin/" + branch }

// The commit of a ref, and nothing if there is none.
func (w *Workspaces) sha(r config.Repo, ref string) (string, error) {
	return line(w.git(inRepo(r, "rev-parse", "--verify", "--quiet", ref), 1))
}

// The commit that git answers.
func (w *Workspaces) commit(o order) (string, error) {
	sha, err := line(w.git(o))
	if err == nil && !aCommit.MatchString(sha) {
		err = fmt.Errorf(`"git %s" returned something unexpected: %s`, o.name, text.Cut(sha, 100))
	}
	return sha, err
}

func (w *Workspaces) headSHA(gitDir string) (string, error) {
	return w.commit(inGitDir(gitDir, "rev-parse", "--verify", "HEAD"))
}

// Where a worktree leaves the branch that is trusted.
func (w *Workspaces) mergeBase(r config.Repo, m Workspace) (string, error) {
	return w.commit(inGitDir(m.GitDir, "merge-base", mainOf(r), "HEAD"))
}

// The branch a worktree is on, whole, and nothing if it is on none.
func (w *Workspaces) headRef(gitDir string) (string, error) {
	return line(w.git(inGitDir(gitDir, "symbolic-ref", "-q", "HEAD"), 1))
}

// The branches of the issue with commits that are neither in the trusted one nor on GitHub.
func (w *Workspaces) ownBranches(r config.Repo, issue int, old *Workspace) ([]string, error) {
	heads, err := w.git(inRepo(r, "for-each-ref", "--format=%(refname:lstrip=2)", fmt.Sprintf("refs/heads/agent/%d-*", issue)))
	if err != nil {
		return nil, err
	}
	var own []string
	for branch := range strings.SplitSeq(heads.Stdout, "\n") {
		if branch == "" {
			continue
		}
		remote, err := w.sha(r, onGitHub(branch))
		if err != nil {
			return nil, err
		}
		known := []string{onGitHub(r.Base), remote}
		if old != nil && old.Branch == branch {
			known = append(known, old.publishedSHA())
		}
		args := slices.Concat([]string{"rev-list", "--max-count=1", "refs/heads/" + branch, "--not"}, known)
		one, err := line(w.git(inRepo(r, slices.DeleteFunc(args, func(s string) bool { return s == "" })...)))
		if err != nil {
			return nil, err
		}
		if one != "" {
			own = append(own, branch)
		}
	}
	return own, nil
}

// Where the commits are that a new folder on that branch leaves out. The last branch that was used goes first.
func leftOut(branch string, old *Workspace, own []string) string {
	if old != nil && old.Branch != branch && slices.Contains(own, old.Branch) {
		return old.Branch
	}
	for _, b := range own {
		if b != branch {
			return b
		}
	}
	return ""
}

// ---- the worktrees that git knows ----

// The folder where it keeps them.
func (w *Workspaces) registry(r config.Repo) (string, error) {
	common, err := line(w.git(inRepo(r, "rev-parse", "--path-format=absolute", "--git-common-dir")))
	return filepath.Join(common, "worktrees"), err
}

// What git keeps of the worktree in a folder, which may be gone, and nothing if it does not know it. The .git of the worktree is not asked.
func (w *Workspaces) findGitDir(r config.Repo, dir string) (string, error) {
	registry, err := w.registry(r)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(registry)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	real, err := gitFileOf(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		gitDir := filepath.Join(registry, e.Name())
		pointer, err := pointerOf(gitDir)
		if oneOf(err, syscall.ENOENT, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return "", err
		}
		if pointer == filepath.Join(dir, ".git") || pointer == real {
			return gitDir, nil
		}
	}
	return "", nil
}

// Where git writes what the .git of a worktree is, with no links in the way.
func gitFileOf(dir string) (string, error) {
	parent, err := filepath.EvalSymlinks(filepath.Dir(dir))
	return filepath.Join(parent, filepath.Base(dir), ".git"), err
}

// The worktree that something git keeps is of, by its .git.
func pointerOf(gitDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(gitDir, "gitdir"))
	return text.Trim(string(raw)), err
}

// owns makes it an error that what git keeps of a worktree is not in the repo: another one with the same short name has its folders where this one
// does. Git is only asked where it keeps them when it is not the usual place.
func (w *Workspaces) owns(r config.Repo, m Workspace) error {
	gitDir := filepath.Clean(m.GitDir)
	if strings.HasPrefix(gitDir, filepath.Join(r.Path, ".git", "worktrees")+"/") {
		return nil
	}
	registry, err := w.registry(r)
	if err == nil && !strings.HasPrefix(gitDir, registry+"/") {
		err = fail("The worktree %s does not belong to %s: git keeps it in %s, not in %s", m.Dir, r.Name, m.GitDir, registry)
	}
	return err
}

// Git no longer knows the worktree.
func forget(m Workspace) error {
	pointer, err := pointerOf(m.GitDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if pointer != filepath.Join(m.Dir, ".git") {
		if real, err := gitFileOf(m.Dir); err != nil {
			return err
		} else if pointer != real {
			return fail("The record %s points to %s, not to %s", m.GitDir, pointer, m.Dir)
		}
	}
	return os.RemoveAll(m.GitDir)
}
