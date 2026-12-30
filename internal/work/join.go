package work

import (
	"slices"
	"strings"

	"agent-desk/internal/config"
)

// Join brings the base branch into the worktree of a pull request that has conflicts with it, and gives the files to solve, which have what each side
// says. The merge is a commit of the worktree until Publish puts in it what the agent did. If one is there already it goes on with that. With work of
// its own that is not on GitHub, or no conflicts, everything stays as it is.
func (w *Workspaces) Join(r config.Repo, m Workspace, conflicts bool) (paths []string, err error) {
	if m, err = w.open(m, &r); err != nil {
		return nil, err
	}
	err = w.sealed(m, func(s Workspace) (err error) {
		paths, err = w.join(r, s, conflicts)
		return err
	})
	return paths, err
}

func (w *Workspaces) join(r config.Repo, m Workspace, conflicts bool) ([]string, error) {
	head, err := w.headSHA(m.GitDir)
	if err != nil {
		return nil, err
	}
	if joined, paths, err := w.joined(r, m, head); err != nil || joined || !conflicts {
		return paths, err
	}
	seen, err := w.examine(r, m)
	if err != nil || seen.Tampered != "" || len(seen.dirty) > 0 || head != m.publishedSHA() { // Inspect says it better
		return nil, err
	}
	base, err := w.sha(r, mainOf(r))
	if err != nil || base == seen.base {
		return nil, err
	}
	tree, paths, err := w.mergeOf(m, seen.base, head, base)
	if err != nil {
		return nil, err
	}
	// The print of what the owner approved would be another one, and the agent cannot change it.
	moved, err := list(w.git(inWorktree(m, seen.base, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", head, tree, "--")))
	if err != nil {
		return nil, err
	}
	closed := slices.DeleteFunc(moved, func(path string) bool { return !slices.Contains(seen.Protected, path) })
	if closed = only(protectedBy(rulesOf(r)), closed, paths); len(closed) > 0 {
		return nil, fail("This pull request and %s both change protected files, and only you can bring them together, on GitHub: %s", r.Base, strings.Join(closed, ", "))
	}
	// Whole or not at all: the folder is never in the middle of a merge.
	merge, err := w.commit(inWorktree(m, seen.base, "commit-tree", tree, "-p", head, "-p", base, "-m", "chore: merge "+r.Base))
	if err != nil {
		return nil, err
	}
	_, err = w.git(inWorktree(m, seen.base, "merge", "--ff-only", "--quiet", merge))
	return paths, err
}

// joined says whether the worktree is at a merge of Join that is not on GitHub yet, and which files had conflicts.
func (w *Workspaces) joined(r config.Repo, m Workspace, head string) (bool, []string, error) {
	if m.Published == nil || m.Published.SHA == head {
		return false, nil, nil
	}
	raw, err := line(w.git(inGitDir(m.GitDir, "rev-list", "--parents", "--max-count=1", head)))
	if err != nil {
		return false, nil, err
	}
	is := strings.Fields(raw)
	if len(is) != 3 || is[1] != m.publishedSHA() {
		return false, nil, nil
	}
	if of, err := w.git(inGitDir(m.GitDir, "merge-base", "--is-ancestor", is[2], mainOf(r)), 1); err != nil || of.Code != 0 {
		return false, nil, err
	}
	_, paths, err := w.mergeOf(m, is[2], is[1], is[2])
	return true, paths, err
}

// What a merge of two commits gives, with the marks of its conflicts, and the files that have any. It touches nothing.
func (w *Workspaces) mergeOf(m Workspace, attributes, ours, theirs string) (tree string, paths []string, err error) {
	all, err := list(w.git(inWorktree(m, attributes, "merge-tree", "--write-tree", "--no-messages", "--name-only", "-z", ours, theirs), 1))
	if err != nil {
		return "", nil, err
	}
	if len(all) == 0 || !aCommit.MatchString(all[0]) {
		return "", nil, fail("The merge could not be worked out")
	}
	return all[0], slices.Clip(all[1:]), nil
}

// Those of some files that still have the marks of a conflict.
func (w *Workspaces) marked(m Workspace, base string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	args := []string{"grep", "--name-only", "-z", "-I", "-E", "-e", "^(<{7}|>{7}) ", "--"}
	for _, path := range paths {
		args = append(args, ":(top,literal)"+path)
	}
	return list(w.git(inWorktree(m, base, args...), 1))
}
