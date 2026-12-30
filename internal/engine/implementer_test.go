package engine

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// falls has the engine fall when a command that has that is run for the first time from now on: before it, or once it is done. Another one starts then.
func (o *office) falls(command string, after bool) {
	fell := false
	o.around = func(line string, run func()) {
		if order, _, _ := strings.Cut(line, " --body="); fell || !strings.Contains(order, command) {
			run()
			return
		}
		fell = true
		if after {
			run()
		}
		panic("a fall")
	}
}

// goOnAfterFall goes on for so long with another engine, once this one has fallen. There is never more than one session alive.
func (o *office) goOnAfterFall(long time.Duration) {
	o.Helper()
	if !slices.ContainsFunc(o.log, func(line string) bool { return strings.HasPrefix(line, "Internal error: a fall") }) {
		o.Fatal("it did not fall")
	}
	o.engine()
	for range int(long / (15 * second)) {
		o.pass(15*second, true)
		if o.alive() > 1 {
			o.Fatalf("%d sessions are alive", o.alive())
		}
	}
}

// appears has the lists give the sessions that they did not have.
func (o *office) appears() {
	o.sessions, o.hidden, o.late = slices.Concat(o.sessions, o.hidden), nil, false
}

func (o *office) say(text string, how How) Answer {
	o.Helper()
	got, err := o.e.say(key, text, how)
	o.must(err)
	return got
}

// said gives each message of the 7, with how it is.
func (o *office) said() (all []string) {
	for _, x := range journal.Understand(o.journal()).Of(key).Talk.Exchanges {
		for _, m := range x.Said {
			all = append(all, m.Text+": "+string(m.State))
		}
	}
	return all
}

// asked has the 7 ask which one.
func (o *office) asked() {
	o.pass(0, true)
	o.question("Which one?")
	o.goOn(time.Minute)
}

func TestFallAroundALaunch(t *testing.T) {
	for _, x := range []struct {
		name, command string
		after, late   bool
		launched      []string
		journal       string
	}{
		{"before anything is written", "gh issue edit", true, false, []string{"widgets#7 i2"}, "started"},
		{"before the launch", "claude --bg", false, false, []string{"widgets#7 i2"}, "started retried"},
		{"after it", "claude --bg", true, false, []string{"widgets#7 i1"}, "started"},
		{"after it, and the lists are late", "claude --bg", true, true, []string{"widgets#7 i1"}, "started"},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.falls(x.command, x.after)
			o.late = x.late
			o.pass(0, true)
			o.goOnAfterFall(time.Minute)
			o.appears()
			o.goOnAfterFall(4 * time.Minute)
			o.launched(x.launched...)
			o.wrote(key, x.journal)
		})
	}
}

// skill has dana choose one for her repos.
func (o *office) skill() {
	o.write("skills/go-rules/SKILL.md", "---\nname: go-rules\ndescription: Rules of %s\n---\nx\n", "Go")
	o.config = strings.Replace(o.config, `"owner"`, `"skills":{"dana":["`+filepath.Join(o.data(), "skills/go-rules")+`"]},"owner"`, 1)
}

// skilled says whether each session that was launched has it, and the one for writing.
func (o *office) skilled() {
	o.Helper()
	for i, l := range o.launches {
		if l.skills["go-rules"] == "" || l.skills[brief.WritingSkill] == "" {
			o.Errorf("session %d has only the skills %v", i+1, slices.Sorted(maps.Keys(l.skills)))
		}
	}
}

// A message waits for the session to stop, and goes to its conversation. What it says then is the answer.
func TestTells(t *testing.T) {
	o := newOffice(t)
	o.skill()
	o.pass(0, true)
	o.pass(5*second, false)
	if got := o.say("Use a cookie", Send); got != Said {
		t.Fatalf("got %s", got)
	}
	o.goOn(time.Minute)
	o.launched("widgets#7 i1")
	o.session("s1", "done", "idle")
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	o.skilled()
	o.wrote(key, "started said heard")
	if o.alive() != 1 || !strings.Contains(o.launches[1].brief, "Use a cookie") || !slices.Equal(o.said(), []string{"Use a cookie: read"}) {
		t.Errorf("%d alive, it was told %q, and the messages are %q", o.alive(), o.launches[1].brief, o.said())
	}
	o.write("workspaces/widgets/7/a.go", "changed")
	o.left(doneText)
	o.session("s2", "done", "")
	o.goOn(time.Minute)
	if !slices.Equal(o.said(), []string{"Use a cookie: answered"}) || o.last(journal.Answered) != "Yes" {
		t.Errorf("the messages are %q, and it answered %q", o.said(), o.last(journal.Answered))
	}
}

