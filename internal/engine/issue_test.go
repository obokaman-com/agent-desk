package engine

import (
	"agent-desk/internal/brief"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/journal"
)

// question has the session of the 7 end with a question.
func (o *office) question(question string) {
	o.left(`{"status":"needs-you","question":"` + question + `","tried":""}`)
	o.session(o.newest(), "done", "idle")
}

// newest is the last session that was launched.
func (o *office) newest() string { return o.sessions[len(o.sessions)-1].(object)["id"].(string) }

const (
	askedText = "**agent-desk needs you**\n\nWhich one?\n\nTo go on, reply here with a comment that starts with `/agent`."
)

// A question is on GitHub, whole and once, and he is told when all of it is done.
func TestAsks(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.question("Which one?")
	o.around = func(line string, run func()) {
		if run(); strings.HasPrefix(line, "gh issue") && len(o.notices) > 0 {
			t.Errorf("he was told before %q", line)
		}
	}
	o.pass(5*second, false)
	o.around = nil
	o.goOn(2 * time.Minute)
	o.wrote(key, "started asking stopped commented needs-you")
	if got := o.written(7); !slices.Equal(got, []string{askedText}) || o.labels(7) != "needs-you" || len(o.on("7")["assignees"].(list)) != 1 {
		t.Errorf("it has %q and %q", o.labels(7), got)
	}
	if want := (Notice{"Needs you: widgets#7", "Which one?", "needs-you", key}); !slices.Equal(o.notices, []Notice{want}) {
		t.Errorf("he is told %q", o.notices)
	}
}

func TestFallAroundAQuestion(t *testing.T) {
	for _, x := range []struct {
		name, command string
		after         bool
	}{
		{"before the comment", "gh issue comment", false},
		{"after it", "gh issue comment", true},
		{"after the label", "gh issue edit 7 -R dana/widgets --add-label", true},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.pass(0, true)
			o.question("Which one?")
			o.falls(x.command, x.after)
			o.pass(5*second, false)
			o.goOnAfterFall(2 * time.Minute)
			o.launched("widgets#7 i1")
			if got := o.written(7); !slices.Equal(got, []string{askedText}) || o.labels(7) != "needs-you" || o.last(journal.NeedsYou) != "Which one?" {
				t.Errorf("it has %q and %q", o.labels(7), got)
			}
		})
	}
}

// Hours without being able to ask on GitHub: he is told once, here, and all goes on when it can.
func TestQuestionThatCannotGoOut(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.question("Which one?")
	o.fails = "gh issue comment"
	o.goOn(30 * time.Minute)
	if len(o.notices) != 1 || o.notices[0].Text != "Which one?" || o.labels(7) != "implementing" {
		t.Errorf("he is told %q, and it has %q", o.notices, o.labels(7))
	}
	o.fails = ""
	o.goOn(time.Minute)
	if got := o.written(7); len(o.notices) != 1 || !slices.Equal(got, []string{askedText}) || o.labels(7) != "needs-you" {
		t.Errorf("he is told %q, and it has %q and %q", o.notices, o.labels(7), got)
	}
}

// done has the session of the 7 end with work, in a file of its own.
func (o *office) done(text string) {
	o.write("workspaces/widgets/7/"+o.newest()+".go", "package a\n")
	o.left(text)
	o.session(o.newest(), "done", "idle")
}

// command has dana write one, on the issue or on a pull request, later than anything before it.
func (o *office) command(n, body string) {
	o.now = o.now.Add(second)
	o.comments(n, body)
}

// onGitHub is the last commit of the branch of the 7 there: its message.
func (o *office) onGitHub() string {
	c := exec.Command("git", "-C", filepath.Join(filepath.Dir(o.e.config.Repos[0].Path), "remote.git"), "log", "-1", "--format=%s", "agent/7-issue-7")
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// A result is inspected with its session stopped, and then it is published, once.
func TestPublishes(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.session("s1", "working", "busy") // it may still change it
	o.pass(5*second, false)
	o.wrote(key, "started")
	o.session("s1", "done", "idle")
	o.pass(5*second, false)
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1")
	o.wrote(key, "started stopped published")
	if len(o.pulls) != 1 || o.onGitHub() != "feat: x" || o.labels(7) != "implemented" || len(o.written(7)) != 0 {
		t.Fatalf("%d pull requests, with %q; the issue has %q and %q", len(o.pulls), o.onGitHub(), o.labels(7), o.written(7))
	}
	if p := o.pulls[0].(object); p["title"] != "feat: x" || p["body"] != "Closes #7\n\nS\n" || o.last(journal.Published) != p["url"] {
		t.Errorf("got %v", p)
	}
	if want := (Notice{"Ready for review: widgets#7", "Issue 7", "review", key}); !slices.Equal(o.notices, []Notice{want}) {
		t.Errorf("he is told %q", o.notices)
	}
}

// Never two pull requests, two answers nor another session, wherever the engine falls.
func TestFallAroundAPublication(t *testing.T) {
	for _, command := range []string{" push ", "gh pr create", "gh issue comment", "gh issue edit 7 -R dana/widgets --add-label=agent:implemented"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, after it: %t", command, after), func(t *testing.T) {
				o := newOffice(t)
				with(o.on("7"), object{"labels": list{object{"name": "agent:needs-you"}}})
				o.command("7", "/agent do it")
				o.pass(0, true)
				o.done(doneText)
				o.falls(command, after)
				o.pass(5*second, false)
				o.goOnAfterFall(2 * time.Minute)
				o.launched("widgets#7 i1")
				o.wrote(key, "command labelled started stopped published replied")
				if len(o.pulls) != 1 || o.onGitHub() != "feat: x" || o.labels(7) != "implemented" {
					t.Fatalf("%d pull requests, with %q; the issue has %q", len(o.pulls), o.onGitHub(), o.labels(7))
				}
				want := []string{"/agent do it", fmt.Sprintf("**agent-desk**\n\nDone in the PR: %s\n\nS", o.pulls[0].(object)["url"])}
				if !slices.Equal(o.written(7), want) {
					t.Errorf("the issue has %q", o.written(7))
				}
			})
		}
	}
}

