package work

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Publish commits what there is in a worktree and pushes it, and gives the commit. approved: the print of the protected files that the owner
// approved: without it, or with another, they are not published.
func (w *Workspaces) Publish(r config.Repo, m Workspace, message, approved string) (sha string, err error) {
	if m, err = w.open(m, &r); err != nil {
		return "", err
	}
	if text.Trim(message) == "" {
		return "", fail("The commit message is empty")
	}
	err = w.sealed(m, func(s Workspace) (err error) {
		sha, err = w.publishSealed(r, s, message, approved)
		return err
	})
	if err != nil {
		return "", err
	}
	m.Published = &Published{sha, m.Attempt}
	return sha, w.write(m)
}

func (w *Workspaces) publishSealed(r config.Repo, m Workspace, message, approved string) (string, error) {
	seen, err := w.examine(r, m)
	if err != nil {
		return "", err
	}
	if seen.Tampered != "" {
		return "", fail("Not published: the worktree was tampered with (%s)", seen.Tampered)
	}
	// It has a print if there is any protected file.
	if len(seen.Protected) > 0 && (!seen.Approvable || seen.Print != approved) {
		return "", fail("Not published: it touches protected paths: %s", strings.Join(seen.Protected, ", "))
	}
	if len(seen.Protected) > 0 {
		if err := ownCopies(m.Dir, seen.Protected); err != nil {
			return "", err
		}
		if now, _ := printFiles(m.Dir, seen.Protected); now != approved {
			return "", fail("Not published: the protected files changed while it was being published")
		}
	}
	head, err := w.headRef(m.GitDir)
	if err != nil {
		return "", err
	}
	if head != "refs/heads/"+m.Branch {
		return "", fail("Not published: HEAD is on %s, not on %s", cmp.Or(head, "a detached commit"), m.Branch)
	}
	index, err := list(w.git(inWorktree(m, seen.base, "ls-files", "-s", "-z")))
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(index, isSubmodule) {
		return "", fail("Not published: %s", noSubmodules)
	}
	before, err := w.headSHA(m.GitDir)
	if err != nil {
		return "", err
	}
	joined, clashed, err := w.joined(r, m, before)
	if err != nil {
		return "", err
	}
	if marked, err := w.marked(m, seen.base, clashed); err != nil {
		return "", err
	} else if len(marked) > 0 {
		return "", fail("Not published: these files still have the marks of the conflicts: %s", strings.Join(marked, ", "))
	}
	if err := w.commitAll(r, m, seen, message, joined); err != nil {
		// The index as it was, and the files as they are: another try starts clean.
		if _, undo := w.git(inWorktree(m, seen.base, "reset", "-q")); undo != nil {
			return "", fmt.Errorf("%w (and the index could not be cleaned: %w)", err, undo)
		}
		return "", err
	}
	// What was committed is what the owner looked at: the files still have the print that he approved, also those that are now as in the base, and
	// the commit has nothing else in them.
	if len(seen.Protected) > 0 {
		again, err := w.examine(r, m, seen.Protected...)
		if err != nil {
			return "", err
		}
		if !again.Approvable || again.Print != seen.Print || slices.ContainsFunc(again.dirty, protectedBy(rulesOf(r))) {
			undone := ""
			if _, err := w.git(inWorktree(m, seen.base, "reset", "-q", before)); err != nil {
				undone = fmt.Sprintf(" (and the commit could not be undone: %v)", err)
			}
			return "", fail("Not published: the protected files changed while it was being published%s", undone)
		}
	}
	order := inWorktree(m, seen.base, "push", "--no-verify", "--no-follow-tags", "--recurse-submodules=no", "origin", "HEAD:refs/heads/"+m.Branch)
	order.env = append(os.Environ(), "LC_ALL=C") // why it was refused is only in its words, which git translates
	push, err := w.git(order, 1)
	if err != nil {
		return "", err
	}
	if push.Code != 0 {
		said := strings.ToLower(cmp.Or(push.Stderr, push.Stdout))
		if strings.Contains(said, "non-fast-forward") || strings.Contains(said, "fetch first") {
			return "", fail("Could not publish %s: the remote branch has commits that this worktree does not have. Detail: %s\n\n%s", m.Branch, push.Said(), w.howToJoin(r, m))
		}
		return "", fmt.Errorf(`"git push" failed (code %d): %s`, push.Code, push.Said())
	}
	return w.headSHA(m.GitDir)
}

var aChange = regexp.MustCompile(`^:(\d+) (\d+) \w+ \w+ ([A-Z])\d*$`)

