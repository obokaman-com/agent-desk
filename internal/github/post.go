package github

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

// SetLabel leaves an issue with that label of the engine and no other; "" is none. keepReady leaves a LabelReady that the owner set in the
// meantime: it asks for another attempt.
func (c *Client) SetLabel(repo string, issue int, label Label, current []Label, keepReady bool) error {
	all := issueLabels
	if keepReady {
		all = all[1:] // it is the first one
	}
	return edit(c, "issue", repo, issue, label, current, all)
}

// SetPullLabel leaves a pull request with that label and no other; "" is none.
func (c *Client) SetPullLabel(repo string, n int, label PullLabel, current []PullLabel) error {
	return edit(c, "pr", repo, n, label, current, pullLabels)
}

// AddReady asks for an attempt, and leaves the other labels of an issue.
func (c *Client) AddReady(repo string, issue int, current []Label) error {
	return edit(c, "issue", repo, issue, LabelReady, current, nil)
}

// edit puts a label, and takes off the others of `all` that are there.
func edit[L ~string](c *Client, kind, repo string, n int, label L, current, all []L) error {
	var changes []string
	if label != "" && !slices.Contains(current, label) {
		changes = append(changes, "--add-label="+string(label))
	}
	for _, l := range all {
		if l != label && slices.Contains(current, l) {
			changes = append(changes, "--remove-label="+string(l))
		}
	}
	if len(changes) == 0 {
		return nil
	}
	_, err := c.gh(append([]string{kind, "edit", strconv.Itoa(n), "-R", repo}, changes...)...)
	return err
}

// CreateLabels creates them in a repo, up to the first that fails.
func (c *Client) CreateLabels(repo string, labels []string) error {
	for _, l := range labels {
		if _, err := c.gh("label", "create", l, "-R", repo); err != nil {
			return err
		}
	}
	return nil
}

// Assign puts the owner on an issue.
func (c *Client) Assign(repo string, issue int) error {
	_, err := c.gh("issue", "edit", strconv.Itoa(issue), "-R", repo, "--add-assignee="+c.owner)
	return err
}

// React marks a comment as seen. To repeat it does no harm: GitHub keeps one reaction of each kind from each user.
func (c *Client) React(id string) error {
	r := c.reader("api graphql")
	out := r.object(r.ask(graphql("mutation($id: ID!) { addReaction(input: { subjectId: $id, content: EYES }) { reaction { content } } }", "-f", "id="+id)...), "the output")
	r.object(out["data"], "data")
	return r.err
}

// Place is where a comment goes, as gh calls it.
type Place string

// An issue, or a pull request.
const (
	OnIssue Place = "issue"
	OnPull  Place = "pr"
)

// Comment writes one with the mark of the engine, unless it is there already.
func (c *Client) Comment(repo string, n int, body string, on Place) error {
	_, err := c.comment(repo, n, body, on)
	return err
}

// Say is Comment on a pull request, and gives its address.
func (c *Client) Say(repo string, n int, body string) (url string, err error) {
	return c.comment(repo, n, body, OnPull)
}

func (c *Client) comment(repo string, n int, body string, on Place) (url string, err error) {
	r := c.reader(string(on) + " view")
	var mine, urls []string
	for _, v := range r.comments(string(on), repo, n) {
		o := r.object(v, "comentario")
		author, body := r.login(o["author"], "comment.author"), r.text(o["body"], "comment.body")
		if c.mine(author) {
			mine, urls = append(mine, body), append(urls, loose(o["url"]))
		}
	}
	if r.err != nil {
		return "", r.err
	}
	full := body + "\n" + Mark
	same := func(s string) bool { return text.Trim(s) == text.Trim(full) }
	if last := len(mine) - 1; last >= 0 && same(mine[last]) {
		return urls[last], nil
	}
	// The notice of a record is written once, even if the owner wrote below it before the engine noted it.
	if strings.Contains(body, reviewMark) && slices.ContainsFunc(mine, same) {
		return "", nil
	}
	out, err := c.gh(string(on), "comment", strconv.Itoa(n), "-R", repo, "--body="+full)
	return text.Trim(out), err
}

// NewPull is a pull request to open.
type NewPull struct{ Base, Branch, Title, Body string }