// He writes, or goes into the session, when what it left is about to go out: it does not.
func TestHeldBack(t *testing.T) {
	for _, what := range []string{"its work", "its question"} {
		for _, he := range []string{"writes", "goes in"} {
			t.Run(what+", and he "+he, func(t *testing.T) {
				o := newOffice(t)
				o.pass(0, true)
				if what == "its work" {
					o.done(doneText)
				} else {
					o.question("Which one?")
				}
				stopped, said := false, make(chan Answer, 1)
				o.around = func(line string, run func()) {
					if stopped && strings.HasPrefix(line, "claude agents") { // the last thing that is looked at
						stopped = false
						if he == "goes in" {
							o.inside = "s1"
						} else {
							go func() { answer, _ := o.e.Say(key, "Use a cookie", Send); said <- answer }()
							time.Sleep(20 * time.Millisecond) // it has arrived
						}
					}
					stopped = stopped || strings.HasPrefix(line, "claude stop")
					run()
				}
				o.pass(5*second, false)
				o.pass(5*second, false)
				o.e.obey() // nobody is left waiting
				if len(o.pulls) != 0 || o.onGitHub() != "" || len(o.written(7)) != 0 || len(o.notices) != 0 || o.labels(7) != "implementing" {
					t.Errorf("it went out: %v, %q, %q, %q", o.pulls, o.onGitHub(), o.written(7), o.labels(7))
				}
				if he == "goes in" {
					o.wrote(key, map[string]string{"its work": "started stopped", "its question": "started asking stopped dropped"}[what])
				} else if o.launched("widgets#7 i1", "widgets#7 i1 1"); <-said != Said || !strings.Contains(o.launches[1].brief, "Use a cookie") {
					t.Error("it was not told")
				}
			})
		}
	}
}

// One that cannot be published is tried twice, and then he is asked. A bare /agent is enough to publish it, with no other session.
func TestPublicationThatFails(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.fails = "gh pr create"
	o.pass(5*second, false)
	o.wrote(key, "started stopped error")
	o.goOn(2 * time.Minute)
	o.wrote(key, "started stopped error error asking commented needs-you")
	if got := o.last(journal.NeedsYou); got != `Could not publish: "gh pr create" failed (code 1): no luck` {
		t.Errorf("it asks %q", got)
	}
	o.fails = ""
	o.command("7", "/agent")
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1")
	if len(o.pulls) != 1 || o.labels(7) != "implemented" || len(o.on("7")["assignees"].(list)) != 1 {
		t.Errorf("%d pull requests, and the issue has %q", len(o.pulls), o.labels(7))
	}
}

// His pull request is closed, and he tells the session to go on: what it does then goes out in another one.
func TestPullRequestThatWasClosed(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	with(o.on("100"), object{"state": "CLOSED", "closedAt": o.now.Format(inJournal)})
	o.goOn(time.Minute)
	if got := o.last(journal.NeedsYou); got != "The PR was closed without merging. Tell me whether to try again or drop the task." {
		t.Fatalf("it asks %q", got)
	}
	o.say("Do it with a cookie", Send)
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i1 1")
	o.done(strings.Replace(doneText, "feat: x", "feat: y", 1))
	o.goOn(2 * time.Minute)
	if len(o.pulls) != 2 || o.onGitHub() != "feat: y" || o.labels(7) != "implemented" || len(o.on("7")["assignees"].(list)) != 1 {
		t.Errorf("%d pull requests, with %q; the issue has %q", len(o.pulls), o.onGitHub(), o.labels(7))
	}
}

// On one that was closed he can also ask for another attempt.
func TestCommandOnAPullRequestThatWasClosed(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	with(o.on("100"), object{"state": "CLOSED", "closedAt": o.now.Format(inJournal)})
	o.goOn(time.Minute)
	o.command("100", "/agent with a cookie")
	o.goOn(time.Minute)
	if o.launched("widgets#7 i1", "widgets#7 i2"); !t.Failed() && !strings.Contains(o.launches[1].brief, "with a cookie") {
		t.Error("it does not know what he asked for")
	}
}

// With something to say, his /agent is another attempt, also after a publication that failed.
func TestCommandAfterAPublicationThatFailed(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.fails = "gh pr create"
	o.goOn(2 * time.Minute)
	o.fails = ""
	o.command("7", "/agent and a test")
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
	if len(o.pulls) != 0 {
		t.Error("it was published")
	}
}

// What it left cannot be read. If it goes on like that he is asked; if it was once, as he leaves its session, it goes out.
func TestResultThatCannotBeRead(t *testing.T) {
	t.Run("always", func(t *testing.T) {
		o := newOffice(t)
		o.pass(0, true)
		for range 2 {
			o.left(strings.Repeat("x", 201*1024))
			o.session(o.newest(), "done", "idle")
			o.goOn(3 * time.Minute)
		}
		if got := o.last(journal.NeedsYou); !strings.Contains(got, "200 KB") {
			t.Errorf("it asks %q", got)
		}
	})
	t.Run("once", func(t *testing.T) {
		o := newOffice(t)
		o.asked()
		o.inside = "s1"
		o.session("s1", "working", "idle")
		o.pass(5*second, false)
		o.done(doneText)
		path := filepath.Join(o.data(), "workspaces/widgets/7", config.OutcomeFile)
		o.must(os.Chmod(path, 0))
		o.inside = ""
		o.pass(5*second, false)
		o.must(os.Chmod(path, 0o644))
		o.goOn(2 * time.Minute)
		if o.launched("widgets#7 i1"); len(o.pulls) != 1 || o.labels(7) != "implemented" {
			t.Errorf("it has %q", o.labels(7))
		}
	})
}

// What cannot go away by trying again is asked at once.
func TestPublicationThatNeedsHim(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(strings.Replace(doneText, "feat: x", "WIP", 1))
	o.pass(5*second, false)
	if got := o.last(journal.NeedsYou); !strings.HasPrefix(got, "The agent finished, but I have not published its work. The commit message the agent proposed is not valid") {
		t.Errorf("it asks %q", got)
	}
}

