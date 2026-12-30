package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

const maxPatch = 200 << 10

// Protected is what the owner sees of the protected files before he approves them. Patch: only if he can.
type Protected struct {
	Paths        []string
	Patch, Print string
	Approvable   bool
}

// Changing is the error of a worktree that something was writing in while it was looked at.
type Changing struct{ Why string }

func (c Changing) Error() string { return c.Why }

// Review shows the protected files as the owner will see them, without moving the folder: he may be in it.
func (w *Workspaces) Review(r config.Repo, m Workspace) (Protected, error) {
	m, err := w.open(m, &r)
	if err != nil {
		return Protected{}, err
	}
	if top, err := topProblem(m.Dir); err != nil || top != "" {
		return Protected{}, err
	}
	seen, err := w.examine(r, m)
	if err != nil || seen.Tampered != "" || len(seen.Protected) == 0 {
		return Protected{}, err
	}
	shown := Protected{Paths: seen.Protected, Print: seen.Print, Approvable: seen.Approvable}
	if !seen.Approvable {
		return shown, nil
	}
	patch, err := w.patchOf(m, seen.base, seen.Protected)
	if err != nil {
		return Protected{}, err
	}
	again, err := w.examine(r, m)
	if err != nil {
		return Protected{}, err
	}
	if again.Print != seen.Print || !slices.Equal(again.Protected, seen.Protected) {
		return Protected{}, Changing{"The protected files are being changed right now"}
	}
	if len(patch) > maxPatch {
		shown.Approvable = false
		return shown, nil
	}
	shown.Patch = patch
	return shown, nil
}

// The patch of some paths, from the base to what they are now, also of those that are new or deleted, and always as text. It is made in an index
// of its own: neither the real one nor the files are touched.
func (w *Workspaces) patchOf(m Workspace, base string, paths []string) (patch string, err error) {
	dir, err := os.MkdirTemp("", "desk-review-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	apart := func(args ...string) (string, error) {
		o := inWorktree(m, base, args...)
		o.env = append(os.Environ(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"), "GIT_LITERAL_PATHSPECS=1",
			"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.quotePath", "GIT_CONFIG_VALUE_0=false")
		r, err := w.git(o)
		return r.Stdout, err
	}
	if _, err := apart("read-tree", base); err != nil {
		return "", err
	}
	if _, err := apart(slices.Concat([]string{"update-index", "--add", "--remove", "--"}, paths)...); err != nil {
		return "", err
	}
	return apart(slices.Concat([]string{"diff", "--cached", "--no-renames", "--no-ext-diff", "--no-textconv", "--text", "--no-color", "--ignore-submodules=none",
		"--src-prefix=a/", "--dst-prefix=b/", base, "--"}, paths)...)
}

// TakeOut writes what some paths are in the base, in a folder that is made for it. Nothing of a worktree is read.
func (w *Workspaces) TakeOut(r config.Repo, base string, paths []string, to string) error {
	if w.untouched {
		return errUntouched
	}
	if !aCommit.MatchString(base) {
		return fail("Invalid base")
	}
	return w.takeOut(r, base, to, func(ask func(input *string, args ...string) (string, error)) error {
		there, err := ask(nil, "ls-files", "-z")
		if err != nil {
			return err
		}
		inBase, wanted := map[string]bool{}, ""
		for path := range strings.SplitSeq(there, "\x00") {
			inBase[path] = true
		}
		for _, path := range paths {
			if inBase[path] {
				wanted += path + "\x00"
			}
		}
		_, err = ask(&wanted, "checkout-index", "--prefix="+to+"/", "-z", "--stdin")
		return err
	})
}

// TakeBranch writes all that the trusted branch has, as the copy knows it, in a folder that is made for it. Nothing that is only on this computer
// goes there, like the keys that the owner has in a file that git ignores.
func (w *Workspaces) TakeBranch(r config.Repo, to string) error {
	if w.untouched {
		return errUntouched
	}
	ref, err := refOf(w.run, r.Path, r.Base)
	if err != nil {
		return err
	}
	return w.takeOut(r, ref, to, func(ask func(input *string, args ...string) (string, error)) error {
		_, err := ask(nil, "checkout-index", "--all", "--prefix="+to+"/")
		return err
	})
}

// takeOut makes a folder and lets write do it, with a git that has what there is at from in an index of its own.
func (w *Workspaces) takeOut(r config.Repo, from, to string, write func(ask func(input *string, args ...string) (string, error)) error) (err error) {
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "desk-base-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	ask := func(input *string, args ...string) (string, error) {
		r, err := w.run(host.Command{
			Name: "git", Args: slices.Concat([]string{"-C", r.Path}, safe, []string{"--attr-source=" + from}, args),
			Env: append(os.Environ(), "GIT_INDEX_FILE="+filepath.Join(dir, "index")), Input: input, Timeout: gitTimeout,
		})
		if err == nil && r.Code != 0 {
			err = fmt.Errorf(`"git %s" failed (code %d): %s`, args[0], r.Code, text.Cut(text.Trim(r.Stderr), 300))
		}
		return r.Stdout, err
	}
	if _, err := ask(nil, "read-tree", from); err != nil {
		return err
	}
	return write(ask)
}
