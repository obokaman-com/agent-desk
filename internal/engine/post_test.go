package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// drafted is an office with a draft of the pull request of eve, that nobody has posted.
func drafted(t *testing.T) *office {
	o := reviewed(t)
	o.eves()
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.leaves(21, oneFind)
	o.goOn(2 * time.Minute)
	return o
}

// again is one whose second review answers in the thread of the first, where eve has said something, and would close another.
func again(t *testing.T) *office {
	o := talked(t)
	o.writing = `{"opening":"Again.","comments":[{"n":1,"body":"Because it breaks."}]}`
	o.leaves(21, `{"mode":"incremental","findings":[],"still_open":[{"id":"P1"}],"threads":[{"id":"T1","state":"open","reply":"Because it breaks."},{"id":"T2","state":"fixed"}],`+fine+`}`)
	o.goOn(time.Minute)
	return o
}

// talked is one whose second reviewer is at work.
func talked(t *testing.T) *office {
	o := drafted(t)
	o.posts(github.RequestChanges)
	o.now = o.now.Add(time.Minute)
	o.thread("N1", "dana", "Can you add a test?")
	o.thread("N2", "dana", "Is this used?")
	o.now = o.now.Add(time.Minute)
	o.thread("N1", "eve", "Why?")
	o.thread("N2", "eve", "I took it out.")
	p := o.on("21")
	o.pushes(p)
	o.goOn(time.Minute)
	if got, err := o.e.askReview(theirs); got != Asked || err != nil {
		t.Fatalf("got %s, %v", got, err)
	}
	o.goOn(time.Minute)
	return o
}

// post presses the button, with what the board has now.
func (o *office) post(event github.Event, closing ...string) (Answer, error) {
	o.Helper()
	d := o.e.onBoard(theirs)
	if d == nil || d.Draft == nil {
		o.Fatalf("there is no draft: %+v", d)
	}
	print := d.Draft.Print(event, closing)
	o.posting = true
	defer func() { o.posting = false }()
	return o.e.postDraft(theirs, print, event, closing)
}

func (o *office) posts(event github.Event, closing ...string) {
	o.Helper()
	if got, err := o.post(event, closing...); got != Posted || err != nil {
		o.Fatalf("got %s, %v", got, err)
	}
}

// Nothing goes out of a draft by itself: `reviewing` fails if something does.
func TestDraft(t *testing.T) {
	o := drafted(t)
	o.goOn(10 * time.Minute)
	o.engine()
	o.goOn(10 * time.Minute)
	o.wrote(theirs, "review-asked theirs reviewing reviewed")
	o.saysSent("21")
	if len(o.notices) != 1 || o.notices[0].Title != "Needs a person: "+theirs {
		t.Errorf("he is told %q", o.notices)
	}
	if code := o.e.onBoard(theirs).Code; len(code) != 1 || code[0] == nil {
		t.Errorf("over its comment there is %+v", code)
	}
}

func TestPost(t *testing.T) {
	o := drafted(t)
	d := o.e.onBoard(theirs).Draft
	if got, _ := o.e.postDraft(theirs, d.Print(github.Approve, nil), github.CommentOnly, nil); got != Changed {
		t.Errorf("he saw another thing, and it says %s", got)
	}
	if got, _ := o.e.postDraft(theirs, d.Print(github.CommentOnly, []string{"T1"}), github.CommentOnly, []string{"T1"}); got != Changed {
		t.Errorf("that thread is not offered, and it says %s", got)
	}
	if got, _ := o.e.postDraft(own, "", github.CommentOnly, nil); got != Gone {
		t.Errorf("there is none, and it says %s", got)
	}
	o.reviews["21"] = list{object{"id": 1, "node_id": "R", "user": object{"login": "dana"}, "state": "PENDING", "body": "Hm", "commit_id": "x", "comments": list{}}}
	if got, _ := o.post(github.CommentOnly); got != Pending {
		t.Errorf("she has one half written, and it says %s", got)
	}
	o.reviews["21"] = nil
	o.saysSent("21")
	o.fails = "gh pr view 21"
	if got, err := o.post(github.CommentOnly); got == Posted || err == nil {
		t.Errorf("it cannot be read, and it says %s", got)
	}
	o.fails = ""
	o.posts(github.Approve)
	o.saysSent("21", "APPROVED One thing. (1)")
	if got := o.last(journal.ReviewPosted); got != o.on("21")["headRefOid"].(string)+" APPROVE" {
		t.Errorf("it writes %q", got)
	}
	if got, _ := o.e.postDraft(theirs, d.Print(github.Approve, nil), github.Approve, nil); got != Gone {
		t.Errorf("it is posted, and it says %s", got)
	}
	o.goOn(2 * time.Minute)
	o.saysSent("21", "APPROVED One thing. (1)")
}

