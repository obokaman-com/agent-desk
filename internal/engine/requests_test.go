package engine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// is fails if an order has another answer.
func (o *office) is(want Answer) func(Answer, error) {
	o.Helper()
	return func(got Answer, err error) {
		o.Helper()
		if got != want || err != nil {
			o.Errorf("it says %s, %v\nwant %s", got, err, want)
		}
	}
}

func (o *office) copied(n int) bool {
	s, err := o.e.reviews.Read(o.e.config.Repos[0], n)
	o.must(err)
	return s != nil
}

// requested is an office where eve asks for a review of hers, and nobody has done anything with it.
func requested(t *testing.T) *office {
	o := reviewed(t)
	o.asks = list{o.computer.asked(o.offers(21, "eve", nil))}
	o.asks[0].(object)["timelineItems"] = nodes(object{"createdAt": opened.Format(time.RFC3339), "actor": object{"login": "eve"}, "requestedReviewer": object{"login": "dana"}})
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.goOn(2 * time.Minute)
	o.launched()
	o.wrote(theirs, "")
	return o
}

func TestAskAndDiscard(t *testing.T) {
	o := requested(t)
	o.is(Gone)(o.e.askReview("widgets!22"))
	o.e.soon = false
	o.is(Asked)(o.e.askReview(theirs))
	o.is(Busy)(o.e.askReview(theirs))
	if !o.e.soon {
		t.Error("it waits for the minute")
	}
	o.goOn(time.Minute)
	o.launched("desk-review widgets#21 r1")
	o.is(Busy)(o.e.askReview(theirs))
	o.inside = "s1"
	o.goOn(15 * second)
	o.is(Busy)(o.e.discard(theirs))
	o.inside = ""
	o.goOn(15 * second)
	o.is(Discarded)(o.e.discard(theirs))
	if o.alive() != 0 || o.copied(21) {
		t.Errorf("%d alive, and its copies are there: %v", o.alive(), o.copied(21))
	}
	o.is(Gone)(o.e.discard(theirs))
	o.goOn(2 * time.Minute)
	o.wrote(theirs, "review-asked theirs reviewing review-discarded")
	o.is(Asked)(o.e.askReview(theirs))
	o.goOn(time.Minute)
	o.leaves(21, oneFind)
	o.goOn(time.Minute)
	o.is(Marked)(o.e.mark(theirs))
	o.is(Gone)(o.e.mark(theirs))
	o.is(Gone)(o.post(github.CommentOnly))
	o.is(Gone)(o.e.discard(theirs))
	o.goOn(2 * time.Minute)
	o.saysSent("21")
	o.wrote(theirs, "review-asked theirs reviewing review-discarded review-asked reviewing reviewed review-marked")
}

// One that was sent, and nobody knew, is not discarded; and one half written on GitHub goes with it.
func TestDiscardOfASendThatWasCut(t *testing.T) {
	for _, step := range []string{"addPullRequestReviewThreadReply", "reviews/501/events"} {
		t.Run(step, func(t *testing.T) {
			o := again(t)
			o.cuts(step, true)
			_, _ = o.post(github.CommentOnly)
			o.posting = true
			if step == "reviews/501/events" {
				o.is(Gone)(o.e.discard(theirs))
			} else {
				o.is(Discarded)(o.e.discard(theirs))
			}
			if len(o.reviews["21"]) != len(o.sent("21")) {
				t.Errorf("half of it is there: %v", o.reviews["21"])
			}
		})
	}
}

func TestHide(t *testing.T) {
	o := requested(t)
	o.is(Gone)(o.e.remove(theirs))
	o.is(Hidden)(o.e.hide(theirs))
	o.is(Gone)(o.e.hide(theirs))
	o.is(Gone)(o.e.askReview(theirs))
	o.is(Shown)(o.e.unhide(theirs))
	o.is(Gone)(o.e.unhide(theirs))
	o.is(Hidden)(o.e.hide(theirs))
	o.is(Added)(o.e.add("https://github.com/dana/widgets/pull/21"))
	o.is(Asked)(o.e.askReview(theirs))
	o.wrote(theirs, "review-hidden review-shown review-hidden review-shown review-added review-asked")
}

