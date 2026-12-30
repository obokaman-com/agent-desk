package engine

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/shots"
	"agent-desk/internal/work"
)

const (
	maxPrepares = 5 // of a round, that fail
	sweepEach   = 24 * time.Hour

	noCopies = "The review's copies could not be read to check its result."
)

// review is the one of a key as it is now. nil: there is none.
func (e *Engine) review(key string) *desk.Review {
	for _, x := range e.view().Reviews {
		if x.Key == key {
			return x
		}
	}
	return nil
}

// know changes what this engine knows by itself of a pull request, for this pass and for the next ones.
func (e *Engine) know(key string, change func(*desk.PullReads)) {
	known, read := e.known[key], e.reads.Pulls[key]
	change(&known)
	change(&read)
	e.known[key] = known
	if e.reads.Pulls != nil {
		e.reads.Pulls[key] = read
	}
}

type fields = map[string]any

// detail is how some fields are written down.
func detail(v any) string {
	raw, _ := json.Marshal(v, jsontext.AllowInvalidUTF8(true), json.Deterministic(true)) // texts, numbers and lists of them can always be written
	return string(raw)
}

func (e *Engine) carryOutReview(a desk.Action) error {
	if a.Do == desk.DoStop {
		return e.stopReviewer(a.Key, a.Session)
	}
	x := e.review(a.Key)
	if x == nil {
		return nil // something that was done before this has changed it
	}
	switch a.Do {
	case desk.DoRequest:
		return e.request(x)
	case desk.DoReset:
		return e.write(x.Key, 0, journal.ReviewReset, x.Pull.SHA)
	case desk.DoDropped:
		return e.write(x.Key, 0, journal.ReviewDropped, x.Pull.SHA)
	case desk.DoLabel:
		return e.relabelPull(x, github.PullLabel(a.Label))
	case desk.DoLaunch:
		return e.launchReviewer(x)
	case desk.DoRetry:
		if err := e.write(x.Key, 0, journal.ReviewInvalid, e.cause(x, a.Why)); err != nil {
			return err
		}
		return e.launchReviewer(e.review(x.Key))
	case desk.DoGiveUp:
		return e.giveUp(x, e.cause(x, a.Why))
	case desk.DoTell:
		return e.tellReviewer(x)
	case desk.DoVerdict:
		return e.verdict(x, a.Reviewed)
	case desk.DoRecheck:
		return e.recheck(x)
	case desk.DoPost:
		return e.post(x)
	case desk.DoBack:
		return e.sendBack(x)
	case desk.DoClosed:
		return e.closed(x)
	}
	return fmt.Errorf("nobody knows how to do this: %s", a.Do)
}

// request asks for a review. With the event first, a fall before the label would look as if the owner had taken it off.
func (e *Engine) request(x *desk.Review) error {
	if err := e.relabelPull(x, github.PullReview); err != nil {
		return err
	}
	return e.write(x.Key, 0, journal.ReviewRequested, x.Pull.SHA)
}

// ---- its session ----

// tried is the reviewer of the round in course, and the commit that it reads.
func tried(x *desk.Review) (try journal.Try, sha string) {
	try = x.Log.Review.Try(x.Pull.SHA)
	return try, cmp.Or(try.SHA, x.Pull.SHA)
}