// It is of the commit that he saw, and says nothing while its reviewer has something of his to read.
func TestPostOfAnother(t *testing.T) {
	o := drafted(t)
	if got, err := o.e.say(theirs, "Is it so?", Now); got != Said || err != nil {
		t.Fatalf("got %s, %v", got, err)
	}
	if got, _ := o.post(github.CommentOnly); got != Changed {
		t.Errorf("it has not read what she said, and it says %s", got)
	}
}

func TestPostOfAnOldCommit(t *testing.T) {
	o := drafted(t)
	o.pushes(o.on("21"))
	if got, _ := o.post(github.CommentOnly); got != Gone {
		t.Errorf("there is another commit, and it says %s", got)
	}
	o.saysSent("21")
}

// It was closed, and no pass has seen it.
func TestPostOfOneThatWasClosed(t *testing.T) {
	o := drafted(t)
	o.on("21")["state"] = "CLOSED"
	o.is(Gone)(o.post(github.CommentOnly))
	o.saysSent("21")
}

// checks has the CI of a pull request be so, for who looks for it and for who asks for that one.
func checks(p object, status, conclusion string) {
	run := object{"__typename": "CheckRun", "name": "lint", "status": status, "conclusion": conclusion}
	p["commits"] = nodes(object{"commit": object{"statusCheckRollup": object{"contexts": nodes(run)}}})
	p["statusCheckRollup"] = list{run}
}

// One that would approve does not go out if the CI is not green when he presses. While it runs the draft stays as it is, and one that is red has it worked
// out again.
func TestPostWithoutAGreenCI(t *testing.T) {
	o := reviewed(t)
	p := o.eves()
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	o.leaves(21, nothing)
	o.goOn(2 * time.Minute)
	proposes := func(want github.Event) {
		t.Helper()
		if x := o.e.onBoard(theirs); x.Propose != want {
			t.Errorf("it proposes %s, not %s", x.Propose, want)
		}
	}
	proposes(github.Approve)
	checks(p, "IN_PROGRESS", "")
	o.is(Early)(o.post(github.Approve))
	o.goOn(2 * time.Minute)
	o.wrote(theirs, "review-asked theirs reviewing reviewed")
	proposes(github.Approve)
	checks(p, "COMPLETED", "FAILURE")
	o.is(Changed)(o.post(github.Approve))
	o.wrote(theirs, "review-asked theirs reviewing reviewed reviewed")
	proposes(github.CommentOnly)
	o.saysSent("21")
	o.posts(github.CommentOnly)
}

// What he says without approving does not depend on the CI: it goes out while it runs.
func TestCommentsWhileTheCIRuns(t *testing.T) {
	o := reviewed(t)
	p := o.eves()
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	o.leaves(21, nothing)
	o.goOn(2 * time.Minute)
	checks(p, "IN_PROGRESS", "")
	o.posts(github.CommentOnly)
	o.saysSent("21", "COMMENTED All good. (0)")
}

