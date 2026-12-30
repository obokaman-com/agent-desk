package claude

import (
	"os"
	"path/filepath"
	"slices"

	"agent-desk/internal/config"
)

// Trusts says whether Claude Code trusts a folder: the owner accepted it there, or in its real path. claudeJSON is the ~/.claude.json where it keeps
// them, and known is false if it cannot be read. The engine never writes it: `claude --bg` refuses a folder that was never trusted, and the trust is
// for the owner to give.
func Trusts(claudeJSON, path string) (trusted, known bool) {
	raw, err := os.ReadFile(claudeJSON)
	if err != nil {
		return false, false
	}
	o, err := config.ReadObject(raw)
	if err != nil {
		return false, false
	}
	projects := config.Field[config.Object](o, "projects")
	real, err := filepath.EvalSymlinks(path)
	if err != nil { // it is not there yet
		real = path
	}
	return slices.ContainsFunc([]string{path, real}, func(p string) bool {
		return config.Field[bool](config.Field[config.Object](projects, p), "hasTrustDialogAccepted")
	}), true
}

// Find gives the path of claude, and "" if it is not installed.
func Find(home string) string { return firstOf(installs(home)) }

func installs(home string) []string {
	return []string{home + "/.local/bin/claude", "/opt/homebrew/bin/claude", "/usr/local/bin/claude", "/usr/bin/claude"}
}

func firstOf(paths []string) string {
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// GitReadable is the git configuration of the owner and, if it is a link, what it leads to: without them, git stops in a session.
func GitReadable(home string) []string {
	link := home + "/.gitconfig"
	real, err := filepath.EvalSymlinks(link)
	switch {
	case err != nil: // there is none
		return nil
	case real == link:
		return []string{link}
	default:
		return []string{link, real}
	}
}