func (e *Engine) launchReviewer(x *desk.Review) error {
	previous := lastReview(x, false)
	space, err := e.copies(x, previous)
	if err != nil {
		if _, moved := errors.AsType[work.Moved](err); moved || errors.Is(err, errWait) {
			return err
		}
		err = fmt.Errorf("%s: %w", desk.WhyUnprepared, err)
		fails := 1
		for _, o := range x.Log.Review.Round(x.Pull.SHA) {
			if o.What == journal.Failed && strings.HasPrefix(o.Detail, desk.WhyUnprepared) {
				fails++
			}
		}
		if fails < maxPrepares {
			return err
		}
		why := err.Error()
		if err := e.write(x.Key, 0, journal.Failed, why); err != nil {
			return err
		}
		return e.giveUp(x, why)
	}
	temp, err := claude.ReviewTemp(e.Temp, x.Repo.Name, x.Pull.Number)
	if err != nil {
		return err
	}
	b := brief.ReviewerBrief{
		Repo: x.Repo, Pull: *x.Pull, Space: *space, Round: x.Round, MaxRounds: x.Repo.MaxRounds, Previous: previous, Own: x.Own,
		Rejected: rejected(x), Told: x.Log.Talk.Told, Skills: e.skills(x.Repo.Name), Shots: e.shotsOfReview(x), Sees: e.shotsOfReview(x) != "" && e.pictures.Ready(x.Repo), Fresh: e.fresh(x), ResultPath: filepath.Join(temp, config.ReviewFile),
	}
	if x.Pull.AgentDesk {
		if issue := e.issue(x.Issue); issue == nil {
			b.Talk = e.log.Of(x.Issue).Talk.Exchanges
		} else if b.Talk = e.said(issue); issue.On != nil {
			b.Comments = slices.Concat(issue.On.Comments, issue.Feedback)
		}
	}
	b.Guide = e.guides().Review
	mode := "full"
	if space.Incremental {
		mode = "incremental"
	}
	if err := e.do(x.Key, 0, &effect{
		before: note{journal.Reviewing, detail(fields{"sha": space.SHA, "round": x.Round, "mode": mode})},
		do:     func() error { return launched(e.reviewer(x, *space, x.Round, brief.Reviewer(b), b.Skills, "")) },
	}); err != nil || !x.Own {
		return err
	}
	return e.relabelPull(x, github.PullReviewing)
}

// reviewer launches one, or goes on with the conversation of another.
func (e *Engine) reviewer(x *desk.Review, space work.ReviewSpace, round int, brief string, skills []brief.Skill, resume string) error {
	id, err := e.claude.LaunchReview(claude.ReviewLaunch{
		Repo: x.Repo, Pull: x.Pull.Number, Round: round, Space: space, Model: e.config.Model, Brief: brief, Skills: skills, Resume: resume,
	})
	if err == nil {
		e.sessions.launch(id, claude.Name{Repo: config.Short(x.Repo.Name), Number: x.Pull.Number, Round: round, Review: true}, e.Now(), 0)
		e.know(x.Key, func(r *desk.PullReads) { r.Launched = id })
	}
	return err
}

// Why what the last one left was of no use, if it was for what it said: the next one is told.
func rejected(x *desk.Review) string {
	why := journal.LastOf(x.Log.Review.Round(x.Pull.SHA), journal.ReviewInvalid).Detail
	for _, other := range []string{noCopies, desk.WhyEnded, desk.WhyLate, desk.WhyNotStarted, desk.WhyUnreadable} {
		if strings.HasPrefix(why, other) {
			return ""
		}
	}
	return why
}

// lastReview is the one that a new one goes on from: the last that left a result since the owner asked for it from the start. On an own pull request it
// is of an earlier commit; that of another person can be asked for again when they answer. withText: one that has something to post.
func lastReview(x *desk.Review, withText bool) *journal.Record {
	all := x.Log.Review.Records
	for i, r := range slices.Backward(all) {
		if r.Result != nil && r.At.After(x.Log.Review.Reset) && !(x.Own && x.Record != nil && r.SHA == x.Pull.SHA) && !(withText && r.Text() == nil) {
			return &all[i]
		}
	}
	return nil
}

// copies prepares what a reviewer reads. Nothing of the pull request is run to make them: see work.Reviews.
func (e *Engine) copies(x *desk.Review, previous *journal.Record) (*work.ReviewSpace, error) {
	if x.Repo.Clone {
		if _, err := e.clones.Ensure(x.Repo.Name); err != nil {
			return nil, err
		}
		if err := e.trusted(x); err != nil {
			return nil, err
		}
	}
	since, extra := "", work.Extra{}
	if previous != nil {
		since = previous.SHA
	}
	if x.Pull.AgentDesk {
		extra.Issue, extra.Reply = e.issueOf(x)
	}
	if !x.Own && slices.ContainsFunc(x.Log.Review.Records, func(r journal.Record) bool { return r.Result != nil }) {
		said, err := e.gh.Conversation(x.Pull.Repo, x.Pull.Number)
		if err != nil {
			return nil, err // it is not reviewed again without what was answered
		}
		extra.Before = desk.BeforeOf(x.Log.Review, said)
	}
	if x.Own {
		said, err := e.gh.Conversation(x.Pull.Repo, x.Pull.Number)
		if err != nil {
			return nil, err
		}
		extra.Public = brief.OnGitHub(said)
	}
	s, err := e.reviews.Prepare(x.Repo, *x.Pull, since, extra)
	return &s, err
}

