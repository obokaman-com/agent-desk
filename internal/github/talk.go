package github

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"agent-desk/internal/text"
)

// Act is something that was done on a pull request.
type Act string

// What may be done on a pull request.
const (
	Opened    Act = "opened"
	Merged    Act = "merged"
	Closed    Act = "closed"
	Approved  Act = "approved"
	Changes   Act = "changes" // they were asked for
	Commented Act = "commented"
	Commit    Act = "commit"
	Forced    Act = "forced" // a push that changes what was there
	Answer    Act = "answer" // its author wrote something
	Asked     Act = "asked"  // the owner's review was
	Ready     Act = "ready"  // it was a draft
	Reviewed  Act = "review" // by the owner: the journal says it already, and it is there for its address

	Commits Act = "commits" // this one and the next, only in News
	Mention Act = "mention"
)

// Talk is what was said on the pull request of another person, as the owner's turn needs it.
type Talk struct {
	Said     string // his last word: a comment, a review or a commit. "": none
	Approved bool   // that is his last opinion
	Changes  bool   // or that one is
	News     []News // what others did that may be for him, the oldest first; not what bots say
}

// News is one thing that others did.
type News struct {
	At   string
	What Act
}

// Did is one thing that was done on a pull request, for its history: first the commits in their order, and then the rest. Of its author, not of
// others, what they answered.
type Did struct {
	At   string
	What Act
	ID   string
	By   string // the login. "": GitHub gives none
	Name string // of who made a commit, for when there is no login
	Said string // the title of a commit, or the text of what they wrote
	URL  string // its own address, if GitHub gives one
}

// Answered is what others say of an open pull request of the owner.
type Answered struct {
	Repo     string
	Number   int
	Decision string     // what GitHub makes of their reviews where the branch asks for them (APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED), or ""
	Approved []Approval // the ones whose last opinion is that
	Refused  bool       // the one of somebody is the opposite
	Asked    []string   // whose review is asked for and has not come: a login, or the name of a team
	AskedAt  string     // when the last one was asked for, if any was
	Spoke    string     // when the owner last wrote there, if he did
	Did      []Did
}

// Approval is of one commit.
type Approval struct{ By, SHA, At string }

// The conversation of a pull request. A commit has no date of its own for when it was pushed: the first check suite of the head tells.
const talkFields = `latestOpinionatedReviews(first:50){nodes{author{login} state}} head:commits(last:1){nodes{commit{committedDate author{user{login}} checkSuites(first:10){nodes{createdAt}}}}} talk:timelineItems(last:60,itemTypes:[ISSUE_COMMENT,PULL_REQUEST_REVIEW,HEAD_REF_FORCE_PUSHED_EVENT,REVIEW_REQUESTED_EVENT,READY_FOR_REVIEW_EVENT,MENTIONED_EVENT]){nodes{__typename ... on Node{id} ... on IssueComment{url body createdAt author{login __typename}} ... on PullRequestReview{url body submittedAt author{login __typename}} ... on HeadRefForcePushedEvent{createdAt actor{login}} ... on ReviewRequestedEvent{createdAt actor{login} requestedReviewer{... on User{login}}} ... on ReadyForReviewEvent{url createdAt actor{login}} ... on MentionedEvent{createdAt actor{login}}}}`

// What others say of one of his own.
const othersFields = `said:reviews(last:30){nodes{id url body state submittedAt author{login __typename}}} comments(last:30){nodes{id url body createdAt author{login __typename}}}`

func answeredQuery(after string) string {
	return fmt.Sprintf(`query{search(query:"is:pr is:open author:@me archived:false sort:updated-desc",type:ISSUE,first:50%s){`+pageInfo+`nodes{... on PullRequest{number repository{nameWithOwner} reviewDecision opinions:latestOpinionatedReviews(first:20){nodes{state submittedAt commit{oid} author{login}}} asked:reviewRequests(first:20){nodes{requestedReviewer{... on User{login} ... on Bot{login} ... on Team{name}}}} asks:timelineItems(last:1,itemTypes:[REVIEW_REQUESTED_EVENT]){nodes{... on ReviewRequestedEvent{createdAt}}} `+othersFields+`}}}}`, after)
}

