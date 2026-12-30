package desk

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/work"
)

const (
	aProblem = `{"path":"a.ts","line":2,"severity":"high","category":"security","title":"The token is logged","body":"Anybody can use it."}`
	aSmall   = `{"path":"a.ts","line":9,"severity":"low","category":"quality","title":"A name","body":"b","post":"skip"}`
	oneMet   = `[{"text":"It expires","met":true,"reason":"The test covers it"}]`
	asksIt   = `[{"name":"security","asks":true,"reason":"One is high"},{"name":"ci","asks":false,"reason":"CI is passing"}]`
	oneSay   = `{"opening":"One thing.","stance":"changes","aside":false,"comments":[{"path":"a.ts","line":2,"inline":true,"body":"This logs it."}]}`
	otherSay = `{"opening":"Hi.","stance":"changes","aside":false,"comments":[{"path":"a.ts","line":2,"inline":true,"body":"This logs it."}]}`
)

// A whole review: what it found, and its text or `null`.
func wholeOf(sha string, round int, verdict, findings, text string) string {
	return fmt.Sprintf(`{"sha":%q,"round":%d,"verdict":%q,"signals":%s,"result":{"mode":"full","findings":[%s],"criteria":%s,"review":%s}}`,
		sha, round, verdict, asksIt, findings, oneMet, text)
}

type showed struct {
	name string
	set  func(s *pulled)
	want string // the fields of its JSON that it is about
}

// Each field that is said has to be so in the JSON of what is shown.
func shows(t *testing.T, name string, shown any, want string) {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal([]byte(want), &fields); err != nil {
		t.Fatalf("%s: %v in %s", name, err, want)
	}
	got, _ := plain(t, shown).(map[string]any)
	for key, value := range fields {
		if is, there := got[key]; !there {
			t.Errorf("%s: there is no %s", name, key)
		} else if diff := differencesWithValues(key, is, value); len(diff) > 0 {
			t.Errorf("%s: %s", name, strings.Join(diff, "\n"))
		}
	}
}

func checkShown(t *testing.T, rows []showed) {
	t.Helper()
	for _, c := range rows {
		s := pulledOf(9)
		c.set(s)
		b := Board(Understand(first(inOne(s)), journal.Understand(s.events)))
		if len(b.Reviews) != 1 {
			t.Errorf("%s: got %d reviews", c.name, len(b.Reviews))
			continue
		}
		shows(t, c.name, b.Reviews[0], c.want)
	}
}

func first(r Reads, _ []journal.Event) Reads { return r }