// trusted gives errWait if Claude Code does not trust the clone of a review: a session there would not begin, and the trust is for the owner to give.
// Nothing is counted nor written down, and the board tells him.
func (e *Engine) trusted(x *desk.Review) error {
	if !x.Repo.Clone || e.trusts(x.Repo.Path) {
		return nil
	}
	e.know(x.Key, func(r *desk.PullReads) { r.Untrusted = true })
	return errWait
}

func (e *Engine) trusts(path string) bool {
	trusted, _ := claude.Trusts(filepath.Join(e.Home, ".claude.json"), path)
	return trusted
}

// nowTrusted has the reviews go on that waited for the owner to trust their clones.
func (e *Engine) nowTrusted() {
	for key, r := range e.known {
		if t := e.tracked[key]; r.Untrusted && (t.Repo == nil || e.trusts(t.Repo.Path)) {
			e.know(key, func(r *desk.PullReads) { r.Untrusted = false })
			e.soon = true
		}
	}
}

// What the reviewer of an agent's work is given with it: the issue, with what the agent says of each criterion, and what it answers to the last review.
func (e *Engine) issueOf(x *desk.Review) (text, reply *string) {
	issue, o := e.issue(x.Issue), e.outcome(x)
	if issue == nil || issue.On == nil {
		return nil, nil
	}
	on := issue.Given()
	said := "## " + on.Title + "\n\n" + strings.TrimSpace(on.Body)
	if o != nil {
		said += "\n\n## What the implementer said of each criterion\n"
		for _, c := range o.Criteria {
			met := "Not met"
			if c.Met {
				met = "Met"
			}
			said += fmt.Sprintf("\n- %s: %s", met, c.Text)
			if c.Evidence != "" {
				said += ". " + c.Evidence
			}
		}
		if said := o.ToReview(); x.Round > 1 && said != "" {
			reply = &said
		}
	}
	return &said, reply
}

// outcome is what the agent of a pull request left with its work. nil: it is not known.
func (e *Engine) outcome(x *desk.Review) *brief.Outcome {
	if issue := e.issue(x.Issue); issue != nil && issue.Outcome != nil && issue.Outcome.Works() {
		return issue.Outcome
	}
	return nil
}

// tellReviewer gives its reviewer what the owner said, in the same round and with the same copies. What it left stays until it writes another.
func (e *Engine) tellReviewer(x *desk.Review) error {
	if err := e.trusted(x); err != nil {
		return err
	}
	try, sha := tried(x)
	_, err := e.tell(x.Key, 0, x.Run, func(resume string) error {
		space, err := e.reviews.Read(x.Repo, x.Pull.Number)
		if err != nil || space == nil || space.SHA != sha {
			return errors.New("the copies that the reviewer reads could not be read")
		}
		temp, err := claude.ReviewTemp(e.Temp, x.Repo.Name, x.Pull.Number)
		if err != nil {
			return err
		}
		says := brief.ToldReviewer(x.Said.Texts, filepath.Join(temp, config.ReviewFile), x.Own)
		if folder := e.shotsOfReview(x); folder != "" {
			sees, fresh := e.pictures.Ready(x.Repo), e.fresh(x)
			can := []string{brief.Runs(x.Repo, folder, sees, fresh)}
			if sees {
				can = append(can, brief.Pictures(folder, true, fresh))
			}
			says = e.withNew(resume, says, can...)
		}
		return e.reviewer(x, *space, try.Round, says, e.skills(x.Repo.Name), resume)
	})
	return err
}

func (e *Engine) stopReviewer(key, id string) error {
	now, err := e.sessions.again(key)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(now, func(c claude.Session) bool { return c.ID == id }) {
		return errWait // it cannot be seen, and somebody may be inside
	}
	return e.end(id)
}