// One that was written while the CI ran is worked out again when it ends, once, with its text and what he had changed. What is protected still asks for him.
func TestDraftWrittenWhileTheCIRan(t *testing.T) {
	for file, want := range map[string]github.Event{"b.go": github.Approve, "vercel.json": github.CommentOnly} {
		t.Run(file, func(t *testing.T) {
			o := reviewed(t)
			p := o.eves()
			o.pushes(p, file)
			o.writing = writing("All good.", 0)
			o.pass(0, true)
			checks(p, "IN_PROGRESS", "")
			o.leaves(21, nothing)
			o.goOn(time.Minute)
			o.is(Said)(o.e.say(theirs, "Softer", Send))
			o.goOn(30 * second)
			o.writing = writing("Fine by me.", 0)
			o.leaves(21, strings.Replace(nothing, "{", `{"answer":"Done.","request":"Softer words",`, 1))
			o.goOn(2 * time.Minute)
			const before = "review-asked theirs reviewing reviewed said heard answered reviewed"
			o.wrote(theirs, before)
			checks(p, "COMPLETED", "SUCCESS")
			o.goOn(3 * time.Minute)
			o.wrote(theirs, before+" reviewed")
			x := o.e.onBoard(theirs)
			if x.Propose != want || x.Draft.Opening != "Fine by me." || x.Edited == nil || !x.Edited.Opening {
				t.Errorf("it proposes %s, says %q, and what he changed is %+v", x.Propose, x.Draft.Opening, x.Edited)
			}
		})
	}
}

// The one of the engine waits for a review of hers that she has not submitted, and says so.
func TestOwnPostWaitsForHers(t *testing.T) {
	o := reviewed(t)
	o.mine(nil)
	o.writing = writing("One thing.", 1)
	o.reviews["9"] = list{object{"id": 1, "node_id": "R", "user": object{"login": "dana"}, "state": "PENDING", "body": "Hm", "commit_id": "x", "comments": list{}}}
	o.pass(0, true)
	o.leaves(9, oneFind)
	o.goOn(2 * time.Minute)
	o.wrote(own, "reviewing reviewed")
	o.is(Gone)(o.e.postDraft(own, o.e.onBoard(own).Draft.Print(github.CommentOnly, nil), github.CommentOnly, nil)) // it is for the engine
	o.is(Gone)(o.e.mark(own))
	if p := o.problems(); len(p) != 1 || !strings.Contains(p[0], "is not submitted on GitHub") || len(o.reviews["9"]) != 1 {
		t.Errorf("the board says %q", p)
	}
	o.reviews["9"] = nil
	o.goOn(2 * time.Minute)
	o.saysSent("9", "COMMENTED One thing. (1)")
}

// A fall before or after it is sent: it is sent once, and he can post it if it was not.
func TestFallAroundAPost(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprint("done: ", after), func(t *testing.T) {
			o := drafted(t)
			o.cuts("--method POST", after)
			if got, err := o.post(github.CommentOnly); got == Posted || err == nil {
				t.Fatalf("got %s, %v", got, err)
			}
			o.engine()
			o.goOn(time.Minute)
			o.posts(github.CommentOnly)
			o.saysSent("21", "COMMENTED One thing. (1)")
		})
	}
}

// It went out with nobody knowing it, and then the CI ended and the draft was worked out again: it is the same one, and it is not sent twice.
func TestPostAfterTheCIEnds(t *testing.T) {
	o := reviewed(t)
	p := o.eves()
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	checks(p, "IN_PROGRESS", "")
	o.goOn(time.Minute)
	o.leaves(21, nothing)
	o.goOn(2 * time.Minute)
	o.cuts("--method POST", true)
	if got, err := o.post(github.CommentOnly); got == Posted || err == nil {
		t.Fatalf("got %s, %v", got, err)
	}
	checks(p, "COMPLETED", "SUCCESS")
	o.goOn(3 * time.Minute)
	o.wrote(theirs, "review-asked theirs reviewing reviewed reviewed")
	o.posts(github.CommentOnly)
	if n := len(o.reviews["21"]); n != 1 {
		t.Errorf("there are %d", n)
	}
}