// One that asked is told at once, and it works again. Nothing of that is seen on GitHub.
func TestTellsOneThatAsked(t *testing.T) {
	o := newOffice(t)
	o.asked()
	o.say("The first", Send)
	o.pass(5*second, false)
	o.wrote(key, "started asking stopped commented needs-you said heard resumed")
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	if x := o.e.issue(key); x.Stage != desk.StageWorking || o.labels(7) != "needs-you" {
		t.Errorf("it is %s, and GitHub has %s", x.Stage, o.labels(7))
	}
}

func TestTellsNow(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.pass(5*second, false)
	o.say("Stop that", Now)
	o.pass(5*second, false)
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	if o.alive() != 1 {
		t.Errorf("%d alive", o.alive())
	}
}

// There is nobody to write to, or he is in there and can write himself.
func TestSayIsRefused(t *testing.T) {
	o := newOffice(t)
	if got := o.say("Hello", Send); got != Gone {
		t.Errorf("before anything is read, %s", got)
	}
	o.pass(0, true)
	o.pass(5*second, false)
	o.inside = "s1"
	o.pass(5*second, false)
	if got := o.say("Hello", Send); got != Inside {
		t.Errorf("inside, %s", got)
	}
	if got, err := o.e.say("widgets#99", "Hello", Send); got != Gone || err != nil {
		t.Errorf("to nobody, %s, %v", got, err)
	}
	o.wrote(key, "started")
}

func TestFallAroundAMessage(t *testing.T) {
	for _, x := range []struct {
		name, command string
		after         bool
		journal       string
	}{
		{"before its session is stopped", "claude stop", false, "started said heard"},
		{"once it is", "claude stop", true, "started said heard"},
		{"before the launch", "claude --bg", false, "started said heard unheard heard"},
		{"after it", "claude --bg", true, "started said heard"},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.pass(0, true)
			o.pass(5*second, false)
			o.falls(x.command, x.after)
			o.say("Use a cookie", Now)
			o.pass(5*second, false)
			o.goOnAfterFall(5 * time.Minute)
			o.launched("widgets#7 i1", "widgets#7 i1 1")
			o.wrote(key, x.journal)
			if !slices.Equal(o.said(), []string{"Use a cookie: read"}) {
				t.Errorf("the messages are %q", o.said())
			}
		})
	}
}

// One that cannot be delivered is tried three times; then the owner knows, and may send it again.
func TestMessageThatDoesNotArrive(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.pass(5*second, false)
	o.fails = "claude --bg"
	o.say("Use a cookie", Now)
	o.goOn(2 * time.Minute)
	o.wrote(key, "started said heard unheard heard unheard heard unheard")
	if len(o.notices) != 1 || o.notices[0].Title != "Your message did not arrive: widgets#7" || !slices.Equal(o.said(), []string{"Use a cookie: lost"}) {
		t.Errorf("he is told %q, and the messages are %q", o.notices, o.said())
	}
	o.fails = ""
	id := journal.Understand(o.journal()).Of(key).Talk.Exchanges[0].Said[0].ID
	if got := o.say(id, Again); got != Said {
		t.Fatalf("got %s", got)
	}
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	if !slices.Equal(o.said(), []string{"Use a cookie: read"}) {
		t.Errorf("the messages are %q", o.said())
	}
}

// Nobody can tell whether it was launched: it is not launched again until the lists have said for a while that it is not there.
func TestUnsureLaunch(t *testing.T) {
	o := newOffice(t)
	o.cut = "claude --bg"
	o.pass(0, true)
	o.cut = ""
	o.goOn(100 * second)
	o.launched()
	o.wrote(key, "started error")
	if got := o.last(journal.Failed); got != "Not sure the session was launched: claude: killed" {
		t.Errorf("it says %q", got)
	}
	o.goOn(time.Minute)
	o.launched("widgets#7 i2")
}