// cause is why a try left nothing, which may be known better than by how its session ended.
func (e *Engine) cause(x *desk.Review, why string) string {
	if p := e.reads.Results[x.Key].Problem; p != "" {
		return desk.WhyUnreadable + " " + p
	}
	try, _ := tried(x)
	for _, o := range slices.Backward(x.Log.Review.Round(x.Pull.SHA)) {
		if o.What == journal.Failed && !o.Time().Before(try.At) && (strings.HasPrefix(o.Detail, string(journal.Launching)) || strings.HasPrefix(o.Detail, string(journal.Unsure))) {
			return desk.WhyNotStarted + " " + o.Detail
		}
	}
	return why
}

// ---- what is decided ----

// record is a review that ended, as it is written down.
type record struct {
	SHA     string           `json:"sha"`
	Round   int              `json:"round"`
	Verdict journal.Verdict  `json:"verdict"`
	Result  *journal.Result  `json:"result"`
	Signals []journal.Signal `json:"signals"`
	By      string           `json:"by"`
	Why     string           `json:"why,omitempty"`
	Code    []desk.CodeLines `json:"code,omitempty"`
}

// writeRecord writes one down: it is posted in another pass, once the pull request has been read again. out: it goes to GitHub by itself, so it is not
// even written if the owner has just said something.
func (e *Engine) writeRecord(x *desk.Review, out bool, r record) error {
	if r.By == "" && x.Labelled != nil {
		r.By = x.Labelled.By
	} else if r.By == "" && x.Own {
		r.By = e.config.Owner
	}
	return e.do(x.Key, 0, &effect{out: out, do: func() error { return e.write(x.Key, 0, journal.Reviewed, detail(r)) }})
}

func (e *Engine) giveUp(x *desk.Review, why string) error {
	_, sha := tried(x)
	return e.writeRecord(x, true, record{SHA: sha, Round: x.Round, Verdict: journal.ForYou, Why: why})
}

// verdict works it out from what the reviewer left, in which nothing changes the rules, and from what the engine knows. Not reviewed: the CI is red and
// there are no more rounds. Of a result that is not one only that is written down, and there is another try.
func (e *Engine) verdict(x *desk.Review, reviewed bool) error {
	r := record{SHA: x.Pull.SHA, Round: x.Round}
	unmet, known := e.unmet(x)
	facts := desk.Facts{
		AgentDesk: x.Pull.AgentDesk, Round: x.Round, MaxRounds: x.Repo.MaxRounds, Unmet: unmet, UnmetUnknown: !known, CI: x.Pull.CI, FailedChecks: x.Pull.FailedChecks,
		Pictures: e.taken(x), Weighed: slices.ContainsFunc(x.Log.Review.Records, func(r journal.Record) bool { return r.Round < x.Round && r.Small() }),
	}
	if reviewed {
		_, r.SHA = tried(x)
		space, err := e.reviews.Read(x.Repo, x.Pull.Number)
		if err != nil || space == nil || space.SHA != r.SHA {
			return e.write(x.Key, 0, journal.ReviewInvalid, noCopies)
		}
		result, err := desk.ParseReview(e.reads.Results[x.Key].Text, desk.Known{
			Incremental: space.Incremental, Lines: space.Lines, AgentDesk: x.Pull.AgentDesk, Before: space.Before,
		})
		if err != nil {
			return e.write(x.Key, 0, journal.ReviewInvalid, err.Error())
		}
		r.Result = &result
		if result.Review, result.Unposted = e.text(x, *space, result); result.Review != nil {
			r.Code = e.code(*space, *result.Review)
		}
		rules := slices.Concat(config.AlwaysProtected, x.Repo.Protected)
		facts.Protected = slices.DeleteFunc(slices.Clone(space.Changed), func(path string) bool { return !work.IsProtected(path, rules) })
	}
	if r.Verdict, r.Signals, _ = desk.VerdictOf(r.Result, facts); r.Result == nil {
		r.Why = r.Signals[0].Reason
	}
	return e.writeRecord(x, x.Own, r) // the one of another person is a draft, that he can have changed
}

// The lines of the diff over each comment. They are only to be shown: without them there is a review all the same.
func (e *Engine) code(space work.ReviewSpace, said journal.Text) (out []desk.CodeLines) {
	var places []work.Place
	for _, c := range said.Comments {
		places = append(places, work.Place{Path: c.Path, Line: c.Line})
	}
	all, err := e.reviews.Excerpts(space, places)
	if err != nil {
		return nil
	}
	for i := range all {
		if all[i] == nil {
			out = append(out, nil)
		} else {
			out = append(out, &all[i])
		}
	}
	return out
}