func TestShownReview(t *testing.T) {
	t.Parallel()
	asked := func(s *pulled) {
		s.eves()
		s.labels(queue)
		s.labelled("dana", 9)
		s.log(10, journal.ReviewRequested, "c2")
	}
	// One of eve that the owner asked for, with its draft.
	drafted := func(s *pulled) {
		s.onBoard()
		s.log(20, journal.Reviewing, reviewing2)
		s.log(30, journal.Reviewed, wholeOf("c2", 1, "needs-you", aProblem, oneSay))
	}
	// The text of that review, or of the one of another commit.
	text := func(sha string, round int) string {
		return `{"opening":"One thing.","text":"One thing.\n\n- ` + "`a.ts:2`" + `: This logs it.",
			"mark":"` + markOf(t, wholeOf(sha, round, "needs-you", aProblem, oneSay)) + `",
			"comments":[{"path":"a.ts","line":2,"inline":true,"body":"This logs it."}]}`
	}
	// One of the owner, reviewed twice.
	twice := func(s *pulled) {
		s.mine()
		s.labels(needsYou)
		s.log(10, journal.ReviewRequested, "c1", journal.Reviewed, wholeOf("c1", 1, "needs-you", aProblem, oneSay), journal.ReviewPosted, "c1")
		s.log(20, journal.Reviewed, wholeOf("c2", 2, "needs-you", aProblem, oneSay), journal.ReviewPosted, "c2")
	}
	read := func(steps ...claude.Step) func(s *pulled) {
		return func(s *pulled) {
			s.mine()
			s.launched()
			s.busy()
			s.Activities = map[string]claude.Activity{"widgets!9": {StartedAt: minute(20), Total: 4, Steps: steps}}
		}
	}
	reads := []claude.Step{
		{At: minute(21), Until: minute(22), Kind: "read", Text: "a.go"}, {At: minute(22), Kind: "read", Text: "a.go"},
		{At: minute(23), Kind: "read", Text: "/h/input/diff.patch"}, {At: minute(24), Kind: "run", Text: "b.go"},
	}
	approved := func(decision string, all ...github.Approval) func(s *pulled) {
		return func(s *pulled) {
			s.mine()
			s.reviewed("automerge")
			s.reads(func(read *PullReads) { read.Answered = &github.Answered{Decision: decision, Approved: all} })
		}
	}
	by := func(who, sha string, at int) github.Approval {
		return github.Approval{By: who, SHA: sha, At: minute(at).Format(inGitHub)}
	}
	asks := func(at int) func(s *pulled) {
		return func(s *pulled) {
			approved("REVIEW_REQUIRED")(s)
			s.reads(func(read *PullReads) {
				read.Answered.Asked, read.Answered.AskedAt = []string{"mara"}, minute(at).Format(inGitHub)
			})
		}
	}
	sending := func(tries int) []any {
		one := strings.Replace(wholeOf("c2", 1, "needs-you", aProblem, oneSay), `"mode"`,
			`"threads":[`+inJSON(t, noted("T1", "fixed", nil))+`,`+inJSON(t, noted("T2", "fixed", nil))+`],"mode"`, 1)
		return []any{journal.Reviewed, one, journal.ReviewStarted,
			`{"repo":"dana/widgets","sha":"c2","since":"2026-12-19T10:40:00.000Z","close":["T2"],"reopen":["T1"]}`,
			journal.ReviewPosted, "c2",
			journal.ReviewThreads, fmt.Sprintf(`{"sha":"c2","left":["T1","T2"],"tries":%d}`, tries)}
	}
	spoken := func(s *pulled, at int) {
		s.reads(func(read *PullReads) {
			read.Talk = &github.Talk{News: []github.News{{At: minute(at).Format(inGitHub), What: github.Answer},
				{At: minute(59).Format(inGitHub), What: github.Commits}}}
		})
	}

	checkShown(t, []showed{
		{"in the line", func(s *pulled) { asked(s); s.Title = "Fix it" }, `{"stage":"queued","key":"widgets!9","repo":"dana/widgets","number":9,"title":"Fix it",
			"url":"https://github.com/dana/widgets/pull/9","author":"eve","round":1,"maxRounds":3,"sha":"c2","issueKey":null,"base":"main","trustedBase":"main",
			"reviewedSha":null,"reviewedAt":null,"outdated":false,"draft":null,"posted":false,"refusedBy":null,"sessionId":null,"activity":null,"diffRead":null,
			"propose":"COMMENT","chat":null,"board":false,"moves":[],"signals":[],"earlier":[],"sent":[],"judged":[],"code":[]}`},
		{"there is a commit after its last review", func(s *pulled) {
			asked(s)
			s.log(20, journal.Reviewed, wholeOf("c1", 1, "needs-you", aProblem, oneSay))
		},
			`{"stage":"queued","outdated":true,"reviewedSha":"c1","reviewedAt":"2026-12-19T10:20:00.000Z","sha":"c2","draft":` + text("c1", 1) + `}`},

		// Its reviewer is at it.
		{"what it does and what it has read", func(s *pulled) {
			read(reads...)(s)
			s.reads(func(read *PullReads) { read.Copies = &work.ReviewSpace{Changed: []string{"a.go", "b.go", "c.go"}} })
		}, `{"stage":"reviewing","sessionId":"r","diffRead":{"read":1,"total":3},"activity":{"startedAt":1797675600000,"total":4,"steps":[
			{"at":"2026-12-19T10:21:00.000Z","until":"2026-12-19T10:22:00.000Z","kind":"read","text":"a.go"},
			{"at":"2026-12-19T10:22:00.000Z","until":null,"kind":"read","text":"a.go"},
			{"at":"2026-12-19T10:23:00.000Z","until":null,"kind":"read","text":"/h/input/diff.patch"},
			{"at":"2026-12-19T10:24:00.000Z","until":null,"kind":"run","text":"b.go"}]},
			"chat":{"open":true,"begins":false,"inside":false,"busy":true,"who":"reviewer","since":"2026-12-19T10:20:00.000Z","exchanges":[]}}`},
		{"nobody knows which files it changes", read(reads...), `{"diffRead":null,"sessionId":"r"}`},
		{"nobody knows what it does", func(s *pulled) {
			read()(s)
			s.Activities = nil
			s.reads(func(read *PullReads) { read.Copies = &work.ReviewSpace{Changed: []string{"a.go"}} })
		}, `{"diffRead":null,"activity":null,"sessionId":"r"}`},
		{"its session is over", func(s *pulled) { read(reads...)(s); s.Sessions = nil; s.ended() },
			`{"stage":"reviewing","sessionId":null,"activity":null,
			"chat":{"open":true,"begins":false,"inside":false,"busy":false,"who":"reviewer","since":null,"exchanges":[]}}`},
		{"a session that was stopped says that it is busy", func(s *pulled) { read(reads...)(s); s.Sessions = nil; s.session("stopped", "busy") },
			`{"chat":{"open":true,"begins":false,"inside":false,"busy":false,"who":"reviewer","since":null,"exchanges":[]}}`},

		// It went back.
		{"with the agent", func(s *pulled) {
			s.log(10, journal.Reviewed, wholeOf("c2", 1, "back", aProblem, oneSay), journal.ReviewPosted, "c2")
			s.log(20, journal.ReviewBack, `{"sha":"c2","why":"review","reply":"`+strings.Repeat("r", 5000)+`"}`)
			s.labels()
			s.issue(github.LabelReady)
		}, `{"stage":"back","round":2,"issueKey":"widgets#7","posted":true,"findings":[` + aProblem + `],"events":[
			{"at":"2026-12-19T10:10:00.000Z","key":"widgets!9","attempt":1,"what":"reviewed","detail":"{\"sha\":\"c2\",\"round\":1,\"verdict\":\"back\"}"},
			{"at":"2026-12-19T10:11:00.000Z","key":"widgets!9","attempt":1,"what":"review-posted","detail":"c2"},
			{"at":"2026-12-19T10:20:00.000Z","key":"widgets!9","attempt":1,"what":"review-back","detail":"{\"sha\":\"c2\",\"why\":\"review\"}"}]}`},

		// What it found.
		{"one of the owner", twice, `{"stage":"needs-you","posted":true,"reviewedSha":"c2","outdated":false,"round":2,"signals":` + asksIt + `,
			"findings":[` + aProblem + `],"criteria":` + oneMet + `,"sessionId":null,"draft":` + text("c2", 2) + `,"marked":false,"kept":false,"discard":false,
			"earlier":[{"round":1,"sha":"c1","findings":[` + aProblem + `]}],
			"judged":[{"at":"2026-12-19T10:11:00.000Z","sha":"c1","signals":` + asksIt + `,"findings":[` + aProblem + `]},
			{"at":"2026-12-19T10:20:00.000Z","sha":"c2","signals":` + asksIt + `,"findings":[` + aProblem + `]}],"code":[null]}`},
		{"the lines of the diff over each comment, where it has them", func(s *pulled) {
			twice(s)
			say := `{"opening":"Hi.","comments":[{"path":"a.ts","line":2,"body":"a"},{"path":"a.ts","line":9,"body":"b"},{"path":null,"line":null,"body":"c"}]}`
			whole := wholeOf("c2", 2, "needs-you", aProblem, say)
			s.log(30, journal.Reviewed, strings.TrimSuffix(whole, "}")+`,"code":[[{"n":2,"sign":"+","text":"log(token)"}],null]}`)
		}, `{"code":[[{"n":2,"sign":"+","text":"log(token)"}],null,null]}`},
		{"a review that was worked out again takes the place of the one before", func(s *pulled) {
			twice(s)
			s.log(30, journal.Reviewed, wholeOf("c2", 2, "needs-you", aSmall, oneSay))
		}, `{"earlier":[{"round":1,"sha":"c1","findings":[` + aProblem + `]}]}`},
		{"it could not be done", func(s *pulled) {
			s.mine()
			s.labels(needsYou)
			s.log(10, journal.ReviewRequested, "c2", journal.Reviewed, `{"sha":"c2","round":1,"verdict":"needs-you","signals":[],"result":null,"why":"It ended."}`)
		}, `{"stage":"needs-you","why":"It ended.","findings":[],"criteria":[],"draft":null,"unposted":null}`},
		{"it left no text", func(s *pulled) {
			s.mine()
			s.labels(needsYou)
			s.log(10, journal.ReviewRequested, "c2")
			s.log(20, journal.Reviewed, strings.Replace(wholeOf("c2", 1, "needs-you", aProblem, "null"), `"mode"`, `"unposted":"It is not JSON","mode"`, 1))
			s.log(30, journal.ReviewPosted, "c2")
		}, `{"draft":null,"unposted":"It is not JSON","findings":[` + aProblem + `],"sent":[],"events":[
			{"at":"2026-12-19T10:10:00.000Z","key":"widgets!9","attempt":1,"what":"review-requested","detail":"c2"},
			{"at":"2026-12-19T10:20:00.000Z","key":"widgets!9","attempt":1,"what":"reviewed",
			"detail":"{\"sha\":\"c2\",\"round\":1,\"verdict\":\"needs-you\",\"unposted\":\"It is not JSON\"}"}]}`},

		// One of somebody else, that only the board has.
		{"its draft", func(s *pulled) { drafted(s); s.ended() },
			`{"stage":"draft","posted":false,"sessionId":"r","refusedBy":null,"propose":"REQUEST_CHANGES","leftOut":[],"board":true,"discard":true,"editing":null,
			"draft":` + text("c2", 1) + `}`},
		{"its draft, of one that the owner opened: GitHub only takes a comment", func(s *pulled) { drafted(s); s.Author = "Dana" }, `{"stage":"draft","propose":"COMMENT","board":true}`},
		{"it was posted", func(s *pulled) { drafted(s); s.ended(); s.log(40, journal.ReviewPosted, "c2") },
			`{"stage":"draft","posted":true,"marked":false,"sessionId":null,"chat":null}`},
		{"the owner says that he posted it", func(s *pulled) { drafted(s); s.log(40, journal.ReviewMarked, "c2") }, `{"posted":true,"marked":true}`},
		{"he said it of a commit of before, and this one went out by itself", func(s *pulled) {
			drafted(s)
			s.log(35, journal.ReviewMarked, "c1", journal.ReviewPosted, "c2")
		}, `{"posted":true,"marked":false}`},
		{"it is asked for again, and that one could not be done", func(s *pulled) {
			drafted(s)
			s.log(40, journal.ReviewAsked, fromBoard, journal.Reviewing, reviewing2,
				journal.Reviewed, `{"sha":"c2","round":1,"verdict":"needs-you","result":null,"why":"r"}`)
		}, `{"stage":"draft","draft":null,"kept":true,"discard":true}`},
		{"it is asked for again, and there is another", func(s *pulled) {
			drafted(s)
			s.log(40, journal.ReviewAsked, fromBoard, journal.Reviewing, reviewing2, journal.Reviewed, wholeOf("c2", 1, "needs-you", aSmall, oneSay))
		}, `{"stage":"draft","kept":false,"discard":true}`},
		{"he asked for it again, and thought better of it", func(s *pulled) {
			drafted(s)
			s.log(40, journal.ReviewAsked, fromBoard, journal.Reviewing, reviewing2, journal.ReviewRemoved, fromBoard)
		}, `{"stage":"draft","kept":false,"discard":true}`},
		{"what is not brought up", func(s *pulled) {
			drafted(s)
			s.log(40, journal.Reviewed, wholeOf("c2", 1, "needs-you", aProblem+","+aSmall, oneSay))
		}, `{"findings":[` + aProblem + `,` + aSmall + `],"leftOut":[` + aSmall + `]}`},
		{"what is not brought up in one of the owner is not told apart", func(s *pulled) {
			twice(s)
			s.log(40, journal.Reviewed, wholeOf("c2", 2, "needs-you", aProblem+","+aSmall, oneSay))
		},
			`{"leftOut":[]}`},
		{"the verdict of one of an agent is not thrown away", func(s *pulled) { s.decided("automerge") }, `{"discard":false}`},
		{"with agent:review there is nothing to throw away", func(s *pulled) { drafted(s); s.labels(queue); s.labelled("dana", 9) },
			`{"stage":"draft","discard":false}`},
		{"with the owner inside its session there is nothing to throw away", func(s *pulled) { drafted(s); s.ended().Attached = true },
			`{"discard":false,"editing":"inside"}`},
		{"it is being written again", func(s *pulled) { drafted(s); s.idle(); s.left(50) }, `{"editing":"writing"}`},
		{"what was written again is no good", func(s *pulled) { drafted(s); s.log(40, journal.ReviewInvalid, "r") }, `{"editing":"failed"}`},
		{"what was written before was no good, and this is", func(s *pulled) {
			drafted(s)
			s.log(25, journal.ReviewInvalid, "r")
		}, `{"editing":null}`},

		// There can be another one of the same commit.
		{"its author answered after it began", func(s *pulled) { drafted(s); spoken(s, 21) }, `{"again":{"by":"eve","stale":false}}`},
		{"its author answered before it began", func(s *pulled) { drafted(s); spoken(s, 19) }, `{"again":null}`},
		{"it did not go out because of what was said", func(s *pulled) {
			drafted(s)
			spoken(s, 21)
			s.reads(func(read *PullReads) { read.Stale = &Stale{By: "mia", At: minute(40)} })
		}, `{"again":{"by":"mia","stale":true}}`},
		{"it did not go out because of what was said, and later it did", func(s *pulled) {
			drafted(s)
			s.reads(func(read *PullReads) { read.Stale = &Stale{By: "mia", At: minute(40)} })
			s.log(50, journal.ReviewPosted, "c2")
		}, `{"again":null}`},

		// The ones that are not reviewed.
		{"it does not go into main", func(s *pulled) { asked(s); s.Base = "dev" }, `{"stage":"off-base","base":"dev","refusedBy":null}`},
		{"another put its label", func(s *pulled) { asked(s); s.labelled("mia", 9) }, `{"stage":"refused","refusedBy":"mia"}`},
		{"the owner put it, and GitHub writes him in another way", func(s *pulled) { asked(s); s.labelled("Dana", 9) }, `{"refusedBy":null}`},

		// Asked from the board.
		{"it has a new commit", func(s *pulled) { drafted(s); s.SHA = "c3" }, `{"stage":"changed","outdated":true}`},
		{"it goes into another branch than the one that is trusted", func(s *pulled) { s.onBoard(); s.Config.Repos[0].Base = "master" },
			`{"stage":"off-base","base":"main","trustedBase":"master"}`},

		// What went out, with the text that it had then.
		{"what was sent", func(s *pulled) {
			drafted(s)
			s.log(40, journal.ReviewPosted, "c2 APPROVE")
			s.log(50, journal.Reviewed, `{"sha":"c2","round":1,"verdict":"needs-you","result":{"mode":"full","review":{"opening":"Another"}}}`)
		}, `{"sent":[{"at":"2026-12-19T10:40:00.000Z","sha":"c2","code":[null],"draft":` + text("c2", 1) + `}]}`},

		{"what is only for the engine is not in its history", func(s *pulled) {
			s.onBoard()
			s.log(20, journal.ReviewStarted, "{}", journal.ReviewUnsent, "c2", journal.ReviewThreads, "{}", journal.Reviewing, "x")
		}, `{"events":[{"at":"2026-12-19T10:10:00.000Z","key":"widgets!9","attempt":1,"what":"review-asked","detail":"{\"repo\":\"dana/widgets\",\"sha\":\"c2\"}"},
			{"at":"2026-12-19T10:23:00.000Z","key":"widgets!9","attempt":1,"what":"reviewing","detail":"x"}]}`},

		// What others did in one of the owner.
		{"it is approved", approved("APPROVED", by("eve", "c2", 45), by("mia", "c2", 40), by("leo", "c1", 50)),
			`{"approval":{"by":["eve","mia"],"at":"2026-12-19T10:45:00Z"},"awaits":null}`},
		{"it is approved, and GitHub asks for nothing", approved("", by("mia", "c2", 40)), `{"approval":{"by":["mia"],"at":"2026-12-19T10:40:00Z"}}`},
		{"only a commit of before is approved", approved("APPROVED", by("mia", "c1", 40)), `{"approval":null}`},
		{"it is approved and its CI is red", func(s *pulled) { approved("APPROVED", by("mia", "c2", 40))(s); s.CI = github.CIFailing }, `{"approval":null}`},
		{"it is approved and its CI runs", func(s *pulled) { approved("APPROVED", by("mia", "c2", 40))(s); s.CI = github.CIPending }, `{"approval":null}`},
		{"somebody asked for changes, and GitHub asks for nothing", func(s *pulled) {
			approved("", by("mia", "c2", 40))(s)
			s.reads(func(read *PullReads) { read.Answered.Refused = true })
		}, `{"approval":null}`},
		{"it needs more approvals", func(s *pulled) {
			approved("REVIEW_REQUIRED", by("mia", "c2", 40), by("eve", "c1", 30))(s)
			s.log(30, journal.Theirs, `{"at":"2026-12-19T10:30:00Z","what":"approved","id":"m1","by":"eve"}`)
			s.log(40, journal.Theirs, `{"at":"2026-12-19T10:40:00Z","what":"approved","id":"m2","by":"mia"}`)
			s.log(41, journal.Theirs, `{"at":"2026-12-19T10:20:00Z","what":"approved","id":"m3","by":"eve"}`)
			s.reads(func(read *PullReads) {
				read.Answered.Spoke = minute(35).Format(inGitHub)
				read.Answered.Did = []github.Did{
					{At: minute(34).Format(inGitHub), What: github.Changes, By: "eve"}, {At: minute(38).Format(inGitHub), What: github.Commented, By: "leo"},
					{At: minute(37).Format(inGitHub), What: github.Changes, By: "eve"}, {At: minute(39).Format(inGitHub), What: github.Approved, By: "mia"},
				}
			})
		}, `{"approval":null,"awaits":{"by":["mia"],"before":["eve"],"news":{"at":"2026-12-19T10:38:00Z","by":"leo","what":"commented"}}}`},
		{"nobody said anything since the owner did", func(s *pulled) {
			approved("CHANGES_REQUESTED")(s)
			s.reads(func(read *PullReads) {
				read.Answered.Spoke = minute(35).Format(inGitHub)
				read.Answered.Did = []github.Did{{At: minute(35).Format(inGitHub), What: github.Changes, By: "eve"}}
			})
		}, `{"awaits":{"by":[],"before":[],"news":null}}`},
		{"somebody is asked for a review", func(s *pulled) {
			approved("REVIEW_REQUIRED")(s)
			s.reads(func(read *PullReads) { read.Answered.Asked = []string{"mara"} })
		}, `{"awaits":{"by":[],"before":[],"news":null,"asked":["mara"]}}`},
		{"the owner asked for it after its review", asks(50), `{"awaits":{"by":[],"before":[],"news":null,"asked":["mara"],"decided":true}}`},
		{"it was asked for before its review", asks(10), `{"awaits":{"by":[],"before":[],"news":null,"asked":["mara"]}}`},
		{"the owner asked for it, and its CI is red", func(s *pulled) { asks(50)(s); s.CI = github.CIFailing }, `{"awaits":{"by":[],"before":[],"news":null,"asked":["mara"]}}`},
		{"it is of another, and the owner has nothing to merge", func(s *pulled) {
			drafted(s)
			s.reads(func(read *PullReads) {
				read.Answered = &github.Answered{Decision: "APPROVED", Approved: []github.Approval{by("mia", "c2", 40)}}
			})
		}, `{"approval":null,"awaits":null}`},

		{"threads that could not be closed", func(s *pulled) {
			drafted(s)
			s.log(40, sending(3)...)
		}, `{"unclosed":[{"url":"https://T1","path":"src/a.ts","line":42,"reopen":true},{"url":"https://T2","path":"src/a.ts","line":42,"reopen":false}]}`},
		{"threads of a review that did not go out", func(s *pulled) {
			drafted(s)
			s.log(40, sending(3)...)
			s.events = slices.DeleteFunc(s.events, func(e journal.Event) bool { return e.What == journal.ReviewPosted })
		}, `{"unclosed":[]}`},
		{"threads that are still being closed", func(s *pulled) {
			drafted(s)
			s.log(40, sending(2)...)
		}, `{"unclosed":[]}`},
	})
}

