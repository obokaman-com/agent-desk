package github

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"agent-desk/internal/text"
)

// Pull is a pull request.
type Pull struct {
	Repo         string
	Number       int
	URL, Branch  string
	State        State
	MergedAt     string // "": it is not merged
	CreatedAt    string
	CI           CI
	FailedChecks []string
	SHA, Base    string
	Draft        bool
	Author       string // "": GitHub gives none
	Title, Body  string
	Labels       []PullLabel
	AgentDesk    bool // agent-desk's own: an agent/ branch opened by the owner
	Fork         bool // only Client.Pull and Client.Requested give one: its labels are never followed

	Conflicts bool `json:"-"` // with its base. GitHub works it out after each change, and until then it does not say

	manyChecks bool // as many as a list brings, which may have cut them
}

// State is whether a pull request is open.
type State string

// The states of a pull request.
const (
	StateOpen   State = "OPEN"
	StateMerged State = "MERGED"
	StateClosed State = "CLOSED"
)

// CI is what its checks say, all together.
type CI string

// What the checks say.
const (
	CINone    CI = "none"
	CIPending CI = "pending"
	CIPassing CI = "passing"
	CIFailing CI = "failing"
)

// `gh pr list` and a search bring this many checks of a pull request, and do not say that there are more. `gh pr view` asks for every page of them
// (preloadPrChecks, in its pkg/cmd/pr/shared/finder.go).
const checksLimit = 100

const pullFields = "number,url,headRefName,state,mergedAt,createdAt,isCrossRepository,statusCheckRollup,headRefOid,baseRefName,isDraft,author,title,body,labels,mergeable"

var pullAddress = regexp.MustCompile(`^https://[^/]+/([^/]+/[^/]+)/pull/\d+`)

// Pull reads one. Its repo is the one of its address: what the caller typed may differ in case or be from before a rename.
func (c *Client) Pull(repo string, n int) (Pull, error) {
	r := c.reader("pr view")
	v := r.ask("pr", "view", strconv.Itoa(n), "-R", repo, "--json", pullFields)
	if r.err != nil {
		return Pull{}, orNotFound(r.err)
	}
	o := r.object(v, "the output")
	m := pullAddress.FindStringSubmatch(r.text(o["url"], "url"))
	if m == nil {
		r.wrong("url is not a pull request address")
		return Pull{}, r.err
	}
	p := r.pull(o, m[1])
	return p, r.err
}

// withAllChecks reads again one of a list, if it is open and its checks may be cut. All of it: they are those of its commit. Its repo is still
// called as in the list.
func (c *Client) withAllChecks(p *Pull) error {
	if !p.manyChecks || p.State != StateOpen {
		return nil
	}
	whole, err := c.Pull(p.Repo, p.Number)
	whole.Repo = p.Repo
	*p = whole
	return err
}

var notFound = regexp.MustCompile(`Could not resolve to a (PullRequest|Repository)`)

func orNotFound(err error) error {
	if notFound.MatchString(err.Error()) {
		return NotFound{err.Error()}
	}
	return err
}

// flat gives one of a search as gh does: with its labels and the checks of its head commit in it.
func (r *reader) flat(o object) object {
	var checks []any
	if commits := r.nodes(o["commits"], "commits"); len(commits) > 0 {
		head := r.object(r.object(commits[len(commits)-1], "commit")["commit"], "commit.commit")
		if head["statusCheckRollup"] != nil {
			checks = r.nodes(r.object(head["statusCheckRollup"], "statusCheckRollup")["contexts"], "statusCheckRollup.contexts")
		}
	}
	out := object{}
	maps.Copy(out, o)
	out["labels"], out["statusCheckRollup"] = r.nodes(o["labels"], "labels"), checks
	return out
}

