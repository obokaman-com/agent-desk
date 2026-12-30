package github

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"agent-desk/internal/text"
)

// Snapshot is what there is in a repo.
type Snapshot struct {
	Issues   []Issue
	Open     []OpenIssue
	Pulls    []Pull            // the open ones and the latest, but those from a fork
	Reserved map[string]string // what the computers of the owner have, `issue-7` or `pull-9`, with the commit of the one that has it
}

// Issue is one that has a label of the engine, whoever wrote it.
type Issue struct {
	Repo                                string
	Number                              int
	Title, Body, URL, Author, CreatedAt string
	Labels                              []Label
	Assignees                           []string
	Comments                            []Comment // the owner's, but not the engine's own
}

// OpenIssue is one that no agent has: the board offers it.
type OpenIssue struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	CreatedAt string `json:"createdAt"`
	Mine      bool   `json:"mine"`            // the owner wrote it
	Assigned  bool   `json:"assigned"`        // to the owner
	Others    bool   `json:"others,omitzero"` // other people are assigned
	Author    string `json:"-"`
	Body      string `json:"-"`
}

// Comment is what the owner wrote.
type Comment struct {
	ID, Author, Body, CreatedAt string
	Seen                        bool // it has the mark of the engine, which is a reaction
}

const (
	openLimit       = 1000 // issues or pull requests: gh asks for them by hundreds and stops at the last one, so only a repo with many pays for it
	recentPullLimit = 100
	labelLimit      = 200
	commentCut      = 100 // `gh issue list` cuts the comments of each issue here; `gh issue view` gives all of them
)

// Snapshot reads the open issues, the open pull requests and the latest ones, and what is reserved.
func (c *Client) Snapshot(repo string) (Snapshot, error) {
	issues, open, recent, reserved := c.reader("issue list"), c.reader("pr list"), c.reader("pr list"), c.reader("api")
	var issueList, openList, recentList any
	var s Snapshot
	var all sync.WaitGroup
	all.Go(func() {
		issueList = issues.ask("issue", "list", "-R", repo, "--state", "open", "--limit", strconv.Itoa(openLimit), "--json", "number,title,body,url,author,createdAt,labels,assignees,comments")
	})
	all.Go(func() {
		openList = open.ask("pr", "list", "-R", repo, "--state", "open", "--limit", strconv.Itoa(openLimit), "--json", pullFields)
	})
	all.Go(func() {
		recentList = recent.ask("pr", "list", "-R", repo, "--state", "all", "--limit", strconv.Itoa(recentPullLimit), "--json", pullFields)
	})
	all.Go(func() { s.Reserved = reserved.reservations(repo) })
	all.Wait()
	if issues.err != nil && strings.Contains(issues.err.Error(), "the '"+repo+"' repository has disabled issues") { // in the words of gh
		issueList, issues.err = []any{}, nil
	}
	if err := cmp.Or(issues.err, open.err, recent.err, reserved.err); err != nil {
		return Snapshot{}, err
	}

	// The open ones must be all there. The recent ones (merged, closed) may be cut: a repo has more than 100 sooner or later, and that must not
	// stop the engine.
	open.whole("pr list", len(open.list(openList, "the output")), openLimit, "open pull requests")
	seen := map[int]bool{}
	for _, list := range []any{openList, recentList} {
		for _, v := range open.list(list, "the output") {
			o := open.object(v, "pr")
			if open.truth(o["isCrossRepository"], "isCrossRepository") {
				continue
			}
			if p := open.pull(o, repo); !seen[p.Number] {
				seen[p.Number] = true
				s.Pulls = append(s.Pulls, p)
			}
		}
	}
	if open.err != nil {
		return Snapshot{}, open.err
	}

	cut := issues.issues(&s, repo, issueList)
	if issues.err != nil {
		return Snapshot{}, issues.err
	}
	return s, cmp.Or(
		atOnce(len(cut), func(i int) error {
			r, issue := c.reader("issue view"), &s.Issues[cut[i]]
			issue.Comments = r.ownerComments(r.comments("issue", repo, issue.Number))
			return r.err
		}),
		atOnce(len(s.Pulls), func(i int) error { return c.withAllChecks(&s.Pulls[i]) }),
	)
}

// atOnce does something n times, and gives the first error in that order.
func atOnce(n int, do func(i int) error) error {
	errs := make([]error, n)
	var all sync.WaitGroup
	for i := range n {
		all.Go(func() { errs[i] = do(i) })
	}
	all.Wait()
	return cmp.Or(errs...)
}