// One that has ended is in no search: it is read once, with who ended it.
var historyQuery = `query($owner:String!,$name:String!,$n:Int!){repository(owner:$owner,name:$name){pullRequest(number:$n){state createdAt author{login} ` + talkFields + ` ` + othersFields + ` ` + pushes(100) + ` ends:timelineItems(last:10,itemTypes:[MERGED_EVENT,CLOSED_EVENT]){nodes{__typename ... on Node{id} ... on MergedEvent{url createdAt actor{login}} ... on ClosedEvent{url createdAt actor{login}}}}}}}`

// Its last commits, with nothing inside others: they cost one point more of GitHub's in each search, however many.
func pushes(n int) string {
	return fmt.Sprintf(`pushes:commits(last:%d){nodes{commit{oid committedDate messageHeadline author{name user{login}}}}}`, n)
}

// History is all that was done on a pull request, with its end if it has ended: GitHub notes a merge as a merge and a close.
func (c *Client) History(repo string, n int) ([]Did, error) {
	r := c.reader("api graphql")
	owner, name, _ := strings.Cut(repo, "/")
	v := r.ask(graphql(historyQuery, "-f", "owner="+owner, "-f", "name="+name, "-F", fmt.Sprintf("n=%d", n))...)
	if r.err != nil {
		return nil, orNotFound(r.err)
	}
	o := r.object(r.object(r.object(r.object(v, "the output")["data"], "data")["repository"], "repository")["pullRequest"], "pullRequest")
	var did []Did
	if c.mine(loginOrNobody(o["author"])) {
		did = r.others(o)
	} else {
		_, did = r.talk(o)
	}
	end := map[string]any{"MERGED": "MergedEvent", "CLOSED": "ClosedEvent"}[r.text(o["state"], "state")]
	for _, e := range slices.Backward(r.objects(o["ends"], "ends", "end")) {
		if e["__typename"] == end {
			x := Did{At: r.text(e["createdAt"], "end.createdAt"), What: Closed, ID: r.text(e["id"], "end.id"), By: loginOrNobody(e["actor"]), URL: loose(e["url"])}
			if end == "MergedEvent" {
				x.What = Merged
			}
			did = append(did, x)
			break
		}
	}
	return did, r.err
}

// Answered reads the open pull requests of the owner, with what others say of them.
func (c *Client) Answered() ([]Answered, error) {
	r := c.reader("api graphql")
	var all []Answered
	for after, more := "", true; more; {
		search := r.object(r.object(r.object(r.ask(graphql(answeredQuery(after))...), "the output")["data"], "data")["search"], "data.search")
		for _, v := range r.list(search["nodes"], "nodes") {
			if v != nil {
				all = append(all, r.answered(r.object(v, "pull")))
			}
		}
		after, more = r.next(search)
	}
	return all, r.err
}

func (r *reader) answered(o object) Answered {
	opinions := r.objects(o["opinions"], "opinions", "opinion")
	x := Answered{Repo: r.text(r.object(o["repository"], "repository")["nameWithOwner"], "repository.nameWithOwner"), Number: r.number(o["number"], "number"), Decision: loose(o["reviewDecision"])}
	for _, p := range opinions {
		if p["state"] == "CHANGES_REQUESTED" {
			x.Refused = true
		} else if p["state"] == "APPROVED" && p["commit"] != nil {
			x.Approved = append(x.Approved, Approval{By: loginOrNobody(p["author"]), SHA: r.text(r.object(p["commit"], "opinion.commit")["oid"], "opinion.commit.oid"), At: r.text(p["submittedAt"], "opinion.submittedAt")})
		}
	}
	for _, a := range r.objects(o["asked"], "asked", "request") {
		if who, is := a["requestedReviewer"].(object); is { // GitHub gives none of one that the owner cannot see
			x.Asked = append(x.Asked, cmp.Or(loose(who["login"]), loose(who["name"])))
		}
	}
	for _, a := range r.objects(o["asks"], "asks", "event") {
		x.AskedAt = r.text(a["createdAt"], "asks.createdAt")
	}
	x.Spoke, x.Did = r.spoke(o), r.others(o)
	return x
}

// ofAgent says whether the engine wrote it for the agent that makes the pull request: the owner has not spoken.
func ofAgent(o object) bool {
	body := loose(o["body"])
	return strings.HasPrefix(body, FromAgent) && strings.Contains(body, Mark)
}

