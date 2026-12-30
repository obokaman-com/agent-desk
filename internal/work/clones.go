package work

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

// Clones are the engine's own copies of the repos that are not in config.json, to review their pull requests from: one of each in root/owner/repo,
// without blobs nor a checkout. The copies of a review get their files from it when they are made.
type Clones struct {
	run  host.Run
	root string
}

// NewClones gives the clones that are in that folder.
func NewClones(run host.Run, root string) *Clones { return &Clones{run, filepath.Clean(root)} }

const (
	cloneLife = 30 * 24 * time.Hour // one that is not touched for longer goes
	// The first clone of a big repo brings all its commits and trees: it may take long, and one that is cut halfway is only tried again.
	cloneTimeout = 10 * time.Minute
	// Where a clone is made before it is renamed into place: GitHub allows no owner with that name, so it is never taken for a clone.
	partial = ".partial"
)

// owner/repo as GitHub allows them: nothing else is ever a folder under the root, and neither part can be taken for an option.
var aCloneName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.][A-Za-z0-9_.-]{0,99}$`)

// IsCloneName says whether there can be a clone of a repo with that name.
func IsCloneName(s string) bool {
	name := config.Short(s) // the owner cannot be `.` nor `..`
	return aCloneName.MatchString(s) && name != "." && name != ".."
}

// PathOf is where the clone of a repo is, or would be.
func (c *Clones) PathOf(name string) (string, error) {
	if !IsCloneName(name) {
		said, _ := json.Marshal(text.Cut(name, 200), jsontext.AllowInvalidUTF8(true)) // a text can always be written
		return "", fail("Not a repository name: %s", said)
	}
	return inside(c.root, filepath.Join(c.root, name))
}

// Ensure gives the clone of a repo, which it makes if it is not there, with the gh session of the owner. One that is there is only touched: its
// review keeps it.
func (c *Clones) Ensure(name string) (string, error) {
	path, err := c.PathOf(name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		now := time.Now()
		return path, os.Chtimes(path, now, now)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	apart := filepath.Join(c.root, partial, name)
	// An engine that fell in the middle of a clone left this.
	if err := os.RemoveAll(apart); err != nil {
		return "", err
	}
	if err := c.clone(name, apart, path); err != nil {
		_ = os.RemoveAll(apart)
		return "", err
	}
	return path, nil
}

func (c *Clones) clone(name, apart, path string) error {
	if err := os.MkdirAll(filepath.Dir(apart), 0o700); err != nil {
		return err
	}
	r, err := c.run(host.Command{Name: "gh", Args: []string{"repo", "clone", name, apart, "--", "--filter=blob:none", "--no-checkout", "--quiet"}, Timeout: cloneTimeout})
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return fail(`"gh repo clone %s" failed (code %d): %s`, name, r.Code, r.Said())
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.Rename(apart, path)
}

// Sweep removes the clones that were not touched for 30 days and whose repo is not in use, and gives their names.
func (c *Clones) Sweep(now time.Time, inUse []string) ([]string, error) {
	var removed []string
	owners, err := namesOf(c.root)
	if err != nil {
		return nil, err
	}
	for _, owner := range owners {
		repos, err := namesOf(filepath.Join(c.root, owner))
		if err != nil {
			return nil, err
		}
		for _, repo := range repos {
			name := owner + "/" + repo
			if !IsCloneName(name) || slices.ContainsFunc(inUse, func(used string) bool { return config.SameName(used, name) }) {
				continue
			}
			path, err := c.PathOf(name)
			if err != nil {
				return nil, err
			}
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			if !info.IsDir() || now.Sub(info.ModTime()) <= cloneLife {
				continue
			}
			// Out of its place first: a sweep cut halfway leaves it in .partial, which Ensure clears, never half a clone that it would use.
			apart := filepath.Join(c.root, partial, name)
			if err := os.RemoveAll(apart); err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(apart), 0o700); err != nil {
				return nil, err
			}
			if err := os.Rename(path, apart); err != nil {
				return nil, err
			}
			if err := os.RemoveAll(apart); err != nil {
				return nil, err
			}
			removed = append(removed, name)
		}
	}
	return removed, nil
}

// The names in a folder, in order; none if it is not one.
func namesOf(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !oneOf(err, syscall.ENOENT, syscall.ENOTDIR) {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}
