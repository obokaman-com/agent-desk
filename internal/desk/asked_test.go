package desk

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// The kinds of the journal and their details, as the board and a reviewer write them.
const (
	inWidgets  = `{"repo":"dana/widgets","url":"https://github.com/dana/widgets/pull/9","sha":"c1"}`
	inEves     = `{"repo":"eve/widgets"}`
	aDraft     = `{"sha":"c1","round":1,"verdict":"needs-you","result":{"mode":"full","review":{"opening":"One thing"}}}`
	noDraft    = `{"sha":"c1","round":1,"verdict":"needs-you","result":{"mode":"full","review":null}}`
	gaveUp     = `{"sha":"c1","round":1,"verdict":"needs-you","result":null,"why":"It failed"}`
	fromMark   = `{"sha":"c1","round":1,"verdict":"needs-you","rebuilt":true}`
	draftOfOld = `{"sha":"c0","round":1,"verdict":"needs-you","result":{"mode":"full","review":{"opening":"One thing"}}}`
)

// asking is some pull requests of eve in dana/widgets. The one it begins with, widgets!9, is followed, and nobody has asked for anything.
type asking struct {
	Reads
	events []journal.Event
	stages map[string]ReviewStage // of those that are reviewed
}

func newAsking() *asking {
	a := &asking{stages: map[string]ReviewStage{}}
	a.Config = config.Config{Owner: "dana", Repos: []config.Repo{{Name: "dana/widgets", Path: "/src/widgets", Base: "main"}}}
	a.Lists, a.Asked.Tracked, a.Pulls = map[string]github.Snapshot{}, map[string]Tracked{}, map[string]PullReads{}
	a.pull(9)
	return a
}

// One more, in the list of its repo.
func (a *asking) pull(n int) {
	list := a.Lists["dana/widgets"]
	list.Pulls = append(list.Pulls, github.Pull{
		Repo: "dana/widgets", Number: n, URL: fmt.Sprintf("https://github.com/dana/widgets/pull/%d", n), State: github.StateOpen, SHA: "c1", Base: "main",
		Author: "eve", Title: fmt.Sprintf("Fix %d", n),
	})
	a.Lists["dana/widgets"] = list
	a.Asked.Tracked[config.PullKey("dana/widgets", n)] = Tracked{Name: "dana/widgets", Repo: &a.Config.Repos[0]}
}

func (a *asking) nine() *github.Pull { return &a.Lists["dana/widgets"].Pulls[0] }

// It cannot be reviewed here: "" is one that has never been read.
func (a *asking) problem(why string) {
	a.Lists["dana/widgets"] = github.Snapshot{}
	t := Tracked{Name: "dana/widgets", Repo: &a.Config.Repos[0], Problem: why}
	if why != "" {
		t.Repo = nil
	}
	a.Asked.Tracked["widgets!9"] = t
}

// GitHub gives it as one that asks for the review, or that he reviewed.
func (a *asking) found(repo string, n int, at string, asks, approved bool) {
	a.Asked.Found = append(a.Asked.Found, github.Requested{
		Repo: repo, Number: n, URL: fmt.Sprintf("https://github.com/%s/pull/%d", repo, n), Title: fmt.Sprintf("Fix %d", n), Author: "eve", RequestedAt: at,
		Asks: asks, Talk: github.Talk{Approved: approved},
	})
}

func (a *asking) asks() { a.found("dana/widgets", 9, "2026-12-20T10:00:01Z", true, false) }

// He approved it at ten, and somebody names him.
func (a *asking) mentioned(at string) {
	a.found("dana/widgets", 9, "2026-12-20T10:00:01Z", false, true)
	a.Asked.Found[0].Talk = github.Talk{Said: "2026-12-20T10:00:00Z", Approved: true, News: []github.News{{At: at, What: github.Mention}}}
}

func (a *asking) followed() { a.found("dana/widgets", 9, "2026-12-20T10:00:01Z", false, false) }

// What is written of widgets!9, or of the key that goes first: a kind and its detail, each a minute after the one before.
func (a *asking) log(parts ...string) {
	key := "widgets!9"
	if len(parts)%2 == 1 {
		key, parts = parts[0], parts[1:]
	}
	for p := range slices.Chunk(parts, 2) {
		a.events = append(a.events, journal.Event{At: minute(len(a.events)).Format(inJournal), Key: key, What: journal.Kind(p[0]), Detail: p[1]})
	}
}

func (a *asking) stage(s ReviewStage) { a.stages["widgets!9"] = s }

func (a *asking) view() View {
	s := journal.Understand(a.events)
	v := Understand(a.Reads, s)
	v.Reviews = nil
	for key, stage := range a.stages {
		log := s.Of(key)
		v.Reviews = append(v.Reviews, &Review{Key: key, Stage: stage, Pull: &github.Pull{SHA: "c1"}, Log: log, Record: journal.RecordOf(log.Review.Records, "c1")})
	}
	return v
}