// issues sorts out those of a repo, and says which ones have more comments than what is there.
func (r *reader) issues(s *Snapshot, repo string, v any) (cut []int) {
	list := r.list(v, "the output")
	r.whole("issue list", len(list), openLimit, "issues")
	for _, v := range list {
		o := r.object(v, "issue")
		names := r.labels(o["labels"])
		author, number := r.login(o["author"], "author"), r.number(o["number"], "number")
		var assignees []string
		for _, a := range r.list(o["assignees"], "assignees") {
			assignees = append(assignees, r.login(a, "assignee"))
		}
		if !slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "agent:") }) {
			s.Open = append(s.Open, OpenIssue{
				Number: number, Title: r.text(o["title"], "title"), URL: r.text(o["url"], "url"), CreatedAt: r.text(o["createdAt"], "createdAt"),
				Mine: r.c.mine(author), Assigned: slices.ContainsFunc(assignees, r.c.mine),
				Others: slices.ContainsFunc(assignees, func(a string) bool { return !r.c.mine(a) }), Author: author, Body: r.text(o["body"], "body"),
			})
			continue
		}
		comments := r.list(o["comments"], "comments")
		if len(comments) >= commentCut {
			cut = append(cut, len(s.Issues))
		}
		s.Issues = append(s.Issues, Issue{
			Repo: repo, Number: number, Title: r.text(o["title"], "title"), Body: r.text(o["body"], "body"), URL: r.text(o["url"], "url"), Author: author,
			CreatedAt: r.text(o["createdAt"], "createdAt"), Labels: among(issueLabels, names), Assignees: assignees, Comments: r.ownerComments(comments),
		})
	}
	return cut
}

// labels are the names of the ones that gh gives, in lower case.
func (r *reader) labels(v any) []string {
	var out []string
	for _, l := range r.list(v, "labels") {
		out = append(out, text.Lower(r.text(r.object(l, "label")["name"], "label.name")))
	}
	return out
}

func among[L ~string](all []L, names []string) []L {
	var out []L
	for _, l := range all {
		if slices.Contains(names, string(l)) {
			out = append(out, l)
		}
	}
	return out
}

func (r *reader) comments(kind, repo string, n int) []any {
	return r.list(r.object(r.ask(kind, "view", strconv.Itoa(n), "-R", repo, "--json", "comments"), "the output")["comments"], "comments")
}

func (r *reader) ownerComments(list []any) []Comment {
	var out []Comment
	for _, v := range list {
		o := r.object(v, "comentario")
		c := Comment{Author: r.login(o["author"], "comment.author"), Body: r.text(o["body"], "comment.body"), ID: r.text(o["id"], "comment.id"), Seen: r.eyes(o["reactionGroups"], "comment.reactionGroups")}
		if r.c.counts(c.Author, c.Body) {
			c.CreatedAt = r.text(o["createdAt"], "comment.createdAt")
			out = append(out, c)
		}
	}
	return out
}

// eyes looks for the mark of the engine in the reactions to a comment.
func (r *reader) eyes(v any, field string) bool {
	for _, g := range r.list(v, field) {
		o := r.object(g, field+"[]")
		if r.text(o["content"], field+"[].content") == "EYES" && r.number(r.object(o["users"], field+"[].users")["totalCount"], field+"[].users.totalCount") > 0 {
			return true
		}
	}
	return false
}

// Requested is a pull request that asks for the owner's review.
type Requested struct {
	Repo                            string
	Number                          int
	URL, Title, Author, RequestedAt string
	Pull                            Pull // as Client.Pull reads it, from the search itself: one that is listed costs no call of its own
	Asks                            bool // it asks for it now. If not, he reviewed it
	Talk                            Talk
	Did                             []Did
}

const (
	requestedLimit = 100
	// GitHub stops asking for a review once there is one: the pull requests he reviewed not long ago are looked for apart.
	follow     = 60 * 24 * time.Hour
	followPage = 50
)

// The fields of pullFields as GraphQL names them: the labels and the checks of the head commit come inside others, and flat takes them out.
const searchPull = `headRefName state mergedAt isCrossRepository headRefOid baseRefName isDraft body labels(first:100){nodes{name}} commits(last:1){nodes{commit{statusCheckRollup{contexts(first:100){nodes{__typename ... on CheckRun{name status conclusion} ... on StatusContext{context state}}}}}}}`

var foundPulls = `issueCount nodes{... on PullRequest{number url title createdAt author{login} repository{nameWithOwner} ` + searchPull + ` ` + talkFields + ` ` + pushes(20) + ` timelineItems(itemTypes:[REVIEW_REQUESTED_EVENT], last:1){nodes{... on ReviewRequestedEvent{createdAt}}}}}`

// Those that ask for his review come only with the first page of those he reviewed.
func requestedQuery(since, after string) string {
	asked := ""
	if after == "" {
		asked = fmt.Sprintf(`search(query:"is:pr is:open review-requested:@me archived:false",type:ISSUE,first:%d){%s} `, requestedLimit, foundPulls)
	}
	return fmt.Sprintf(`query{%sreviewed:search(query:"is:pr is:open reviewed-by:@me -author:@me -review-requested:@me archived:false updated:>=%s sort:updated-desc",type:ISSUE,first:%d%s){%s%s}}`,
		asked, since, followPage, after, pageInfo, foundPulls)
}