// pull reads one with pullFields. One from a fork is read too: the caller decides what to do with it.
func (r *reader) pull(o object, repo string) Pull {
	p := Pull{Repo: repo, Branch: r.text(o["headRefName"], "headRefName"), State: State(r.text(o["state"], "state")), Author: loginOrNobody(o["author"])}
	if p.State != StateOpen && p.State != StateMerged && p.State != StateClosed {
		r.wrong("unknown state: %s", p.State)
	}
	if at := o["mergedAt"]; at != nil {
		p.MergedAt = r.text(at, "mergedAt")
	}
	var checks []any
	if v := o["statusCheckRollup"]; v != nil {
		checks = r.list(v, "statusCheckRollup")
	}
	p.CI, p.FailedChecks = r.ci(checks)
	p.manyChecks = len(checks) >= checksLimit
	p.Labels = among(pullLabels, r.labels(o["labels"])) // those of an issue are not its own
	p.Fork = r.truth(o["isCrossRepository"], "isCrossRepository")
	p.Number, p.URL, p.CreatedAt = r.number(o["number"], "number"), r.text(o["url"], "url"), r.text(o["createdAt"], "createdAt")
	p.SHA, p.Base, p.Draft = r.text(o["headRefOid"], "headRefOid"), r.text(o["baseRefName"], "baseRefName"), r.truth(o["isDraft"], "isDraft")
	p.Conflicts = o["mergeable"] == "CONFLICTING"
	p.Title, p.Body = r.text(o["title"], "title"), r.text(o["body"], "body")
	// A colleague who can push may name a branch agent/ too: only the owner's are agent-desk's, which opens them with his account. One from a
	// fork never is: its branch is not in the repo.
	p.AgentDesk = !p.Fork && strings.HasPrefix(p.Branch, "agent/") && r.c.mine(p.Author)
	return p
}

// The checks of GitHub Actions have a status, a conclusion and a name; those of other services, a state and a context.
func (r *reader) ci(checks []any) (CI, []string) {
	var failed []string
	fails := func(name string) {
		if !slices.Contains(failed, name) {
			failed = append(failed, name)
		}
	}
	pending := false
	for _, v := range checks {
		o := r.object(v, "check")
		if state, ok := o["state"].(string); ok {
			switch state {
			case "SUCCESS":
			case "PENDING", "EXPECTED":
				pending = true
			case "FAILURE", "ERROR":
				fails(r.text(o["context"], "check.context"))
			default:
				r.wrong("unknown check state: %s", state)
			}
			continue
		}
		if r.text(o["status"], "check.status") != "COMPLETED" {
			pending = true
			continue
		}
		switch r.text(o["conclusion"], "check.conclusion") {
		case "SUCCESS", "NEUTRAL", "SKIPPED":
		default:
			fails(r.text(o["name"], "check.name"))
		}
	}
	switch {
	case len(checks) == 0:
		return CINone, nil
	case len(failed) > 0:
		return CIFailing, failed
	case pending:
		return CIPending, nil
	default:
		return CIPassing, nil
	}
}

// Feedback is what the owner says on a pull request, on its lines too, the oldest first.
func (c *Client) Feedback(repo string, n int) ([]Comment, error) {
	r := c.reader("pr view")
	view := r.object(r.ask("pr", "view", strconv.Itoa(n), "-R", repo, "--json", "comments,reviews"), "the output")
	all := r.ownerComments(r.list(view["comments"], "comments"))
	pending := false
	for _, v := range r.list(view["reviews"], "reviews") {
		o := r.object(v, "review")
		x := Comment{Author: r.login(o["author"], "review.author"), Body: r.text(o["body"], "review.body"), ID: r.text(o["id"], "review.id"), Seen: r.eyes(o["reactionGroups"], "review.reactionGroups")}
		if null(o, "submittedAt") {
			pending = true
		} else if c.counts(x.Author, x.Body) {
			x.CreatedAt = r.text(o["submittedAt"], "review.submittedAt")
			all = append(all, x)
		}
	}
	if r.err != nil {
		return nil, r.err
	}

	r = c.reader("api")
	path := fmt.Sprintf("repos/%s/pulls/%d/", repo, n)
	// The comments on the lines of a review that was not submitted are not the owner's word yet.
	drafts := map[int]bool{}
	if pending {
		for o := range r.pages(path+"reviews", "review") {
			if r.text(o["state"], "review.state") == "PENDING" {
				drafts[r.number(o["id"], "review.id")] = true
			}
		}
	}
	for o := range r.pages(path+"comments", "line comment") {
		by := "" // of a user who was deleted: it is nobody, so never the owner
		if !null(o, "user") {
			by = r.login(o["user"], "user")
		}
		x := Comment{Author: by, Body: r.text(o["body"], "body"), ID: r.text(o["node_id"], "node_id"), Seen: r.number(r.object(o["reactions"], "reactions")["eyes"], "reactions.eyes") > 0}
		draft := !null(o, "pull_request_review_id") && drafts[r.number(o["pull_request_review_id"], "pull_request_review_id")]
		if draft || !c.counts(x.Author, x.Body) {
			continue
		}
		place := r.text(o["path"], "path")
		line, ok := o["line"].(float64)
		if !ok {
			line, ok = o["original_line"].(float64)
		}
		if ok {
			place += ":" + strconv.FormatFloat(line, 'f', -1, 64)
		}
		if CommandOf(x.Body) != Bare { // which says nothing else: the place would only make it a text
			x.Body = place + "\n" + x.Body
		}
		x.CreatedAt = r.text(o["created_at"], "created_at")
		all = append(all, x)
	}
	slices.SortStableFunc(all, func(a, b Comment) int { return cmp.Compare(a.CreatedAt, b.CreatedAt) })
	return all, r.err
}