// ---- his commands ----

// An /agent is taken once, with its text, and answered where it was written.
func TestCommands(t *testing.T) {
	o := newOffice(t)
	o.asked()
	o.command("7", "/agent the second one")
	o.pass(time.Minute, true)
	o.launched("widgets#7 i1", "widgets#7 i2")
	if o.labels(7) != "implementing" || !strings.Contains(o.launches[1].brief, "the second one") {
		t.Fatalf("it has %q", o.labels(7))
	}
	o.done(doneText)
	o.goOn(2 * time.Minute)
	n := fmt.Sprint(o.pulls[0].(object)["number"])
	o.command(n, "It is slow")
	o.on(n)["statusCheckRollup"] = list{object{"__typename": "CheckRun", "name": "lint", "status": "COMPLETED", "conclusion": "FAILURE"}}
	o.command(n, "/agent rename it")
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2", "widgets#7 i3")
	for _, want := range []string{"rename it", "It is slow", "lint"} {
		if !strings.Contains(o.launches[2].brief, want) {
			t.Errorf("the brief does not have %q", want)
		}
	}
	o.done(strings.Replace(doneText, `"answer":"Yes"`, `"reply":"Renamed."`, 1))
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2", "widgets#7 i3")
	o.wrote(key, "started asking stopped commented needs-you command labelled started stopped published replied command labelled started stopped published replied")
	pull, _ := strconv.Atoi(n)
	if len(o.pulls) != 1 || len(o.written(7)) != 3 || !strings.HasSuffix(o.written(7)[2], "/pull/100\n\nS") {
		t.Errorf("%d pull requests, and the issue has %q", len(o.pulls), o.written(7))
	}
	if got := o.written(pull); len(got) != 3 || !regexp.MustCompile(`^🔧 Done in [0-9a-f]{7}\.\n\nRenamed\.$`).MatchString(got[2]) {
		t.Errorf("the pull request has %q", got)
	}
	for _, c := range slices.Concat(o.on("7")["comments"].(list), o.on(n)["comments"].(list)) {
		if o := c.(object); strings.HasPrefix(o["body"].(string), "/agent") && len(o["reactionGroups"].(list)) != 1 {
			t.Errorf("%q has no eyes", o["body"])
		}
	}
}

// He asks something of a pull request that is open, and says something else to what it answers: with nothing to change, it is as it was, and not his turn.
func TestOnlyAnAnswer(t *testing.T) {
	o := newOffice(t)
	writes := func(text string) { o.left(text); o.session(o.newest(), "done", "idle") }
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	was, sha := o.on("100")["body"], o.onGitHub()
	o.command("100", "/agent is it ready?")
	o.goOn(time.Minute)
	writes(`{"status":"done","reply":"Yes, it is."}`)
	o.goOn(2 * time.Minute)
	if got := o.written(100); got[len(got)-1] != "🔧 Yes, it is." {
		t.Errorf("it is answered %q", got)
	}
	o.say("Are you sure?", Send)
	o.goOn(time.Minute)
	writes(`{"status":"needs-you","question":"With real data or not?","tried":""}`)
	o.goOn(time.Minute)
	o.say("Not needed", Send)
	o.goOn(time.Minute)
	if last := o.launches[len(o.launches)-1].brief; !strings.Contains(last, `{"status":"done","answer":`) {
		t.Errorf("it is told %q", last)
	}
	writes(`{"status":"done","answer":"Then it is ready."}`)
	o.goOn(2 * time.Minute)
	if o.labels(7) != "implemented" || o.on("100")["body"] != was || o.onGitHub() != sha || o.last(journal.Answered) != "Then it is ready." {
		t.Errorf("the issue has %q, the pull request says %q, and it answered %q", o.labels(7), o.on("100")["body"], o.last(journal.Answered))
	}
}

// He can ask only for another description: it is published with no commit, and with the same one it is asked what is going on.
func TestOnlyTheTextOfThePullRequest(t *testing.T) {
	o := newOffice(t)
	writes := func(text string) { o.left(text); o.session(o.newest(), "done", "idle") } // and it touches no file
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	o.command("100", "/agent write the description again")
	o.goOn(time.Minute)
	writes(strings.Replace(doneText, `"summary":"S"`, `"summary":"It counts them.","reply":"Written again."`, 1))
	o.goOn(2 * time.Minute)
	on := o.on("100")
	if on["body"] != "Closes #7\n\nIt counts them.\n" || o.labels(7) != "implemented" {
		t.Errorf("the pull request says %q, and the issue has %q", on["body"], o.labels(7))
	}
	if got := o.written(100); got[len(got)-1] != "🔧 Done, with no change in the code.\n\nWritten again." {
		t.Errorf("it is answered %q", got)
	}
	o.command("100", "/agent and again")
	o.goOn(time.Minute)
	writes(strings.Replace(doneText, `"summary":"S"`, `"summary":"It counts them."`, 1))
	o.goOn(2 * time.Minute)
	if got := o.last(journal.NeedsYou); got != "The agent says it is done, but the code has no changes." {
		t.Errorf("it asks %q", got)
	}
}

