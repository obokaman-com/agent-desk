package desk

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// pulled is what there is of a pull request under review, widgets!9, and of the issue it was made for, widgets#7. The one it begins with is of an
// agent and has agent:review, its commit is c2 and its CI is green, its issue is implemented, and nothing is written of it. It is now minute 60.
type pulled struct {
	Reads
	github.Pull
	on     []github.Issue
	events []journal.Event
	listed bool // it is in the list of its repo
}

const (
	queue, reviewing, automerge, needsYou = github.PullReview, github.PullReviewing, github.PullAutomerge, github.PullNeedsYou

	reviewing2 = `{"sha":"c2","round":1,"mode":"full"}`
	backOf1    = `{"sha":"c1","why":"review"}`
	backOf2    = `{"sha":"c2","why":"review"}`
	fromBoard  = `{"repo":"dana/widgets","sha":"c2"}`

	gives = "verdict of the result"
	stops = "stop r"
)

func pulledOf(n int) *pulled {
	s := &pulled{
		listed: true,
		Reads: Reads{
			Now: minute(60), Since: minute(0), GitHubRead: true,
			Config:  config.Config{Owner: "dana", Repos: []config.Repo{{Name: aRepo, Base: "main", MaxRounds: 3}}},
			Results: map[string]Result{}, Clocks: map[string]Clock{}, Pulls: map[string]PullReads{}, Asked: Asked{Tracked: map[string]Tracked{}},
			GivenUp: map[string]bool{"desk-review widgets#9 r1": true},
		},
		Pull: github.Pull{
			Repo: aRepo, Number: n, URL: fmt.Sprintf("https://github.com/dana/widgets/pull/%d", n), Branch: "agent/7-offer", State: github.StateOpen,
			CreatedAt: minute(9).Format(inGitHub), CI: github.CIPassing, SHA: "c2", Base: "main", Author: "dana", AgentDesk: true, Labels: []github.PullLabel{queue},
		},
	}
	s.issue(toReview)
	return s
}

func (s *pulled) key() string                    { return config.PullKey(aRepo, s.Number) }
func (s *pulled) labels(all ...github.PullLabel) { s.Labels = all }
func (s *pulled) log(from int, parts ...any) {
	s.events = append(s.events, eventsOf(s.key(), from, parts...)...)
}
func (s *pulled) left(at int) { s.Results[s.key()] = Result{Text: "{}", At: minute(at)} }
func (s *pulled) clock(ran, idle time.Duration) {
	s.Clocks[s.key()] = Clock{Ran: ran, Idle: idle, At: s.Now}
}
func (s *pulled) mine() { s.AgentDesk, s.Branch = false, "fix" }
func (s *pulled) eves() { s.mine(); s.Author = "eve" }
func (s *pulled) reads(set func(read *PullReads)) {
	x := s.Pulls[s.key()]
	set(&x)
	s.Pulls[s.key()] = x
}
func (s *pulled) issue(all ...github.Label) {
	s.on = []github.Issue{{Repo: aRepo, Number: 7, Author: "dana", Body: criteria, Labels: all, CreatedAt: minute(1).Format(inGitHub)}}
}
func (s *pulled) labelled(by string, at int) {
	s.reads(func(read *PullReads) { read.Labelled = &github.Labelled{By: by, At: minute(at).Format(inGitHub)} })
}

// There are as many reviewers as this is called; the first is `r`, the one of its first round.
func (s *pulled) session(state, status string) *claude.Session {
	id, name := "r"+strings.Repeat("'", len(s.Sessions)), claude.Name{Repo: "widgets", Number: s.Number, Round: 1, Review: true}
	s.Sessions = append(s.Sessions, claude.Session{ID: id, Name: name.String(), State: state, Status: status, Background: true, StartedAt: minute(20)})
	return &s.Sessions[len(s.Sessions)-1]
}
func (s *pulled) busy() *claude.Session  { return s.session("working", "busy") }
func (s *pulled) idle() *claude.Session  { return s.session("idle", "idle") }
func (s *pulled) ended() *claude.Session { return s.session("stopped", "") }

// The owner asked for it from the board, and it is followed.
func (s *pulled) onBoard() {
	s.eves()
	s.labels()
	s.follow()
	s.log(10, journal.ReviewAsked, fromBoard)
}
func (s *pulled) follow() {
	t := Tracked{Name: aRepo, Repo: &s.Config.Repos[0]}
	if !s.listed {
		t.Pull = &s.Pull
	}
	s.Asked.Tracked[s.key()] = t
}