// Commits what the inspection saw, and nothing else. joined: in the merge that is there, which has the marks of its conflicts and must not go out.
func (w *Workspaces) commitAll(r config.Repo, m Workspace, seen look, message string, joined bool) error {
	if _, err := w.git(inWorktree(m, seen.base, "add", "-A", "--", ".", ":(exclude,top,icase)"+config.OutcomeFile)); err != nil {
		return err
	}
	raw, err := w.git(inWorktree(m, seen.base, "diff", "--cached", "--raw", "--no-renames", "-z", "--ignore-submodules=none", "--no-ext-diff", "--no-textconv", "HEAD", "--"))
	if err != nil {
		return err
	}
	var staged []string
	deleted := 0
	for words := strings.Split(raw.Stdout, "\x00"); len(words) > 1; words = words[2:] {
		change, path := aChange.FindStringSubmatch(words[0]), words[1]
		if change == nil {
			return fmt.Errorf(`"git diff --raw" returned something unexpected: %s`, text.Cut(words[0], 100))
		}
		if change[1] == "160000" || change[2] == "160000" {
			return fail("Not published: %s is a submodule (mode 160000)", path)
		}
		if change[3] == "D" {
			deleted++
		}
		staged = append(staged, path)
	}
	// Those that git staged and nobody wants, in its order.
	unwanted := func(is func(path string) bool) string {
		return strings.Join(slices.DeleteFunc(slices.Clone(staged), func(path string) bool { return !is(path) }), ", ")
	}
	if paths := unwanted(func(path string) bool { return IsProtected(path, rulesOf(r)) && !slices.Contains(seen.Protected, path) }); paths != "" {
		return fail("Not published: it staged protected paths: %s", paths)
	}
	allowed := map[string]bool{}
	for _, path := range slices.Concat(seen.Changed, seen.dirty) {
		allowed[path] = true
	}
	if paths := unwanted(func(path string) bool { return isOutcome(path) || !allowed[path] }); paths != "" {
		return fail("Not published: it staged paths that the inspection did not see: %s", paths)
	}
	tracked, err := list(w.git(inWorktree(m, seen.base, "ls-tree", "-r", "-z", "--name-only", "HEAD")))
	if err != nil {
		return err
	}
	if len(tracked) > 0 && deleted >= len(tracked) {
		return fail("Not published: the change deletes every file in the repository")
	}
	if len(staged) == 0 && !joined {
		return nil
	}
	args := []string{"commit", "--quiet", "--no-verify", "--no-signoff", "-m", message}
	if joined {
		args = append(args, "--amend")
	}
	_, err = w.git(inWorktree(m, seen.base, args...))
	return err
}

// HasUnpublished says whether something would be lost with the worktree: changes, commits that are not on GitHub, or one that cannot be trusted. It
// only looks, and somebody may be there: the folder stays in its place.
func (w *Workspaces) HasUnpublished(r config.Repo, m Workspace) (bool, error) {
	m, err := w.open(m, &r)
	if err != nil {
		return false, err
	}
	there, err := onDisk(m.Dir)
	if err != nil {
		return false, err
	}
	if !there {
		return w.leftInBranch(r, m)
	}
	seen, err := w.examine(r, m)
	if err != nil || seen.Tampered != "" || len(seen.dirty) > 0 {
		return true, err
	}
	head, err := w.headSHA(m.GitDir)
	return head != cmp.Or(m.publishedSHA(), seen.base), err
}

// Whether there are commits that are not on GitHub in the branch of a folder that is gone, by hand or in a Remove that was cut.
func (w *Workspaces) leftInBranch(r config.Repo, m Workspace) (bool, error) {
	known, err := onDisk(m.GitDir)
	if err != nil {
		return false, err
	}
	var tip string
	if known {
		tip, err = w.headSHA(m.GitDir)
	} else {
		tip, err = w.sha(r, "refs/heads/"+m.Branch)
	}
	if err != nil || tip == "" {
		return false, err
	}
	base := m.publishedSHA()
	if base == "" && known {
		base, err = w.mergeBase(r, m)
	} else if base == "" {
		base, err = line(w.git(inRepo(r, "merge-base", mainOf(r), tip)))
	}
	return tip != base, err
}

// ownCopies puts in place of some files a copy of each: a process that had one open for writing goes on with the old one, which is nowhere now. By
// its path it cannot write in the sealed folder.
func ownCopies(dir string, paths []string) error {
	apart := dir + ".copy"
	defer func() { _ = os.Remove(apart) }()
	for _, path := range paths {
		at := filepath.Join(dir, path)
		raw, info, err := readSome(at, maxApproved)
		if oneOf(err, syscall.ENOENT, syscall.ENOTDIR, syscall.ELOOP) { // it is not there, or it is a link: nobody has it open
			continue
		}
		if err == nil && len(raw) > maxApproved {
			err = errors.New("it is too big")
		}
		_ = os.Remove(apart) // of a try that was cut
		if err == nil {
			err = os.WriteFile(apart, raw, 0o600)
		}
		if err == nil {
			err = os.Chmod(apart, info.Mode().Perm())
		}
		if err == nil {
			err = rename(apart, at)
		}
		if err != nil {
			return fail("Not published: %s could not be replaced with a copy of it: %v", path, err)
		}
	}
	return nil
}
