// Package engine looks at everything there is, pass after pass, and has internal/desk say what it means.
package engine

import (
	"fmt"
	"slices"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
)

const (
	longGone = 2 * time.Minute  // out of the lists for so long, what should be in them is over
	lag      = time.Minute      // for so long, a list may still say what there was before the engine did something
	maxStep  = 15 * time.Second // two lists never count for more, whatever time there is between them: the computer may have slept
)

// sessions is what is known of the sessions of Claude from one pass to the next. Each pass calls read, has desk.Understand work with what it gives,
// and calls learn with that.
type sessions struct {
	list        func() (all []claude.Session, unseen []string, err error)
	transcripts *claude.Transcripts

	at         time.Time                // of the last list that worked. The rest is as that one left it
	all        []claude.Session         // the ones it gave, and the ones it left out and may be alive
	unlisted   map[string]bool          // by id: these last ones
	out        map[string]time.Duration // by name: how long the ones that should be in the lists have been out of them
	unseen     map[string]time.Duration // the same of the ids that somebody is inside of and that are of no session
	whole      bool                     // what read gave the last time
	clocks     map[string]desk.Clock
	activities map[string]claude.Activity

	// Only of an engine that acts.
	stopped map[string]time.Time // by id: the ones that it has just stopped, which a list may still give as alive
	opened  map[string]bool      // by id: whether the owner has been inside of the ones that it launched or saw him in. They keep the mode that he chose there
}

func newSessions(list func() ([]claude.Session, []string, error), t *claude.Transcripts) *sessions {
	return &sessions{list: list, transcripts: t, out: map[string]time.Duration{}, clocks: map[string]desk.Clock{}, stopped: map[string]time.Time{}, opened: map[string]bool{}}
}

// read asks for the list and fills in all that is of the sessions, with the last that is known if it fails. whole: it worked and nobody is inside a
// session that it leaves out, so something may be decided.
func (s *sessions) read(r *desk.Reads) (whole bool) {
	listed, unseen, err := s.list()
	if err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("Could not read the Claude sessions: %v", err))
	} else {
		s.take(r.Now, listed, unseen)
	}
	s.whole = err == nil
	for _, d := range s.unseen {
		if d < longGone {
			r.Problems = append(r.Problems, "You are inside a session that is not in the list from Claude: waiting a little before going on.")
			s.whole = false
			break
		}
	}
	s.fill(r)
	return s.whole
}

// fill gives all that is known of the sessions.
func (s *sessions) fill(r *desk.Reads) {
	r.Read.Sessions, r.Sessions, r.Unlisted, r.Clocks, r.Activities = s.at, s.all, s.unlisted, s.clocks, s.activities
	r.GivenUp = map[string]bool{}
	for name, d := range s.out {
		r.GivenUp[name] = d >= longGone
	}
}

// take makes a list the last one.
func (s *sessions) take(now time.Time, listed []claude.Session, unseen []string) {
	step := min(max(now.Sub(s.at), 0), maxStep) // for the first list there is nothing to count
	s.at = now
	for name := range s.out {
		s.out[name] += step
	}
	for i, c := range listed {
		if at, ours := s.stopped[c.ID]; ours && (c.Attached || c.StartedAt.After(at) || now.Sub(at) >= lag) {
			delete(s.stopped, c.ID) // it was opened again, or the list is not late any more
		} else if ours {
			listed[i].State, listed[i].Status = "stopped", ""
		}
		if c.Attached {
			s.opened[c.ID] = true
		}
	}
	// A reviewer that the owner leaves at work has its time from the start.
	for _, c := range listed {
		if name, ours := claude.ParseName(c.Name); ours && name.Review && !c.Attached && c.Busy() && slices.ContainsFunc(s.all, func(o claude.Session) bool { return o.ID == c.ID && o.Attached }) {
			delete(s.clocks, keyOf(name))
		}
	}
	for _, c := range listed { // one that is over says nothing of another one with its name
		if here(c) {
			delete(s.out, c.Name)
		}
	}
	before := s.all
	s.all, s.unlisted = listed, map[string]bool{}
	for _, c := range before {
		if !here(c) || slices.ContainsFunc(listed, func(o claude.Session) bool { return o.ID == c.ID }) {
			continue
		}
		s.miss(c.Name)
		if s.out[c.Name] < longGone {
			s.all, s.unlisted[c.ID] = append(s.all, c), true
		}
	}
	still := map[string]time.Duration{}
	for _, id := range unseen {
		if d, known := s.unseen[id]; known {
			still[id] = d + step
		} else {
			still[id] = 0
		}
	}
	s.unseen = still
}