// unmet are the criteria that the agent of a pull request said it did not meet. known: what it left can be read.
func (e *Engine) unmet(x *desk.Review) (texts []string, known bool) {
	if !x.Pull.AgentDesk {
		return nil, true
	}
	o := e.outcome(x)
	if o == nil {
		return nil, false
	}
	for _, c := range o.Criteria {
		if !c.Met {
			texts = append(texts, c.Text)
		}
	}
	return texts, true
}

// recheck works out again a review whose CI is not as it was: from what is written of it, whose commit is the same.
func (e *Engine) recheck(x *desk.Review) error {
	was := x.Record
	verdict, signals, _ := desk.VerdictOf(was.Result, desk.Facts{Round: was.Round, MaxRounds: x.Repo.MaxRounds, CI: x.Pull.CI, FailedChecks: x.Pull.FailedChecks})
	for i, s := range signals {
		for _, old := range was.Signals {
			if s.Name == "protected" && old.Name == s.Name {
				signals[i] = old
				if old.Asks {
					verdict = journal.ForYou
				}
			}
		}
	}
	r := record{SHA: was.SHA, Round: was.Round, Verdict: verdict, Result: was.Result, Signals: signals, By: was.By}
	for i := range was.Code {
		if was.Code[i] == nil {
			r.Code = append(r.Code, nil)
		} else {
			r.Code = append(r.Code, &was.Code[i])
		}
	}
	return e.writeRecord(x, x.Own, r)
}

// sendBack gives the work back to its agent: it is written first, so that the round counts even if the label is not put, and the label is what an
// attempt begins with. What the agent had answered goes in it, as the next attempt deletes that.
func (e *Engine) sendBack(x *desk.Review) error {
	issue := e.issue(x.Issue)
	if issue == nil || issue.On == nil || !slices.Equal(issue.On.Labels, []github.Label{github.LabelReview}) {
		return nil // a command of this pass has it
	}
	f := effect{out: true, do: func() error { return e.relabel(issue, github.LabelReady, false) }}
	if last := x.Log.Review.Last; last == nil || last.What != journal.ReviewBack || last.SHA != x.Pull.SHA {
		why, reply := "ci", (*string)(nil)
		if last != nil && last.What == journal.Reviewed && last.Verdict == journal.SendBack && last.SHA == x.Pull.SHA {
			why = "review"
			if o := e.outcome(x); o != nil && o.ToReview() != "" {
				reply = new(o.ToReview())
			}
		}
		f.before = note{journal.ReviewBack, journal.BackDetail(x.Pull.SHA, why, reply)}
	}
	return e.do(x.Key, 0, &f)
}

// relabelPull leaves an own pull request with that label, or with none.
func (e *Engine) relabelPull(x *desk.Review, label github.PullLabel) error {
	if !x.Own {
		return nil // never on the one of another person
	}
	var after []github.PullLabel
	if label != "" {
		after = append(after, label)
	}
	if slices.Equal(x.Pull.Labels, after) {
		return nil
	}
	if err := e.gh.SetPullLabel(x.Repo.Name, x.Pull.Number, label, x.Pull.Labels); err != nil {
		return err
	}
	remember(e.writtenPulls, x.Key, e.Now(), x.Pull.Labels, after)
	x.Pull.Labels = after // it is the one of the list
	return nil
}

// ---- its end, and what is left on this computer ----