// cuts has a command of gh end without anybody knowing how, done or not.
func (o *office) cuts(command string, after bool) {
	o.breaks = func(line string) (bool, bool) {
		if !strings.Contains(line, command) {
			return false, false
		}
		o.breaks = nil
		return true, after
	}
}

// One that answers in threads goes out by steps. Whatever step is cut, it goes out once, whole, and nothing of it stays there half written.
func TestPostInSteps(t *testing.T) {
	o := again(t)
	d := o.e.onBoard(theirs).Draft
	if d.Threads == nil || len(d.Threads.Close) != 1 {
		t.Fatalf("got %+v", d)
	}
	o.posts(github.CommentOnly, d.Threads.Close[0].Ref)
	o.isDone(t)
	for _, step := range []string{"pulls/21/reviews", "addPullRequestReviewThreadReply", "reviews/501/events", "resolveReviewThread"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, done: %v", step, after), func(t *testing.T) {
				o := again(t)
				o.cuts(step, after)
				ref := o.e.onBoard(theirs).Draft.Threads.Close[0].Ref
				got, _ := o.post(github.CommentOnly, ref)
				o.engine()
				o.posting = true // what is finished after a fall is what he posted
				o.goOn(2 * time.Minute)
				o.posting = false
				if x := o.e.onBoard(theirs); !x.Posted {
					if slices.ContainsFunc(o.reviews["21"], func(r any) bool { return r.(object)["state"] == "PENDING" }) {
						t.Error("half of it is there")
					}
					got, _ = o.post(github.CommentOnly, ref)
				}
				if got != Posted && step != "reviews/501/events" {
					t.Errorf("it says %s", got)
				}
				o.goOn(2 * time.Minute)
				o.isDone(t)
			})
		}
	}
}

// It went out, and GitHub did not get to say so: he presses again at once, and it is not sent twice.
func TestPostOfOneThatWentOut(t *testing.T) {
	o := again(t)
	o.cuts("reviews/501/events", true)
	_, _ = o.post(github.Approve, "T2")
	o.posts(github.Approve, "T2")
	if got := o.last(journal.ReviewPosted); !strings.HasSuffix(got, " APPROVE") || len(o.sent("21")) != 2 {
		t.Errorf("it writes %q, and there is %q", got, o.sent("21"))
	}
}

// The same, and he ticks a thread the second time: that is all there is to do.
func TestTicksAThreadAfterItWentOut(t *testing.T) {
	o := talked(t)
	o.writing = writing("Again.", 0)
	o.leaves(21, `{"mode":"incremental","findings":[],"threads":[{"id":"T2","state":"fixed"}],`+fine+`}`)
	o.goOn(time.Minute)
	o.cuts("--method POST", true)
	_, _ = o.post(github.CommentOnly)
	o.posts(github.CommentOnly, "T2")
	o.isDone(t)
}

func (o *office) isDone(t *testing.T) {
	t.Helper()
	o.saysSent("21", "CHANGES_REQUESTED One thing. (1)", "COMMENTED Again. (0)")
	if first, second := o.threads[0].(object), o.threads[1].(object); first["isResolved"] == true || second["isResolved"] == false {
		t.Errorf("the threads are %v and %v", first["isResolved"], second["isResolved"])
	}
}

// Somebody spoke in a thread since it was written: nothing goes out over that.
func TestPostOverAnAnswer(t *testing.T) {
	o := again(t)
	mine := object{"id": 1, "node_id": "R", "user": object{"login": "dana"}, "state": "PENDING", "body": "Hm", "commit_id": "x", "comments": list{}}
	o.reviews["21"] = append(o.reviews["21"], mine)
	if got, _ := o.post(github.CommentOnly); got != Pending || o.last(journal.ReviewStarted) != "" {
		t.Errorf("she has one half written, and it says %s", got)
	}
	o.reviews["21"] = o.reviews["21"][:1]
	o.now = o.now.Add(second)
	o.thread("N1", "eve", "It is there now.")
	if got, err := o.post(github.CommentOnly); got != Spoke || err != nil {
		t.Errorf("got %s, %v", got, err)
	}
	if o.goOn(time.Minute); len(o.sent("21")) != 1 || o.e.onBoard(theirs).Again == nil {
		t.Errorf("there is %q, and the board has %+v", o.sent("21"), o.e.onBoard(theirs))
	}
}