// EnsurePull gives the address of the open pull request of that branch, with that title and that text. If there is none, it opens one.
func (c *Client) EnsurePull(repo string, p NewPull) (string, error) {
	r := c.reader("pr list")
	for _, v := range r.list(r.ask("pr", "list", "-R", repo, "--state", "open", "--head", p.Branch, "--limit", "200", "--json", "number,title,body,url,headRefName,isCrossRepository"), "the output") {
		o := r.object(v, "pr")
		if r.text(o["headRefName"], "headRefName") != p.Branch || r.truth(o["isCrossRepository"], "isCrossRepository") {
			continue
		}
		// After changes were asked for, it still says what the attempt before did.
		if Plain(r.text(o["title"], "title")) != Plain(p.Title) || Plain(r.text(o["body"], "body")) != Plain(p.Body) {
			path := fmt.Sprintf("repos/%s/pulls/%d", repo, r.number(o["number"], "number"))
			if r.err == nil {
				_, r.err = c.gh("api", "--method", "PATCH", path, "-f", "title="+p.Title, "-f", "body="+p.Body)
			}
		}
		url := r.text(o["url"], "url")
		return url, r.err
	}
	if r.err != nil {
		return "", r.err
	}
	out, err := c.gh("pr", "create", "-R", repo, "--base="+p.Base, "--head="+p.Branch, "--title="+p.Title, "--body="+p.Body)
	if err != nil {
		return "", err
	}
	out = text.Trim(out)
	url := out[strings.LastIndexByte(out, '\n')+1:]
	if rest, ok := strings.CutPrefix(url, "https://"); !ok || rest == "" || strings.ContainsFunc(rest, text.Space) {
		return "", fmt.Errorf(`"gh pr create" did not return the pull request URL: %s`, text.Cut(out, 500))
	}
	return url, nil
}

// Attach gives the pull request with that address a text that names files of a folder, and uploads them. It returns the text that is left, with the
// address of each one instead of its name. After an error there is no telling what is left.
func (c *Client) Attach(repo, url, body, folder string, files []string) (string, error) {
	n := path.Base(url)
	args := []string{"pr", "edit", n, "-R", repo, "--body=" + body}
	for _, f := range files {
		args = append(args, "--attach=./"+f)
	}
	r, err := c.run(host.Command{Name: "gh", Args: args, Dir: folder, Timeout: timeout})
	if err != nil {
		return "", err
	} else if r.Code != 0 {
		return "", fmt.Errorf(`"gh pr edit" failed (code %d): %s`, r.Code, r.Said())
	}
	left := c.reader("pr view")
	body = left.text(left.object(left.ask("pr", "view", n, "-R", repo, "--json", "body"), "the output")["body"], "body")
	return body, left.err
}

// Plain is a text without what GitHub changes in it.
func Plain(s string) string { return text.Trim(strings.ReplaceAll(s, "\r\n", "\n")) }

// Event is what a review says of a pull request, as GitHub calls it.
type Event string

// What a review may say.
const (
	Approve        Event = "APPROVE"
	RequestChanges Event = "REQUEST_CHANGES"
	CommentOnly    Event = "COMMENT"
)

// Review is one to send, of a commit.
type Review struct {
	SHA      string
	Event    Event
	Body     string
	Whole    string // the body with every comment in it, for when GitHub does not take a line
	Comments []LineComment
	Own      bool      // it is on an own pull request, whose text takes the engine's marks. On another person's it takes none
	Since    time.Time // when the draft was written, if it is not own
}

// LineComment is one on a line of the new version of a file.
type LineComment struct {
	Path string
	Line int
	Body string
}

// Review posts it in one call, unless it is already there. It is not posted if the owner has a review of their own started on that pull
// request, which GitHub allows one of: that one is left alone.
func (c *Client) Review(repo string, n int, v Review) (posted bool, err error) {
	path := reviewsOf(repo, n)
	mark := ""
	if v.Own {
		mark = "\n" + Mark
	}
	same := []string{Plain(v.Body + mark), Plain(v.Whole + mark)}
	since := v.Since.Truncate(time.Second) // GitHub's dates have no more
	pending := false
	r := c.reader("api")
	for o := range r.pages(path, "review") {
		if !c.mine(loginOrNobody(o["user"])) {
			continue
		}
		if r.text(o["state"], "review.state") == "PENDING" {
			pending = true
			continue
		}
		// With no mark, the same words may be of an earlier review: only one of that commit, submitted after the draft, is this one.
		if slices.Contains(same, Plain(r.text(o["body"], "review.body"))) &&
			(v.Own || o["commit_id"] == v.SHA && !When(r.text(o["submitted_at"], "review.submitted_at")).Before(since)) {
			return r.err == nil, r.err
		}
	}
	if r.err != nil || pending {
		return false, r.err
	}

	send := func(body string, comments []LineComment) (host.Result, error) {
		if v.Own {
			comments = slices.Clone(comments)
			for i := range comments {
				comments[i].Body += "\n" + mark
			}
		}
		return c.api(newReview(v.SHA, v.Event, body+mark, comments), "--method", "POST", path)
	}
	res, err := send(v.Body, v.Comments)
	// GitHub takes all of it or nothing: a line it does not have in the diff refuses the whole review.
	if err == nil && res.Code != 0 && len(v.Comments) > 0 && strings.Contains(res.Stderr, "HTTP 422") {
		res, err = send(v.Whole, nil)
	}
	if err == nil && res.Code != 0 {
		err = couldNot("post the review", res.Code, res.Said())
	}
	return err == nil, err
}