// The hidden line that a review carries, as DraftOf writes it: it has its own tests.
func markOf(t *testing.T, reviewed string) string {
	t.Helper()
	s := pulledOf(9)
	s.onBoard()
	s.log(30, journal.Reviewed, reviewed)
	return DraftOf(journal.Understand(s.events).Of("widgets!9").Review.Records[0]).Mark
}

func TestShownIssue(t *testing.T) {
	t.Parallel()
	mergedAt := func(s *scene, at time.Time) *github.Pull {
		p := s.pull(31, github.StateMerged, 9)
		p.MergedAt, p.Title = at.Format(inGitHub), "fix(cart): keep the coupon"
		return p
	}
	merged := func(n int, url, at string) string {
		return fmt.Sprintf(`{"label":"merged","pull":{"repo":"","number":%d,"url":%q,"state":"MERGED","mergedAt":%s,"ci":"","failedChecks":[],
			"title":"fix(cart): keep the coupon","body":""}}`, n, url, at)
	}
	only := func(s *scene) { s.on, s.at = nil, nil } // nothing but its pull request is left
	asked := func(s *scene) {
		s.labels(github.LabelNeedsYou)
		s.wrote(1, journal.Started, "", journal.Asking, "", journal.NeedsYou, "Which one?")
	}
	files := func(s *scene) {
		asked(s)
		s.events[len(s.events)-1].Detail = protected
		s.left(doneResult, 2)
		s.Issues[s.key()] = IssueReads{Shown: &work.Protected{Approvable: true, Print: "p1"}}
	}
	inside := func(s *scene) {
		asked(s)
		s.session("s1", 1, "idle", "idle").Attached = true
	}
	left := `{"open":true,"begins":false,"inside":false,"busy":false,"who":"agent","since":null,"exchanges":[]}`
	for _, c := range []struct {
		name string
		set  func(s *scene)
		want string // empty: it is not on the board
	}{
		{"at work", func(s *scene) {
			s.wrote(1, journal.Started)
			s.session("s1", 1, "working", "busy")
			s.Clocks[s.key()] = Clock{Ran: time.Minute, At: s.Now}
			s.on.Title, s.on.URL = "Offer", "https://github.com/Dana/widgets/issues/7"
			s.Activities = map[string]claude.Activity{s.key(): {StartedAt: minute(2), Total: 3}}
		}, `{"key":"widgets#7","label":"working","title":"Offer","url":"https://github.com/Dana/widgets/issues/7","attempt":1,"runningMs":60000,"sessionId":"s1",
			"question":null,"note":null,"pull":null,"criteria":[],"shots":null,"folder":true,"askedIn":"issue","inside":null,"approval":null,
			"activity":{"startedAt":1797674520000,"total":3,"steps":[]},
			"chat":{"open":true,"begins":false,"inside":false,"busy":true,"who":"agent","since":"2026-12-19T10:02:00.000Z","exchanges":[]}}`},
		{"a pull request of its branch that no agent made is not its own", func(s *scene) { s.pull(31, github.StateOpen, 9).AgentDesk = false }, `{"pull":null}`},
		{"of two pull requests of its branch, its own is the one of an agent", func(s *scene) {
			p := s.pull(31, github.StateOpen, 9)
			p.Repo, p.URL, p.Title, p.Body, p.CI, p.FailedChecks = "dana/widgets", "u", "Keep it", "Closes #7", github.CIFailing, []string{"lint"}
			s.pull(32, github.StateOpen, 10).AgentDesk = false
		}, `{"pull":{"repo":"dana/widgets","number":31,"url":"u","state":"OPEN","mergedAt":null,"ci":"failing","failedChecks":["lint"],"title":"Keep it",
			"body":"Closes #7"}}`},
		{"its folder is gone", func(s *scene) { s.session("s1", 1, "working", "busy"); s.at.Gone = true }, `{"label":"working","folder":false,"chat":null}`},
		{"nobody knows when its session began", func(s *scene) { s.session("s1", 1, "working", "busy").StartedAt = time.Time{} },
			`{"chat":{"open":true,"begins":false,"inside":false,"busy":true,"who":"agent","since":"1970-01-01T00:00:00.000Z","exchanges":[]}}`},
		{"its session is not on the list", func(s *scene) { s.session("s1", 1, "working", "busy"); s.Unlisted["s1"] = true },
			`{"note":"Its session is not in the list from Claude: waiting a little before giving it up."}`},
		{"what was said stays when there is nobody to write to", func(s *scene) {
			s.labels(toReview)
			s.wrote(1, journal.Started, "", journal.Said, message)
		}, `{"chat":{"open":false,"begins":false,"inside":false,"busy":false,"who":"agent","since":null,"exchanges":[
			{"said":[{"id":"0000000a","at":"2026-12-19T10:02:00.000Z","text":"and the tests?","state":"waits"}],"answer":null}]}}`},
		{"it asks", func(s *scene) {
			asked(s)
			s.left(asksResult, 2)
			s.session("s1", 1, "stopped", "")
			s.Activities = map[string]claude.Activity{s.key(): {Total: 1}}
		}, `{"note":null,"label":"needs-you","sessionId":"s1","question":"Which one?","askedIn":"issue","activity":null,"chat":` + left + `}`},
		{"it asks again, and that is not finished", func(s *scene) {
			s.labels(github.LabelNeedsYou)
			s.wrote(1, journal.Started, "", journal.NeedsYou, "Which one?", journal.Asking, "And now?")
		}, `{"question":"And now?"}`},
		{"it asks, and only its result says what", func(s *scene) { s.labels(github.LabelNeedsYou); s.wrote(1, journal.Started); s.left(asksResult, 2) },
			`{"question":"Which one?"}`},
		{"it asks, and nobody knows what", func(s *scene) { s.labels(github.LabelNeedsYou); s.wrote(1, journal.Started) }, `{"question":null}`},
		{"it asks, and its session is still there", func(s *scene) {
			asked(s)
			s.session("s1", 1, "idle", "idle")
			s.Activities = map[string]claude.Activity{s.key(): {Total: 1}}
		}, `{"sessionId":"s1","activity":null}`},
		{"it asks, and there is no folder to go back to", func(s *scene) { asked(s); s.at.Gone = true; s.session("s1", 1, "stopped", "") },
			`{"sessionId":null,"folder":false,"question":"Which one?","chat":null}`},
		{"it asks in its pull request", func(s *scene) {
			s.labels(github.LabelNeedsYou)
			s.pull(31, github.StateOpen, 9)
			s.wrote(1, journal.Started, "", journal.Published, "https://github.com/dana/widgets/pull/31", journal.Commanded, "pull IC_1\n/agent go on",
				journal.Retried, "", journal.NeedsYou, "Which one?")
		}, `{"askedIn":"pull"}`},
		{"it asks in the issue, with its pull request closed", func(s *scene) {
			s.labels(github.LabelNeedsYou)
			s.pull(31, github.StateClosed, 9)
			s.wrote(1, journal.Started, "", journal.NeedsYou, "Which one?")
		}, `{"askedIn":"issue"}`},
		{"it asks in its pull request, and nobody asked for it there", func(s *scene) {
			s.labels(github.LabelNeedsYou)
			s.pull(31, github.StateOpen, 9)
			s.wrote(1, journal.Started, "", journal.NeedsYou, "Which one?")
		}, `{"askedIn":"pull"}`},
		{"it asks what only he can read", func(s *scene) {
			s.labels(github.LabelNeedsYou)
			s.pull(31, github.StateOpen, 9)
			s.wrote(1, journal.Started, "", journal.Heard, `{"ids":["0000000a"]}`, journal.NeedsYou, "Which one?")
		}, `{"askedIn":"desk"}`},
		{"what it has done", func(s *scene) { s.labels(toReview); s.left(doneResult, 2) }, `{"criteria":[{"text":"It expires","met":true,"evidence":"e"}]}`},
		{"what the owner asked for on GitHub", func(s *scene) {
			s.wrote(1, journal.Commanded, "issue IC_1\n/agent go on", journal.Commanded, "desk 1\n"+strings.Repeat("🎬", 1100), journal.Approved, "p1")
			s.wrote(4, journal.Asking, journal.Commented, journal.Dropped, journal.Resulted, journal.Labelled, journal.Replied, journal.Said, message,
				journal.Heard, `{"ids":["0000000a"]}`)
		}, `{"events":[{"at":"2026-12-19T10:01:00.000Z","key":"widgets#7","attempt":1,"what":"command","detail":"issue\ngo on"},
			{"at":"2026-12-19T10:02:00.000Z","key":"widgets#7","attempt":1,"what":"command","detail":"desk\n` + strings.Repeat("🎬", 1000) + `…"},
			{"at":"2026-12-19T10:03:00.000Z","key":"widgets#7","attempt":1,"what":"approved","detail":""}]}`},
		{"its pictures", func(s *scene) {
			s.Issues[s.key()] = IssueReads{Pictures: &Pictures{At: "a", Pictures: []Picture{{Title: "Cart", Width: 1200, After: "1.png"}}, Stale: true}}
		}, `{"shots":{"at":"a","pictures":[{"title":"Cart","width":1200,"after":"1.png","before":null,"beforeFailed":null}],
			"answers":[],"noBefore":null,"stale":true}}`},

		// The protected files.
		{"the protected files wait for the owner", files, `{"approval":"needed"}`},
		{"he approved the protected files", func(s *scene) { files(s); s.wrote(10, journal.Approved, "p1") }, `{"approval":"given"}`},
		{"he approved the same files before it asked", func(s *scene) {
			files(s)
			for i := range s.events {
				s.events[i].At = minute(3 + i).Format(inJournal)
			}
			s.events = append(eventsOf(s.key(), 2, journal.Approved, "p1"), s.events...)
		}, `{"approval":"needed"}`},
		{"he approved the protected files, with something undone", func(s *scene) {
			files(s)
			s.left(strings.Replace(doneResult, `"met":true`, `"met":false`, 1), 2)
			s.wrote(10, journal.Approved, "p1")
		}, `{"approval":"needed"}`},
		{"the protected files changed after he approved them", func(s *scene) {
			files(s)
			s.wrote(10, journal.Approved, "p1")
			s.Issues[s.key()] = IssueReads{Shown: &work.Protected{Approvable: true, Print: "p2"}}
		}, `{"approval":"needed"}`},
		{"the protected files can only be changed by hand", func(s *scene) { files(s); s.Issues[s.key()] = IssueReads{Shown: &work.Protected{Print: "p1"}} },
			`{"approval":null}`},
		{"its worktree was tampered with, and he is inside", func(s *scene) {
			inside(s)
			s.events[len(s.events)-1].Detail = "The agent tampered with the worktree environment: x"
			s.left(doneResult, 9)
			s.Issues[s.key()] = IssueReads{Shown: &work.Protected{Approvable: true, Print: "p1"}}
		}, `{"approval":null,"inside":null}`},
		{"it asked about something else", func(s *scene) {
			asked(s)
			s.left(doneResult, 2)
			s.Issues[s.key()] = IssueReads{Shown: &work.Protected{Approvable: true, Print: "p1"}}
		},
			`{"approval":null}`},

		// The owner is inside its session.
		{"he was there before it asked again, and nobody has seen him now", func(s *scene) {
			inside(s)
			s.wrote(5, journal.Joined, "", journal.Stopped, "desk widgets#7 i1", journal.NeedsYou, "Which one?")
		}, `{"inside":{"since":null,"busy":false,"left":null},"activity":null}`},
		{"he went into its session", func(s *scene) {
			inside(s)
			s.left(asksResult, 2)
			s.wrote(10, journal.Joined)
			s.Activities = map[string]claude.Activity{s.key(): {StartedAt: minute(2), Total: 9, Steps: []claude.Step{
				{At: minute(9), Kind: "read", Text: "a.go"}, {At: minute(10), Kind: "read", Text: "b.go"}}}}
		}, `{"inside":{"since":"2026-12-19T10:10:00.000Z","busy":false,"left":null},"activity":{"startedAt":1797675000000,"total":1,
			"steps":[{"at":"2026-12-19T10:10:00.000Z","until":null,"kind":"read","text":"b.go"}]},
			"note":"You are inside its session. When you leave, I will pick up whatever it left."}`},
		{"it left a result while he is there", func(s *scene) { inside(s); s.wrote(10, journal.Joined); s.left(doneResult, 20) },
			`{"inside":{"since":"2026-12-19T10:10:00.000Z","busy":false,"left":"done"},
			"note":"It has left a result. When you leave its session, I will check it and go on from there."}`},
		{"it left a question while he is there", func(s *scene) {
			inside(s)
			s.wrote(10, journal.Joined)
			s.left(strings.Replace(asksResult, "Which one?", "And now?", 1), 20)
		}, `{"question":"And now?","inside":{"since":"2026-12-19T10:10:00.000Z","busy":false,"left":"needs-you"}}`},
		{"he left it as it was", func(s *scene) { asked(s); s.session("s1", 1, "idle", "idle"); s.wrote(10, journal.Joined) },
			`{"inside":null,"note":"You left its session without a new result, so the question is still open."}`},
		{"he left it with a result, and the engine has not taken it back yet", func(s *scene) {
			asked(s)
			s.session("s1", 1, "idle", "idle")
			s.wrote(10, journal.Joined)
			s.left(doneResult, 20)
		}, `{"inside":null,"note":null}`},
		{"he left it at work", func(s *scene) { asked(s); s.session("s1", 1, "working", "busy"); s.wrote(10, journal.Joined) }, `{"inside":null,"note":null}`},
		{"he is in the session of one that waits", func(s *scene) { s.labels(github.LabelReady); s.session("s1", 1, "idle", "idle").Attached = true },
			`{"note":"You are inside the session of #7: I will go on when you leave.","inside":null}`},
		{"nothing new is begun, and it asks", func(s *scene) { asked(s); pauseOf(s) }, `{"note":null}`},
		{"nothing new is begun", func(s *scene) { s.labels(github.LabelReady); s.at = nil; pauseOf(s) },
			`{"note":"The last two tasks ended without a result. You may have reached your Claude usage limit. I will try again at 11:59."}`},

		// What he writes begins another attempt, unless a reviewer has its pull request.
		{"its pull request is out", func(s *scene) { s.labels(toReview); s.pull(31, github.StateOpen, 9) },
			`{"chat":{"open":true,"begins":true,"inside":false,"busy":false,"who":"agent","since":null,"exchanges":[]}}`},
		{"it is under review", func(s *scene) { s.labels(toReview); queued(s, 31) }, `{"chat":null}`},
		{"one of its pull requests is under review, and another was closed", func(s *scene) {
			s.labels(toReview)
			s.pull(30, github.StateClosed, 8).Labels = []github.PullLabel{needsYou}
			s.events = append(s.events, eventsOf("widgets!30", 8, journal.ReviewRequested, "c1", journal.Reviewed, ofCommit("c1", 1, "needs-you"))...)
			queued(s, 31)
		}, `{"chat":null}`},
		{"the first of its open pull requests is under review", func(s *scene) {
			s.labels(toReview)
			queued(s, 31)
			p := s.pull(32, github.StateOpen, 10)
			p.Labels, p.CI, p.SHA = []github.PullLabel{needsYou}, github.CIPassing, "c1"
			s.events = append(s.events, eventsOf("widgets!32", 11, journal.ReviewRequested, "c1", journal.Reviewed, ofCommit("c1", 1, "needs-you"))...)
		}, `{"chat":null}`},

		// The ones that are over.
		{"it was merged, and he is still in its session", func(s *scene) {
			mergedAt(s, minute(30))
			only(s)
			s.session("s1", 1, "idle", "idle").Attached = true
		}, `{"label":"merged","sessionId":null,"note":"You are inside the session of #7: I will go on when you leave."}`},
		{"it was merged, and it is called as its issue", func(s *scene) { mergedAt(s, minute(30)); only(s); s.Titles = map[string]string{"widgets#7": "Keep it"} },
			`{"key":"widgets#7","label":"merged","title":"Keep it","url":"https://github.com/dana/widgets/issues/7","folder":false}`},
		{"it was merged, and nobody knows its title", func(s *scene) { mergedAt(s, minute(30)); only(s) }, `{"title":"fix(cart): keep the coupon"}`},
		{"it was merged, and its pull request has none either", func(s *scene) { mergedAt(s, minute(30)).Title = ""; only(s) }, `{"title":"agent/7-x"}`},
		{"the pull request that was merged is not of an agent", func(s *scene) { mergedAt(s, minute(30)).AgentDesk = false; only(s) }, ""},
		{"two of its pull requests were merged: the last one is shown", func(s *scene) {
			mergedAt(s, minute(20)).Number = 32
			mergedAt(s, minute(30))
			only(s)
		}, merged(32, "", `"2026-12-19T10:20:00Z"`)},
		{"GitHub and the journal both say that it was merged", func(s *scene) {
			mergedAt(s, minute(30))
			only(s)
			s.wrote(30, journal.Merged, "https://github.com/dana/widgets/pull/9")
		}, merged(31, "", `"2026-12-19T10:30:00Z"`)},
		{"only the journal says when it was merged, and with which pull request", func(s *scene) {
			p := mergedAt(s, minute(30))
			p.MergedAt, p.URL = "", "https://31"
			other := mergedAt(s, minute(20))
			other.Number, other.MergedAt, other.URL = 30, "", "https://30"
			only(s)
			s.wrote(30, journal.Merged, p.URL)
		}, merged(31, "https://31", "null")},
		{"it was merged more than a week ago", func(s *scene) { mergedAt(s, minute(60).Add(-week)); only(s) }, ""},
		{"only the journal knows that it was merged", func(s *scene) { only(s); s.wrote(30, journal.Merged, "https://github.com/dana/widgets/pull/9") },
			`{"label":"merged","title":"widgets#7","pull":null,"attempt":1}`},
		{"it was merged, and there is work that was not", func(s *scene) { mergedAt(s, minute(30)); s.on = nil; s.at.Dir = "/w/7" },
			`{"label":"abandoned","folder":true,
			"question":"The PR was merged, but /w/7 still has unpublished work. Check it and delete the folder if you do not need it."}`},
		{"it was merged, and its folder is gone with commits in its branch", func(s *scene) { mergedAt(s, minute(30)); s.on = nil; s.at.Gone = true },
			`{"label":"abandoned","folder":false,"question":"The PR was merged, but branch agent/7-x of /r/widgets still has unpublished commits."}`},
		{"it was merged, and nobody can tell what is in its folder", func(s *scene) { mergedAt(s, minute(30)); s.on = nil; s.at.Stuck = "Look at /w/7" },
			`{"label":"abandoned","question":"Look at /w/7"}`},
	} {
		s := newScene()
		c.set(s)
		b := Board(s.view())
		if c.want == "" || len(b.Tasks) != 1 {
			if (c.want == "") != (len(b.Tasks) == 0) || len(b.Tasks) > 1 {
				t.Errorf("%s: got %d tasks", c.name, len(b.Tasks))
			}
			continue
		}
		shows(t, c.name, b.Tasks[0], c.want)
	}
}