// He asks for a change in a draft: it is written again from the one that he had, with his nuances. A question leaves it as it is.
func TestChangesADraft(t *testing.T) {
	o := reviewed(t)
	o.write("nuances/dana/widgets.md", "Never say %s.\n", "please")
	o.skill()
	o.eves()
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	if !strings.Contains(o.launches[0].brief, "go-rules") {
		t.Errorf("its reviewer does not know of the skill: %q", o.problems())
	}
	o.leaves(21, oneFind)
	o.goOn(2 * time.Minute)
	if len(o.prompts) != 1 || strings.Contains(o.prompts[0], "go-rules") || !strings.Contains(o.prompts[0], "Never say please.") || strings.Contains(o.prompts[0], "START DRAFT") {
		t.Fatalf("it was asked %q", o.prompts)
	}
	tells := func(what, kind, answer string) {
		o.is(Said)(o.e.say(theirs, what, Send))
		o.goOn(30 * second)
		o.leaves(21, strings.Replace(strings.Replace(oneFind, "{", "{"+answer+",", 1), "quality", kind, 1))
		o.goOn(time.Minute)
	}
	tells("Is it so?", "quality", `"answer":"Yes, it is."`)
	if len(o.prompts) != 1 || o.last(journal.Answered) != "Yes, it is." || o.e.onBoard(theirs).Draft == nil {
		t.Errorf("a question had it written again: %d", len(o.prompts))
	}
	if len(o.launches) != 2 || o.launches[0].skills["go-rules"] == "" || o.launches[1].skills["go-rules"] == "" || o.launches[1].skills[brief.WritingSkill] != "" {
		t.Errorf("the skill is of the session that begins and of the one that is told: %+v", o.launches)
	}
	seen := o.e.onBoard(theirs).Draft.Print(github.CommentOnly, nil)
	o.writing = writing("Softly.", 1)
	tells("Softer", "security", `"answer":"Done.","request":"Softer words"`)
	if joke := `"aside"`; !strings.Contains(o.prompts[0], joke) || strings.Contains(o.prompts[1], joke) {
		t.Error("he can joke on the first one, and not next to a security problem")
	}
	if len(o.prompts) != 2 || !strings.Contains(o.prompts[1], "One thing.") || !strings.Contains(o.prompts[1], "Softer words") {
		t.Errorf("it was asked %q", o.prompts[1:])
	}
	o.is(Changed)(o.e.postDraft(theirs, seen, github.CommentOnly, nil))
	o.posts(github.CommentOnly)
	o.saysSent("21", "COMMENTED Softly. (1)")
}

// What eve said on one of ours, and dana passed on to its agent: the review of what comes out thanks her.
func TestThanks(t *testing.T) {
	o := ofAnAgent(t)
	o.writing = writing("All good.", 0)
	o.leaves(100, ofAgent(nothing))
	o.goOn(2 * time.Minute)
	o.must(o.e.write("widgets!100", 0, journal.Theirs, `{"at":"`+o.now.Format(time.RFC3339)+`","what":"commented","id":"c1","by":"eve","said":"Rename it"}`))
	o.is(Said)(o.e.say(key, "> @eve wrote:\n> Rename it\n\nDo it.", Send))
	o.goOn(time.Minute)
	o.works("two", strings.Replace(doneText, `"answer":"Yes"`, `"reply":"Renamed."`, 1))
	o.goOn(30 * second)
	o.pushed()
	o.goOn(2 * time.Minute)
	o.writing = writing("Thanks, @eve.", 0)
	o.leaves(100, ofAgent(strings.Replace(nothing, "full", "incremental", 1)))
	o.goOn(2 * time.Minute)
	if last := o.prompts[len(o.prompts)-1]; strings.Contains(o.prompts[0], "START ASKED") || strings.Contains(last, `"aside"`) || !strings.Contains(last, "Renamed.") || len(o.prompts) != 2 {
		t.Errorf("it was asked %d times, and last %s", len(o.prompts), last[max(0, len(last)-900):])
	}
	o.saysSent("100", "COMMENTED 🔍 All good. (0)", "COMMENTED 🔍 Thanks, @eve. (0)")
}

