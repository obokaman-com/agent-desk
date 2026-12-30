package desk

import (
	"slices"

	"agent-desk/internal/claude"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

const sendTries = 3 // of a thread to be closed, before the owner has to do it

// shown takes what it reads, as one that ended has nothing on GitHub to read.
func (x *Review) shown(read PullReads, moves []journal.Move, activity *claude.Activity) ShownReview {
	r := ShownReview{
		Key: x.Key, Repo: x.Pull.Repo, Number: x.Pull.Number, Title: x.Pull.Title, URL: x.Pull.URL, Author: x.Pull.Author, Issue: OrNull(x.Issue),
		Stage: x.Stage, Round: x.Round, MaxRounds: x.Repo.MaxRounds, SHA: x.Pull.SHA, Propose: github.CommentOnly, Base: x.Pull.Base, TrustedBase: x.Repo.Base,
		OnBoard: x.OnBoard, Conflicts: x.Pull.Conflicts, Held: x.held(), Again: x.answered(read), Moves: moves, Elsewhere: x.Claim.Elsewhere, Chat: chatOf(x.Log.Talk, x.Session, x.Talks(), "reviewer"),
	}
	hers := !x.Own && !x.has(github.PullReview)
	r.Discard = hers && !(x.Session != nil && x.Session.Attached) && x.Log.Review.Discardable
	if !x.Pull.AgentDesk && x.Labelled != nil && !x.ByOwner {
		r.RefusedBy = OrNull(x.Labelled.By)
	}
	if x.Own {
		r.Approval, r.Awaits = approvedNow(x.Pull, read.Answered), awaits(x.Pull, read.Answered, moves)
	}
	if x.Session != nil && x.Stage == ReviewReviewing && x.Session.Live() {
		r.SessionID, r.Activity = OrNull(x.Session.ID), shownActivity(activity)
		if activity != nil && read.Copies != nil {
			r.Files = filesRead(activity, read.Copies.Changed)
		}
	}
	if s := x.Log.Review.Sending; s != nil && s.Sent && s.Tries >= sendTries {
		for _, l := range s.Left {
			r.Unclosed = append(r.Unclosed, Unclosed{l.Thread.URL, l.Thread.Path, l.Thread.Line, l.Reopen})
		}
	}
	r.Pictures = read.Pictures
	x.history(&r)
	if len(x.Log.Review.Records) == 0 {
		return r
	}
	last := x.latest()
	x.records(&r, last)
	if a := r.Awaits; a != nil {
		a.Decided = len(a.Asked) > 0 && github.When(read.Answered.AskedAt).After(last.At) && x.Pull.CI != github.CIFailing
	}
	if x.Stage == ReviewDraft && !last.Posted {
		if x.Session != nil {
			r.SessionID = OrNull(x.Session.ID)
		}
		r.Kept = hers && last.Text() == nil && x.Log.Review.KeepsDraft
		r.Editing, r.Edited = x.editing(last), EditedOf(x.Log.Review.Records, journal.LastOf(x.Log.Events, journal.Reviewing).Time())
	}
	return r
}

// Its last review, if it has one: maybe not of the commit that it has now.
func (x *Review) latest() journal.Record { return x.Log.Review.Records[len(x.Log.Review.Records)-1] }

// What is of its last review, and what those of before found.
func (x *Review) records(r *ShownReview, last journal.Record) {
	r.ReviewedSHA, r.ReviewedAt, r.Outdated = OrNull(last.SHA), OrNull(iso(last.At)), last.SHA != x.Pull.SHA
	r.Signals, r.Findings, r.Why, r.Posted = last.Signals, last.Open, OrNull(last.Why), last.Posted
	r.Draft, r.Propose, r.LeftOut, r.Code = DraftOf(last), ProposalOf(last), LeftOut(last, x.Own), codeOf(last)
	if x.His { // GitHub lets nobody approve their own, nor ask it for changes
		r.Propose = github.CommentOnly
	}
	if last.Result != nil {
		r.Criteria, r.Unposted = last.Result.Criteria, OrNull(last.Result.Unposted)
	}
	r.Marked = last.Posted && slices.ContainsFunc(x.Log.Events, func(e journal.Event) bool { return e.What == journal.ReviewMarked && e.Detail == last.SHA })
	all := x.Log.Review.Records
	for i, was := range all {
		r.Judged = append(r.Judged, Judged{iso(was.At), was.SHA, was.Signals, was.Open})
		// One that was worked out again for the same commit and round, as when a draft is said better, takes the place of the one before.
		again := slices.ContainsFunc(all[i+1:], func(x journal.Record) bool { return x.SHA == was.SHA && x.Round == was.Round })
		if i < len(all)-1 && !again {
			r.Earlier = append(r.Earlier, Earlier{was.Round, was.SHA, was.Open})
		}
	}
}

// What happened to it, and the text of each review that went out. What could not be written was not posted, though the engine is done with it.
func (x *Review) history(r *ShownReview) {
	records := x.Log.Review.Records
	silent := func(e journal.Event) bool {
		return slices.ContainsFunc(records, func(was journal.Record) bool {
			return was.SHA == e.SHA() && was.Result != nil && was.Result.Unposted != ""
		})
	}
	r.Events = slices.DeleteFunc(eventsShown(x.Log.Events), func(e journal.Event) bool { return e.What == journal.ReviewPosted && silent(e) })
	for _, e := range x.Log.Events {
		if e.What != journal.ReviewPosted && e.What != journal.ReviewMarked || silent(e) {
			continue
		}
		until := slices.DeleteFunc(slices.Clone(records), func(was journal.Record) bool { return was.At.After(e.Time()) })
		if was := journal.RecordOf(until, e.SHA()); was != nil && was.Text() != nil {
			r.Sent = append(r.Sent, Sent{e.At, was.SHA, DraftOf(*was), codeOf(*was)})
		}
	}
}

// The lines of the diff over each comment of a review.
func codeOf(r journal.Record) (out []CodeLines) {
	if r.Text() == nil {
		return nil
	}
	for i := range r.Text().Comments {
		var lines CodeLines
		if i < len(r.Code) && r.Code[i] != nil {
			lines = &r.Code[i]
		}
		out = append(out, lines)
	}
	return out
}

// Talks says whether the owner can write to its reviewer: at work, or the one of a draft that is not posted.
func (x *Review) Talks() Box {
	if !x.Claim.Elsewhere && x.Session != nil && (x.Stage == ReviewReviewing || x.Stage == ReviewDraft && !x.latest().Posted) {
		return BoxOpen
	}
	return BoxClosed
}

func (x *Review) editing(last journal.Record) OrNull {
	switch {
	case x.Session != nil && x.Session.Attached:
		return EditingInside
	case x.LeftAt.After(last.At):
		return EditingWriting
	case journal.LastOf(x.Log.Events, journal.ReviewInvalid).Time().After(last.At):
		return EditingFailed
	}
	return ""
}

// Somebody has spoken since the last review of a pull request of another person began: there can be another one, of the same commit. nil: nobody has.
func (x *Review) answered(read PullReads) *Again {
	if x.Stage != ReviewDraft || x.latest().SHA != x.Pull.SHA || x.latest().Result == nil {
		return nil
	}
	last := x.latest()
	began := last.At
	if e := journal.LastOf(x.Log.Events, journal.Reviewing); e.What != "" {
		began = e.Time()
	}
	if read.Stale != nil && read.Stale.At.After(began) && !last.Posted {
		return &Again{By: OrNull(read.Stale.By), Stale: true}
	}
	if read.Talk != nil && slices.ContainsFunc(read.Talk.News, func(n github.News) bool { return n.What == github.Answer && github.When(n.At).After(began) }) {
		return &Again{By: OrNull(x.Pull.Author)}
	}
	return nil
}

// Of the files that a pull request changes, those that its reviewer has read.
func filesRead(a *claude.Activity, changed []string) *FilesRead {
	read := map[string]bool{}
	for _, s := range a.Steps {
		if s.Kind == "read" && slices.Contains(changed, s.Text) {
			read[s.Text] = true
		}
	}
	return &FilesRead{len(read), len(changed)}
}

// Who approved the commit that it has now: what the reviewer left to a person is done.
func approvedNow(p *github.Pull, a *github.Answered) *Approved {
	if a == nil || p.CI == github.CIFailing || p.CI == github.CIPending || a.Decision != "APPROVED" && (a.Decision != "" || a.Refused) {
		return nil
	}
	by, at := approvers(p, a)
	if len(by) == 0 {
		return nil
	}
	return &Approved{by, at}
}

// Who approved that commit, and when the last of them did.
func approvers(p *github.Pull, a *github.Answered) (by []string, at string) {
	for _, one := range a.Approved {
		if one.SHA != p.SHA {
			continue
		}
		by = append(by, one.By)
		if github.When(one.At).After(github.When(at)) {
			at = one.At
		}
	}
	return by, at
}

// GitHub does not let it be merged, for lack of approvals or because somebody asked for changes. nil: it does, or nobody knows.
func awaits(p *github.Pull, a *github.Answered, moves []journal.Move) *Awaits {
	if a == nil || a.Decision != "REVIEW_REQUIRED" && a.Decision != "CHANGES_REQUESTED" {
		return nil
	}
	by, _ := approvers(p, a)
	out := &Awaits{By: by, Asked: a.Asked}
	for _, m := range moves {
		if m.What == string(github.Approved) && m.By != "" && !slices.Contains(out.By, m.By) && !slices.Contains(out.Before, m.By) {
			out.Before = append(out.Before, m.By)
		}
	}
	at := github.When(a.Spoke)
	for _, d := range a.Did {
		wrote := d.What == github.Changes || d.What == github.Commented
		if when := github.When(d.At); wrote && when.After(at) || wrote && out.News != nil && when.Equal(at) {
			at, out.News = when, &Wrote{d.At, d.By, d.What}
		}
	}
	return out
}