func TestAdd(t *testing.T) {
	o := reviewed(t)
	p := o.offers(22, "eve", nil)
	o.closed = list{p} // no search gives it
	o.pass(0, true)
	const url = "https://github.com/dana/widgets/pull/22"
	o.is(Invalid)(o.e.add("https://example.com/dana/widgets/pull/22"))
	p["state"] = "CLOSED"
	o.is(Closed)(o.e.add(url))
	with(p, object{"state": "OPEN", "headRefName": "agent/22-x", "author": object{"login": "dana"}})
	o.is(OfAnAgent)(o.e.add(url))
	with(p, object{"headRefName": "fix", "author": object{"login": "eve"}})
	o.is(Added)(o.e.add(url))
	o.is(Listed)(o.e.add(url))
	o.goOn(time.Minute)
	o.launched()
	o.is(Removed)(o.e.remove("widgets!22"))
	o.is(Gone)(o.e.remove("widgets!22"))
	o.wrote("widgets!22", "review-added review-removed")
	o.asks = list{o.computer.asked(o.pull("eve/widgets", 23, "eve", nil))}
	o.is(NameTaken)(o.e.add("https://github.com/eve/widgets/pull/23"))
}

// What he puts off comes back at its time, and he is told once.
func TestSnooze(t *testing.T) {
	o := drafted(t)
	o.is(Gone)(o.e.snooze("widgets!22", desk.Snooze3h))
	o.is(Snoozed)(o.e.snooze(theirs, desk.Snooze3h))
	o.goOn(time.Minute)
	was := len(o.notices)
	o.now = o.now.Add(3 * time.Hour)
	o.goOn(time.Minute)
	if len(o.notices) != was+1 || o.notices[was].Title != "Your turn again: "+theirs {
		t.Errorf("he is told %q", o.notices[was:])
	}
	o.is(Snoozed)(o.e.snooze(theirs, desk.SnoozeTomorrow))
	o.goOn(time.Minute)
	o.is(Woken)(o.e.wake(theirs))
	o.is(Gone)(o.e.wake(theirs))
	o.goOn(time.Minute)
	if len(o.notices) != was+1 {
		t.Errorf("he woke it himself, and is told %q", o.notices[was+1:])
	}
}

// One that would merge and lacks an approval says nothing until it has it.
func TestWaitsForAnApproval(t *testing.T) {
	o := reviewed(t)
	p := o.mine(nil)
	said := object{"number": 9, "repository": object{"nameWithOwner": aRepo}, "reviewDecision": "REVIEW_REQUIRED", "opinions": nodes(), "asked": nodes(), "asks": nodes(), "said": nodes(), "comments": nodes()}
	o.answers = list{said}
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	o.leaves(9, nothing)
	o.goOn(3 * time.Minute)
	if o.labels(9) != "automerge" || len(o.notices) != 0 {
		t.Errorf("labels %q, and he is told %q", o.labels(9), o.notices)
	}
	with(said, object{"reviewDecision": "APPROVED", "opinions": nodes(object{
		"state": "APPROVED", "submittedAt": o.now.Format(time.RFC3339), "commit": object{"oid": p["headRefOid"]}, "author": object{"login": "eve", "__typename": "User"},
	})})
	o.goOn(3 * time.Minute)
	if len(o.notices) != 1 || o.notices[0].Title != "Your turn again: "+own || !strings.HasPrefix(o.notices[0].Text, "Approved by @eve: merge it") {
		t.Errorf("he is told %q", o.notices)
	}
}

// What eve does on hers is written down once, with how it ended.
func TestWhatOthersDid(t *testing.T) {
	o := drafted(t)
	p := o.on("21")
	talk := func(body string) object {
		return object{"__typename": "IssueComment", "id": "IC1", "url": "u", "body": body, "createdAt": o.now.Format(time.RFC3339), "author": object{"login": "eve", "__typename": "User"}}
	}
	p["talk"] = nodes(talk("It is done."))
	o.goOn(2 * time.Minute)
	o.wrote(theirs, "review-asked theirs reviewing reviewed theirs")
	if d := o.last(journal.Theirs); !strings.Contains(d, `"said":"It is done."`) || !strings.Contains(d, `"by":"eve"`) || !o.met["eve"] {
		t.Errorf("it writes %s", d)
	}
	with(p, object{"state": "MERGED", "mergedAt": o.now.Format(time.RFC3339)})
	o.asks = list{}
	o.closed = list{p}
	p["ends"] = nodes(object{"__typename": "MergedEvent", "id": "M1", "url": "m", "createdAt": o.now.Format(time.RFC3339), "actor": object{"login": "eve"}})
	o.goOn(3 * time.Minute)
	o.wrote(theirs, "review-asked theirs reviewing reviewed theirs review-closed theirs")
	if d := o.last(journal.Theirs); !strings.Contains(d, `"what":"merged"`) {
		t.Errorf("it writes %s", d)
	}
}