// Each row with what it lets do.
func (a *asking) rows() string {
	var all []string
	rows, _ := a.view().Asked()
	for _, r := range rows {
		s := strings.TrimPrefix(r.Key, "widgets!") + " " + string(r.State)
		for _, can := range []struct {
			is   bool
			what string
		}{{r.CanAsk, "ask"}, {r.CanRemove, "remove"}, {r.CanHide, "hide"}, {r.CanHide && !r.Requested, "unasked"}} {
			if can.is {
				s += " " + can.what
			}
		}
		all = append(all, s)
	}
	return strings.Join(all, ", ")
}

func (a *asking) hidden() string {
	var all []string
	_, hidden := a.view().Asked()
	for _, h := range hidden {
		all = append(all, h.Key+" of "+h.Repo)
	}
	return strings.Join(all, ", ")
}

func (a *asking) tracked() string {
	var requested []string
	for _, r := range a.Asked.Found {
		requested = append(requested, config.PullKey(r.Repo, r.Number))
	}
	if journal.Understand(a.events).Tracked(requested)["widgets!9"] {
		return "tracked"
	}
	return ""
}

func TestAskedRow(t *testing.T) {
	t.Parallel()
	a := newAsking()
	a.asks()
	want := AskedRow{
		Key: "widgets!9", Repo: "dana/widgets", Number: 9, URL: "https://github.com/dana/widgets/pull/9", Title: "Fix 9", Author: "eve",
		Since:     "2026-12-20T10:00:01Z",
		Requested: true, State: AskedNew, Base: new("main"), TrustedBase: new("main"), CanAsk: true, CanHide: true,
	}
	rows, _ := a.view().Asked()
	same(t, "one that GitHub asks for", rows, []AskedRow{want})
	a.Asked.Found[0].Asks, want.Requested = false, false
	rows, _ = a.view().Asked()
	same(t, "one that he waits on", rows, []AskedRow{want})
	a.Asked.Found[0].Asks, want.Requested = true, true

	// What it says there wins over what the search said.
	*a.nine() = github.Pull{Number: 9, URL: "u", State: github.StateOpen, Base: "next", Title: "Another"}
	want.URL, want.Title, want.Author, want.Base = "u", "Another", "", new("next")
	rows, _ = a.view().Asked()
	same(t, "one whose title changed", rows, []AskedRow{want})

	a.problem("unreadable")
	want = AskedRow{
		Key: "widgets!9", Repo: "dana/widgets", Number: 9, URL: "https://github.com/dana/widgets/pull/9", Title: "Fix 9", Author: "eve",
		Since:     "2026-12-20T10:00:01Z",
		Requested: true, State: AskedUnreadable, CanHide: true,
	}
	rows, _ = a.view().Asked()
	same(t, "one that cannot be read", rows, []AskedRow{want})

	a.Asked.Found = nil
	a.log("review-added", inWidgets, "review-asked", `{"sha":"c1"}`)
	rows, _ = a.view().Asked()
	want = AskedRow{
		Key: "widgets!9", Repo: "dana/widgets", Number: 9, URL: "https://github.com/dana/widgets/pull/9", Since: minute(0).Format(inJournal), Added: true,
		State: AskedUnreadable, CanRemove: true,
	}
	same(t, "nor was it found", rows, []AskedRow{want})

	// One of a repo that is not configured, which GitHub writes in another way.
	a = newAsking()
	gears := config.Repo{Name: "acme/gears", Path: "/clones/acme/gears", Base: "master", Clone: true}
	a.Asked.Tracked = map[string]Tracked{"gears!812": {Name: "acme/gears", Repo: &gears, Pull: &github.Pull{Number: 812, State: github.StateOpen, Base: "master"}}}
	a.found("Acme/gears", 812, "2026-12-20T10:00:01Z", true, false)
	rows, _ = a.view().Asked()
	if len(rows) != 1 || rows[0].Repo != "Acme/gears" || rows[0].Number != 812 || rows[0].State != AskedNew || *rows[0].TrustedBase != "master" {
		t.Errorf("one of a clone: got %+v", rows)
	}
}