// While the owner is inside nothing is done to it. When he leaves it working, it goes on in a copy with the limits of the start.
func TestOwnerInside(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.goOn(20 * time.Minute)
	o.inside = "s1"
	o.goOn(90 * time.Minute)
	o.launched("widgets#7 i1")
	o.wrote(key, "started")
	o.inside = ""
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	if o.alive() != 1 {
		t.Errorf("%d alive", o.alive())
	}
	o.goOn(35 * time.Minute)
	o.wrote(key, "started")
	o.goOn(10 * time.Minute) // its hour is the one of before, without the time that he was inside
	o.wrote(key, "started asking stopped commented needs-you")
}

// What was read at the beginning of the pass may not be so any more when a session is about to be stopped: the list is asked for again.
func TestLooksAgainBeforeAStop(t *testing.T) {
	for _, x := range []struct {
		name, journal string
		changes       func(o *office)
	}{
		{"he goes in", "started said", func(o *office) { o.inside = "s1" }},
		{"he goes into one that the list does not have", "started said", func(o *office) { o.inside = "da1be401" }},
		{"the list fails", "started said error", func(o *office) { o.fails = "claude agents" }},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.pass(0, true)
			o.pass(5*second, false)
			o.say("Use a cookie", Now)
			lists := 0
			o.around = func(line string, run func()) {
				if strings.HasPrefix(line, "claude agents") {
					if lists++; lists == 2 {
						x.changes(o)
					}
				}
				run()
			}
			o.pass(5*second, false)
			o.launched("widgets#7 i1")
			o.wrote(key, x.journal)
			if lists != 2 || o.alive() != 1 {
				t.Errorf("%d lists, and %d alive", lists, o.alive())
			}
		})
	}
}

// He goes into the session of one that asked, and leaves it at work: the engine takes it back, with its limits. Its label on GitHub stays.
func TestTakesBack(t *testing.T) {
	o := newOffice(t)
	o.skill()
	o.asked()
	o.inside = "s1"
	o.session("s1", "working", "busy")
	o.goOn(time.Minute)
	o.wrote(key, "started asking stopped commented needs-you joined")
	o.launched("widgets#7 i1")
	o.inside = ""
	o.goOn(time.Minute)
	o.wrote(key, "started asking stopped commented needs-you joined resumed")
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	o.skilled()
	if x := o.e.issue(key); x.Stage != desk.StageWorking || o.alive() != 1 || o.labels(7) != "needs-you" {
		t.Errorf("it is %s, with %d alive, and GitHub has %s", x.Stage, o.alive(), o.labels(7))
	}
}

// The engine starts again when he has just left it at work: only the journal knows that he was inside. It gets its limits back, and once.
func TestTakesBackAfterARestart(t *testing.T) {
	o := newOffice(t)
	o.asked()
	o.inside = "s1"
	o.session("s1", "working", "busy")
	o.pass(5*second, false)
	o.inside = ""
	o.engine()
	o.pass(5*second, true)
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	if o.alive() != 1 {
		t.Errorf("%d alive", o.alive())
	}
}

// He leaves it with nothing new, and it is stopped. The stop is written before, once however many times it fails, so a later visit comes after it.
func TestStopAfterAVisit(t *testing.T) {
	o := newOffice(t)
	o.asked()
	o.inside = "s1"
	o.session("s1", "done", "idle")
	o.pass(5*second, false)
	o.inside, o.fails = "", "claude stop"
	o.goOn(3 * time.Minute)
	o.wrote(key, "started asking stopped commented needs-you joined stopped error error error error")
	o.inside, o.fails = "s1", ""
	o.session("s1", "working", "busy")
	o.goOn(time.Minute)
	o.inside = ""
	o.goOn(time.Minute)
	o.wrote(key, "started asking stopped commented needs-you joined stopped error error error error joined resumed")
	o.launched("widgets#7 i1", "widgets#7 i1 1")
}