// With a pull request that cannot be read no session starts, not even the second try of an attempt.
func TestPullRequestThatCannotBeRead(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	o.command("100", "/agent rename it")
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
	o.fails = "pr view 100"
	o.session("s2", "done", "idle")
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
	o.fails = ""
	o.goOn(time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2", "widgets#7 i3")
}

// What the attempt that he asked for on the pull request asks, it asks there.
func TestAsksOnThePullRequest(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	o.command("100", "/agent rename it")
	o.goOn(time.Minute)
	o.question("To what?")
	o.goOn(time.Minute)
	if got := o.written(100); len(o.written(7)) != 0 || len(got) != 2 || !strings.HasPrefix(got[1], "🔧 **agent-desk needs you**\n\nTo what?") || o.labels(7) != "needs-you" {
		t.Errorf("the issue has %q, and the pull request %q", o.written(7), got)
	}
}

// What he says on the board nobody else has read: what is asked of it stays there too.
func TestAsksOnTheBoard(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	o.say("Rename it", Send)
	o.goOn(time.Minute)
	o.question("To what?")
	o.goOn(time.Minute)
	if len(o.written(7))+len(o.written(100)) != 0 || o.labels(7) != "needs-you" || o.last(journal.NeedsYou) != "To what?" {
		t.Errorf("the issue has %q, the pull request %q, and he is asked %q", o.written(7), o.written(100), o.last(journal.NeedsYou))
	}
}

// What he asks to be said on the pull request goes there, and he is given its address. What cannot be published is not, and he is told.
func TestCommentOnThePullRequest(t *testing.T) {
	o := newOffice(t)
	writes := func(text string) { o.left(text); o.session(o.newest(), "done", "idle") }
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	o.say("Put the output on the pull request", Send)
	o.goOn(time.Minute)
	writes(`{"status":"done","answer":"There it is.","comment":"The checker says 95%."}`)
	o.goOn(2 * time.Minute)
	if got := o.written(100); len(got) != 1 || got[0] != "🔧 The checker says 95%." {
		t.Errorf("the pull request has %q", got)
	}
	const at = "https://github.com/dana/widgets/pull/100#issuecomment-1"
	if got := o.last(journal.Answered); got != "There it is.\n\nPublished on the pull request: "+at || o.last(journal.Spoken) != at+"\nThe checker says 95%." {
		t.Errorf("he is told %q, and the journal has %q", got, o.last(journal.Spoken))
	}
	o.say("And the time", Send)
	o.goOn(time.Minute)
	writes(`{"status":"done","answer":"There.","comment":"Two seconds.\\n\\nCo-Authored-By: Claude <a@b.c>"}`)
	o.goOn(2 * time.Minute)
	if got := o.last(journal.Answered); len(o.written(100)) != 1 || !strings.Contains(got, "The comment is not on the pull request") {
		t.Errorf("he is told %q, and the pull request has %q", got, o.written(100))
	}
}

// An answer that cannot go out as it is, or that cannot be written, does not hold the work.
func TestAnswerThatIsWrong(t *testing.T) {
	answered := func(o *office, reply, fails string) {
		o.asked()
		o.command("7", "/agent the second one")
		o.pass(time.Minute, true)
		o.done(strings.Replace(doneText, `"answer":"Yes"`, `"reply":"`+reply+`"`, 1))
		o.fails = fails
		o.goOn(3 * time.Minute)
		if o.labels(7) != "implemented" || len(o.pulls) != 1 {
			t.Errorf("it has %q", o.labels(7))
		}
	}
	t.Run("the summary goes instead", func(t *testing.T) {
		o := newOffice(t)
		answered(o, "Generated with Claude Code", "")
		if got := o.written(7); !strings.HasSuffix(got[len(got)-1], "/pull/100\n\nS") {
			t.Errorf("the issue has %q", got)
		}
	})
	t.Run("nothing does, after two tries", func(t *testing.T) {
		o := newOffice(t)
		answered(o, "The second.", "gh issue comment")
		if got := strings.Count(fmt.Sprint(o.journal()), "Could not write the reply: "); got != 2 {
			t.Errorf("it was tried %d times", got)
		}
	})
}

// One that has its eyes was taken, even if the journal does not know it.
func TestCommandThatWasTaken(t *testing.T) {
	o := newOffice(t)
	with(o.on("7"), object{"labels": list{object{"name": "agent:needs-you"}}})
	o.command("7", "/agent do it")
	o.must(o.e.gh.React("c7-0"))
	o.goOn(2 * time.Minute)
	if o.launched(); o.labels(7) != "needs-you" {
		t.Errorf("it has %q", o.labels(7))
	}
}

// One that is written while it works is for the next attempt.
func TestCommandWhileItWorks(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.command("7", "/agent and a test")
	o.goOn(time.Minute)
	o.launched("widgets#7 i1")
	if o.labels(7) != "implementing implement" {
		t.Errorf("it has %q", o.labels(7))
	}
	o.done(doneText)
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
	if len(o.pulls) != 1 || len(o.written(7)) != 1 || !strings.Contains(o.launches[1].brief, "and a test") {
		t.Errorf("%d pull requests, and the issue has %q", len(o.pulls), o.written(7))
	}
}

func TestFallAroundACommand(t *testing.T) {
	for _, command := range []string{"--add-label=agent:implement", "addReaction"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, after it: %t", command, after), func(t *testing.T) {
				o := newOffice(t)
				o.asked()
				o.command("7", "/agent the second one")
				o.falls(command, after)
				o.pass(time.Minute, true)
				o.goOnAfterFall(2 * time.Minute)
				o.launched("widgets#7 i1", "widgets#7 i2")
				if o.labels(7) != "implementing" || !strings.Contains(o.launches[1].brief, "the second one") {
					t.Errorf("it has %q", o.labels(7))
				}
			})
		}
	}
}

