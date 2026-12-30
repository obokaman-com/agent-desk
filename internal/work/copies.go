package work

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Where the copies of the repos are on this computer. Everybody keeps them somewhere else, so nothing here knows of any folder by name: it looks
// where he has opened Claude Code, and next to it.

const maxBeside = 2000 // folders looked at in one place

// What JavaScript takes for a space, and for the end of a line.
const (
	space     = `[` + text.Spaces + `]`
	inLine    = `[^\n\r\x{2028}\x{2029}]`
	lineStart = `(?:^|[\n\r\x{2028}\x{2029}])`
	lineEnd   = `(?:$|[\n\r\x{2028}\x{2029}])`
)

var (
	originURL = regexp.MustCompile(`^` + space + `*url` + space + `*=` + space + `*(` + inLine + `+?)` + space + `*$`)
	inQuotes  = regexp.MustCompile(`^"(` + inLine + `*)"$`)
)

// The GitHub repo of the `origin` of a main checkout, read from its own file: with no process for each folder. A worktree or a submodule, whose
// .git is a file, is not one to work from. "": there is none.
func originOf(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		return ""
	}
	inside := false
	for line := range strings.SplitSeq(string(raw), "\n") {
		if start := strings.TrimLeftFunc(line, text.Space); strings.HasPrefix(start, "[") {
			inside = strings.HasPrefix(start, `[remote "origin"]`)
		}
		if url := originURL.FindStringSubmatch(line); inside && url != nil {
			return config.RepoOf(inQuotes.ReplaceAllString(url[1], "$1"))
		}
	}
	return ""
}

var inTmp = regexp.MustCompile(`^(/private)?/tmp/`)

// FindCopies looks in the folders where he opened Claude Code, in those of the repos he has, and in what is next to them. By repo, in lower case,
// the first one found: his own folders go before the ones beside. His home and the root are never looked into: it is where macOS asks for
// permission.
func FindCopies(claudeJSON, home string, configured []string) map[string]string {
	own := func(p string) bool {
		return strings.HasPrefix(p, "/") && p != "/" && p != home && !inTmp.MatchString(p) &&
			!slices.ContainsFunc(strings.Split(p, "/"), func(part string) bool { return strings.HasPrefix(part, ".") })
	}
	raw, _ := os.ReadFile(claudeJSON)
	claude, _ := config.ReadObject(raw) // one that cannot be read has no projects
	dirs := slices.Clone(configured)
	for _, p := range config.Field[config.Object](claude, "projects") {
		if own(p.Name) {
			dirs = append(dirs, p.Name)
		}
	}
	found := map[string]string{}
	seen := map[string]bool{}
	var places []string // next to the ones that have a repo
	look := func(dir string) bool {
		name := originOf(dir)
		if key := text.Lower(name); name != "" && found[key] == "" {
			found[key] = dir
		}
		return name != ""
	}
	for _, dir := range dirs {
		if look(dir) {
			if place := filepath.Dir(strings.TrimRight(dir, "/")); !seen[place] {
				seen[place] = true
				places = append(places, place)
			}
		}
	}
	var next []string
	for _, place := range places {
		if !own(place) {
			continue
		}
		entries, _ := os.ReadDir(place) // one that cannot be read has nothing beside
		beside := 0
		for _, e := range entries {
			if beside < maxBeside && e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				next, beside = append(next, filepath.Join(place, e.Name())), beside+1
			}
		}
	}
	for _, dir := range next {
		look(dir)
	}
	return found
}