// miss begins to count the time that one is out of the lists, if it is not counted yet.
func (s *sessions) miss(name string) { s.out[name] += 0 }

// It is of the engine, and alive or with somebody inside.
func here(c claude.Session) bool {
	_, ours := claude.ParseName(c.Name)
	return ours && c.Background && (c.Live() || c.Attached)
}

// learn takes what only the core can tell from what was read: the clocks, which sessions it misses, and who is at work, to read what they do. The
// next pass gives it all. Without a whole list it learns nothing.
func (s *sessions) learn(r desk.Reads, v desk.View) {
	if !s.whole {
		return
	}
	s.clocks, s.activities = map[string]desk.Clock{}, map[string]claude.Activity{}
	var ids []string
	follow := func(key string, c *claude.Session, folder string) {
		if !c.Live() || c.SessionID == "" {
			return
		}
		ids = append(ids, c.SessionID)
		if a := s.transcripts.Read(c.SessionID, folder, c.StartedAt); a != nil {
			s.activities[key] = *a
		}
	}
	for _, x := range v.Issues {
		s.clocks[x.Key] = x.Clock
		if x.Worktree == nil {
			continue
		}
		at, c := x.Worktree, x.Session
		switch {
		case c == nil && x.Log.Work.Launched(at.Attempt):
			s.miss(claude.Name{Repo: config.Short(x.Repo.Name), Number: x.Number, Round: at.Attempt}.String())
		case c != nil && (x.Stage == desk.StageWorking || x.Stage == desk.StageNeedsYou && c.Attached):
			follow(x.Key, c, at.Dir)
		}
	}
	for _, x := range v.Reviews {
		s.clocks[x.Key] = x.Clock
		if x.Missing {
			s.miss(claude.Name{Repo: config.Short(x.Repo.Name), Number: x.Pull.Number, Round: x.Log.Review.Try(x.Pull.SHA).Round, Review: true}.String())
		}
		if copies := r.Pulls[x.Key].Copies; x.Stage == desk.ReviewReviewing && x.Session != nil && copies != nil {
			follow(x.Key, x.Session, copies.PullDir)
		}
	}
	s.transcripts.Keep(ids)
}

// ---- what an engine that acts does to them ----

// again gives the list as it is right now, for something that is about to be done to a session of an issue or a review. With errWait, somebody is
// inside one of them, or of one that the list leaves out.
func (s *sessions) again(key string) ([]claude.Session, error) {
	now, unseen, err := s.list()
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(unseen, func(id string) bool { return s.unseen[id] < longGone }) {
		return nil, errWait
	}
	for _, c := range now {
		if name, ours := claude.ParseName(c.Name); ours && c.Attached && keyOf(name) == key {
			return nil, errWait
		}
	}
	return now, nil
}

// alive says whether one of the list of right now is, unless this engine has just stopped it: the list may be late.
func (s *sessions) alive(c claude.Session) bool {
	_, over := s.stopped[c.ID]
	return c.Live() && !over
}

func isOf(key string, c claude.Session) bool {
	name, ours := claude.ParseName(c.Name)
	return ours && c.Background && keyOf(name) == key
}

func keyOf(n claude.Name) string {
	if n.Review {
		return config.PullKey(n.Repo, n.Number)
	}
	return config.IssueKey(n.Repo, n.Number)
}

// keyOf gives what a session is of, by its id.
func (s *sessions) keyOf(id string) string {
	for _, c := range s.all {
		if c.ID == id {
			name, _ := claude.ParseName(c.Name)
			return keyOf(name)
		}
	}
	return ""
}

// launch remembers one that was just launched, until the lists have it. Its clock is the one given.
func (s *sessions) launch(id string, n claude.Name, now time.Time, ran time.Duration) {
	delete(s.out, n.String())
	s.opened[id] = false
	s.all = append(s.all, claude.Session{ID: id, Name: n.String(), State: "working", Status: "busy", Background: true, StartedAt: now})
	s.clocks[keyOf(n)] = desk.Clock{Ran: ran, At: now}
}

// stop remembers one that was just stopped, whatever the next lists say.
func (s *sessions) stop(id string, now time.Time) {
	s.stopped[id] = now
	for i, c := range s.all {
		if c.ID == id {
			s.all[i].State, s.all[i].Status = "stopped", ""
		}
	}
}