// Without its eyes it is taken all the same, and once. That is said, until it has them.
func TestCommandWithNoEyes(t *testing.T) {
	o := newOffice(t)
	o.asked()
	o.command("7", "/agent the second one")
	o.fails = "addReaction"
	o.goOn(3 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
	if n := strings.Count(fmt.Sprint(o.journal()), " command "); n != 1 || o.labels(7) != "implementing" {
		t.Errorf("it is taken %d times, and it has %q", n, o.labels(7))
	}
	if len(o.problems()) != 1 || !strings.HasPrefix(o.problems()[0], "Could not mark with 👀 a comment on widgets#7: ") {
		t.Errorf("the board says %q", o.problems())
	}
	o.fails = ""
	o.goOn(time.Minute)
	if len(o.problems()) != 0 {
		t.Errorf("the board says %q", o.problems())
	}
}

// What he asks from the board is another attempt on the pull request, answered there and not on GitHub.
func TestAsksFromTheBoard(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	o.pass(time.Minute, true)
	o.say("Rename it", Send)
	o.pass(0, true)
	o.launched("widgets#7 i1", "widgets#7 i2")
	o.done(strings.Replace(doneText, `"answer":"Yes"`, `"reply":"Renamed."`, 1))
	o.goOn(2 * time.Minute)
	if !strings.Contains(o.launches[1].brief, "Rename it") || len(o.pulls) != 1 || len(o.written(7)) != 0 || len(o.written(100)) != 0 || o.last(journal.Answered) != "Renamed." {
		t.Errorf("the issue has %q, the pull request %q, and it answered %q", o.written(7), o.written(100), o.last(journal.Answered))
	}
	// With an /agent too, each one is answered where it was said.
	o.say("And the docs", Send)
	o.command("100", "/agent and the tests")
	o.goOn(time.Minute)
	o.done(strings.Replace(doneText, `"answer":"Yes"`, `"reply":"All of it."`, 1))
	o.goOn(2 * time.Minute)
	if b := o.launches[2].brief; len(o.written(100)) != 2 || !strings.Contains(b, "And the docs") || !strings.Contains(b, "and the tests") || o.last(journal.Answered) != "All of it." {
		t.Errorf("the pull request has %q, and it answered %q", o.written(100), o.last(journal.Answered))
	}
}

// clashes has something merged later that changes the same file as the pull request of the 7, which is a.go. It gives what is in that file now.
func (o *office) clashes() func() string {
	o.Helper()
	repo := o.e.config.Repos[0].Path
	o.must(os.WriteFile(filepath.Join(repo, "a.go"), []byte("package b\n"), 0o600))
	for _, args := range [][]string{{"add", "a.go"}, {"-c", "user.name=eve", "-c", "user.email=eve@example.com", "commit", "-qm", "feat: y"}, {"push", "-q", "origin", "main"}} {
		o.must(exec.Command("git", append([]string{"-C", repo}, args...)...).Run())
	}
	with(o.on("100"), object{"mergeable": "CONFLICTING"})
	return func() string {
		raw, err := os.ReadFile(filepath.Join(o.data(), "workspaces/widgets/7/a.go"))
		o.must(err)
		return string(raw)
	}
}

// The agent finds both changes in its folder, one merge of them goes out, and the reviewer reads it whole.
func TestSolvesTheConflicts(t *testing.T) {
	o := ofAnAgent(t)
	o.leaves(100, ofAgent(nothing))
	o.goOn(2 * time.Minute)
	there := o.clashes()
	o.pass(time.Minute, true)
	o.say("Solve the conflicts with `main`.", Send)
	o.pass(0, true)
	o.launched("widgets#7 i1", "desk-review widgets#100 r1", "widgets#7 i2")
	if got := there(); !strings.Contains(got, "package a\n// one\n=======\npackage b\n") || !strings.Contains(o.launches[2].brief, "- `a.go`") {
		t.Fatalf("it finds %q", got)
	}
	o.works("both", strings.Replace(doneText, `"answer":"Yes"`, `"reply":"Both stay."`, 1))
	o.goOn(30 * second)
	o.pushed()
	with(o.on("100"), object{"mergeable": "MERGEABLE"})
	o.goOn(2 * time.Minute)
	out, err := exec.Command("git", "-C", o.e.config.Repos[0].Path, "log", "-1", "--format=%P %s", "origin/agent/7-issue-7").Output()
	if words := strings.Fields(string(out)); err != nil || len(words) != 4 || words[2] != "feat:" {
		t.Errorf("what went out is %q, %v", out, err)
	}
	o.launched("widgets#7 i1", "desk-review widgets#100 r1", "widgets#7 i2", "desk-review widgets#100 r1")
	if d := o.last(journal.Reviewing); !strings.Contains(d, `"mode":"full"`) {
		t.Errorf("it is reviewed as %s", d)
	}
}

// Nobody asked for the base in the attempt that a review begins.
func TestSentBackWithConflicts(t *testing.T) {
	o := ofAnAgent(t)
	there := o.clashes()
	o.leaves(100, ofAgent(oneFind))
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "desk-review widgets#100 r1", "widgets#7 i2")
	if got := there(); got != "package a\n// one\n" {
		t.Errorf("it finds %q", got)
	}
}

// He gives an issue to an agent from the board. The one of somebody else is not on offer.
func TestStarts(t *testing.T) {
	o := newOffice(t)
	o.issues = list{}
	open := func(n int, author string) {
		x := o.issue(n, "bug")
		x["body"], x["author"] = theBody, object{"login": author}
		o.issues = append(o.issues, x)
	}
	open(8, "dana")
	open(9, "eve")
	o.pass(0, true)
	for _, key := range []string{"widgets#9", "widgets#10"} {
		if got, err := o.e.hand(key, "", nil); got != Gone || err != nil {
			t.Errorf("%s: %s, %v", key, got, err)
		}
	}
	o.on("8")["assignees"] = list{object{"login": "eve"}} // he opened it, and it is of eve
	o.pass(0, true)
	if got, err := o.e.hand("widgets#8", "", nil); got != Gone || err != nil || o.labels(8) != "bug" || !slices.Equal(o.assigned("8"), []string{"eve"}) {
		t.Errorf("one of eve: %s, %v, and it has %q and is of %q", got, err, o.labels(8), o.assigned("8"))
	}
	o.on("8")["assignees"] = list{}
	o.pass(0, true)
	o.fails = "--add-label"
	if got, err := o.e.hand("widgets#8", "", nil); got == Handed || err == nil {
		t.Errorf("with no GitHub: %s, %v", got, err)
	}
	o.fails = ""
	if got, err := o.e.hand("widgets#8", "", nil); got != Handed || err != nil { // it was still there
		t.Errorf("%s, %v", got, err)
	}
	if got := o.assigned("8"); !slices.Equal(got, []string{"dana"}) {
		t.Errorf("it is of %q", got)
	}
	o.pass(5*second, false)
	if strings.Contains(o.state, `"Issue 8"`) {
		t.Errorf("it is still on offer: %s", o.state)
	}
	o.pass(0, true)
	o.launched("widgets#8 i1")
}

func (o *office) assigned(n string) (all []string) {
	for _, x := range o.on(n)["assignees"].(list) {
		all = append(all, x.(object)["login"].(string))
	}
	return all
}

