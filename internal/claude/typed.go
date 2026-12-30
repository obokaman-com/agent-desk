package claude

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Typed is something that the owner said inside a session, and what the agent had said to him just before.
type Typed struct {
	At          time.Time
	Asked, Text string
}

const (
	maxAskedOf = 1500
	maxTyped   = 4000 // of each message
	lastTyped  = 50   // messages that are kept
)

var notInFolder = regexp.MustCompile(`[^a-zA-Z0-9]`)

// Told says whether a session has that text, word for word, in what it was told. What cannot be read was not.
func (t *Transcripts) Told(sessionID, words string) bool {
	if !uuid.MatchString(sessionID) { // it goes in a path
		return false
	}
	raw, err := os.ReadFile(t.find(sessionID))
	if err != nil {
		return false
	}
	var written strings.Builder // as Claude Code writes it: only what JSON has to escape
	to := json.NewEncoder(&written)
	to.SetEscapeHTML(false)
	return to.Encode(text.Trim(words)) == nil && bytes.Contains(raw, []byte(strings.Trim(written.String(), "\"\n")))
}

// Typed gives what the owner typed in the sessions of a worktree since then, in order: Claude Code keeps it whole and says that a person did. It takes
// what the engine wrote for the same, and `ours` tells it: as each session begins with that, it is an error to find none. A session that goes on in a
// copy has all of the one before: each thing is given once.
func (t *Transcripts) Typed(worktree string, since time.Time, ours func(string) bool) ([]Typed, error) {
	if real, err := filepath.EvalSymlinks(worktree); err == nil {
		worktree = real
	}
	files, err := filepath.Glob(filepath.Join(t.projects, notInFolder.ReplaceAllString(worktree, "-"), "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var all []Typed
	known := false
	inTree := func(cwd string) bool { return cwd == worktree || strings.HasPrefix(cwd, worktree+"/") }
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		asked, cwd := "", ""
		for line := range bytes.SplitSeq(raw, []byte("\n")) {
			o, _ := config.ReadObject(line) // nothing, if it is not JSON
			if cwd = cmp.Or(cwd, config.Field[string](o, "cwd")); cwd != "" && !inTree(cwd) {
				break // of another folder, whose name ends up being the same
			}
			at, err := time.Parse(time.RFC3339, config.Field[string](o, "timestamp"))
			if err != nil || config.Field[bool](o, "isSidechain") || config.Field[bool](o, "isMeta") {
				continue
			}
			for _, x := range typedIn(o) {
				x.At, x.Asked, x.Text = at, text.Cut(text.Trim(cmp.Or(x.Asked, asked)), maxAskedOf), text.Cut(text.Trim(x.Text), maxTyped)
				same := func(y Typed) bool { return y.At.Equal(x.At) && y.Text == x.Text }
				if ours(x.Text) {
					known = true
				} else if x.Text != "" && at.After(since) && !slices.ContainsFunc(all, same) {
					all = append(all, x)
				}
			}
			if config.Field[string](o, "type") == "assistant" {
				if said := textIn(config.Field[config.Object](o, "message"), "content"); said != "" {
					asked = said
				}
			}
		}
	}
	if !known {
		return nil, errors.New("what Claude Code keeps is not as it was")
	}
	slices.SortStableFunc(all, func(a, b Typed) int { return a.At.Compare(b.At) })
	return all[max(0, len(all)-lastTyped):], nil
}

// What a person typed in a line of a transcript: a message, one that waited for the agent to finish something, or the answers to its questions.
func typedIn(o config.Object) (all []Typed) {
	from := func(o config.Object) string {
		return config.Field[string](config.Field[config.Object](o, "origin"), "kind")
	}
	switch config.Field[string](o, "type") {
	case "user":
		if from(o) == "human" {
			return []Typed{{Text: textIn(config.Field[config.Object](o, "message"), "content")}}
		}
		for _, x := range config.Field[config.Object](config.Field[config.Object](o, "toolUseResult"), "answers") {
			if answer, ok := x.Value.(string); ok {
				all = append(all, Typed{Asked: x.Name, Text: answer})
			}
		}
	case "attachment":
		if x := config.Field[config.Object](o, "attachment"); config.Field[string](x, "type") == "queued_command" && from(x) == "human" {
			return []Typed{{Text: textIn(x, "prompt")}}
		}
	}
	return all
}

// A text that may come in blocks, some of them of something else.
func textIn(o config.Object, name string) string {
	if s := config.Field[string](o, name); s != "" {
		return s
	}
	var all []string
	for _, v := range config.Field[[]any](o, name) {
		block, _ := v.(config.Object)
		if s := config.Field[string](block, "text"); s != "" {
			all = append(all, s)
		}
	}
	return strings.Join(all, "\n\n")
}