func (r *reader) spoke(o object) (last string) {
	for _, x := range r.objects(o["said"], "reviews", "reviews") {
		if r.c.mine(loginOrNobody(x["author"])) && !ofAgent(x) {
			last = max(last, loose(x["submittedAt"]))
		}
	}
	for _, x := range r.objects(o["comments"], "comments", "comments") {
		if r.c.mine(loginOrNobody(x["author"])) && !ofAgent(x) {
			last = max(last, loose(x["createdAt"]))
		}
	}
	return last
}

var reviewActs = map[string]Act{"APPROVED": Approved, "CHANGES_REQUESTED": Changes, "COMMENTED": Commented}

// others gives the reviews and the comments of people on a pull request of the owner. Of his own, the reviews.
func (r *reader) others(o object) []Did {
	var all []Did
	bot := func(x object, name string) bool {
		return x["author"] != nil && r.object(x["author"], name+".author")["__typename"] == "Bot"
	}
	did := func(x object, what Act, at any) {
		d := Did{At: r.text(at, string(what)+".at"), What: what, ID: r.text(x["id"], string(what)+".id"), By: loginOrNobody(x["author"]), URL: loose(x["url"])}
		if what != Reviewed {
			d.Said = words(x)
		}
		all = append(all, d)
	}
	for _, x := range r.objects(o["said"], "reviews", "reviews") {
		what, known := reviewActs[loose(x["state"])]
		if bot(x, "reviews") || !known || ofAgent(x) {
			continue
		}
		if r.c.mine(loginOrNobody(x["author"])) {
			what = Reviewed
		}
		did(x, what, x["submittedAt"])
	}
	for _, x := range r.objects(o["comments"], "comments", "comments") {
		if !bot(x, "comments") && !r.c.mine(loginOrNobody(x["author"])) {
			did(x, Commented, x["createdAt"])
		}
	}
	return all
}

var hidden = regexp.MustCompile(`(?s)<!--.*?-->`)

// Unsigned is a text without what the engine adds to it: its mark, and who is speaking.
func Unsigned(s string) string {
	return text.Trim(strings.TrimPrefix(strings.TrimPrefix(hidden.ReplaceAllString(s, ""), FromReviewer), FromAgent))
}

// words are what somebody wrote, without what is not seen.
func words(o object) string { return text.Trim(hidden.ReplaceAllString(loose(o["body"]), "")) }

// push is when commits were sent, and by whom.
type push struct{ at, by string }

