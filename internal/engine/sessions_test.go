package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

const (
	second = time.Second
	aRepo  = "dana/widgets"
	aName  = "desk widgets#7 i1"
	aUUID  = "0a1b2c3d-1111-4222-8333-444455556666"
)

var opened = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

// world is what each pass reads. It begins with an issue at work in its first attempt, `s1`, launched 4 minutes ago.
type world struct {
	*sessions
	now    time.Time
	listed []claude.Session
	inside []string // the ids that somebody is inside of and that no session has
	err    error    // of the list
	events []journal.Event
	labels []github.Label
	pulls  []github.Pull
	reads  map[string]desk.PullReads
	left   map[string]desk.Result

	// Of the last pass.
	decides bool
	last    desk.Reads
	view    desk.View
}

func newWorld(t *testing.T) *world {
	w := &world{now: opened.Add(5 * time.Minute), labels: []github.Label{github.LabelWorking}, listed: []claude.Session{session("s1", aName)}}
	w.sessions = newSessions(func() ([]claude.Session, []string, error) { return slices.Clone(w.listed), w.inside, w.err }, claude.NewTranscripts(t.TempDir()))
	w.wrote("widgets#7", journal.Started, "")
	return w
}

func session(id, name string) claude.Session {
	return claude.Session{ID: id, Name: name, State: "working", Status: "busy", Background: true, StartedAt: opened.Add(time.Minute)}
}

func (w *world) wrote(key string, what journal.Kind, detail string) {
	at := opened.Add(time.Minute + time.Duration(len(w.events))*second)
	w.events = append(w.events, journal.Event{At: at.Format(inJournal), Key: key, Attempt: 1, What: what, Detail: detail})
}

// reviewer puts one to work in the pull request of eve, and nobody in the issue.
func (w *world) reviewer() {
	w.labels, w.events = nil, nil
	w.pulls = []github.Pull{{
		Repo: aRepo, Number: 50, Branch: "fix", State: github.StateOpen, CreatedAt: opened.Format(inJournal), CI: github.CIPassing, SHA: "c1", Base: "main",
		Author: "eve", Labels: []github.PullLabel{github.PullReviewing},
	}}
	w.wrote("widgets!50", journal.ReviewRequested, "c1")
	w.wrote("widgets!50", journal.Reviewing, `{"sha":"c1","round":2,"mode":"full"}`)
	w.listed = []claude.Session{session("r1", "desk-review widgets#50 r2")}
}

func (w *world) pass(later time.Duration) {
	w.now = w.now.Add(later)
	r := desk.Reads{
		Now: w.now, GitHubRead: true, Config: config.Config{Owner: "dana", Repos: []config.Repo{{Name: aRepo, Base: "main", MaxRounds: 3}}},
		Lists: map[string]github.Snapshot{aRepo: {Pulls: w.pulls, Issues: []github.Issue{
			{Repo: aRepo, Number: 7, Author: "dana", Body: "## Acceptance criteria\n- [ ] It expires\n", Labels: w.labels, CreatedAt: opened.Format(inJournal)},
		}}},
		Worktrees: map[string][]work.Workspace{aRepo: {{Issue: 7, Dir: "/h/ws/widgets/7", Branch: "agent/7-x", Attempt: 1, CreatedAt: opened.Format(inJournal)}}},
		Results:   w.left, Pulls: w.reads,
	}
	w.decides = w.read(&r)
	w.view = desk.Understand(r, journal.Understand(w.events))
	w.learn(r, w.view)
	w.last = r
}

// goOn is a pass each 5 seconds for so long.
func (w *world) goOn(long time.Duration) {
	for range long / (5 * second) {
		w.pass(5 * second)
	}
}

// lose is a first list without any session, and more of them for so long.
func (w *world) lose(long time.Duration) {
	w.listed = nil
	w.pass(5 * second)
	w.goOn(long)
}

func (w *world) fails(long time.Duration) {
	w.err = errors.New("claude does not answer")
	w.goOn(long)
	w.err = nil
}

// says is how the session is, and what is done then: nothing, if the pass is held.
func (w *world) says() string {
	run, kind := w.view.Issues[0].Run, desk.Implementer
	if len(w.view.Reviews) > 0 {
		run, kind = w.view.Reviews[0].Run, desk.Reviewer
	}
	said := []string{string(run.State(kind))}
	if !w.decides {
		return said[0] + ", held"
	}
	for _, a := range desk.Decide(w.view) {
		said = append(said, string(a.Do))
	}
	return strings.Join(said, " ")
}