// Requested reads the open pull requests that ask for the owner's review, or their teams', and those he reviewed, also if he approved them: only
// their history follows those. user-review-requested:@me would be only the owner's.
func (c *Client) Requested() ([]Requested, error) {
	r := c.reader("api graphql")
	since := c.now().UTC().Add(-follow).Format(time.DateOnly)
	ask := func(after string) object {
		return r.object(r.object(r.ask(graphql(requestedQuery(since, after))...), "the output")["data"], "data")
	}
	data := ask("")
	search := r.object(data["search"], "data.search")
	r.whole("search", r.number(search["issueCount"], "issueCount"), requestedLimit, "pull requests")
	var asked, reviewed []Requested
	for more := true; more; {
		page := r.object(data["reviewed"], "data.reviewed")
		for _, v := range r.list(page["nodes"], "reviewed.nodes") {
			if x := r.requested(v, false); x.Talk.Said != "" {
				reviewed = append(reviewed, x)
			}
		}
		var after string
		if after, more = r.next(page); more {
			data = ask(after)
		}
	}
	for _, v := range r.list(search["nodes"], "nodes") {
		asked = append(asked, r.requested(v, true))
	}
	if r.err != nil {
		return nil, r.err
	}
	all := append(asked, reviewed...)
	return all, atOnce(len(all), func(i int) error { return c.withAllChecks(&all[i].Pull) })
}

func (r *reader) requested(v any, asks bool) Requested {
	o := r.object(v, "pull")
	at := r.text(o["createdAt"], "createdAt")
	if events := r.nodes(o["timelineItems"], "timelineItems"); len(events) > 0 {
		last := r.object(events[len(events)-1], "event")
		at = r.text(last["createdAt"], "event.createdAt")
	}
	repo := r.text(r.object(o["repository"], "repository")["nameWithOwner"], "repository.nameWithOwner")
	x := Requested{
		Repo: repo, Number: r.number(o["number"], "number"), URL: r.text(o["url"], "url"), Title: r.text(o["title"], "title"), Author: loginOrNobody(o["author"]),
		RequestedAt: at, Pull: r.pull(r.flat(o), repo), Asks: asks,
	}
	x.Talk, x.Did = r.talk(o)
	return x
}

// MissingLabels are the ones of the engine that a repo does not have.
func (c *Client) MissingLabels(repo string) ([]string, error) {
	r := c.reader("label list")
	list := r.list(r.ask("label", "list", "-R", repo, "--limit", strconv.Itoa(labelLimit), "--json", "name"), "the output")
	r.whole("label list", len(list), labelLimit, "labels")
	have := r.labels(list)
	var missing []string
	look := func(l string) {
		if !slices.Contains(have, l) && !slices.Contains(missing, l) { // needs-you is of both
			missing = append(missing, l)
		}
	}
	for _, l := range issueLabels {
		look(string(l))
	}
	for _, l := range pullLabels {
		look(string(l))
	}
	return missing, r.err
}

// DefaultBranch is the one of a repo.
func (c *Client) DefaultBranch(repo string) (string, error) {
	r := c.reader("repo view")
	ref := r.object(r.object(r.ask("repo", "view", repo, "--json", "defaultBranchRef"), "the output")["defaultBranchRef"], "defaultBranchRef")
	name := r.text(ref["name"], "defaultBranchRef.name")
	return name, r.err
}

// MyRepo is a repo that the owner can write to.
type MyRepo struct {
	Name    string
	Private bool
	Base    string
	At      string // its last push, if it has any
}

// MyRepos are the ones he can write to, the one with the latest push first: all of them, or those among the latest 100. An archived one takes
// no work.
func (c *Client) MyRepos(all bool) ([]MyRepo, error) {
	args := []string{"api", "user/repos?affiliation=owner,collaborator,organization_member&sort=pushed&per_page=100"}
	if all {
		args = append(args, "--paginate")
	}
	out, err := c.gh(append(args, "--jq", ".[] | [.full_name, .private, .default_branch, .pushed_at, (.archived or .disabled), (.permissions.push // false)] | @json")...)
	if err != nil {
		return nil, err
	}
	r := c.reader("api user/repos")
	var repos []MyRepo
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			continue
		}
		v, err := decode(line)
		if err != nil {
			r.wrong("not JSON")
		}
		f := append(r.list(v, "repo"), make([]any, 6)...) // name, private, base, last push, archived, can write
		if f[5] != true || f[4] == true {
			continue
		}
		repo := MyRepo{Name: r.text(f[0], "full_name"), Private: f[1] == true, Base: r.text(f[2], "default_branch")}
		if f[3] != nil {
			repo.At = r.text(f[3], "pushed_at")
		}
		repos = append(repos, repo)
	}
	return repos, r.err
}