// talk reads the conversation of the pull request of another person, and what was done on it.
func (r *reader) talk(o object) (Talk, []Did) {
	var (
		t      Talk
		did    []Did
		author = loginOrNobody(o["author"])
		pushed *push  // the last one
		forced string // when the last push by force was
	)
	spoke := func(at string) { t.Said = max(t.Said, at) }
	if head := r.nodes(o["head"], "head"); len(head) > 0 && head[0] != nil {
		c := r.object(r.object(head[0], "commit")["commit"], "commit.commit")
		var by any
		if c["author"] != nil {
			by = r.object(c["author"], "commit.author")["user"]
		}
		var began []string
		for _, s := range r.objects(c["checkSuites"], "checkSuites", "checkSuite") {
			began = append(began, r.text(s["createdAt"], "checkSuite.createdAt"))
		}
		at := r.text(c["committedDate"], "commit.committedDate")
		if len(began) > 0 {
			at = max(at, slices.Min(began))
		}
		pushed = &push{at, loginOrNobody(by)}
	}
	for _, n := range r.objects(o["talk"], "talk", "talk event") {
		kind, at := loose(n["__typename"]), n["createdAt"]
		if kind == "PullRequestReview" {
			if at = n["submittedAt"]; null(n, "submittedAt") {
				continue // the owner's, which is not submitted yet
			}
		}
		who := n["author"]
		if who == nil {
			who = n["actor"]
		}
		e := Did{At: r.text(at, "talk event.at"), By: loginOrNobody(who), URL: loose(n["url"])}
		mine := r.c.mine(e.By)
		note := func(what Act) {
			e.What, e.ID = what, r.text(n["id"], "talk event.id")
			did = append(did, e)
		}
		news := func(what Act) { t.News = append(t.News, News{e.At, what}) }
		switch kind {
		case "IssueComment", "PullRequestReview":
			if mine {
				spoke(e.At)
				if kind == "PullRequestReview" {
					note(Reviewed)
				}
			} else if e.By != "" && e.By == author && r.object(n["author"], "talk event.author")["__typename"] != "Bot" {
				news(Answer)
				e.Said = words(n)
				note(Answer)
			}
		case "HeadRefForcePushedEvent":
			if pushed == nil || e.At > pushed.at {
				pushed = &push{e.At, e.By}
			}
			forced = max(forced, e.At)
			note(Forced)
		case "ReadyForReviewEvent":
			if !mine {
				news(Ready)
				note(Ready)
			}
		case "ReviewRequestedEvent":
			if r.c.mine(loginOrNobody(n["requestedReviewer"])) {
				news(Asked)
				note(Asked)
			}
		case "MentionedEvent":
			if mine { // who did it is who was mentioned
				news(Mention)
			}
		}
	}

	all := []Did{{At: r.text(o["createdAt"], "createdAt"), What: Opened, ID: "opened", By: author}}
	for _, p := range r.objects(o["pushes"], "pushes", "push") {
		c := r.object(p["commit"], "push.commit")
		var by object
		if c["author"] != nil {
			by = r.object(c["author"], "push.author")
		}
		all = append(all, Did{At: r.text(c["committedDate"], "push.committedDate"), What: Commit, ID: r.text(c["oid"], "push.oid"), By: loginOrNobody(by["user"]), Name: loose(by["name"]), Said: r.text(c["messageHeadline"], "push.messageHeadline")})
	}
	// When the last one was pushed is known better than when it was made.
	if last := &all[len(all)-1]; pushed != nil && last.What == Commit && pushed.at > last.At && forced < pushed.at {
		last.At = pushed.at
	}
	if pushed != nil && r.c.mine(pushed.by) {
		spoke(pushed.at)
	} else if pushed != nil {
		t.News = append(t.News, News{pushed.at, Commits})
	}
	opinions := r.objects(o["latestOpinionatedReviews"], "latestOpinionatedReviews", "opinion")
	if i := slices.IndexFunc(opinions, func(x object) bool { return r.c.mine(loginOrNobody(x["author"])) }); i >= 0 {
		t.Approved, t.Changes = opinions[i]["state"] == "APPROVED", opinions[i]["state"] == "CHANGES_REQUESTED"
	}
	slices.SortStableFunc(t.News, func(a, b News) int { return cmp.Compare(a.At, b.At) })
	return t, append(all, did...)
}

// Message is what somebody wrote in a conversation. These three have the names they have in the files of the engine before this one.
type Message struct {
	ID     string `json:"id"`
	Author string `json:"author"`
	Mine   bool   `json:"mine"` // the owner wrote it
	Body   string `json:"body"`
	At     string `json:"at"` // when it was sent
	Bot    bool   `json:"bot,omitzero"`
	Writes bool   `json:"writes,omitzero"` // it is of somebody else who can write in the repo
	Full   string `json:"full,omitzero"`   // the whole text of a long one, if it is the owner's
}

// Thread is a conversation on a line.
type Thread struct {
	ID         string    `json:"id"`
	URL        string    `json:"url"`
	Path       string    `json:"path"`
	Line       *int      `json:"line"`       // where it is now, or where it was if the code is gone
	From       *int      `json:"from"`       // the line it was opened on
	Mine       bool      `json:"mine"`       // the owner opened it
	ResolvedBy *string   `json:"resolvedBy"` // `owner` or `other`. nil: it is open
	Messages   []Message `json:"messages"`
}

// Conversation is what was said on a pull request.
type Conversation struct {
	Threads []Thread  `json:"threads"`
	Remarks []Message `json:"remarks"` // the comments on the pull request and the texts of its reviews, in order
	Cut     bool      `json:"cut"`     // there was more than what is here
}

// What a review goes on from. More than this is not read, and it is said that there is more.
const (
	threadLimit = 100
	remarkLimit = 50
	charLimit   = 2000

	saidFields = `id url author{__typename login} authorAssociation body createdAt state`
)