// The copy with the limits of the start cannot be made: nothing is left at work without them.
func TestCopyThatCannotStart(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.pass(5*second, false)
	o.inside = "s1"
	o.pass(5*second, false)
	o.inside, o.fails = "", "claude --bg"
	o.pass(5*second, false)
	o.wrote(key, "started error")
	if o.alive() != 0 || !strings.HasPrefix(o.last(journal.Failed), string(journal.Launching)) {
		t.Errorf("%d alive, and it says %q", o.alive(), o.last(journal.Failed))
	}
	o.fails = ""
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
}

func TestStopsAStray(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.sessions = append(o.sessions, object{
		"id": "old", "name": "desk widgets#7 i0", "state": "working", "status": "busy", "kind": "background", "sessionId": aUUID, "startedAt": opened.UnixMilli(),
	})
	o.goOn(time.Minute)
	o.wrote(key, "started stopped")
	o.launched("widgets#7 i1")
	if o.last(journal.Stopped) != "desk widgets#7 i0" {
		t.Errorf("it stopped %q", o.last(journal.Stopped))
	}
}

// A new attempt knows what the one before asked and what he says, and writes as he likes. What cannot be used is said, and it starts without it.
func TestWhatAnAttemptIsGiven(t *testing.T) {
	o := newOffice(t)
	o.asked()
	with(o.on("7"), object{
		"labels":   list{object{"name": "agent:implement"}},
		"comments": list{object{"id": "c1", "reactionGroups": list{}, "author": object{"login": "dana"}, "body": "The second one", "createdAt": o.now.Add(second).Format(inJournal), "url": ""}},
	})
	o.write("nuances/default.md", "Short sentences, always.\n")
	o.write("nuances/dana/widgets.md", "%s", strings.Repeat("x", 9000))
	o.config = strings.Replace(o.config, `"owner"`, `"skills":{"dana":["/nowhere/rules"]},"owner"`, 1)
	o.pass(time.Minute, true)
	if o.launched("widgets#7 i1", "widgets#7 i2"); o.Failed() {
		o.Fatal(o.log)
	}
	for _, want := range []string{"Which one?", "The second one"} {
		if !strings.Contains(o.launches[1].brief, want) {
			t.Errorf("the brief does not have %q", want)
		}
	}
	if page := o.launches[1].skills[brief.WritingSkill]; !strings.HasSuffix(page, "\n## From the user\n\nShort sentences, always.\n") {
		t.Errorf("the skill for writing ends in %q", page[max(0, len(page)-200):])
	}
	if p := o.problems(); len(p) != 2 || !strings.HasPrefix(p[0], "The skill /nowhere/rules cannot be used: ") || !strings.HasSuffix(p[1], "/nuances/dana/widgets.md are over 8 KB: the texts are written without them") {
		t.Errorf("the board says %q", p)
	}
}

