package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// How the board changes config.json. It is the owner's: what is changed is the text as they wrote it, with the fields that are not known, the
// order and the `~`, and nothing that the engine could not read again is ever given back.

// Entry is a repo as the form gives it.
type Entry struct {
	Repo
	KeepApp bool // the form did not say how the app starts, and the one there is stays
}

// WithRepo puts a repo, or changes the one there is, with its skills.
func WithRepo(text []byte, e Entry, skills []string, home string) ([]byte, error) {
	return edited(text, home, func(raw *Object) {
		repos, at := reposOf(*raw), -1
		var repo Object
		for i, r := range repos {
			if SameName(nameOf(r), e.Name) {
				at, repo = i, r.(Object)
				break
			}
		}
		if at < 0 {
			repo = Object{{"name", e.Name}}
		}
		if expand(Field[string](repo, "path"), home) != e.Path {
			repo.set("path", Tilde(e.Path, home))
		}
		repo.set("base", e.Base)
		if e.Base == trustedBase {
			repo.drop("base")
		}
		repo.set("setup", e.Setup)
		repo.set("checks", e.Checks)
		repo.set("domains", e.Domains)
		repo.set("protected", e.Protected)
		repo.set("facts", e.Facts)
		if _, there := repo.Get("agents"); there || e.Agents > 1 {
			repo.set("agents", max(1, e.Agents))
		}
		if old, there := repo.Get("review"); there || e.MaxRounds != DefaultRounds {
			review, _ := old.(Object)
			review.set("maxRounds", e.MaxRounds)
			repo.set("review", review)
		}
		switch {
		case e.KeepApp:
		case e.App == nil:
			repo.drop("app")
		default:
			env := Object{}
			for _, line := range e.App.Env {
				name, value, _ := strings.Cut(line, "=")
				env.set(name, value)
			}
			repo.set("app", Object{{"start", e.App.Start}, {"env", env}, {"images", e.App.Images}})
		}
		if at < 0 {
			repos = append(repos, repo)
		} else {
			repos[at] = repo
		}
		raw.set("repos", repos)
		setSkills(raw, e.Name, skills, home)
	})
}

// WithFacts changes only what is known of a repo that is there.
func WithFacts(text []byte, name string, facts []string, home string) ([]byte, error) {
	return edited(text, home, func(raw *Object) {
		repos := reposOf(*raw)
		for i, r := range repos {
			if SameName(nameOf(r), name) {
				repo := r.(Object)
				repo.set("facts", facts)
				repos[i] = repo
			}
		}
		raw.set("repos", repos)
	})
}

// WithoutRepo takes one off. Its skills stay: they are also for the reviews of a repo that is not configured.
func WithoutRepo(text []byte, name, home string) ([]byte, error) {
	return edited(text, home, func(raw *Object) {
		left := []any{}
		for _, r := range reposOf(*raw) {
			if !SameName(nameOf(r), name) {
				left = append(left, r)
			}
		}
		raw.set("repos", left)
	})
}

// WithSettings sets the folder of the guide, "" for the one that comes with agent-desk, and how many sessions there can be at once.
func WithSettings(text []byte, dir string, sessions int, home string) ([]byte, error) {
	return edited(text, home, func(raw *Object) {
		if dir == "" {
			raw.drop("guides")
		} else {
			raw.set("guides", Tilde(dir, home))
		}
		if _, there := raw.Get("sessions"); there || sessions != DefaultSessions {
			raw.set("sessions", sessions)
		}
	})
}

func edited(text []byte, home string, change func(*Object)) ([]byte, error) {
	raw, err := ReadObject(text)
	if err == nil {
		_, err = parse(raw, home)
	}
	if err != nil {
		return nil, fmt.Errorf("config.json has a mistake, fix it first: %w", err)
	}
	change(&raw)
	out, err := json.Marshal(raw, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	if _, err := Parse(out, home); err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// Both are of one that was read: there are repos, and each has its name.
func reposOf(raw Object) []any { return Field[[]any](raw, "repos") }

func nameOf(repo any) string { return Field[string](repo.(Object), "name") }

// The key it has, whatever its case: a second one would be the same repo twice.
func setSkills(raw *Object, name string, refs []string, home string) {
	skills := Field[Object](*raw, "skills")
	for _, m := range skills {
		if SameName(m.Name, name) {
			name = m.Name
			break
		}
	}
	short := []string{}
	for _, ref := range refs {
		short = append(short, Tilde(ref, home))
	}
	switch _, there := skills.Get(name); {
	case len(short) > 0:
		skills.set(name, short)
		raw.set("skills", skills)
	case there && len(skills) == 1:
		raw.drop("skills")
	case there:
		skills.drop(name)
		raw.set("skills", skills)
	}
}

// Tilde is a path as a person writes it, with ~ for the home folder.
func Tilde(path, home string) string {
	if path == home || strings.HasPrefix(path, home+"/") {
		return "~" + path[len(home):]
	}
	return path
}

// WriteWhole writes a file apart and renames it: whoever reads it finds the old one or the new one. A link to it stays, and what it leads to is
// changed. Only the owner of the computer can read it.
func WriteWhole(path string, text []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.partial")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }() // the rename leaves nothing there
	_, err = f.Write(text)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