// closed ends the review of a pull request that ended. It is written down last: until then all of it can be done again.
func (e *Engine) closed(x *desk.Review) error {
	if err := e.removeCopies(x.Key, x.Repo, x.Pull.Number); err != nil {
		return err
	}
	// One that was given up says nothing of the reviewer. Of an own one the owner has only seen what was posted, or what he merged from the board.
	var last *journal.Record
	for i, r := range slices.Backward(x.Log.Review.Records) {
		if r.Result != nil && (r.Posted || !x.Own || r.SHA == e.merges[x.Key]) {
			last = &x.Log.Review.Records[i]
			break
		}
	}
	state := cmp.Or(map[github.State]string{github.StateMerged: "MERGED"}[x.Pull.State], "CLOSED")
	d := fields{
		"sha": x.Pull.SHA, "verdict": nil, "state": state, "agreed": nil,
		"title": x.Pull.Title, "author": x.Pull.Author, "repo": x.Pull.Repo, "number": x.Pull.Number,
	}
	if last != nil {
		d["agreed"] = last.Agreed(journal.End{
			Merged: state == "MERGED", SHA: x.Pull.SHA,
			AskedAfter: x.Pull.AgentDesk && journal.LastOf(e.log.Of(x.Issue).Events, journal.Commanded).Time().After(last.At),
		})
	} else if n := len(x.Log.Review.Records); n > 0 {
		last = &x.Log.Review.Records[n-1]
	}
	if last != nil {
		d["sha"], d["verdict"] = last.SHA, last.Verdict
	}
	return e.write(x.Key, 0, journal.ReviewClosed, detail(d))
}

// removeCopies removes all that a review left on this computer, once nobody reads it.
func (e *Engine) removeCopies(key string, repo config.Repo, n int) error {
	now, err := e.sessions.again(key)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(now, func(c claude.Session) bool { return e.sessions.alive(c) && isOf(key, c) }) {
		return errWait
	}
	e.pictures.Drop(shots.Of{Repo: repo.Name, Number: n, Review: true})
	if err := e.claude.CleanReview(repo.Name, n); err != nil {
		return err
	}
	return e.reviews.Remove(repo, n)
}

// sweep removes the copies of the pull requests that ended with no review, of which nothing is written, and once a day the old clones that are not in use.
func (e *Engine) sweep() {
	var used []string
	for _, x := range e.view().Reviews {
		if x.Repo.Clone && slices.Contains([]desk.ReviewStage{desk.ReviewQueued, desk.ReviewWaitsCI, desk.ReviewReviewing}, x.Stage) {
			used = append(used, x.Repo.Name)
		}
		if x.Stage != desk.ReviewClosed || len(x.Log.Review.Records) > 0 || e.skipped[x.Key] {
			continue
		}
		if s, err := e.reviews.Read(x.Repo, x.Pull.Number); s != nil || err != nil {
			e.try(x.Key, func() error { return e.removeCopies(x.Key, x.Repo, x.Pull.Number) })
		}
	}
	if e.Now().Sub(e.sweptAt) < sweepEach {
		return
	}
	if _, err := e.clones.Sweep(e.Now(), used); err != nil {
		e.held["clones"] = fmt.Sprintf("Could not delete the old clones: %v", err)
		return
	}
	e.sweptAt = e.Now()
}

// remarked brings back the reviews of a pull request of which nothing is written, as when the journal was lost: from the marks of the engine in its
// comments, so that it is not reviewed as if it never was. Until they can be read nothing is done with it.
func (e *Engine) remarked(key string, repo config.Repo, p github.Pull) {
	bodies, err := e.gh.ReviewMarks(repo.Name, p.Number)
	if err != nil {
		e.held[key], e.skipped[key] = fmt.Sprintf("Could not read the review comments of %s: %v", key, err), true
		return
	}
	for _, body := range bodies {
		m := desk.ReadMark(body)
		if m == nil {
			continue
		}
		open := []journal.Finding{}
		for _, f := range m.Open {
			open = append(open, journal.Finding{Path: f.Path, Line: f.Line, Severity: f.Severity, Category: f.Category, Title: f.Title})
		}
		e.try(key, func() error {
			err := e.write(key, 0, journal.Reviewed, detail(fields{
				"sha": m.SHA, "round": m.Round, "verdict": m.Verdict, "result": nil, "signals": []journal.Signal{}, "open": open, "by": e.config.Owner, "rebuilt": true,
			}))
			if err == nil && m.Verdict == journal.SendBack && m.SHA != p.SHA { // that of its last commit is still to be given
				err = e.write(key, 0, journal.ReviewBack, journal.BackDetail(m.SHA, "review", nil))
			}
			return err
		})
	}
	e.looked[key] = true
	read := e.reads.Pulls[key]
	read.Unmarked = false
	e.reads.Pulls[key] = read
}