// A session never starts in a clone that Claude Code does not trust, also when its trust is taken away: nothing is written of it, and it goes on by
// itself once he gives it.
func TestCloneThatIsNotTrusted(t *testing.T) {
	const gears = "gears!5"
	o := reviewed(t)
	from := filepath.Dir(o.e.config.Repos[0].Path) + "/remote.git"
	p := o.offers(5, "eve", object{"baseRefName": "trunk", "repository": object{"nameWithOwner": "eve/gears"}, "url": "https://github.com/eve/gears/pull/5"})
	if out, err := exec.Command("git", "--git-dir="+from, "branch", "trunk", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	o.asks = list{o.computer.asked(p)}
	o.clone = func(to string) {
		if out, err := exec.Command("git", "clone", "-q", "--no-checkout", from, to).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	trust := func(yes string) {
		path, err := o.e.clones.PathOf("eve/gears")
		o.must(err)
		o.must(os.WriteFile(filepath.Join(o.home, ".claude.json"), []byte(`{"projects":{"`+path+`":{"hasTrustDialogAccepted":`+yes+`}}}`), 0o600))
	}
	trust("false")
	o.pass(0, true)
	o.is(Asked)(o.e.askReview(gears))
	o.fails = "gh repo clone"
	o.goOn(time.Minute)
	o.fails = ""
	o.goOn(3 * time.Minute)
	o.launched()
	o.wrote(gears, "review-asked theirs error")
	if rows, _ := o.e.view().Asked(); len(rows) != 1 || rows[0].State != desk.AskedUntrusted || len(o.problems()) != 0 {
		t.Fatalf("got %+v, and the board says %q", rows, o.problems())
	}
	trust("true")
	o.goOn(time.Minute)
	o.launched("desk-review gears#5 r1")
	trust("false")
	if got, err := o.e.say(gears, "Is it so?", Now); got != Said || err != nil {
		t.Errorf("got %s, %v", got, err)
	}
	o.goOn(time.Minute)
	o.launched("desk-review gears#5 r1")
	trust("true")
	o.goOn(time.Minute)
	o.launched("desk-review gears#5 r1", "desk-review gears#5 r1 1")
}

// The clones that nobody uses go after a month, and never one of a review in course.
func TestOldClones(t *testing.T) {
	o := reviewed(t)
	path, err := o.e.clones.PathOf("eve/gears")
	o.must(err)
	o.must(os.MkdirAll(path, 0o755))
	o.must(os.Chtimes(path, opened, opened))
	o.now = opened.Add(29 * 24 * time.Hour)
	o.pass(0, true)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("it went too soon: %v", err)
	}
	o.pass(48*time.Hour, true)
	if _, err := os.Stat(path); err == nil {
		t.Error("it is still there")
	}
}

// The copies of a pull request that ended with no review go too.
func TestCopiesOfNoReview(t *testing.T) {
	o := requested(t)
	o.is(Asked)(o.e.askReview(theirs))
	o.goOn(time.Minute)
	if err := o.e.removeCopies(theirs, o.e.config.Repos[0], 21); !errors.Is(err, errWait) || !o.copied(21) {
		t.Errorf("its reviewer reads them, and got %v", err)
	}
	with(o.on("21"), object{"state": "CLOSED"})
	o.closed, o.asks = list{o.on("21")}, list{}
	o.inside = "s1"
	o.goOn(2 * time.Minute)
	if !o.copied(21) {
		t.Error("she was reading them")
	}
	o.inside = ""
	o.goOn(2 * time.Minute)
	if o.copied(21) || o.alive() != 0 {
		t.Errorf("they are still there, or its reviewer is: %d", o.alive())
	}
	o.wrote(theirs, "review-asked theirs reviewing review-closed")
}

// What she says to a reviewer stops it, and it goes on with that in the same conversation.
func TestTellsAReviewer(t *testing.T) {
	o := reviewed(t)
	o.mine(nil)
	o.pass(0, true)
	o.pass(second, false)
	o.is(Said)(o.e.say(own, "It has a test", Now))
	o.goOn(30 * second)
	o.launched("desk-review widgets#9 r1", "desk-review widgets#9 r1 1")
	if b := o.launches[1].brief; !strings.Contains(b, "It has a test") || !strings.Contains(b, config.ReviewFile) || o.alive() != 1 {
		t.Errorf("%d alive, and it is told %s", o.alive(), b)
	}
	o.leaves(9, `{"answer":"Right."}`) // that is no review: the next one knows what she said
	o.goOn(time.Minute)
	o.launched("desk-review widgets#9 r1", "desk-review widgets#9 r1 1", "desk-review widgets#9 r1")
	if b := o.launches[2].brief; !strings.Contains(b, "It has a test") {
		t.Errorf("it is told %s", b)
	}
	o.writing = writing("All good.", 0)
	o.leaves(9, nothing)
	o.goOn(2 * time.Minute)
	o.saysSent("9", "COMMENTED All good. (0)")
	o.wrote(own, "reviewing said heard answered review-invalid reviewing reviewed review-posted")
}

// With the copies of its reviewer gone nobody can read it: the draft is as it was.
func TestMessageToADraftThatDoesNotArrive(t *testing.T) {
	o := drafted(t)
	o.must(os.RemoveAll(filepath.Join(o.data(), "reviews")))
	o.is(Said)(o.e.say(theirs, "Softer", Send))
	o.goOn(5 * time.Minute)
	if x := o.e.onBoard(theirs); x.Chat.Exchanges[0].Said[0].State != "lost" {
		t.Errorf("the board has %+v", x.Chat)
	}
	o.launched("desk-review widgets#21 r1")
	o.posts(github.CommentOnly)
}

// Nobody reviews again without what was answered to the first review.
func TestConversationThatCannotBeRead(t *testing.T) {
	o := drafted(t)
	o.posts(github.CommentOnly)
	o.pushes(o.on("21"))
	o.goOn(time.Minute)
	o.is(Asked)(o.e.askReview(theirs))
	o.fails = "reviewThreads"
	o.goOn(2 * time.Minute)
	o.launched("desk-review widgets#21 r1")
	o.fails = ""
	o.goOn(2 * time.Minute)
	o.launched("desk-review widgets#21 r1", "desk-review widgets#21 r2")
}

// What she says while a verdict is worked out keeps it from being written, and it is given to the reviewer.
func TestSaysOverAVerdict(t *testing.T) {
	o := reviewed(t)
	o.mine(nil)
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.leaves(9, oneFind)
	o.around = func(line string, run func()) {
		if run(); strings.HasPrefix(line, "claude -p") {
			o.around = nil
			go o.e.Order(func() { _, _ = o.e.say(own, "Wait", Now) })
			time.Sleep(20 * time.Millisecond) // the order has arrived
		}
	}
	o.pass(5*second, false)
	o.wrote(own, "reviewing said")
	o.goOn(time.Minute)
	o.wrote(own, "reviewing said heard")
	o.launched("desk-review widgets#9 r1", "desk-review widgets#9 r1 1")
	o.saysSent("9")
}

// She goes into the session of a reviewer that has ended and leaves it at work: it has its time from then.
func TestLeavesAReviewerAtWork(t *testing.T) {
	o := reviewed(t)
	o.mine(nil)
	o.pass(0, true)
	o.goOn(20 * time.Minute)
	o.inside = "s1"
	o.goOn(20 * time.Minute)
	o.inside = ""
	o.goOn(20 * time.Minute)
	o.wrote(own, "reviewing")
	o.goOn(15 * time.Minute)
	if o.last(journal.ReviewInvalid) != desk.WhyLate {
		t.Errorf("it writes %q", o.last(journal.ReviewInvalid))
	}
}