type reviewInput struct {
	Commit   string      `json:"commit_id"`
	Event    Event       `json:"event,omitzero"`
	Body     string      `json:"body"`
	Comments []lineInput `json:"comments"`
}

type lineInput struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side"`
	Body string `json:"body"`
}

func newReview(sha string, event Event, body string, comments []LineComment) reviewInput {
	in := reviewInput{Commit: sha, Event: event, Body: body}
	for _, l := range comments {
		in.Comments = append(in.Comments, lineInput{l.Path, l.Line, "RIGHT", l.Body})
	}
	return in
}

// api runs `gh api`, with an input if there is one.
func (c *Client) api(input any, args ...string) (host.Result, error) {
	cmd := host.Command{Name: "gh", Args: append([]string{"api"}, args...), Timeout: timeout}
	if input != nil {
		raw, _ := json.Marshal(input, jsontext.AllowInvalidUTF8(true)) // texts and numbers, which can always be written
		in := string(raw)
		cmd.Args, cmd.Input = append(cmd.Args, "--input", "-"), &in
	}
	return c.run(cmd)
}

func couldNot(doing string, code int, why string) error {
	return fmt.Errorf(`"gh api" could not %s (code %d): %s`, doing, code, why)
}

// A review sent in steps, which is how it can have answers in the threads: the caller puts them in order, and notes each one.

// send runs `gh api` for one of the steps. GraphQL may answer with an error and a code of 0.
func (c *Client) send(doing string, input any, args ...string) (object, error) {
	res, err := c.api(input, args...)
	if err == nil && res.Code != 0 {
		err = couldNot(doing, res.Code, res.Said())
	}
	if err != nil || text.Trim(res.Stdout) == "" {
		return nil, err
	}
	r := c.reader("api")
	v, err := decode(res.Stdout)
	if err != nil {
		r.wrong("not JSON")
		return nil, r.err
	}
	o := r.object(v, "the output")
	if errs, _ := o["errors"].([]any); len(errs) > 0 {
		why, _ := json.Marshal(errs, json.Deterministic(true)) // it was JSON
		return nil, couldNot(doing, res.Code, text.Cut(string(why), 500))
	}
	return o, r.err
}

// Started is a review that is not submitted.
type Started struct {
	ID   int
	Node string // its id in GraphQL
}

// StartReview starts one with its lines. It is pending until it is submitted: with no event nobody else sees it. It says no if GitHub does not
// have one of the lines in the diff.
func (c *Client) StartReview(repo string, n int, v Review) (Started, bool, error) {
	o, err := c.send("start the review", newReview(v.SHA, "", v.Body, v.Comments), "--method", "POST", reviewsOf(repo, n))
	if err != nil {
		if len(v.Comments) > 0 && strings.Contains(err.Error(), "HTTP 422") {
			err = nil
		}
		return Started{}, false, err
	}
	r := c.reader("api")
	s := Started{ID: r.number(o["id"], "review.id"), Node: r.text(o["node_id"], "review.node_id")}
	return s, r.err == nil, r.err
}

type mutation struct {
	Query     string `json:"query"`
	Variables any    `json:"variables"`
}

// ReplyIn answers in a thread, as a part of a review that is started. It takes the ids of GraphQL.
func (c *Client) ReplyIn(review, thread, body string) error {
	const query = "mutation($review:ID!,$thread:ID!,$body:String!){addPullRequestReviewThreadReply(input:{pullRequestReviewId:$review,pullRequestReviewThreadId:$thread,body:$body}){comment{id}}}"
	_, err := c.send("reply in a thread", mutation{query, struct {
		Review string `json:"review"`
		Thread string `json:"thread"`
		Body   string `json:"body"`
	}{review, thread, body}}, "graphql")
	return err
}