// It is posted all the same, and he is told of the thread after three times. One where somebody has spoken since is left as it is.
func TestThreadThatCannotBeClosed(t *testing.T) {
	for _, spoken := range []bool{false, true} {
		t.Run(fmt.Sprint("somebody speaks: ", spoken), func(t *testing.T) {
			o := again(t)
			tries := 0
			o.breaks = func(line string) (bool, bool) {
				is := strings.Contains(line, "resolveReviewThread")
				if is {
					tries++
				}
				return is && !(spoken && tries > 1), false
			}
			o.posts(github.CommentOnly, "T2")
			if spoken {
				o.now = o.now.Add(second)
				o.thread("N2", "eve", "It is not fixed.")
			}
			o.posting = true
			o.goOn(5 * time.Minute)
			want, left := 3, 1
			if spoken {
				want, left = 1, 0
			}
			if x := o.e.onBoard(theirs); tries != want || len(x.Unclosed) != left || o.threads[1].(object)["isResolved"] != false {
				t.Errorf("it was tried %d times, and the board says %+v", tries, x.Unclosed)
			}
			o.saysSent("21", "CHANGES_REQUESTED One thing. (1)", "COMMENTED Again. (0)")
		})
	}
}

// What happened in a thread since its reviewer read it: what matters depends on whether it is answered or only closed.
func TestTouched(t *testing.T) {
	seen := journal.Thread{ID: "N1", State: "open", Seen: journal.Seen{At: "2026-12-01T10:00:00Z"}}
	says := func(by string, mine, bot bool) github.Thread {
		return github.Thread{ID: "N1", Messages: []github.Message{{ID: "m", Author: by, Mine: mine, Bot: bot, At: "2026-12-01T11:00:00Z"}}}
	}
	closed := func(by string) github.Thread { return github.Thread{ID: "N1", ResolvedBy: &by} }
	for name, x := range map[string]struct {
		now              github.Thread
		answered, closes bool
		by               string
	}{
		"nothing":             {github.Thread{ID: "N1"}, false, false, ""},
		"somebody spoke":      {says("eve", false, false), true, true, "eve"},
		"a bot did":           {says("ci", false, true), false, false, ""},
		"he answered by hand": {says("dana", true, false), true, false, ""},
		"he closed it":        {closed("owner"), true, false, ""},
		"somebody closed it":  {closed("other"), true, false, ""},
		"it is not there":     {github.Thread{ID: "N9"}, true, false, ""},
	} {
		for _, replies := range []bool{true, false} {
			by, is := touched(github.Conversation{Threads: []github.Thread{x.now}}, seen, replies)
			if want := replies && x.answered || !replies && x.closes; is != want || is && by != x.by {
				t.Errorf("%s, to answer it: %t: got %t by %q", name, replies, is, by)
			}
		}
	}
}

// GitHub does not have one of the lines: what goes on them goes in the text.
func TestLineThatIsNotThere(t *testing.T) {
	o := talked(t)
	o.writing = writing("Again.", 1)
	o.leaves(21, `{"mode":"incremental","findings":[{"path":"a.go","line":4,"severity":"medium","category":"quality","title":"It is slow","body":"It reads it twice.","post":"blocks"}],"threads":[{"id":"T2","state":"fixed"}],`+fine+`}`)
	o.goOn(time.Minute)
	o.noLines = true
	o.posts(github.CommentOnly, "T2")
	o.isDone(t)
	if body := o.reviews["21"][1].(object)["body"].(string); !strings.Contains(body, "Can you add a test?") {
		t.Errorf("it says %s", body)
	}
}
