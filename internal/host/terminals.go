package host

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Terminals opens sessions of Claude in a terminal of the owner, one at a time. On a Mac, iTerm2 or Terminal: the one that is open.
type Terminals struct {
	Run    Run
	Claude string            // the whole path of claude
	Home   string            // the folder of the owner
	Apps   []string          // the folders where iTerm2 may be
	Log    func(line string) // why it opens another tab, when it could not look for the one that there was

	mu     sync.Mutex
	opened map[string]time.Time // by session: when a tab was opened for it
}

const (
	toChoose    = 10 * time.Minute
	sameSession = 10 * time.Second // for so long a tab may be starting, and nothing shows it yet
)

var aSession = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

// Attach takes the owner into a session: to the tab where it is open, if it can be found, or, with opened, to a new one.
func (t *Terminals) Attach(id string) (opened bool, err error) {
	if !aSession.MatchString(id) {
		return false, errors.New("invalid session id")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	at, is := t.opened[id]
	again := is && time.Since(at) < sameSession // the owner pressed twice
	opened, err = t.attach(id, again)
	if _, unsure := errors.AsType[Unfinished](err); (unsure || opened) && !again {
		if t.opened == nil {
			t.opened = map[string]time.Time{}
		}
		t.opened[id] = time.Now()
	}
	return opened, err
}

// OpenIn opens claude in a folder, always in a new tab.
func (t *Terminals) OpenIn(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("invalid folder")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.openIn(dir)
}

// Quote is a word for a shell.
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