// SubmitReview sends one that was started.
func (c *Client) SubmitReview(repo string, n, id int, event Event, body string) error {
	_, err := c.send("submit the review", struct {
		Event Event  `json:"event"`
		Body  string `json:"body"`
	}{event, body}, "--method", "POST", fmt.Sprintf("%s/%d/events", reviewsOf(repo, n), id))
	return err
}

// DropReview deletes one that was started.
func (c *Client) DropReview(repo string, n, id int) error {
	_, err := c.send("delete the pending review", nil, "--method", "DELETE", fmt.Sprintf("%s/%d", reviewsOf(repo, n), id))
	return err
}

// SettleThread closes a thread, or opens it again.
func (c *Client) SettleThread(thread string, resolved bool) error {
	doing, query := "reopen a thread", "mutation($thread:ID!){unresolveReviewThread(input:{threadId:$thread}){thread{id}}}"
	if resolved {
		doing, query = "close a thread", "mutation($thread:ID!){resolveReviewThread(input:{threadId:$thread}){thread{id}}}"
	}
	_, err := c.send(doing, mutation{query, struct {
		Thread string `json:"thread"`
	}{thread}}, "graphql")
	return err
}

// NotMergeable is why GitHub does not merge a pull request, in the words of gh or its own.
type NotMergeable struct{ Why string }

func (n NotMergeable) Error() string { return "GitHub does not merge it: " + n.Why }

const inConflict = "it has conflicts with its base branch. Solve them there, from Open PR"

// The second is of when GitHub had not looked at it yet since its base changed.
var (
	notMergeable = regexp.MustCompile(`(?:is not mergeable: ([^\n]+?)\.?(?:\n|$))|(?:GraphQL: ([^\n]+?)\.? \(mergePullRequest\))`)
	conflicts    = regexp.MustCompile(`has merge conflicts|cannot be cleanly created`)
)

// Merge merges a pull request if that is still its last commit, with the method that the button of GitHub offers the owner. It is gh that does it, and
// not the API: to an administrator the API lets through what the rules of the branch forbid.
func (c *Client) Merge(repo string, n int, sha string) error {
	r := c.reader("repo view")
	method := r.text(r.object(r.ask("repo", "view", repo, "--json", "viewerDefaultMergeMethod"), "the output")["viewerDefaultMergeMethod"], "viewerDefaultMergeMethod")
	if r.err == nil && !slices.Contains([]string{"MERGE", "SQUASH", "REBASE"}, method) {
		r.wrong("viewerDefaultMergeMethod is %q", method)
	}
	if r.err != nil {
		return r.err
	}
	_, err := c.gh("pr", "merge", strconv.Itoa(n), "-R", repo, "--"+strings.ToLower(method), "--match-head-commit="+sha)
	if err != nil {
		if why := notMergeable.FindStringSubmatch(err.Error()); why != nil {
			if conflicts.MatchString(why[0]) {
				return NotMergeable{inConflict}
			}
			return NotMergeable{why[1] + why[2]}
		}
	}
	return err
}

// Person is somebody on GitHub.
type Person struct {
	Login string `json:"login"`
	Name  string `json:"name"` // "": they give none
}

// Reviewers gives who can be asked for their review of a pull request of the owner: the others with access to the repo.
func (c *Client) Reviewers(repo string) ([]Person, error) {
	r := c.reader("api graphql")
	owner, name, _ := strings.Cut(repo, "/")
	var all []Person
	for after, more := "", true; more; {
		query := `query($owner:String!,$name:String!){repository(owner:$owner,name:$name){assignableUsers(first:100` + after + `){` + pageInfo + `nodes{login name}}}}`
		v := r.ask(graphql(query, "-f", "owner="+owner, "-f", "name="+name)...)
		users := r.object(r.object(r.object(r.object(v, "the output")["data"], "data")["repository"], "repository")["assignableUsers"], "assignableUsers")
		for _, u := range r.objects(users, "assignableUsers", "user") {
			if login := r.text(u["login"], "user.login"); !c.mine(login) {
				all = append(all, Person{login, loose(u["name"])})
			}
		}
		after, more = r.next(users)
	}
	return all, r.err
}

// RequestReview asks them for their review of a pull request. GitHub tells them.
func (c *Client) RequestReview(repo string, n int, logins ...string) error {
	_, err := c.gh("pr", "edit", strconv.Itoa(n), "-R", repo, "--add-reviewer="+strings.Join(logins, ","))
	return err
}

// WithdrawReview takes back what was asked of one of them.
func (c *Client) WithdrawReview(repo string, n int, login string) error {
	_, err := c.gh("pr", "edit", strconv.Itoa(n), "-R", repo, "--remove-reviewer="+login)
	return err
}
