package desk

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// Board says what the owner sees. It reads the journal that the loop writes to, so only the goroutine of the loop may call it; what it gives can go to
// any other, as nothing in it changes later.
func Board(v View) State {
	var lost []string
	loses := func(why any) { lost = append(lost, fmt.Sprintf("Could not show a part of the board: %v", why)) }
	s := State{
		UpdatedAt: Updated{GitHub: isoOrNull(v.reads.Read.GitHub), Sessions: isoOrNull(v.reads.Read.Sessions)},
		Owner:     v.reads.Config.Owner, Tasks: v.tasks(loses), Open: v.open(), Others: v.others(), Agreement: v.log.Agreement(v.reads.Now),
		Learned: v.reads.Learned, Merges: v.reads.Merges, Sessions: v.reads.Config.Sessions, Paused: v.Paused && v.reads.Merges,
	}
	for _, repo := range v.reads.Config.Repos {
		s.Repos = append(s.Repos, repo.Name)
	}
	s.Requested, s.Hidden = v.Asked()
	s.Reviews = eachOf(v.Reviews, loses, func(x *Review) *ShownReview {
		if !x.open {
			return nil
		}
		return new(x.shown(v.reads.Pulls[x.Key], x.Log.Moves, v.activity(x.Key)))
	})
	s.Rows = s.rows(v.reads.Now, func(j Row) Row {
		spoke := ""
		if i := s.reviewOf(&j); i >= 0 {
			spoke = journal.LastOf(s.Reviews[i].Events, journal.ReviewPosted, journal.ReviewMarked).At
		}
		return j.Turned(v.reads.Pulls[string(cmp.Or(j.Request, j.Review))].Talk, spoke, &v.log.Of(j.ID).Rest, v.reads.Now)
	})
	s.Closed = eachOf(s.Rows, loses, func(j Row) *ClosedReview {
		if j.Ended == nil || j.Review != "" {
			return nil
		}
		return v.closed(j.ID, s.Agreement.Items[*j.Ended])
	})
	s.Problems = v.problems(lost)
	return s
}

// eachOf shows each one, but for those that are not to be. One that cannot be shown is left out alone, and it is said why: what is in the journal may
// be anything, and a panic would take the engine down, and not only the board.
func eachOf[T, S any](all []T, loses func(why any), show func(T) *S) (out []S) {
	for _, x := range all {
		func() {
			defer func() {
				if why := recover(); why != nil {
					loses(why)
				}
			}()
			if shown := show(x); shown != nil {
				out = append(out, *shown)
			}
		}()
	}
	return out
}

func (v View) activity(key string) *claude.Activity {
	if a, ok := v.reads.Activities[key]; ok {
		return &a
	}
	return nil
}

// What is wrong, each thing once, and that nothing new is started, if it is not.
func (v View) problems(lost []string) []string {
	var all []string
	for _, p := range slices.Concat(v.reads.Problems, lost) {
		if !slices.Contains(all, p) {
			all = append(all, p)
		}
	}
	if v.Paused {
		all = append(all, v.PauseText())
	}
	return all
}

// PauseText is what the owner reads of the pause.
func (v View) PauseText() string {
	if now := v.reads.Now; now.Before(v.log.Limit) {
		at, day := v.log.Limit.In(now.Location()), "15:04"
		if at.Format(time.DateOnly) != now.Format(time.DateOnly) {
			day = "Mon 2 Jan, 15:04"
		}
		return "You have reached your Claude usage limit. Nothing new starts until " + at.Format(day) + "."
	}
	at := v.log.Pause.In(v.reads.Now.Location()).Format("15:04")
	return "The last two tasks ended without a result. You may have reached your Claude usage limit. I will try again at " + at + "."
}

func (v View) open() (out []OpenIssue) {
	for _, repo := range v.reads.Config.Repos {
		for _, o := range v.reads.Lists[repo.Name].Open {
			out = append(out, OpenIssue{o, config.IssueKey(repo.Name, o.Number), OfferOf(o)})
		}
	}
	slices.SortStableFunc(out, func(a, b OpenIssue) int {
		if a.Assigned != b.Assigned {
			return map[bool]int{true: -1, false: 1}[a.Assigned]
		}
		return github.When(a.CreatedAt).Compare(github.When(b.CreatedAt))
	})
	return out
}

// The other sessions are there to warn that other agents run at the same time, so never one that is over. A state that is not known may be one that
// runs.
func (v View) others() (out []Other) {
	for _, c := range v.reads.Sessions {
		if _, ours := claude.ParseName(c.Name); !ours && !slices.Contains([]string{"done", "failed", "stopped"}, c.State) {
			out = append(out, Other{c.Name, c.State})
		}
	}
	return out
}

