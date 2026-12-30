package work

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// A process that a session started outlives it, and may go on writing in the worktree. The sandbox only lets it write at that path, so the folder
// is taken away from there while the engine works on it: git, the checks and what is deleted only ever see the sealed one. Every exported method
// puts back first what an engine that fell left sealed, but for those of an Untouched.

// Stuck is the error of a worktree that is whole in the sealed place and cannot go back to its own.
type Stuck struct{ Dir, Place, Why string } // no Why: something keeps writing in Dir

func (s Stuck) Error() string {
	if s.Why == "" {
		return fmt.Sprintf("A process left by the session is still writing to %s, so the work folder cannot go back there: it has to be ended. The work is safe in %s.", s.Dir, s.Place)
	}
	return fmt.Sprintf("Could not move the work folder back to %s: %s. The work is safe in %s.", s.Dir, s.Why, s.Place)
}

// Aside is the error of a worktree that is sealed, for an engine that only looks: nothing can be said of what is in it.
type Aside struct{ Dir string }

func (a Aside) Error() string { return fmt.Sprintf("The work folder %s is set aside", a.Dir) }

var errUntouched = errors.New("an engine that only looks does nothing with a worktree")

// The error of what was done in the sealed place, said with the place that the owner knows.
type unsealed struct {
	why string
	error
}

func (u unsealed) Error() string { return u.why }
func (u unsealed) Unwrap() error { return u.error }

func (w *Workspaces) sealedPlace(dir string) string {
	return filepath.Join(filepath.Dir(w.root), "sealed", strings.TrimPrefix(dir, w.root))
}

// sealed does something with the worktree where nobody can reach it, and puts it back.
func (w *Workspaces) sealed(m Workspace, do func(Workspace) error) error {
	top, err := topProblem(m.Dir)
	if err != nil {
		return err
	}
	if top != "" {
		return fail("The worktree was tampered with (%s)", top)
	}
	dir, place := m.Dir, w.sealedPlace(m.Dir)
	if err := os.MkdirAll(filepath.Dir(place), 0o700); err != nil {
		return err
	}
	if err := w.rename(dir, place); err != nil {
		return err
	}
	m.Dir = place
	if err := do(m); err != nil {
		why := strings.ReplaceAll(err.Error(), place, dir)
		if err := w.putBack(dir); err != nil {
			why += fmt.Sprintf(" (also, the folder is still set aside in %s: %v)", place, err)
		}
		return unsealed{why, err}
	}
	return w.putBack(dir)
}

func (w *Workspaces) putBack(dir string) error {
	place := w.sealedPlace(dir)
	if there, err := w.there(place); !there {
		return err
	}
	if w.untouched {
		return Aside{dir}
	}
	for range 50 {
		err := w.rename(place, dir)
		if err == nil {
			return nil
		}
		if !oneOf(err, syscall.ENOTEMPTY, syscall.EEXIST, syscall.ENOTDIR, syscall.EISDIR) {
			return Stuck{dir, place, err.Error()}
		}
		if err := putAside(dir, w.rename); err != nil { // it is deleted with the worktree
			return err
		}
	}
	// It is tried again in every pass, and what was put aside must not pile up. What is left goes with the worktree.
	_ = DestroyTrash(dir)
	return Stuck{Dir: dir, Place: place}
}

func oneOf(err error, codes ...syscall.Errno) bool {
	return slices.ContainsFunc(codes, func(code syscall.Errno) bool { return errors.Is(err, code) })
}

// As the system does it: os.Rename refuses to take the place of an empty folder.
func rename(from, to string) error {
	err := syscall.Rename(from, to)
	for err == syscall.EINTR { // a signal cut it, and nothing was done
		err = syscall.Rename(from, to)
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