func TestSessions(t *testing.T) {
	seen := func(w *world) { w.pass(0); w.goOn(60 * second) }
	resulted := func(w *world) {
		w.wrote("widgets#7", journal.Resulted, "")
		w.left = map[string]desk.Result{"widgets#7": {At: opened.Add(4 * time.Minute), Text: `{"status":"done","commit":"feat: x","summary":"S","criteria":[{"text":"It expires","met":true,"evidence":"e"}]}`}}
	}
	inside := func(w *world, ids ...string) { w.inside = ids; w.pass(5 * second) }
	for _, c := range []struct {
		name string
		do   func(w *world)
		want string
	}{
		{"it is there", seen, "busy"},
		{"out of the lists for 115 s", func(w *world) { seen(w); w.lose(115 * second) }, "unseen"},
		{"for 120 s: it is gone", func(w *world) { seen(w); w.lose(120 * second) }, "none start"},
		{"and it stays so", func(w *world) { seen(w); w.lose(time.Hour) }, "none start"},
		{"it ended, and the list says so", func(w *world) { seen(w); w.listed[0].State, w.listed[0].Status = "failed", ""; w.pass(5 * second) }, "ended start"},
		{"the lists fail", func(w *world) { seen(w); w.fails(10 * time.Minute) }, "busy, held"},
		{"the ones that fail do not count", func(w *world) { seen(w); w.lose(60 * second); w.fails(10 * time.Minute); w.goOn(40 * second) }, "unseen"},
		{"nor an hour that the computer slept", func(w *world) { seen(w); w.lose(60 * second); w.pass(time.Hour); w.goOn(40 * second) }, "unseen"},
		{"but for 15 s", func(w *world) { seen(w); w.lose(60 * second); w.pass(time.Hour); w.goOn(45 * second) }, "none start"},
		{"it is seen again, and lost: it has its 120 s", func(w *world) {
			seen(w)
			was := w.listed
			w.lose(100 * second)
			w.listed = was
			w.pass(5 * second)
			w.lose(115 * second)
		}, "unseen"},
		{"an old one with its name is in the list", func(w *world) {
			seen(w)
			old := session("s0", aName)
			old.State, old.Status = "stopped", ""
			w.listed = []claude.Session{old}
			w.pass(5 * second)
			w.goOn(120 * second)
		}, "ended start"},
		{"a reviewer, for 120 s", func(w *world) { w.reviewer(); seen(w); w.lose(120 * second) }, "none retry"},

		{"a new engine does not see the one that was launched: 115 s", func(w *world) { w.lose(115 * second) }, "unseen"},
		{"and 120 s", func(w *world) { w.lose(120 * second) }, "none start"},
		{"one that left a result is waited for too", func(w *world) { resulted(w); w.lose(115 * second) }, "unseen"},
		{"and then its result goes on", func(w *world) { resulted(w); w.lose(120 * second) }, "none inspect"},
		{"one that was stopped is not", func(w *world) { resulted(w); w.wrote("widgets#7", journal.Stopped, ""); w.lose(0) }, "none inspect"},
		{"nor does it see the reviewer: 115 s", func(w *world) { w.reviewer(); w.lose(115 * second) }, "unseen"},
		{"and the reviewer for 120 s", func(w *world) { w.reviewer(); w.lose(120 * second) }, "none retry"},

		{"he is in one that no list has: 115 s", func(w *world) { inside(w, "da1be401"); w.goOn(115 * second) }, "busy, held"},
		{"for 120 s, and never again", func(w *world) { inside(w, "da1be401"); w.goOn(time.Hour) }, "busy"},
		{"there neither the lists that fail nor the sleep count", func(w *world) {
			inside(w, "da1be401")
			w.goOn(60 * second)
			w.fails(10 * time.Minute)
			w.pass(time.Hour)
			w.goOn(40 * second)
		}, "busy, held"},
		{"it came back, and is out again", func(w *world) {
			inside(w, "da1be401")
			w.goOn(90 * second)
			inside(w)
			inside(w, "da1be401")
			w.goOn(90 * second)
		}, "busy, held"},
		{"he is in another one, 90 s later", func(w *world) {
			inside(w, "da1be401")
			w.goOn(90 * second)
			inside(w, "da1be401", "cc33dd44")
			w.goOn(90 * second)
		}, "busy, held"},
		{"he is in his own chat, that is in the list", func(w *world) {
			chat := session("x", "my own chat")
			chat.Background, chat.Attached = false, true
			w.listed = append(w.listed, chat)
			w.pass(0)
		}, "busy"},
		{"he is in the one at work, and it drops out of the list", func(w *world) {
			w.listed[0].Attached = true
			w.pass(0)
			w.inside = []string{"s1"}
			w.lose(100 * second)
		}, "visited, held"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			c.do(w)
			if got := w.says(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// What is said when the list fails or he is in one that it leaves out, and what the board keeps meanwhile.
func TestSessionProblems(t *testing.T) {
	w := newWorld(t)
	w.pass(0)
	says := func(at time.Time, want ...string) {
		t.Helper()
		b := desk.Board(w.view)
		if !slices.Equal(b.Problems, want) || !w.last.Read.Sessions.Equal(at) {
			t.Errorf("got %q, read at %v; want %q, at %v", b.Problems, w.last.Read.Sessions, want, at)
		}
		if len(b.Tasks) != 1 || b.Tasks[0].Label != desk.StageWorking || b.Tasks[0].SessionID != "s1" {
			t.Errorf("the board does not keep what it had: %+v", b.Tasks)
		}
	}
	first := w.now
	w.fails(5 * time.Minute)
	says(first, "Could not read the Claude sessions: claude does not answer")
	w.inside = []string{"da1be401"}
	w.pass(5 * second)
	says(w.now, "You are inside a session that is not in the list from Claude: waiting a little before going on.")
	w.inside = nil
	w.pass(5 * second)
	says(w.now)
}

func TestClocks(t *testing.T) {
	w := newWorld(t)
	w.pass(0)
	w.goOn(30 * second)
	w.pass(3 * time.Hour) // the computer slept
	if ran := w.view.Issues[0].Ran; ran != 45*second {
		t.Errorf("it has run for %v", ran)
	}
}

// Whose transcripts are read, as the next pass shows it.
func TestActivities(t *testing.T) {
	const pull = "/h/reviews/widgets-50/pull"
	for _, c := range []struct {
		name string
		do   func(w *world)
		want string // the file that it has read
	}{
		{"one at work", func(w *world) {}, "src/a.ts"},
		{"its whole id is not known yet", func(w *world) { w.listed[0].SessionID = "" }, ""},
		{"its issue is in review", func(w *world) { w.labels = []github.Label{github.LabelReview} }, ""},
		{"a reviewer, from its copy of the pull request", func(w *world) {
			w.reviewer()
			w.listed[0].SessionID = aUUID
			w.reads = map[string]desk.PullReads{"widgets!50": {Copies: &work.ReviewSpace{PullDir: pull, Changed: []string{"src/a.ts", "src/b.ts"}}}}
		}, "src/a.ts"},
	} {
		w := newWorld(t)
		projects := t.TempDir()
		w.transcripts = claude.NewTranscripts(projects)
		w.listed[0].SessionID = aUUID
		c.do(w)
		folder := "/h/ws/widgets/7"
		if w.reads != nil {
			folder = pull
		}
		line := `{"type":"assistant","timestamp":"2026-12-19T10:04:00.000Z","message":{"content":[{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"` + folder + `/src/a.ts"}}]}}`
		if err := errors.Join(os.Mkdir(filepath.Join(projects, "x"), 0o700), os.WriteFile(filepath.Join(projects, "x", aUUID+".jsonl"), []byte(line+"\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		w.pass(0)
		w.pass(5 * second)
		got, b := "", desk.Board(w.view)
		for _, x := range b.Tasks {
			if x.Activity != nil {
				got = x.Activity.Steps[0].Text
			}
		}
		for _, x := range b.Reviews {
			if x.Activity == nil || x.Files == nil || *x.Files != (desk.FilesRead{Read: 1, Total: 2}) {
				t.Errorf("%s: shown %+v and %+v", c.name, x.Activity, x.Files)
			} else {
				got = x.Activity.Steps[0].Text
			}
		}
		if read := len(w.last.Activities) > 0; got != c.want || read != (c.want != "") {
			t.Errorf("%s: read: %v, and it shows %q, want %q", c.name, read, got, c.want)
		}
	}
}

// One that was stopped and is listed with a later start was opened again.
func TestReopened(t *testing.T) {
	s := newSessions(nil, nil)
	s.stop("s1", opened)
	for _, x := range []struct {
		started time.Time
		live    bool
	}{{opened.Add(-second), false}, {opened.Add(second), true}} {
		c := session("s1", aName)
		c.StartedAt = x.started
		if s.take(opened.Add(5*second), []claude.Session{c}, nil); s.all[0].Live() != x.live {
			t.Errorf("started at %s, it is %+v", x.started, s.all[0])
		}
	}
}