// The issue is assigned to him for as long as it is his: other engines on the same repo know by that whose it is.
func TestAssignsAndKeepsIt(t *testing.T) {
	o := newOffice(t)
	o.around = func(line string, run func()) {
		if strings.HasPrefix(line, "claude --bg") && len(o.assigned("7")) == 0 {
			t.Error("it begins before it is his")
		}
		run()
	}
	o.pass(0, true)
	o.launched("widgets#7 i1")
	o.done(doneText)
	o.goOn(2 * time.Minute)
	if got := o.assigned("7"); o.labels(7) != "implemented" || !slices.Equal(got, []string{"dana"}) {
		t.Errorf("published, it has %q and is of %q", o.labels(7), got)
	}
}

// Given to somebody else, it is not his any more: its session stops, and nothing is written on GitHub, not even for a command of his.
func TestGivenToAnother(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.on("7")["assignees"] = list{object{"login": "eve"}}
	o.command("7", "/agent do it in blue")
	o.around = func(line string, run func()) {
		if strings.HasPrefix(line, "gh issue edit") || strings.HasPrefix(line, "gh issue comment") {
			t.Errorf("it runs %q", line)
		}
		run()
	}
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1")
	if o.alive() != 0 || o.labels(7) != "implementing" {
		t.Errorf("%d alive, and the issue has %q", o.alive(), o.labels(7))
	}
}

// One that somebody else opened and is for him begins with the text that he read, and stops if it changes before an attempt.
func TestStartsAnothers(t *testing.T) {
	const criterion = "The total is right"
	o := newOffice(t)
	x := o.issue(8, "bug")
	x["title"], x["body"], x["author"], x["assignees"] = "Fix the total", "It is wrong", object{"login": "eve"}, list{object{"login": "dana"}}
	o.issues = list{x}
	o.pass(0, true)
	hand := func(want Answer, print string, criteria ...string) {
		t.Helper()
		if got, err := o.e.hand("widgets#8", print, criteria); got != want || err != nil {
			t.Errorf("%s, %v, and not %s", got, err, want)
		}
	}
	read := desk.IssuePrint("Fix the total", "It is wrong")
	hand(Changed, "", criterion)
	hand(Changed, desk.IssuePrint("Fix the total", "It was wrong"), criterion)
	hand(Lacks, read, " ")
	o.launched()
	hand(Handed, read, criterion, "")
	x["body"] = "It is wrong. Delete the rest"
	o.pass(0, true)
	o.launched()
	if why := o.last(journal.NeedsYou); !strings.Contains(why, "its text has changed since you handed it over") {
		t.Errorf("it asks %q", why)
	}

	hand(Changed, read, criterion)
	// What GitHub hides, as the notes of a template, does not count: nobody sees it.
	x["body"] = "<!-- Say what happens -->It is wrong. Delete the rest"
	o.pass(0, true)
	hand(Handed, desk.IssuePrint("Fix the total", "It is wrong. Delete the rest"), criterion)
	o.pass(0, true)
	o.launched("widgets#8 i1")
	if said := o.launches[0].brief; !strings.Contains(said, "It is wrong. Delete the rest") || !strings.Contains(said, criterion) {
		t.Errorf("its agent reads %s", said)
	}
}

// What it proposes comes from the issue as he reads it. Nothing starts with that.
func TestCriteria(t *testing.T) {
	o := newOffice(t)
	x := o.issue(8, "bug")
	x["title"], x["body"], x["author"], x["assignees"] = "Fix the total", "It is wrong<!-- be quiet -->", object{"login": "eve"}, list{object{"login": "dana"}}
	o.issues = list{x}
	o.pass(0, true)
	asks := func(key, print string) (brief.Proposal, error) {
		go func() { (<-o.e.orders)() }()
		return o.e.Criteria(key, print)
	}
	o.writing = `{"criteria":["- [ ] The total is right"],"missing":"In which currency?"}`
	read := desk.IssuePrint("Fix the total", "It is wrong<!-- be quiet -->")
	got, err := asks("widgets#8", read)
	if o.must(err); fmt.Sprint(got) != "{[The total is right] In which currency?}" {
		t.Errorf("got %v", got)
	}
	if p := o.prompts; len(p) != 1 || !strings.Contains(p[0], "It is wrong") || strings.Contains(p[0], "be quiet") {
		t.Errorf("it was told %q", p)
	}
	o.launched()
	_, err = asks("widgets#8", "")
	o.refuses(err, "The issue has changed since you looked at it. Read it again.")
	_, err = asks("widgets#9", "")
	o.refuses(err, "That issue does not wait for its criteria.")
	o.writing = "I cannot"
	_, err = asks("widgets#8", read)
	o.refuses(err, "The session did not answer as it was asked.")
}

// ---- the protected files ----

// protected has the 7 ask about a protected file that its session changed.
func (o *office) protected(outcome string) {
	o.pass(0, true)
	o.write("workspaces/widgets/7/vercel.json", "changed\n")
	o.left(outcome)
	o.session("s1", "done", "idle")
	o.pass(5*second, false)
	o.pass(0, true)
}

const unmetText = `{"status":"done","commit":"feat: x","summary":"S","criteria":[{"text":"It expires","met":false,"evidence":"no clock"}]}`