// ---- the issues ----

// Those that somebody works on, and those that were merged in the last week, which have nothing left but their pull request and the journal.
func (v View) tasks(loses func(why any)) []ShownIssue {
	merged := v.merged()
	inside := v.visited()
	out := eachOf(v.Issues, loses, func(x *Issue) *ShownIssue {
		i := slices.IndexFunc(merged, func(t ShownIssue) bool { return t.Key == x.Key })
		if i >= 0 && x.Worktree == nil && len(x.Labels) == 0 { // only a session is left of it
			merged[i].Note = v.note(x, inside)
			return nil
		}
		if i >= 0 {
			merged = slices.Delete(merged, i, i+1)
		}
		return new(v.shown(x, inside))
	})
	return append(out, merged...)
}

// The first issue that the owner is inside a session of.
func (v View) visited() *Issue {
	if i := slices.IndexFunc(v.Issues, func(x *Issue) bool { return x.Inside }); i >= 0 {
		return v.Issues[i]
	}
	return nil
}

func (v View) merged() (out []ShownIssue) {
	since := v.reads.Now.Add(-week)
	for _, repo := range v.reads.Config.Repos {
		pulls := slices.DeleteFunc(slices.Clone(v.reads.Lists[repo.Name].Pulls), func(p github.Pull) bool { return !p.AgentDesk })
		slices.SortStableFunc(pulls, func(a, b github.Pull) int { return cmp.Compare(a.Number, b.Number) })
		its := map[int]*github.Pull{}
		var order []int
		add := func(n int, pull *github.Pull) {
			if _, again := its[n]; !again {
				order = append(order, n)
			}
			its[n] = pull
		}
		for i, p := range pulls {
			if m := agentBranch.FindStringSubmatch(p.Branch); m != nil && p.State == github.StateMerged && github.When(p.MergedAt).After(since) {
				n, _ := strconv.Atoi(m[1])
				add(n, &pulls[i])
			}
		}
		for _, e := range v.log.MergedSince(since) {
			_, n := partsOf(e.Key)
			if _, known := its[n]; !known && e.Key == config.IssueKey(repo.Name, n) {
				add(n, find(pulls, func(p github.Pull) bool { return p.URL == e.Detail }))
			}
		}
		for _, n := range order {
			out = append(out, v.ended(repo, n, its[n]))
		}
	}
	return out
}

func (v View) ended(repo config.Repo, n int, pull *github.Pull) ShownIssue {
	key := config.IssueKey(repo.Name, n)
	events := v.log.Of(key).Events
	t := ShownIssue{
		Key: key, Label: StageMerged, URL: issueURL(repo, n), Attempt: journal.LastOf(events).Attempt, Pull: shownPull(pull),
		Events: eventsShown(events), AskedIn: "issue",
	}
	if t.Title = cmp.Or(v.reads.Titles[key], key); t.Title == key && pull != nil {
		t.Title = cmp.Or(pull.Title, pull.Branch)
	}
	return t
}

// ---- the pull requests that ended ----

// The last review of one, from the journal alone: it is in no list of GitHub's, and nothing can be done with it any more. nil: it had none, or nobody
// knows which one it was.
func (v View) closed(id string, e journal.Closed) *ClosedReview {
	at := github.When(e.At)
	log := v.log.Until(e.Key, at)
	if len(log.Review.Records) == 0 || e.Repo == nil || e.Number == nil {
		return nil
	}
	last, author := log.Review.Records[len(log.Review.Records)-1], textOf(e.Author)
	x := &Review{
		Key: e.Key, Repo: config.Repo{Name: *e.Repo, MaxRounds: max(last.Round, 3)}, Log: log, Round: last.Round, open: true, Record: &last,
		Own: strings.EqualFold(author, v.reads.Config.Owner), last: journal.Last{What: journal.Reviewed, At: last.At, SHA: last.SHA, Verdict: last.Verdict},
		Pull: &github.Pull{
			Repo: *e.Repo, Number: *e.Number, URL: fmt.Sprintf("https://github.com/%s/pull/%d", *e.Repo, *e.Number), State: github.State(e.State), SHA: last.SHA,
			CI: github.CINone, Author: author, Title: textOf(e.Title),
		},
	}
	x.Stage = x.stage()
	moves := slices.DeleteFunc(slices.Clone(v.log.Of(e.Key).Moves), func(m journal.Move) bool { return github.When(m.At).After(at) })
	shown := x.shown(PullReads{}, moves, nil)
	shown.Editing, shown.Edited = "", nil // nobody changes it any more
	return &ClosedReview{ID: id, Last: shown}
}