var conversationQuery = fmt.Sprintf(`query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){reviewThreads(last:%d){totalCount nodes{id isResolved resolvedBy{login} path line originalLine opener:comments(first:1){nodes{%s}} comments(last:100){totalCount nodes{%s}}}} comments(last:%d){totalCount nodes{id url author{__typename login} authorAssociation body createdAt}} reviews(last:%d){totalCount nodes{id author{__typename login} authorAssociation body submittedAt state}}}}}`,
	threadLimit, saidFields, saidFields, remarkLimit, remarkLimit)

// Conversation reads the threads of a pull request and what was said on it, without what is not submitted yet.
func (c *Client) Conversation(repo string, n int) (Conversation, error) {
	r := c.reader("api graphql")
	owner, name, _ := strings.Cut(repo, "/")
	out := r.object(r.ask(graphql(conversationQuery, "-f", "owner="+owner, "-f", "name="+name, "-F", fmt.Sprintf("number=%d", n))...), "the output")
	pull := r.object(r.object(r.object(out["data"], "data")["repository"], "repository")["pullRequest"], "pullRequest")
	var t Conversation
	every := func(v any, field string) []object {
		var all []object
		for _, v := range r.nodes(v, field) {
			all = append(all, r.object(v, field))
		}
		return all
	}
	over := func(v any, field string, limit int) {
		t.Cut = t.Cut || r.number(r.object(v, field)["totalCount"], field+".totalCount") > limit
	}
	message := func(o object) Message {
		at := o["createdAt"]
		if at == nil {
			at = o["submittedAt"]
		}
		author, _ := o["author"].(object)
		m := Message{Author: loginOrNobody(author), Body: r.text(o["body"], "body"), ID: r.text(o["id"], "id"), At: r.text(at, "at"), Bot: author["__typename"] == "Bot"}
		m.Mine = c.mine(m.Author)
		m.Writes = !m.Mine && !m.Bot && slices.Contains([]string{"OWNER", "MEMBER", "COLLABORATOR"}, loose(o["authorAssociation"]))
		if text.Units(m.Body) > charLimit {
			t.Cut = true
			if m.Mine {
				m.Full = m.Body
			}
			m.Body = text.Shorten(m.Body, charLimit)
		}
		return m
	}
	line := func(v any) *int {
		if v == nil {
			return nil
		}
		n := r.number(v, "line")
		return &n
	}
	pending := func(o object) bool { return r.text(o["state"], "state") == "PENDING" }

	over(pull["reviewThreads"], "reviewThreads", threadLimit)
	for _, o := range every(pull["reviewThreads"], "reviewThreads") {
		first, last := every(o["opener"], "opener"), every(o["comments"], "comments")
		first = slices.DeleteFunc(first, func(f object) bool { // it is one of the last too, in a short one
			return slices.ContainsFunc(last, func(l object) bool { return loose(l["id"]) == loose(f["id"]) })
		})
		sent := slices.DeleteFunc(slices.Concat(first, last), pending)
		if len(sent) == 0 {
			continue
		}
		over(o["comments"], "comments", len(last))
		x := Thread{}
		for _, m := range sent {
			x.Messages = append(x.Messages, message(m))
		}
		if r.truth(o["isResolved"], "isResolved") {
			by := "other"
			if c.mine(loginOrNobody(o["resolvedBy"])) {
				by = "owner"
			}
			x.ResolvedBy = &by
		}
		x.ID, x.URL, x.Path, x.Mine = r.text(o["id"], "thread.id"), r.text(sent[0]["url"], "url"), r.text(o["path"], "path"), x.Messages[0].Mine
		x.From = line(o["originalLine"])
		if x.Line = line(o["line"]); x.Line == nil {
			x.Line = x.From
		}
		t.Threads = append(t.Threads, x)
	}
	over(pull["comments"], "comments", remarkLimit)
	over(pull["reviews"], "reviews", remarkLimit)
	for _, o := range slices.Concat(every(pull["comments"], "comments"), slices.DeleteFunc(every(pull["reviews"], "reviews"), pending)) {
		if text.Trim(r.text(o["body"], "body")) != "" {
			t.Remarks = append(t.Remarks, message(o))
		}
	}
	slices.SortStableFunc(t.Remarks, func(a, b Message) int { return When(a.At).Compare(When(b.At)) })
	if n := len(t.Remarks) - remarkLimit; n > 0 {
		t.Cut, t.Remarks = true, t.Remarks[n:]
	}
	return t, r.err
}