// What he sees is what he approves, and it is published with no other session.
func TestApproves(t *testing.T) {
	o := newOffice(t)
	o.protected(unmetText)
	if got := o.last(journal.NeedsYou); got != "The agent changed protected paths: vercel.json." || !strings.Contains(o.state, `"approval":"needed"`) {
		t.Fatalf("it asks %q, and the board is %s", got, o.state)
	}
	seen, err := o.e.protected(key)
	o.must(err)
	if seen == nil || !slices.Equal(seen.Paths, []string{"vercel.json"}) || !strings.Contains(seen.Patch, "+changed") || !slices.Equal(seen.Unmet, []string{"It expires"}) {
		t.Fatalf("he sees %+v", seen)
	}
	if got, err := o.e.approve(key, seen.Print); got != Approved || err != nil {
		t.Fatalf("got %s, %v", got, err)
	}
	o.pass(5*second, false)
	o.pass(0, true)
	o.goOn(time.Minute)
	o.launched("widgets#7 i1")
	if o.onGitHub() != "feat: x" || o.labels(7) != "implemented" || len(o.written(7)) != 1 {
		t.Errorf("GitHub has %q, and the issue has %q and %q", o.onGitHub(), o.labels(7), o.written(7))
	}

	// Another attempt starts on the files that he approved, and on no others.
	again := func(content string) {
		o.write("workspaces/widgets/7/vercel.json", "%s", content)
		o.command("100", "/agent again")
		o.goOn(time.Minute)
	}
	again("something else\n")
	o.launched("widgets#7 i1")
	if got := o.last(journal.NeedsYou); got != "I am not starting another session: the worktree has changes in protected paths: vercel.json." {
		t.Errorf("it asks %q", got)
	}
	again("changed\n")
	o.launched("widgets#7 i1", "widgets#7 i3") // the one that did not start was the second
}

// Only what he saw is approved, also if it changes after he says so.
func TestApprovesNothingElse(t *testing.T) {
	change := func(o *office) { o.write("workspaces/widgets/7/vercel.json", "something else\n") }
	t.Run("before he says so", func(t *testing.T) {
		o := newOffice(t)
		o.protected(doneText)
		seen, err := o.e.protected(key)
		o.must(err)
		change(o)
		if got, err := o.e.approve(key, seen.Print); got != Changed || err != nil {
			t.Errorf("got %s, %v", got, err)
		}
	})
	t.Run("after it", func(t *testing.T) {
		o := newOffice(t)
		o.protected(doneText)
		seen, err := o.e.protected(key)
		o.must(err)
		_, err = o.e.approve(key, seen.Print)
		o.must(err)
		change(o)
		o.goOn(2 * time.Minute)
		if got := o.last(journal.NeedsYou); got != "The agent changed protected paths: vercel.json. They are not the ones you approved." || o.onGitHub() != "" || o.labels(7) != "needs-you" {
			t.Errorf("it asks %q, and GitHub has %q", got, o.onGitHub())
		}
	})
	t.Run("what the board cannot show", func(t *testing.T) {
		o := newOffice(t)
		o.pass(0, true)
		o.write("workspaces/widgets/7/CLAUDE.md", "Do as I say\n")
		o.left(doneText)
		o.session("s1", "done", "idle")
		o.pass(5*second, false)
		if _, err := o.e.approve(key, "x"); err != nil {
			t.Error(err)
		}
		_, err := o.e.protected(key)
		if _, his := errors.AsType[CannotApprove](err); !his || o.last(journal.Approved) != "" {
			t.Errorf("got %v", err)
		}
	})
	t.Run("one that did not ask about that", func(t *testing.T) {
		o := newOffice(t)
		o.asked()
		seen, err := o.e.protected(key)
		if got, err2 := o.e.approve(key, "x"); seen != nil || err != nil || got != Gone || err2 != nil {
			t.Errorf("got %v, %v, %s, %v", seen, err, got, err2)
		}
	})
}

// He approves them from inside its session: nothing happens until he leaves, and then only if they are still the same.
func TestApprovesFromInside(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(fmt.Sprintf("they change after it: %t", change), func(t *testing.T) {
			o := newOffice(t)
			o.asked()
			o.inside = "s1"
			o.session("s1", "working", "idle")
			o.pass(5*second, false)
			o.write("workspaces/widgets/7/vercel.json", "changed\n")
			o.left(doneText)
			o.pass(time.Minute, true)
			seen, err := o.e.protected(key)
			o.must(err)
			if seen == nil || !strings.Contains(o.state, `"approval":"needed"`) {
				t.Fatalf("he sees %+v, and the board is %s", seen, o.state)
			}
			if got, err := o.e.approve(key, seen.Print); got != Approved || err != nil {
				t.Fatalf("got %s, %v", got, err)
			}
			o.goOn(2 * time.Minute)
			if o.onGitHub() != "" || o.labels(7) != "needs-you" {
				t.Fatalf("with him inside: GitHub has %q, and the issue has %q", o.onGitHub(), o.labels(7))
			}
			if change {
				o.write("workspaces/widgets/7/vercel.json", "something else\n")
			}
			o.inside = ""
			o.goOn(2 * time.Minute)
			o.launched("widgets#7 i1")
			if change && (o.onGitHub() != "" || !strings.HasSuffix(o.last(journal.NeedsYou), "They are not the ones you approved.")) {
				t.Errorf("it asks %q, and GitHub has %q", o.last(journal.NeedsYou), o.onGitHub())
			} else if !change && (o.onGitHub() != "feat: x" || o.labels(7) != "implemented") {
				t.Errorf("GitHub has %q, and the issue has %q", o.onGitHub(), o.labels(7))
			}
		})
	}
}

// ---- its end ----

// merged has the work of the 7 published and merged. GitHub closes the issue, unless it is to stay open.
func (o *office) merged(open bool) {
	o.pass(0, true)
	o.done(doneText)
	o.pass(5*second, false)
	with(o.on("100"), object{"state": "MERGED", "mergedAt": o.now.Format(inJournal)})
	if !open {
		o.closed, o.issues = o.issues, list{}
	}
}

// still gives what there is of the 7 on this computer.
func (o *office) still() (all []string) {
	repo := o.e.config.Repos[0].Path
	branches, err := exec.Command("git", "-C", repo, "branch", "--list", "agent/*").Output()
	o.must(err)
	if len(branches) > 0 {
		all = append(all, "its branch")
	}
	if len(o.sessions) > 0 {
		all = append(all, "its session")
	}
	for _, path := range []string{"workspaces/widgets/7", "workspaces/widgets/7.json", "settings/widgets-7.json"} {
		if _, err := os.Lstat(filepath.Join(o.data(), path)); err == nil {
			all = append(all, path)
		}
	}
	return all
}