func TestAskedRows(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		with func(a *asking)
		want string
	}{
		{"nobody asks for it and the board has nothing of it", func(*asking) {}, ""},
		{"GitHub asks", (*asking).asks, "9 new ask hide"},
		{"a review that was stopped is a new one", func(a *asking) { a.asks(); a.stage(ReviewStopped) }, "9 new ask hide"},
		{"he reviewed it, and waits for an answer", (*asking).followed, "9 new ask hide unasked"},
		{"he approved it", func(a *asking) { a.found("dana/widgets", 9, "2026-12-20T10:00:01Z", false, true) }, ""},
		{"he approved it, and was mentioned before", func(a *asking) { a.mentioned("2026-12-20T09:00:00Z") }, ""},
		{"he approved it, and is mentioned later", func(a *asking) { a.mentioned("2026-12-20T11:00:00Z") }, "9 new ask hide unasked"},
		{"he approved it, and is asked again", func(a *asking) { a.found("dana/widgets", 9, "2026-12-20T10:00:01Z", true, true) }, "9 new ask hide"},

		{"added", func(a *asking) { a.log("review-added", inWidgets) }, "9 new ask remove"},
		{"added with its repo written in another way", func(a *asking) { a.log("review-added", `{"repo":"Dana/Widgets"}`) }, "9 new ask remove"},
		{"added, and GitHub asks: it would come back", func(a *asking) { a.asks(); a.log("review-added", inWidgets) }, "9 new ask hide"},
		{"added and taken off", func(a *asking) { a.log("review-added", inWidgets, "review-removed", inWidgets) }, ""},
		{"and added again", func(a *asking) {
			a.log("review-added", inWidgets, "review-removed", inWidgets, "review-added", inWidgets)
		}, "9 new ask remove"},
		{"taken off with a draft", func(a *asking) {
			a.log("review-added", inWidgets, "review-asked", inWidgets, "reviewed", aDraft, "review-removed", inWidgets)
			a.stage(ReviewDraft)
		}, ""},
		{"taken off, and GitHub asks", func(a *asking) {
			a.asks()
			a.log("review-added", inWidgets, "review-asked", inWidgets, "review-removed", inWidgets)
		}, "9 new ask hide"},
		{"it was another repo that was added", func(a *asking) { a.log("review-added", inEves, "review-asked", inEves) }, ""},
		{"it was of a configured repo before the journal named them", func(a *asking) { a.log("review-asked", `{"sha":"c1"}`) }, "9 queued"},

		{"it waits for its CI", func(a *asking) { a.log("review-asked", inWidgets); a.stage(ReviewWaitsCI) }, "9 waits-ci"},
		{"and GitHub asks", func(a *asking) { a.asks(); a.log("review-asked", inWidgets); a.stage(ReviewWaitsCI) }, "9 waits-ci"},
		{"it waits its turn", func(a *asking) { a.log("review-asked", inWidgets); a.stage(ReviewQueued) }, "9 queued"},
		{"and GitHub asks for it", func(a *asking) { a.asks(); a.log("review-asked", inWidgets); a.stage(ReviewQueued) }, "9 queued"},
		{"added and in the queue", func(a *asking) { a.log("review-added", inWidgets, "review-asked", inWidgets); a.stage(ReviewQueued) }, "9 queued"},
		{"at work", func(a *asking) { a.log("review-added", inWidgets, "review-asked", inWidgets); a.stage(ReviewReviewing) }, "9 reviewing"},
		{"at work, and GitHub asks", func(a *asking) { a.asks(); a.log("review-asked", inWidgets); a.stage(ReviewReviewing) }, "9 reviewing"},
		{"added, and at work with what an agent asked for", func(a *asking) { a.log("review-added", inWidgets); a.stage(ReviewReviewing) }, "9 reviewing"},
		{"it does not go into the trusted branch", func(a *asking) { a.log("review-asked", inWidgets); a.stage(ReviewOffBase) }, "9 off-base"},
		{"nor one that GitHub asks for", func(a *asking) { a.asks(); a.log("review-asked", inWidgets); a.stage(ReviewOffBase) }, "9 off-base hide"},

		{"with a draft", func(a *asking) { a.log("review-asked", inWidgets, "reviewed", aDraft); a.stage(ReviewDraft) }, "9 draft"},
		{"and GitHub asks", func(a *asking) { a.asks(); a.log("review-asked", inWidgets, "reviewed", aDraft); a.stage(ReviewDraft) }, "9 draft hide"},
		{"added, and never asked for: it can go", func(a *asking) { a.log("review-added", inWidgets, "reviewed", aDraft); a.stage(ReviewDraft) }, "9 draft remove"},
		{"the draft went out", func(a *asking) {
			a.log("review-added", inWidgets, "review-asked", inWidgets, "reviewed", aDraft, "review-posted", "c1")
			a.stage(ReviewDraft)
		}, ""},
		{"it went out, and GitHub asks", func(a *asking) {
			a.asks()
			a.log("review-asked", inWidgets, "reviewed", aDraft, "review-posted", "c1")
			a.stage(ReviewDraft)
		}, "9 posted hide"},
		{"it went out, and he waits for an answer", func(a *asking) {
			a.followed()
			a.log("review-asked", inWidgets, "reviewed", aDraft, "review-posted", "c1")
			a.stage(ReviewDraft)
		}, "9 posted hide unasked"},
		{"it gave up", func(a *asking) { a.log("review-asked", inWidgets, "reviewed", gaveUp); a.stage(ReviewDraft) }, "9 failed ask"},
		{"it left no text to post", func(a *asking) { a.log("review-asked", inWidgets, "reviewed", noDraft); a.stage(ReviewDraft) }, "9 failed ask"},
		{"it came back from GitHub, so it is posted", func(a *asking) { a.asks(); a.log("reviewed", fromMark); a.stage(ReviewDraft) }, "9 posted hide"},
		{"what counts is the last review of its commit", func(a *asking) {
			a.log("review-asked", inWidgets, "reviewed", gaveUp, "review-asked", inWidgets, "reviewed", aDraft, "reviewed", strings.Replace(gaveUp, "c1", "c0", 1))
			a.stage(ReviewDraft)
		}, "9 draft"},

		{"there is another commit", func(a *asking) {
			a.log("review-added", inWidgets, "review-asked", inWidgets, "reviewed", draftOfOld)
			a.stage(ReviewChanged)
		}, "9 changed ask"},
		{"and GitHub asks", func(a *asking) {
			a.asks()
			a.log("review-asked", inWidgets, "reviewed", draftOfOld)
			a.stage(ReviewChanged)
		}, "9 changed ask hide"},
		{"it was asked for again, and no pass has seen it", func(a *asking) {
			a.log("review-asked", inWidgets, "reviewed", draftOfOld, "review-asked", inWidgets)
			a.stage(ReviewChanged)
		}, "9 queued"},
		{"nor of the first time", func(a *asking) { a.asks(); a.log("review-asked", inWidgets) }, "9 queued"},
		{"it ended after that", func(a *asking) {
			a.asks()
			a.log("review-asked", inWidgets, "reviewed", draftOfOld, "review-asked", inWidgets, "review-closed", "")
			a.stage(ReviewStopped)
		}, "9 new ask hide"},

		{"it was closed", func(a *asking) { a.asks(); a.log("review-added", inWidgets); a.nine().State = github.StateClosed }, ""},
		{"it was merged", func(a *asking) { a.asks(); a.log("review-added", inWidgets); a.nine().State = github.StateMerged }, ""},
		{"it is an agent's", func(a *asking) { a.asks(); a.nine().AgentDesk = true }, ""},
		{"it has agent:review", func(a *asking) {
			a.asks()
			a.log("review-added", inWidgets)
			a.nine().Labels = []github.PullLabel{github.PullReview}
		}, ""},
		{"it has another label", func(a *asking) { a.asks(); a.nine().Labels = []github.PullLabel{github.PullNeedsYou} }, "9 new ask hide"},

		{"it has never been read", func(a *asking) { a.problem(""); a.log("review-added", inWidgets, "review-asked", inWidgets) }, "9 unreadable remove"},
		{"its repo cannot be read", func(a *asking) { a.problem("unreadable"); a.log("review-added", inWidgets, "review-asked", inWidgets) }, "9 unreadable remove"},
		{"that wins over where its review is", func(a *asking) { a.problem("unreadable"); a.log("review-asked", inWidgets); a.stage(ReviewQueued) },
			"9 unreadable remove"},
		{"it cannot be read, and only GitHub asks", func(a *asking) { a.problem("unreadable"); a.asks() }, "9 unreadable hide"},
		{"it cannot be read, and it was taken off", func(a *asking) {
			a.problem("unreadable")
			a.log("review-added", inWidgets, "review-asked", inWidgets, "review-removed", inWidgets)
		}, ""},
		{"and added again", func(a *asking) {
			a.problem("unreadable")
			a.log("review-added", inWidgets, "review-asked", inWidgets, "review-removed", inWidgets, "review-added", inWidgets)
		}, "9 unreadable remove"},
		{"taken off, and GitHub still asks", func(a *asking) {
			a.problem("unreadable")
			a.asks()
			a.log("review-added", inWidgets, "review-asked", inWidgets, "review-removed", inWidgets)
		}, "9 unreadable hide"},
		{"another repo has its name", func(a *asking) { a.problem("name-taken"); a.log("review-added", inWidgets) }, "9 name-taken remove"},
		{"also once it was asked for", func(a *asking) { a.problem("name-taken"); a.log("review-added", inWidgets, "review-asked", inWidgets) },
			"9 name-taken remove"},
		{"it was asked for and nothing else, and its name is of another", func(a *asking) { a.problem("name-taken"); a.log("review-asked", inWidgets) },
			"9 name-taken remove"},
		{"and GitHub asks for it: it would come back", func(a *asking) { a.asks(); a.problem("name-taken"); a.log("review-asked", inWidgets) },
			"9 name-taken hide"},
		{"and it was taken off", func(a *asking) {
			a.problem("name-taken")
			a.log("review-asked", inWidgets, "review-removed", inWidgets)
		}, ""},

		{"hidden", func(a *asking) { a.asks(); a.log("review-hidden", inWidgets) }, ""},
		{"hidden while he waits for an answer", func(a *asking) { a.followed(); a.log("review-hidden", inWidgets) }, ""},
		{"shown again, as it was", func(a *asking) {
			a.asks()
			a.log("review-asked", inWidgets, "reviewed", draftOfOld, "review-hidden", inWidgets, "review-shown", inWidgets)
			a.stage(ReviewChanged)
		}, "9 changed ask hide"},
		{"and hidden again", func(a *asking) {
			a.asks()
			a.log("review-hidden", inWidgets, "review-shown", inWidgets, "review-hidden", inWidgets)
		}, ""},
		{"it was one of another repo that was hidden", func(a *asking) { a.asks(); a.log("review-hidden", inEves) }, "9 new ask hide"},
		{"showing that one does not show this one", func(a *asking) {
			a.asks()
			a.log("review-hidden", inEves, "review-hidden", inWidgets, "review-shown", inEves)
		}, ""},

		{"the oldest first, and those of the same time by their key", func(a *asking) {
			for _, n := range []int{1, 2, 3, 4} {
				a.pull(n)
			}
			a.found("dana/widgets", 1, minute(5).Format(inGitHub), true, false)
			a.found("dana/widgets", 2, minute(1).Format(inGitHub), true, false)
			a.found("dana/widgets", 3, minute(0).Format(inGitHub), true, false)
			a.log("widgets!4", "review-added", inWidgets) // in that moment too, written in another way
		}, "3 new ask hide, 4 new ask remove, 2 new ask hide, 1 new ask hide"},
		{"what is read or reviewed of another one says nothing of it", func(a *asking) {
			a.pull(8)
			a.nine().State = github.StateClosed
			a.found("dana/widgets", 8, "2026-12-20T10:00:01Z", true, false)
			a.log("review-asked", inWidgets)
			a.stage(ReviewOffBase)
		}, "8 new ask hide"},
		{"another repo with its name asks", func(a *asking) { a.found("eve/widgets", 9, "2026-12-20T10:00:01Z", true, false) }, ""},
		{"GitHub writes its repo in another way", func(a *asking) { a.found("Dana/Widgets", 9, "2026-12-20T10:00:01Z", true, false) }, "9 new ask hide"},
	} {
		a := newAsking()
		c.with(a)
		if got := a.rows(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// It can be asked for again on the same commit once somebody answers.
func TestAskedRowsAgain(t *testing.T) {
	t.Parallel()
	const began = 2 // the minute in which the review does
	news := func(what github.Act, at int) *github.Talk {
		return &github.Talk{News: []github.News{{At: minute(at).Format(inGitHub), What: what}}}
	}
	for _, c := range []struct {
		name string
		with func(a *asking) PullReads
		want string
	}{
		{"nobody has said anything", func(*asking) PullReads { return PullReads{Talk: &github.Talk{}} }, "9 draft hide"},
		{"they answered", func(*asking) PullReads { return PullReads{Talk: news(github.Answer, began+1)} }, "9 draft ask hide"},
		{"before the review began", func(*asking) PullReads { return PullReads{Talk: news(github.Answer, began)} }, "9 draft hide"},
		{"it was no answer", func(*asking) PullReads { return PullReads{Talk: news(github.Commits, began+1)} }, "9 draft hide"},
		{"they answered to what was posted", func(a *asking) PullReads {
			a.log("review-posted", "c1")
			return PullReads{Talk: news(github.Answer, began+1)}
		}, "9 posted ask hide"},
		{"somebody spoke while it went out", func(*asking) PullReads { return PullReads{Stale: &Stale{By: "eve", At: minute(began + 1)}} }, "9 draft ask hide"},
		{"that was in the review before", func(*asking) PullReads { return PullReads{Stale: &Stale{By: "eve", At: minute(began)}} }, "9 draft hide"},
		{"and it went out later", func(a *asking) PullReads {
			a.log("review-posted", "c1")
			return PullReads{Stale: &Stale{By: "eve", At: minute(began + 1)}}
		}, "9 posted hide"},
		{"the last review is of another commit", func(a *asking) PullReads {
			a.log("reviewed", draftOfOld)
			return PullReads{Talk: news(github.Answer, began+1)}
		}, "9 draft hide"},
		{"there is no result of the last one", func(a *asking) PullReads {
			a.log("reviewed", fromMark)
			return PullReads{Talk: news(github.Answer, began+3)}
		}, "9 posted hide"},
		{"it is being reviewed", func(a *asking) PullReads {
			a.stage(ReviewReviewing)
			return PullReads{Talk: news(github.Answer, began+1)}
		}, "9 reviewing"},
		{"it is not the draft of this repo that is there", func(a *asking) PullReads {
			a.Asked.Tracked["widgets!9"] = Tracked{Name: "dana/widgets", Problem: "name-taken"}
			return PullReads{Talk: news(github.Answer, began+1)}
		}, "9 name-taken hide"},
	} {
		a := newAsking()
		a.asks()
		a.log("review-asked", inWidgets, "reviewing", `{"sha":"c0","round":1}`, "reviewing", `{"sha":"c1","round":1}`, "reviewed", aDraft)
		a.stage(ReviewDraft)
		a.Pulls["widgets!9"] = c.with(a)
		if got := a.rows(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	// One that the board has from its mark on GitHub, with no `reviewing`: it began when it was written down.
	a := newAsking()
	a.asks()
	a.log("reviewed", aDraft)
	a.stage(ReviewDraft)
	for at, want := range map[int]string{0: "9 draft hide", 1: "9 draft ask hide"} {
		a.Pulls["widgets!9"] = PullReads{Talk: news(github.Answer, at)}
		if got := a.rows(); got != want {
			t.Errorf("answered at %d: got %q, want %q", at, got, want)
		}
	}
}

func TestAskedRowsUntrusted(t *testing.T) {
	t.Parallel()
	for stage, want := range map[ReviewStage]string{ReviewQueued: "9 untrusted ask", ReviewWaitsCI: "9 untrusted ask", ReviewReviewing: "9 untrusted ask",
		ReviewDraft: "9 draft"} {
		a := newAsking()
		a.log("review-asked", inWidgets, "reviewed", aDraft, "review-asked", inWidgets)
		a.stage(stage)
		a.Pulls["widgets!9"] = PullReads{Untrusted: true}
		if got := a.rows(); got != want {
			t.Errorf("%s: got %q, want %q", stage, got, want)
		}
		if rows, _ := a.view().Asked(); (rows[0].Path != nil) != (rows[0].State == AskedUntrusted) || rows[0].Path != nil && *rows[0].Path != "/src/widgets" {
			t.Errorf("%s: its folder is %v", stage, rows[0].Path)
		}
		a.Pulls = nil
		if rows, _ := a.view().Asked(); rows[0].State == AskedUntrusted || rows[0].Path != nil {
			t.Errorf("%s, and it is trusted: got %+v", stage, rows[0])
		}
	}
}

func TestHiddenRows(t *testing.T) {
	t.Parallel()
	const nine = "widgets!9 of dana/widgets"
	for _, c := range []struct {
		name string
		with func(a *asking)
		want string
	}{
		{"GitHub asks", func(a *asking) { a.asks(); a.log("review-hidden", inWidgets) }, nine},
		{"he waits for an answer", func(a *asking) { a.followed(); a.log("review-hidden", inWidgets) }, nine},
		{"he has approved it since", func(a *asking) {
			a.found("dana/widgets", 9, "2026-12-20T10:00:01Z", false, true)
			a.log("review-hidden", inWidgets)
		}, ""},
		{"GitHub does not ask any more", func(a *asking) { a.log("review-added", inWidgets, "review-hidden", inWidgets) }, ""},
		{"it is another one that is asked for", func(a *asking) {
			a.found("dana/widgets", 8, "2026-12-20T10:00:01Z", true, false)
			a.log("review-hidden", inWidgets)
		}, ""},
		{"shown again", func(a *asking) { a.asks(); a.log("review-hidden", inWidgets, "review-shown", inWidgets) }, ""},
		{"it was never hidden", (*asking).asks, ""},
		{"in the order of the rows", func(a *asking) {
			for n := 5; n > 0; n-- {
				a.found("dana/widgets", n, minute([]int{30, 20, 10, 10, 10}[n-1]).Format(inGitHub), true, false)
				a.log(fmt.Sprintf("widgets!%d", n), "review-hidden", inWidgets)
			}
		}, "widgets!3 of dana/widgets, widgets!4 of dana/widgets, widgets!5 of dana/widgets, widgets!2 of dana/widgets, widgets!1 of dana/widgets"},
		{"GitHub writes its repo in another way: the key is the one of the journal", func(a *asking) {
			a.found("Dana/Widgets", 9, "2026-12-20T10:00:01Z", true, false)
			a.log("review-hidden", inWidgets)
		}, "widgets!9 of Dana/Widgets"},
		{"another repo with its name", func(a *asking) {
			a.found("eve/widgets", 9, "2026-12-20T10:00:01Z", true, false)
			a.log("review-hidden", inWidgets)
		}, ""},
		{"it was the other one that was hidden", func(a *asking) { a.asks(); a.log("review-hidden", inEves) }, ""},
		{"both were", func(a *asking) { a.asks(); a.log("review-hidden", inWidgets, "review-hidden", inEves) }, nine},

		// It has another place on the board, or it is over.
		{"it has agent:review now", func(a *asking) {
			a.asks()
			a.log("review-hidden", inWidgets)
			a.nine().Labels = []github.PullLabel{github.PullReview}
		}, ""},
		{"it has another label", func(a *asking) {
			a.asks()
			a.log("review-hidden", inWidgets)
			a.nine().Labels = []github.PullLabel{github.PullNeedsYou}
		}, nine},
		{"it is of an agent", func(a *asking) { a.asks(); a.log("review-hidden", inWidgets); a.nine().AgentDesk = true }, ""},
		{"it is over, and GitHub still gives it", func(a *asking) { a.asks(); a.log("review-hidden", inWidgets); a.nine().State = github.StateMerged }, ""},
		{"it cannot be read", func(a *asking) { a.asks(); a.log("review-hidden", inWidgets); a.problem("") }, nine},
		{"the one with agent:review is of another repo with its name", func(a *asking) {
			a.nine().Labels = []github.PullLabel{github.PullReview}
			a.found("eve/widgets", 9, "2026-12-20T10:00:01Z", true, false)
			a.log("review-hidden", inEves)
		}, "widgets!9 of eve/widgets"},
	} {
		a := newAsking()
		c.with(a)
		if got := a.hidden(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	a := newAsking()
	a.asks()
	a.log("review-hidden", inWidgets)
	_, got := a.view().Asked()
	got[0].Since = ""
	same(t, "all of it", got, []HiddenRow{{Key: "widgets!9", Repo: "dana/widgets", Number: 9, URL: "https://github.com/dana/widgets/pull/9", Title: "Fix 9"}})
}

// With agent:review it has a row for its review, also if he had hidden it: what became of that is nowhere else.
func TestRowOfOneHiddenBefore(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, reviewed string
		posted, label  bool
		want           string
		hidden         int
	}{
		{"its review was given up", gaveUp, false, true, "their-pr at Read, you failed: The review failed: try again? @2", 0},
		{"and it has no agent:review", gaveUp, false, false, "", 1},
		{"its review went out", aDraft, true, true, "their-pr at over, done : Review posted @3", 0},
		{"it went out, and it has no agent:review", aDraft, true, false, "", 1},
	} {
		a := newAsking()
		a.asks()
		a.log("review-hidden", inWidgets, "review-requested", "c1", "reviewed", c.reviewed)
		if c.posted {
			a.log("review-posted", "c1")
		}
		if c.label {
			a.nine().Labels = []github.PullLabel{github.PullReview}
		}
		b := Board(Understand(a.Reads, journal.Understand(a.events)))
		if got := inLines(b.Rows); got != c.want || len(b.Hidden) != c.hidden {
			t.Errorf("%s: got %q and %d hidden, want %q and %d", c.name, got, len(b.Hidden), c.want, c.hidden)
		}
	}
}

// What is taken off or hidden goes from the board and from what is read, together.
func TestTracked(t *testing.T) {
	t.Parallel()
	added := []string{"review-added", inWidgets, "review-asked", inWidgets}
	for _, c := range []struct {
		name  string
		log   []string
		asks  bool
		wants string // tracked, then listed or hidden
	}{
		{"asked for", added, false, "tracked listed"},
		{"taken off", append(slices.Clone(added), "review-removed", inWidgets), false, ""},
		{"taken off, and GitHub asks", append(slices.Clone(added), "review-removed", inWidgets), true, "tracked listed"},
		{"and added again", append(slices.Clone(added), "review-removed", inWidgets, "review-added", inWidgets), false, "tracked listed"},
		{"hidden", append(slices.Clone(added), "review-hidden", inWidgets), false, ""},
		{"hidden, and GitHub asks", append(slices.Clone(added), "review-hidden", inWidgets), true, "tracked hidden"},
		{"and shown", append(slices.Clone(added), "review-hidden", inWidgets, "review-shown", inWidgets), false, "tracked listed"},
		{"and shown, and GitHub asks", append(slices.Clone(added), "review-hidden", inWidgets, "review-shown", inWidgets), true, "tracked listed"},
		{"another repo with its key and number was hidden", append(slices.Clone(added), "review-hidden", inEves), true, "tracked listed"},
		{"also if nobody asks", append(slices.Clone(added), "review-hidden", inEves), false, "tracked listed"},
	} {
		for _, readable := range []bool{true, false} {
			a := newAsking()
			if !readable {
				a.problem("unreadable")
			}
			if c.asks {
				a.asks()
			}
			a.log(c.log...)
			got := a.tracked()
			if a.rows() != "" {
				got += " listed"
			}
			if a.hidden() != "" {
				got += " hidden"
			}
			if got != c.wants {
				t.Errorf("%s, readable %v: got %q, want %q", c.name, readable, got, c.wants)
			}
		}
	}

	a := newAsking()
	a.asks()
	a.log("review-asked", inWidgets, "reviewed", draftOfOld, "review-hidden", inWidgets)
	a.stage(ReviewChanged)
	if a.rows() != "" || a.hidden() != "widgets!9 of dana/widgets" {
		t.Errorf("hidden: got %q and %q", a.rows(), a.hidden())
	}
	a.log("review-shown", inWidgets)
	if a.rows() != "9 changed ask hide" || a.hidden() != "" {
		t.Errorf("it comes back as it stands: got %q and %q", a.rows(), a.hidden())
	}
}

func TestFollow(t *testing.T) {
	t.Parallel()
	a := newAsking()
	a.Config.Repos = append(a.Config.Repos, config.Repo{Name: "dana/gadgets"})
	a.found("Dana/Widgets", 9, "", true, false) // with the name that is configured
	a.found("acme/Gears", 812, "", true, false)
	a.found("eve/widgets", 9, "", true, false)
	a.found("eve/gears", 5, "", false, false)
	a.found("eve/gears", 6, "", false, true) // approved
	a.found("Eve/gears", 8, "", true, false)
	a.found("eve/gears", 10, "", true, false)
	a.found("eve/gadgets", 4, "", true, false)
	a.log("review-added", inWidgets)
	a.log("gears!812", "review-added", `{"repo":"acme/gears"}`) // GitHub has changed its case since: it is the same one
	a.log("gears!5", "review-asked", `{"repo":"acme/gears"}`)
	a.log("gears!6", "review-added", `{"repo":"acme/gears"}`)
	a.log("gears!7", "review-added", `{"repo":"acme/gears"}`, "review-removed", `{"repo":"acme/gears"}`)
	a.log("gears!8", "review-added", `{"repo":"eve/gears"}`)
	a.log("gears!10", "review-added", `{"repo":"acme/gears"}`, "review-removed", `{"repo":"acme/gears"}`) // GitHub asks for one with its key
	a.log("gadgets!4", "review-asked", `{"sha":"c1"}`)
	a.log("gadgets!3", "review-asked", `{"sha":"c1"}`)
	a.log("gone!3", "review-asked", `{"sha":"c1"}`)
	var got []string
	for _, f := range Follow(a.Config, journal.Understand(a.events), a.Asked.Found) {
		got = append(got, f.Key+" "+strings.Join(f.Names, " "))
	}
	same(t, "in the order of GitHub, and then those of the board", got, []string{
		"widgets!9 dana/widgets eve/widgets", "gears!812 acme/gears", "gears!5 eve/gears acme/gears", "gears!8 Eve/gears", "gears!10 eve/gears acme/gears",
		"gadgets!4 eve/gadgets", "gadgets!3 dana/gadgets", "gears!6 acme/gears",
	})
}

// GitHub may change the case of the name of a repo after the owner added a pull request of it or asked for its review.
func TestSamePullInAnotherCase(t *testing.T) {
	t.Parallel()
	for did, want := range map[string]string{
		"review-added":  "gears!812 of acme/Gears, requested true, added true",
		"review-hidden": "gears!812 is hidden", // and nothing else was done with it
	} {
		a := newAsking()
		a.found("acme/Gears", 812, "", true, false)
		a.log("gears!812", did, `{"repo":"acme/gears"}`)
		for _, f := range Follow(a.Config, journal.Understand(a.events), a.Asked.Found) {
			a.Asked.Tracked[f.Key] = Tracked{Name: f.Names[0], Problem: "unreadable"}
		}
		var got []string
		rows, hidden := a.view().Asked()
		for _, r := range rows {
			got = append(got, fmt.Sprint(r.Key, " of ", r.Repo, ", requested ", r.Requested, ", added ", r.Added))
		}
		for _, h := range hidden {
			got = append(got, h.Key+" is hidden")
		}
		same(t, did+": it is there once", got, []string{want})
	}
}

func TestParsePullURL(t *testing.T) {
	t.Parallel()
	const gears = "https://github.com/acme/gears/pull/812"
	longest := strings.Repeat("a", 39) + "/" + strings.Repeat("b", 100)
	for _, c := range []struct{ url, want string }{
		{gears, "acme/gears 812"}, {gears + "/files", "acme/gears 812"}, {gears + "/commits/abc", "acme/gears 812"}, {gears + "?w=1", "acme/gears 812"},
		{gears + "#discussion_r1", "acme/gears 812"},
		{gears + "/", "acme/gears 812"}, {"HTTPS://GitHub.com/acme/gears/PULL/812", "acme/gears 812"}, {"  \t" + gears + "\n ", "acme/gears 812"},
		{"https://github.com/acme/.github/pull/26", "acme/.github 26"}, {"https://github.com/acme/gears/pull/999999999", "acme/gears 999999999"},
		{"https://github.com/" + longest + "/pull/1", longest + " 1"},
		{"https://github.com/acme-/_ge.ars-/pull/1", "acme-/_ge.ars- 1"},
		{gears + "?w" + strings.Repeat("🎬", 130), "acme/gears 812"}, // 300 characters as JavaScript counts them, and spaces around

		{"http://github.com/acme/gears/pull/812", ""}, {"https://gitlab.com/acme/gears/pull/812", ""}, {"https://github.com.evil.test/acme/gears/pull/812", ""},
		{"https://githubxcom/acme/gears/pull/812", ""}, {"see " + gears, ""}, {"httpſ://github.com/acme/gears/pull/812", ""},
		{"https://x@github.com/acme/gears/pull/812", ""}, {"https://github.com/acme/gears/issues/812", ""}, {"https://github.com/acme/gears/pull/0", ""},
		{"https://github.com/acme/gears/pull/abc", ""},
		{gears + "abc", ""}, {"https://github.com/acme/gears/pull/", ""}, {"https://github.com/../gears/pull/812", ""},
		{"https://github.com/acme/../pull/812", ""}, {"https://github.com/acme/./pull/812", ""},
		{"https://github.com/-acme/gears/pull/812", ""}, {"https://github.com/acme/-gears/pull/812", ""}, {"https://github.com/acme/pull/812", ""},
		{"https://github.com/pull/812", ""},
		{"https://github.com/acme/gears/pull/1000000000", ""}, {gears + "?" + strings.Repeat("x", 262), ""}, {gears + "?w" + strings.Repeat("🎬", 131), ""},
		{"https://github.com/" + strings.Repeat("a", 40) + "/gears/pull/1", ""}, {"https://github.com/acme/" + strings.Repeat("b", 101) + "/pull/1", ""},
		{"https://github.com/ac_me/gears/pull/1", ""}, {"https://github.com/ac.me/gears/pull/1", ""},
		{"", ""}, {"acme/gears#812", ""},
	} {
		repo, n, ok := ParsePullURL(c.url)
		if got := strings.TrimSuffix(fmt.Sprint(repo, " ", n), " 0"); got != c.want || ok != (c.want != "") {
			t.Errorf("%s: got %q %v, want %q", c.url, got, ok, c.want)
		}
	}
}
