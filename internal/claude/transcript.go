package claude

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Activity is what a session at work is doing, from its transcript. It is only to be shown: nothing is decided from it, and nothing here may stop
// the engine. The format has no documentation, so what is not understood is a line that is skipped, or nothing to say, and never an error.
type Activity struct {
	StartedAt time.Time
	Total     int      // every step that was seen: Steps has the last ones
	Steps     []Step   // the oldest first
	Files     []string // the ones it edited
	Skills    []string // the ones it opened, as it calls them
	Limit     *Limit   // nil: it goes on
}

// Limit is the usage limit of Claude, which a session has reached and has done nothing since.
type Limit struct {
	At, Until time.Time
}

// Step is something that the session does with a tool.
type Step struct {
	At, Until time.Time // no Until: it is not over
	Kind      string    // read, edit or run
	Text      string    // the file, what it looks for or the command
}

const (
	firstRead = 32 << 20 // bytes, to catch up after the engine starts
	laterRead = 4 << 20
	maxHead   = 4096
	maxSteps  = 500
	maxFiles  = 200
	maxText   = 200
)

var (
	uuid  = regexp.MustCompile(`^(?i)[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	kinds = map[string]string{"Read": "read", "Grep": "read", "Glob": "read", "Edit": "edit", "Write": "edit", "Bash": "run"}
	// The agent often starts a command with a move to the folder where it already is.
	move = regexp.MustCompile(`^cd[` + text.Spaces + `]+(?:"[^"]*"|'[^']*'|[^` + text.Spaces + `;&]+)[` + text.Spaces + `]*(?:&&|;)[` + text.Spaces + `]*`)

	isResult = regexp.MustCompile(`"type":[` + text.Spaces + `]*"tool_result"`)
	resultOf = regexp.MustCompile(`"tool_use_id":[` + text.Spaces + `]*"([^"\\]{1,200})"`)
)

// Transcripts are the ones that Claude Code keeps, in projects/<folder>/<session>.jsonl. They can be read from many places at once.
type Transcripts struct {
	projects     string
	first, later int64 // how much is read at once: the first time, and the ones after it
	mu           sync.Mutex
	sessions     map[string]*reading
}

// reading is a session whose transcript is asked for.
type reading struct {
	busy bool // somebody is reading it, and is the only one who uses its transcript
	last *Activity
	*transcript
}

// NewTranscripts gives the transcripts of the ~/.claude/projects of the owner.
func NewTranscripts(projects string) *Transcripts {
	return &Transcripts{projects: projects, first: firstRead, later: laterRead, sessions: map[string]*reading{}}
}

// Keep forgets the sessions that are not asked for any more.
func (t *Transcripts) Keep(ids []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, r := range t.sessions {
		if !r.busy && !slices.Contains(ids, id) {
			delete(t.sessions, id)
		}
	}
}

// Read gives what a session is doing, and nil if there is nothing to say: no transcript, or more of it than what is read at once. The files are told
// from its worktree, and startedAt is for a transcript that does not say when it starts. Each session is read by one at a time: meanwhile, the
// others have what the last one found. Nobody may change it.
func (t *Transcripts) Read(sessionID, worktree string, startedAt time.Time) *Activity {
	if !uuid.MatchString(sessionID) { // it goes in a path
		return nil
	}
	t.mu.Lock()
	r := t.sessions[sessionID]
	if r == nil {
		r = &reading{}
		t.sessions[sessionID] = r
	}
	if r.busy {
		defer t.mu.Unlock()
		return r.last
	}
	r.busy = true
	t.mu.Unlock()

	if r.transcript == nil || r.worktree != worktree {
		r.transcript = &transcript{path: t.find(sessionID), worktree: worktree}
	}
	var found *Activity
	if err := r.advance(t.first, t.later); err != nil {
		r.transcript = nil // it moved, or cannot be read: it is looked for again the next time
	} else if !r.behind {
		found = r.activity(startedAt)
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	r.busy, r.last = false, found
	return found
}

// Where the transcript of a session is, and "" if it has none.
func (t *Transcripts) find(id string) string {
	folders, _ := os.ReadDir(t.projects)
	for _, folder := range folders {
		path := filepath.Join(t.projects, folder.Name(), id+".jsonl")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// transcript is what has been read of one.
type transcript struct {
	path, worktree string
	file           fs.FileInfo // the one that was read. nil: none yet
	offset         int64
	behind         bool // there is more than what is read at once
	skipping       bool // inside a line that is longer than that: it is dropped up to its end
	steps          []*step
	byID           map[string]*step // the ones in steps
	total          int
	files, skills  []string
	startedAt      time.Time
	limit          *Limit
}

type step struct {
	Step
	id string
}

func (t *transcript) activity(startedAt time.Time) *Activity {
	a := &Activity{StartedAt: t.startedAt, Total: t.total, Files: t.files, Skills: t.skills, Limit: t.limit}
	if a.StartedAt.IsZero() {
		a.StartedAt = startedAt
	}
	for _, s := range t.steps {
		a.Steps = append(a.Steps, s.Step)
	}
	return a
}

// advance reads what is new, up to a limit.
func (t *transcript) advance(first, later int64) error {
	file, err := os.OpenFile(t.path, os.O_RDONLY|syscall.O_NONBLOCK, 0) // without it, a pipe would hold this for ever
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("it is not a file")
	}
	limit := later
	if t.file == nil || info.Size() < t.offset || !os.SameFile(info, t.file) { // or it is another one
		*t = transcript{path: t.path, worktree: t.worktree, byID: map[string]*step{}}
		limit = first
	}
	t.file = info
	chunk := make([]byte, min(info.Size()-t.offset, limit))
	n, err := file.ReadAt(chunk, t.offset)
	if err != nil && err != io.EOF { // it is shorter now: the next time will tell
		return err
	}
	chunk = chunk[:n]
	t.behind = t.offset+limit < info.Size()

	if t.skipping {
		end := bytes.IndexByte(chunk, '\n')
		if end < 0 {
			t.offset += int64(n)
			return nil
		}
		t.skipping = false
		t.offset += int64(end + 1)
		chunk = chunk[end+1:]
	}
	if end := bytes.LastIndexByte(chunk, '\n'); end >= 0 {
		t.offset += int64(end + 1)
		for line := range bytes.SplitSeq(chunk[:end], []byte("\n")) {
			t.line(line)
		}
	} else if int64(len(chunk)) == limit {
		t.tooLong(chunk[:min(len(chunk), maxHead)], info.ModTime())
		t.offset += limit
		t.skipping = true
	}
	return nil
}

// A line that is too long to be read: if its start says that it is a result, its step ends when it was seen.
func (t *transcript) tooLong(head []byte, seen time.Time) {
	if m := resultOf.FindSubmatch(head); m != nil && isResult.Match(head) {
		t.end(string(m[1]), seen)
	}
}

func (t *transcript) end(id string, at time.Time) {
	if s := t.byID[id]; s != nil && s.Until.IsZero() {
		s.Until = inMillis(at)
	}
}

func inMillis(at time.Time) time.Time { return at.UTC().Truncate(time.Millisecond) }

func (t *transcript) line(raw []byte) {
	o, _ := config.ReadObject(raw) // nothing, if it is not JSON
	at, err := time.Parse(time.RFC3339, config.Field[string](o, "timestamp"))
	if err != nil || config.Field[bool](o, "isSidechain") { // the last is of another agent
		return
	}
	at = inMillis(at)
	if t.startedAt.IsZero() {
		t.startedAt = at
	}
	if config.Field[string](o, "type") == "assistant" {
		t.limit = limitIn(o, at)
	}
	for _, v := range config.Field[[]any](config.Field[config.Object](o, "message"), "content") {
		block, _ := v.(config.Object)
		switch config.Field[string](block, "type") {
		case "tool_use":
			t.begin(block, at)
		case "tool_result":
			t.end(config.Field[string](block, "tool_use_id"), at)
		}
	}
}

// The limit that a line says was reached. When it is over is in one of two places, in seconds, and at most a week or so away: if not, it is an hour.
func limitIn(o config.Object, at time.Time) *Limit {
	if !config.Field[bool](o, "isApiErrorMessage") || config.Field[string](o, "apiError") != "usage_limit_reached" {
		return nil
	}
	l := &Limit{At: at, Until: at.Add(time.Hour)}
	for _, place := range []config.Object{config.Field[config.Object](o, "quotaLimits"), config.Field[config.Object](config.Field[config.Object](o, "apiErrorParams"), "rate_limit_info")} {
		if until := time.Unix(int64(config.Field[float64](place, "resetsAt")), 0).UTC(); until.After(at) && until.Before(at.AddDate(0, 0, 9)) {
			l.Until = until
			break
		}
	}
	return l
}

func (t *transcript) begin(block config.Object, at time.Time) {
	id, tool := config.Field[string](block, "id"), config.Field[string](block, "name")
	if tool == "Skill" {
		if name := config.Field[string](config.Field[config.Object](block, "input"), "skill"); name != "" && len(t.skills) < maxFiles && !slices.Contains(t.skills, name) {
			t.skills = append(t.skills, name)
		}
		return
	}
	kind := kinds[tool]
	if id == "" || kind == "" || t.byID[id] != nil {
		return
	}
	said, ok := t.textOf(tool, config.Field[config.Object](block, "input"))
	if !ok {
		return
	}
	s := &step{Step{At: at, Kind: kind, Text: said}, id}
	t.steps = append(t.steps, s)
	t.byID[id] = s
	t.total++
	if len(t.steps) > maxSteps {
		delete(t.byID, t.steps[0].id)
		t.steps = t.steps[1:]
	}
	if kind == "edit" && len(t.files) < maxFiles && !slices.Contains(t.files, said) {
		t.files = append(t.files, said)
	}
}

// What a step is shown as, if its input says it.
func (t *transcript) textOf(tool string, input config.Object) (string, bool) {
	field := "file_path"
	switch tool {
	case "Bash":
		field = "command"
	case "Grep", "Glob":
		field = "pattern"
	}
	v, _ := input.Get(field)
	s, ok := v.(string)
	if tool == "Bash" {
		if moved := move.ReplaceAllString(s, ""); text.Trim(moved) != "" {
			s = moved
		}
		s, _, _ = strings.Cut(s, "\n")
	} else {
		s = strings.TrimPrefix(s, t.worktree+"/")
	}
	return text.Cut(text.Trim(text.Printable(s)), maxText), ok
}