// The text of an agent that did not open the skill goes out all the same, and the board says it.
func TestWroteWithoutTheSkill(t *testing.T) {
	const asks = "The agent of widgets#7 did not open the skill for writing: look at how its pull request reads"
	for name, c := range map[string]struct {
		did  string
		want []string
	}{
		"nobody knows": {"", nil},
		"it did not":   {`"name":"Read","input":{"file_path":"x"}`, []string{asks}},
		"it did":       {`"name":"Skill","input":{"skill":"desk:github-writing"}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffice(t)
			o.pass(0, true)
			if c.did != "" {
				folder := filepath.Join(o.home, ".claude", "projects", "x")
				o.must(os.MkdirAll(folder, 0o700))
				o.must(os.WriteFile(filepath.Join(folder, "0a1b2c3d-1111-4222-8333-000000000001.jsonl"),
					[]byte(`{"type":"assistant","timestamp":"2026-12-19T10:04:00.000Z","message":{"content":[{"type":"tool_use","id":"a",`+c.did+"}]}}\n"), 0o600))
			}
			o.done(doneText)
			o.goOn(time.Minute)
			if o.last(journal.Published) == "" || !slices.Equal(o.problems(), c.want) {
				t.Errorf("published %q, and the board says %q", o.last(journal.Published), o.problems())
			}
		})
	}
}

// One that comes back from a review knows its problems, and what was answered to the one before; one that he asks for, what the last review said.
func TestWhatAnAttemptKnowsOfTheReview(t *testing.T) {
	const review = `{"sha":"c100","round":2,"verdict":"back","result":{"mode":"full","findings":[{"path":"a.go","line":3,"severity":"high","category":"quality",` +
		`"title":"It never expires","body":"No clock."}],"review":{"opening":"One thing.","comments":[{"path":"a.go","line":3,"body":"When does it expire?"}]}}}`
	reviewed := func(o *office) {
		o.merged(true)
		with(o.on("100"), object{"state": "OPEN", "mergedAt": nil})
		o.must(o.e.write("widgets!100", 0, journal.Reviewed, review))
		o.must(o.e.write("widgets!100", 0, journal.ReviewPosted, "c100"))
	}
	has := func(o *office, want ...string) {
		o.Helper()
		if o.launched("widgets#7 i1", "widgets#7 i2"); o.Failed() {
			o.Fatal(o.log)
		}
		for _, s := range want {
			if !strings.Contains(o.launches[1].brief, s) {
				o.Errorf("the brief does not have %q", s)
			}
		}
	}
	t.Run("it comes back", func(t *testing.T) {
		o := newOffice(t)
		reviewed(o)
		reply := "It is as you asked"
		o.must(o.e.write("widgets!100", 0, journal.ReviewBack, journal.BackDetail("c100", "review", &reply)))
		with(o.on("7"), object{"labels": list{object{"name": "agent:implement"}}})
		o.pass(2*time.Minute, true)
		has(o, "[high · quality] `a.go:3` It never expires", reply)
	})
	t.Run("he asks", func(t *testing.T) {
		o := newOffice(t)
		reviewed(o)
		o.reviews["100"] = list{object{"id": 1, "comments": list{}, "user": object{"login": "dana"}, "state": "COMMENTED", "body": "🔍 It is on GitHub.\n\n" + github.Mark, "submitted_at": o.now.Format(time.RFC3339)}}
		o.thread("T1", "dana", "🔍 When does it expire?\n\n"+github.Mark)
		o.command("100", "/agent do that")
		o.pass(2*time.Minute, true)
		has(o, `{"by":"reviewer","text":"It is on GitHub."}`, `{"thread":"T1","at":"`+"`a.go:2`"+`","state":"open","said":[{"by":"reviewer","text":"When does it expire?"}]}`, "do that")
	})
}

// What no session may start on is asked, and what may go away by itself is tried again.
func TestAttemptThatCannotStart(t *testing.T) {
	again := func(o *office) {
		with(o.on("7"), object{"labels": list{object{"name": "agent:implement"}}})
		o.pass(time.Minute, true)
	}
	for _, x := range []struct {
		name, asks string
		do         func(o *office)
	}{
		{"it changed what is protected", "I am not starting another session: the worktree has changes in protected paths: vercel.json.", func(o *office) {
			o.write("workspaces/widgets/7/vercel.json", "changed")
			again(o)
		}},
		{"it changed the environment", "I am not starting another session: the worktree environment was tampered with (", func(o *office) {
			o.write("workspaces/widgets/7/.git", "gitdir: /nowhere")
			again(o)
		}},
		{"git cannot make the worktree", "Could not prepare the worktree: ", func(o *office) {
			o.must(os.RemoveAll(filepath.Join(o.data(), "workspaces/widgets")))
			o.fails = "worktree add"
			again(o)
		}},
		{"there is no network, five times", "Could not start: ", func(o *office) {
			o.fails = " fetch "
			again(o)
			for range 3 {
				o.pass(time.Minute, true)
			}
			if got := journal.LastOf(o.journal(), journal.Asking); got.Detail != "Which one?" {
				t.Errorf("it asks too early: %q", got.Detail)
			}
			o.pass(time.Minute, true)
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.asked()
			x.do(o)
			o.launched("widgets#7 i1")
			if got := o.last(journal.Asking); !strings.HasPrefix(got, x.asks) {
				t.Errorf("it asks %q; the log is %q", got, o.log)
			}
		})
	}
}