// Where the approval of its files stands, for one that asked about them and had it given.
func TestApproval(t *testing.T) {
	t.Parallel()
	about := func(x *Issue) { x.Log.Work.Reason = journal.ReasonClass{} } // it asked about something else
	inside := func(x *Issue) { about(x); x.Session, x.NewResult = &claude.Session{Attached: true}, true }
	undone := func(x *Issue, approved string) {
		x.Outcome.Criteria[0].Met = false
		x.Approved = "p1." + work.UnmetPrint([]string{approved})
	}
	for _, c := range []struct {
		name string
		set  func(x *Issue)
		want Approval
	}{
		{"he approved them", func(*Issue) {}, ApprovalGiven},
		{"it was merged", func(x *Issue) { x.Stage = StageMerged }, ""},
		{"what it left is a question", func(x *Issue) { x.Outcome.Question = "Which one?" }, ""},
		{"an approval of no files, and nobody knows how they are", func(x *Issue) { x.Approved, x.Shown.Print = ".", "" }, ""},
		{"it asked about something else, and he is inside with a new result", func(x *Issue) { inside(x); x.Approved = "" }, ApprovalNeeded},
		{"and with no new one", func(x *Issue) { inside(x); x.NewResult = false }, ""},
		{"and he approved the same files before", func(x *Issue) { inside(x); x.Log.Work.ApprovedSince = false }, ApprovalGiven},
		{"he approved them with what is undone", func(x *Issue) { undone(x, "It expires") }, ApprovalGiven},
		{"or with something else undone", func(x *Issue) { undone(x, "In the CI") }, ApprovalNeeded},
	} {
		s := newScene()
		s.labels(github.LabelNeedsYou)
		s.wrote(1, journal.Started, "", journal.NeedsYou, protected, journal.Approved, "p1")
		s.left(doneResult, 1)
		s.Issues[s.key()] = IssueReads{Shown: &work.Protected{Approvable: true, Print: "p1"}}
		x := s.view().Issues[0]
		c.set(x)
		if got := x.Approval(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// The owner is inside the session of widgets#6, which asked him something and goes before widgets#7.
func TestInsideTheSessionOfAnother(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		set  func(s *scene)
		want string
	}{
		{"one that waits says which session it waits for", func(s *scene) { s.labels(github.LabelReady) },
			`{"note":"You are inside the session of #6: I will go on when you leave."}`},
		{"one at work does not wait for it", func(s *scene) { s.session("s7", 1, "working", "busy") }, `{"note":null}`},
		{"one whose session he is inside too says its own", func(s *scene) {
			s.labels(github.LabelReady)
			s.session("s7", 1, "idle", "idle").Attached = true
		}, `{"note":"You are inside the session of #7: I will go on when you leave."}`},
		{"one that asks does not wait for it", func(s *scene) { s.labels(github.LabelNeedsYou); s.wrote(1, journal.NeedsYou, "Which one?") }, `{"note":null}`},
	} {
		s, host := newScene(), sceneOf(6)
		host.labels(github.LabelNeedsYou)
		host.wrote(1, journal.Started, "", journal.Asking, "", journal.NeedsYou, "Blue?")
		host.session("s6", 1, "idle", "idle").Attached = true
		c.set(s)
		s.view()
		s.Lists[aRepo] = github.Snapshot{Issues: []github.Issue{*host.on, *s.on}}
		s.Worktrees[aRepo] = []work.Workspace{*host.at, *s.at}
		s.Sessions = append(s.Sessions, host.Sessions...)
		tasks := Board(Understand(s.Reads, journal.Understand(append(s.events, host.events...)))).Tasks
		if len(tasks) != 2 {
			t.Fatalf("%s: got %d tasks", c.name, len(tasks))
		}
		shows(t, c.name, tasks[slices.IndexFunc(tasks, func(t ShownIssue) bool { return t.Key == s.key() })], c.want)
	}
}

// Its pull request waits for a reviewer.
func queued(s *scene, n int) {
	s.rounds = 3
	p := s.pull(n, github.StateOpen, 9)
	p.Labels, p.CI, p.SHA = []github.PullLabel{queue}, github.CIPassing, "c1"
	s.Pulls = map[string]PullReads{config.PullKey("dana/widgets", n): {Labelled: &github.Labelled{By: "dana", At: minute(9).Format(inGitHub)}}}
}

// Two tasks in a row that left nothing: until minute 119 nothing new is started.
func pauseOf(s *scene) {
	s.paused = true
	s.events = append(s.events, eventsOf("widgets#90", 58, journal.NoResult)...)
	s.events = append(s.events, eventsOf("widgets#91", 59, journal.NoResult)...)
}