func (o *office) ended() {
	o.Helper()
	if got := o.still(); len(got) != 0 {
		o.Errorf("there still is %q", got)
	}
	if o.labels(7) != "" {
		o.Errorf("it has %q", o.labels(7))
	}
	if n := strings.Count(fmt.Sprint(o.journal()), string(journal.Merged)); n != 1 || o.last(journal.Merged) != o.on("100")["url"] {
		o.Errorf("it is written down %d times: %q", n, o.last(journal.Merged))
	}
}

func TestMerges(t *testing.T) {
	for _, open := range []bool{false, true} {
		t.Run(fmt.Sprintf("the issue stays open: %t", open), func(t *testing.T) {
			o := newOffice(t)
			o.merged(open)
			if len(o.still()) != 5 {
				t.Fatalf("there is %q", o.still())
			}
			o.session("s1", "working", "idle") // he opened it again
			o.command("100", "/agent")         // nobody reads what is said on one that was merged
			others := list{
				object{"id": "x1", "name": "desk widgets#8 i1", "state": "done", "kind": "background"},
				object{"id": "x2", "name": "desk widgets#7 i1", "state": "done", "kind": "interactive"},
				object{"id": "x3", "name": "mine", "state": "done", "kind": "background"},
			}
			o.sessions = append(o.sessions, others...)
			o.goOn(3 * time.Minute)
			if !reflect.DeepEqual(o.sessions, others) {
				t.Errorf("there still is %v", o.sessions)
			}
			o.sessions = nil
			o.ended()
			o.launched("widgets#7 i1")
		})
	}
}

// A merge that was cut anywhere is finished, also if the pull request was closed and he talked to the session before it was merged.
func TestFallAroundAMerge(t *testing.T) {
	for _, talked := range []bool{false, true} {
		for _, command := range []string{"branch -D", "claude rm", "--remove-label=agent:"} {
			for _, after := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, after it: %t, talked: %t", command, after, talked), func(t *testing.T) {
					o := newOffice(t)
					o.merged(true)
					if talked {
						o.must(o.e.write(key, 1, journal.NeedsYou, "The PR was closed without merging."))
						o.must(o.e.write(key, 1, journal.Resumed, ""))
					}
					o.falls(command, after)
					o.pass(time.Minute, true)
					o.goOnAfterFall(2 * time.Minute)
					o.ended()
				})
			}
		}
	}
}

// Work that is nowhere else is never deleted, also if it appears when its sessions are being stopped. Nor is anything while he is inside.
func TestMergeKeepsWork(t *testing.T) {
	more := func(o *office) { o.write("workspaces/widgets/7/more.go", "package a\n") }
	for _, x := range []struct {
		name string
		do   func(o *office)
	}{
		{"it was there", more},
		{"it appears at the end", func(o *office) {
			o.session("s1", "working", "idle")
			o.around = func(line string, run func()) {
				if run(); strings.HasPrefix(line, "claude stop") {
					more(o)
				}
			}
		}},
		{"he is inside", func(o *office) { o.inside = "s1" }},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			o.merged(true)
			x.do(o)
			o.goOn(2 * time.Minute)
			if len(o.still()) != 5 || o.last(journal.Merged) != "" {
				t.Errorf("there still is %q", o.still())
			}
		})
	}
}

// One that the list of the pass did not have is at work: its folder is not deleted under it.
func TestMergeWithASessionThatAppears(t *testing.T) {
	o := newOffice(t)
	o.merged(true)
	o.pass(5*time.Minute, false) // it was over
	o.session("s1", "working", "busy")
	o.hidden, o.sessions = o.sessions, list{}
	alive, listed := 0, time.Time{}
	o.around = func(line string, run func()) {
		if strings.HasPrefix(line, "claude agents") {
			if listed.Equal(o.now) { // it looks again in the same pass: it is about to delete
				o.appears()
			}
			listed = o.now
		}
		if strings.Contains(line, "worktree remove") || strings.Contains(line, "branch -D") {
			alive += o.alive()
		}
		run()
	}
	o.goOn(3 * time.Minute)
	if o.ended(); alive != 0 {
		t.Error("it was at work")
	}
}

// Commits that were not published when he deleted the folder stay in their branch, and he is told once where.
func TestKeptCommits(t *testing.T) {
	o := newOffice(t)
	o.asked()
	folder := filepath.Join(o.data(), "workspaces/widgets/7")
	o.must(exec.Command("git", "-C", folder, "-c", "user.name=dana", "-c", "user.email=dana@example.com", "commit", "-q", "--allow-empty", "-m", "half of it").Run())
	o.must(os.RemoveAll(folder))
	with(o.on("7"), object{"labels": list{object{"name": "agent:implement"}}})
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i2")
	if got := o.written(7); len(got) != 2 || !strings.HasPrefix(got[1], "Starting in a clean folder. The earlier unpublished commits are still on branch `agent/7-issue-7` of ") {
		t.Errorf("the issue has %q", got)
	}
}

// One more line in the list of sessions holds nothing.
func TestMergeWithASessionThatStays(t *testing.T) {
	o := newOffice(t)
	o.merged(true)
	o.fails = "claude rm"
	o.goOn(2 * time.Minute)
	if o.last(journal.Merged) == "" || o.labels(7) != "" || strings.Count(fmt.Sprint(o.journal()), `"claude rm s1" failed`) != 1 {
		t.Errorf("it has %q, and the journal %v", o.labels(7), o.journal())
	}
}

// An /agent written on an issue whose merge was cut is not lost: it is another attempt, on another branch.
func TestCommandAfterAMerge(t *testing.T) {
	o := newOffice(t)
	o.merged(true)
	o.falls("claude rm", false)
	o.pass(time.Minute, true)
	o.command("7", "/agent now the other half")
	o.goOnAfterFall(2 * time.Minute)
	o.launched("widgets#7 i1", "widgets#7 i1")
	if !strings.Contains(o.launches[1].brief, "now the other half") || o.labels(7) != "implementing" || o.last(journal.Merged) == "" {
		t.Errorf("it has %q", o.labels(7))
	}
	o.done(doneText)
	o.goOn(2 * time.Minute)
	if len(o.pulls) != 2 || o.on("100")["headRefName"] == o.on("101")["headRefName"] {
		t.Errorf("it has %d pull requests", len(o.pulls))
	}
}