// The reviewer that reads c2 was launched at 20, and it has no session yet.
func (s *pulled) launched() {
	s.labels(reviewing)
	s.log(10, journal.ReviewRequested, "c2")
	s.log(20, journal.Reviewing, reviewing2)
}

// Its review ended with this verdict at 30, and it did not go out.
func (s *pulled) decided(verdict string) {
	s.launched()
	s.log(30, journal.Reviewed, ofCommit("c2", 1, verdict))
}

// Its review went out, and its labels say it.
func (s *pulled) reviewed(verdict string) {
	s.decided(verdict)
	s.log(31, journal.ReviewPosted, "c2")
	s.labels(map[string][]github.PullLabel{"automerge": {automerge}, "needs-you": {needsYou}}[verdict]...)
}

// The draft of the pull request of eve, that the owner was told of.
func (s *pulled) draft() {
	s.onBoard()
	s.log(20, journal.Reviewing, reviewing2)
	s.log(30, journal.Reviewed, ofCommit("c2", 1, "automerge"))
	s.told()
}
func (s *pulled) told() { s.Since = s.Now }

func ofCommit(sha string, round int, verdict string) string {
	return fmt.Sprintf(`{"sha":%q,"round":%d,"verdict":%q,"result":{"mode":"full"}}`, sha, round, verdict)
}

// Two tasks in a row that left nothing: until minute 119 nothing new is started.
func (s *pulled) pause() {
	s.events = append(s.events, eventsOf("widgets#90", 58, journal.NoResult)...)
	s.events = append(s.events, eventsOf("widgets#91", 59, journal.NoResult)...)
}

// The usage limit of Claude was reached, until then.
func (s *pulled) reached(until time.Time) {
	s.events = append(s.events, eventsOf("widgets#90", 59, journal.Limited, until.Format(time.RFC3339))...)
}

// Several pull requests at the same moment, and whatever is said of the issues of the first.
func inOne(all ...*pulled) (Reads, []journal.Event) {
	r, list, events := all[0].Reads, github.Snapshot{Issues: all[0].on}, slices.Clone(all[0].events)
	for i, s := range all {
		if s.listed {
			list.Pulls = append(list.Pulls, s.Pull)
		}
		if i > 0 {
			events = append(events, s.events...)
			r.Sessions = append(r.Sessions, s.Sessions...)
			maps.Copy(r.Results, s.Results)
			maps.Copy(r.Clocks, s.Clocks)
			maps.Copy(r.Pulls, s.Pulls)
			maps.Copy(r.Asked.Tracked, s.Asked.Tracked)
		}
	}
	r.Lists = map[string]github.Snapshot{aRepo: list}
	return r, events
}

type pullRuled struct {
	name string
	set  func(s *pulled)
	want string
}

// What is done for the reviews, and `[slot]` if it is one of them that keeps an issue from starting.
func done(r Reads, events []journal.Event, named bool) string {
	list := r.Lists[aRepo]
	list.Issues = append(slices.Clone(list.Issues), github.Issue{
		Repo: aRepo, Number: 8, Author: "dana", Body: criteria, Labels: []github.Label{toReady}, CreatedAt: minute(0).Format(inGitHub),
	})
	r.Lists = map[string]github.Snapshot{aRepo: list}
	v := Understand(r, journal.Understand(events))
	var its []Action
	starts := v.Paused || len(v.holders()) >= max(1, r.Config.Sessions) || !v.GitHubRead
	for _, a := range Decide(v) {
		if a.Key == "" || strings.Contains(a.Key, "!") {
			its = append(its, a)
		}
		starts = starts || a.Do == DoStart
	}
	s := words(its, named)
	if !starts {
		s = strings.TrimSpace(s + " [slot]")
	}
	return s
}

func checkPulls(t *testing.T, begin func(s *pulled), rows []pullRuled) {
	t.Helper()
	for _, c := range rows {
		s := pulledOf(9)
		begin(s)
		c.set(s)
		r, events := inOne(s)
		if got := done(r, events, false); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// Rows that say the same of the pull request of an agent and of one that the owner wrote.
func checkBoth(t *testing.T, begin func(s *pulled), rows []pullRuled) {
	t.Helper()
	checkPulls(t, begin, rows)
	for i := range rows {
		rows[i].name += ", in one of the owner"
	}
	checkPulls(t, func(s *pulled) { s.mine(); begin(s) }, rows)
}

// Its review, alone.
func (s *pulled) nine() *Review {
	r, events := inOne(s)
	return Understand(r, journal.Understand(events)).Reviews[0]
}
