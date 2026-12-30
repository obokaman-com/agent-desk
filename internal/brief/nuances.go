package brief

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Unused are nuances, by their path, or a skill, by its name in config.json, that cannot be used.
type Unused struct{ Ref, Why string }

// MaxNuances is what a file of nuances can have, in bytes.
const MaxNuances = 8192

var emptyLines = regexp.MustCompile(`\n{3,}`)

// What the owner adds to how agent-desk writes. The part on humour goes only where a joke is allowed.
type nuances struct {
	said, humour string
	bad          []Unused // the ones that it goes without
}

// Where the nuances of a repo are. "": those for all the repos.
func nuancesPath(home, repo string) (string, error) {
	if repo == "" {
		return filepath.Join(home, "nuances", "default.md"), nil
	}
	owner, name, ok := repoFolders(repo)
	if !ok {
		return "", fmt.Errorf("%s is not the name of a repo", repo)
	}
	return filepath.Join(home, "nuances", owner, name+".md"), nil
}

// The two parts of the name of a repo, as folders. Not ok: they are no path.
func repoFolders(repo string) (owner, name string, ok bool) {
	owner, name, _ = strings.Cut(text.Lower(repo), "/")
	return owner, name, config.IsFolder(owner) && config.IsFolder(name)
}

// Those for all the repos and, after them, those of this one: they add up, and the humour of the repo goes in place of the other.
func readNuances(home, repo string) (n nuances) {
	for _, of := range []struct{ title, repo string }{{"From the user", ""}, {"For this repository", repo}} {
		path, err := nuancesPath(home, of.repo)
		if err != nil { // that repo can have none
			continue
		}
		raw, err := os.ReadFile(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			n.bad = append(n.bad, Unused{path, fmt.Sprintf("The nuances in %s cannot be read (%s): the texts are written without them", path, inShort(err))})
		case len(raw) > MaxNuances:
			n.bad = append(n.bad, Unused{path, fmt.Sprintf("The nuances in %s are over 8 KB: the texts are written without them", path)})
		default:
			said, humour := apart(unixLines(raw))
			if said != "" {
				n.said += "\n\n## " + of.title + "\n\n" + said
			}
			if humour != "" {
				n.humour = humour
			}
		}
	}
	return n
}

// NuancesOf gives the nuances of a repo, to change them. "": those for all.
func NuancesOf(home, repo string) (string, error) {
	path, err := nuancesPath(home, repo)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return text.Trim(unixLines(raw)), err
}

// WriteNuances changes them. With nothing in them, the file goes.
func WriteNuances(home, repo, said string) error {
	path, err := nuancesPath(home, repo)
	if err != nil {
		return err
	}
	if said = text.Trim(unixLines([]byte(said))); said != "" {
		return config.WriteWhole(path, []byte(said+"\n"))
	}
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func unixLines(raw []byte) string { return strings.ReplaceAll(text.Valid(string(raw)), "\r\n", "\n") }

// What the system says of a failure, without the path.
func inShort(err error) string {
	if code, ok := errors.AsType[syscall.Errno](err); ok {
		err = code
	}
	return err.Error()
}

func apart(s string) (said, humour string) {
	humour = sectionOf(s, "Humour")
	return text.Trim(emptyLines.ReplaceAllString(strings.Replace(s, humour, "", 1), "\n\n")), humour
}