// ReviewMarks are the texts of the engine's reviews on a pull request, the oldest first: only the owner's, with both marks. They were comments
// once, and the notice of a review that could not be done still is.
func (c *Client) ReviewMarks(repo string, n int) ([]string, error) {
	r := c.reader("pr view")
	view := r.object(r.ask("pr", "view", strconv.Itoa(n), "-R", repo, "--json", "comments,reviews"), "the output")
	type marked struct{ at, body string }
	var all []marked
	read := func(name, at string) {
		for _, v := range r.list(view[name+"s"], name+"s") {
			o := r.object(v, name)
			body := r.text(o["body"], name+".body")
			// A review that is not submitted has no date, and is not there yet.
			if !null(o, at) && c.mine(r.login(o["author"], name+".author")) && strings.Contains(body, Mark) && strings.Contains(body, reviewMark) {
				all = append(all, marked{r.text(o[at], name+"."+at), body})
			}
		}
	}
	read("comment", "createdAt")
	read("review", "submittedAt")
	slices.SortStableFunc(all, func(a, b marked) int { return When(a.at).Compare(When(b.at)) })
	var bodies []string
	for _, m := range all {
		bodies = append(bodies, m.body)
	}
	return bodies, r.err
}

// Labelled is who put a label, and when.
type Labelled struct{ By, At string }

// LabelEvent says who put that label last on an issue or a pull request; nil if nobody ever did. That it was taken off later does not undo it.
func (c *Client) LabelEvent(repo string, n int, label string) (*Labelled, error) {
	r := c.reader("api")
	var last *Labelled
	for o := range r.pages(fmt.Sprintf("repos/%s/issues/%d/events", repo, n), "event") {
		// Events of another kind may have no label.
		if r.text(o["event"], "event.event") == "labeled" && text.Lower(r.text(r.object(o["label"], "event.label")["name"], "event.label.name")) == text.Lower(label) {
			last = &Labelled{By: loginOrNobody(o["actor"]), At: r.text(o["created_at"], "event.created_at")}
		}
	}
	return last, r.err
}

// MyReview is one that the owner wrote.
type MyReview struct {
	ID       int
	Pending  bool // it is not submitted
	Approved bool
	Body     string
	SHA      string // the commit it is of, if GitHub says it
	At       string // when it was submitted
}

// MyReviews are the owner's own, submitted or not.
func (c *Client) MyReviews(repo string, n int) ([]MyReview, error) {
	r := c.reader("api")
	var all []MyReview
	for o := range r.pages(reviewsOf(repo, n), "review") {
		if c.mine(loginOrNobody(o["user"])) {
			state := r.text(o["state"], "review.state")
			all = append(all, MyReview{ID: r.number(o["id"], "review.id"), Pending: state == "PENDING", Approved: state == "APPROVED", Body: r.text(o["body"], "review.body"), SHA: loose(o["commit_id"]), At: loose(o["submitted_at"])})
		}
	}
	return all, r.err
}

func reviewsOf(repo string, n int) string { return fmt.Sprintf("repos/%s/pulls/%d/reviews", repo, n) }
