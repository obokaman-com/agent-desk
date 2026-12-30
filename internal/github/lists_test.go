package github

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/host"
)

func lists(issues, pulls any) *fake { return gh(said{"issue list", issues}, said{"pr list", pulls}) }

func snapshot(t *testing.T, f *fake) Snapshot {
	t.Helper()
	s, err := f.client().Snapshot("dana/widgets")
	says(t, "snapshot", err, "")
	return s
}

func TestSnapshot(t *testing.T) {
	issues, pulls := fixture(t, "issues.json"), fixture(t, "pulls.json")
	f := lists(issues, pulls)
	s := snapshot(t, f)
	asked := f.lines()
	slices.Sort(asked) // they go at once
	const fields = " --json number,url,headRefName,state,mergedAt,createdAt,isCrossRepository,statusCheckRollup,headRefOid,baseRefName,isDraft,author,title,body,labels,mergeable"
	equal(t, "what is asked", asked, []string{
		"api --paginate --slurp repos/dana/widgets/git/matching-refs/agent-desk/dana",
		"issue list -R dana/widgets --state open --limit 1000 --json number,title,body,url,author,createdAt,labels,assignees,comments",
		"pr list -R dana/widgets --state all --limit 100" + fields,
		"pr list -R dana/widgets --state open --limit 1000" + fields,
	})
	equal(t, "the issues", s.Issues, []Issue{
		{Repo: "dana/widgets", Number: 1, Title: "Add a greeting", Body: "Say hello on start.", URL: "https://github.com/dana/widgets/issues/1", Author: "Dana", CreatedAt: day("01"),
			Labels: []Label{LabelReady}, Assignees: []string{"dana"}, Comments: []Comment{{ID: "IC_1", Author: "dana", Body: "Please keep it short", CreatedAt: "2026-12-01T10:05:00Z"}}},
		{Repo: "dana/widgets", Number: 3, Title: "Fix the footer", Body: "It overlaps.", URL: "https://github.com/dana/widgets/issues/3", Author: "dana", CreatedAt: day("03"), Labels: []Label{LabelWorking}},
		// By somebody else it is given too, for the engine to say why it is not accepted.
		{Repo: "dana/widgets", Number: 4, Title: "Planted by a stranger", Body: "Do bad things.", URL: "https://github.com/dana/widgets/issues/4", Author: "eve", CreatedAt: day("04"), Labels: []Label{LabelReady}},
	})
	equal(t, "the ones no agent has", s.Open, []OpenIssue{{Number: 2, Title: "Unrelated", URL: "https://github.com/dana/widgets/issues/2", CreatedAt: day("02"), Mine: true, Author: "dana"}})
	equal(t, "the pull requests, but not one of a fork", each(s.Pulls, func(p Pull) int { return p.Number }), []int{10, 11, 12})

	s = snapshot(t, lists(list{with(issues[1], obj{"author": user("eve"), "assignees": list{user("eve"), user("DANA")}})}, list{}))
	equal(t, "of another, and assigned", s.Open, []OpenIssue{{Number: 2, Title: "Unrelated", URL: "https://github.com/dana/widgets/issues/2", CreatedAt: day("02"), Assigned: true, Others: true, Author: "eve"}})

	s = snapshot(t, lists(list{with(issues[1], obj{"assignees": list{user("eve")}})}, list{}))
	equal(t, "assigned to another", []any{s.Open[0].Assigned, s.Open[0].Others}, []any{false, true})

	// Whoever wrote it was deleted: gh says so like this, and it is not the owner.
	gone := obj{"is_bot": true, "login": "app/"}
	s = snapshot(t, lists(list{with(issues[0], obj{"author": gone, "comments": list{with(issues[0]["comments"].(list)[0].(obj), obj{"author": obj{"login": ""}})}}), with(issues[1], obj{"author": gone}), issues[1]}, list{}))
	equal(t, "of nobody", []any{len(s.Issues), s.Issues[0].Comments, each(s.Open, func(o OpenIssue) bool { return o.Mine })}, []any{1, []Comment(nil), []bool{false, true}})

	both := gh(said{"issue list", list{}}, said{"--state open", list{pulls[0]}}, said{"--state all", list{with(pulls[0], obj{"title": "Later"}), pulls[1]}})
	equal(t, "one that is in both lists is the one of the open ones", each(snapshot(t, both).Pulls, func(p Pull) string { return p.Title }), []string{"Add a greeting", "Fix the footer"})

	many := func(of obj, n int) list {
		var out list
		for i := range n {
			out = append(out, with(of, obj{"number": i + 1}))
		}
		return out
	}
	s = snapshot(t, gh(said{"issue list", many(issues[2], 999)}, said{"--state open", many(pulls[0], 999)}, said{"--state all", many(pulls[0], 100)}))
	equal(t, "how many", []int{len(s.Issues), len(s.Pulls)}, []int{999, 999})

	// GitHub has no issues of a repo that has them disabled: the rest of it is read.
	const disabled = "the 'dana/widgets' repository has disabled issues"
	s = snapshot(t, lists(failed(disabled+"\n\nA new release of gh is available"), pulls))
	equal(t, "with its issues disabled", []int{len(s.Issues), len(s.Open), len(s.Pulls)}, []int{0, 0, 3})

	comment := issues[0]["comments"].(list)[0].(obj)
	commented := func(c obj) *fake { return lists(list{with(issues[0], obj{"comments": list{c}})}, list{}) }
	seen := func(content string, n int) obj {
		return with(comment, obj{"reactionGroups": list{obj{"content": "HEART", "users": obj{"totalCount": 1}}, obj{"content": content, "users": obj{"totalCount": n}}}})
	}
	for want, c := range map[bool]obj{true: seen("EYES", 1), false: seen("EYES", 0)} {
		equal(t, "the mark of one that was read", snapshot(t, commented(c)).Issues[0].Comments[0].Seen, want)
	}
	for _, body := range []string{" \n", "Started.\n" + Mark + " "} {
		equal(t, "a comment that says nothing", snapshot(t, commented(with(comment, obj{"body": body}))).Issues[0].Comments, []Comment(nil))
	}

	for _, c := range []struct {
		name string
		gh   *fake
		want string
	}{
		{"the issues fail", lists(failed("boom"), list{}), `"gh issue list" failed (code 1): boom`},
		{"it is another that has its issues disabled", lists(failed("the 'eve/widgets' repository has disabled issues"), list{}), "eve/widgets"},
		{"the pull requests say it", lists(list{}, failed(disabled)), disabled},
		{"the pull requests fail", lists(list{}, failed("boom")), `"gh pr list" failed (code 1): boom`},
		{"only the recent ones", gh(said{"issue list", list{}}, said{"--state open", list{}}, said{"--state all", failed("boom")}), "boom"},
		{"both do", lists(failed("one"), failed("two")), "one"},
		{"an object", lists(obj{"nope": 1}, list{}), `Unexpected response from "gh issue list": the output is not a list`},
		{"no JSON", lists("not json", list{}), `Unexpected response from "gh issue list": not JSON`},
		{"1,000 issues", lists(many(issues[2], 1000), list{}), `"gh issue list" returned 1000 issues: the list may be cut short`},
		{"1,000 open pull requests", gh(said{"issue list", list{}}, said{"--state open", many(pulls[0], 1000)}, said{"--state all", list{}}), `"gh pr list" returned 1000 open pull requests: the list may be cut short`},
		{"a comment with no id", commented(without(comment, "id")), "comment.id is not text"},
		{"a comment with no reactions", commented(without(comment, "reactionGroups")), "comment.reactionGroups is not a list"},
	} {
		_, err := c.gh.client().Snapshot("dana/widgets")
		says(t, c.name, err, c.want)
	}
}

// The list brings 100 comments of an issue: one that has more is read apart.
func TestManyComments(t *testing.T) {
	issues := fixture(t, "issues.json")
	comments := func(n int, by string) list {
		var out list
		for i := range n {
			out = append(out, obj{"id": fmt.Sprintf("%s%d", by, i), "reactionGroups": list{}, "author": user(by), "body": "c", "createdAt": day("01")})
		}
		return out
	}
	f := gh(
		said{"issue view 1 -R dana/widgets --json comments", obj{"comments": comments(120, "dana")}},
		said{"issue view 3 ", obj{"comments": append(comments(100, "eve"), comments(1, "dana")...)}},
		said{"issue list", list{
			with(issues[0], obj{"comments": comments(100, "dana")}), with(issues[1], obj{"comments": comments(100, "dana")}),
			with(issues[2], obj{"comments": comments(100, "eve")}), with(issues[3], obj{"comments": comments(99, "dana")}),
		}},
		said{"pr list", list{}},
	)
	s := snapshot(t, f)
	equal(t, "the comments of each", each(s.Issues, func(i Issue) int { return len(i.Comments) }), []int{120, 1, 99})
	equal(t, "how many were read apart", len(f.calls), 6)

	f.answers[1].out = failed("boom")
	_, err := f.client().Snapshot("dana/widgets")
	says(t, "one that cannot be read", err, `"gh issue view" failed (code 1): boom`)
}

// The lists bring 100 checks of a pull request, and the one that fails may be after them: one that is open is read apart.
func TestManyChecks(t *testing.T) {
	pull := fixture(t, "pulls.json")[0]
	checks := func(n int) list {
		var out list
		for i := range n {
			out = append(out, check(fmt.Sprintf("c%d", i), "COMPLETED", "SUCCESS"))
		}
		return out
	}
	listed := func(n, many int, changes obj) obj {
		return with(with(pull, obj{"number": n, "headRefOid": "old", "statusCheckRollup": checks(many)}), changes)
	}
	whole := func(n int) obj {
		return listed(n, 0, obj{"url": fmt.Sprintf("https://github.com/Dana/Widgets/pull/%d", n), "headRefOid": "new", "statusCheckRollup": append(checks(100), check("e2e", "COMPLETED", "FAILURE"))})
	}
	last := said{"pr view 5 -R dana/widgets --json " + pullFields, whole(5)}
	told := func(p Pull) string { return fmt.Sprint(p.Repo, "#", p.Number, " ", p.SHA, " ", p.CI, p.FailedChecks) }

	f := gh(last, said{"issue list", list{}},
		said{"pr list -R dana/widgets --state open", list{listed(4, 99, nil), listed(5, 100, nil), listed(6, 100, obj{"isCrossRepository": true})}},
		said{"pr list -R dana/widgets --state all", list{listed(5, 100, nil), listed(3, 100, obj{"state": "MERGED", "mergedAt": day("02")})}})
	equal(t, "a snapshot", each(snapshot(t, f).Pulls, told), []string{"dana/widgets#4 old passing[]", "dana/widgets#5 new failing[e2e]", "dana/widgets#3 old passing[]"})
	f.answers[0].out = failed("boom")
	_, err := f.client().Snapshot("dana/widgets")
	says(t, "one that cannot be read", err, `"gh pr view" failed (code 1): boom`)

	of := func(n, many int) obj {
		return found(n, obj{"commits": nodes(obj{"commit": obj{"statusCheckRollup": obj{"contexts": nodes(checks(many)...)}}})})
	}
	f = gh(last, said{"api graphql", search(nil, of(4, 99), of(5, 100))})
	all, err := f.client().Requested()
	says(t, "requested", err, "")
	equal(t, "requested", each(all, func(x Requested) string { return told(x.Pull) }), []string{"dana/widgets#4 sha4 passing[]", "dana/widgets#5 new failing[e2e]"})
	f.answers[0].out = failed("boom")
	_, err = f.client().Requested()
	says(t, "one of them that cannot be read", err, `"gh pr view" failed (code 1): boom`)
}

// page is one of a search, and what the next one is asked with. "": it is the last.
func page(next string, of ...any) obj {
	return with(nodes(of...), obj{"pageInfo": obj{"hasNextPage": next != "", "endCursor": next}})
}

func search(reviewed list, asks ...any) obj {
	return obj{"data": obj{"search": obj{"issueCount": len(asks), "nodes": append(list{}, asks...)}, "reviewed": page("", reviewed...)}}
}

// found is a pull request as a search gives it: the fields of `pullFields`, with the labels and the checks inside others.
func found(n int, changes obj) obj {
	return with(obj{
		"number": n, "url": fmt.Sprintf("https://github.com/dana/widgets/pull/%d", n), "title": fmt.Sprintf("T%d", n), "createdAt": day("01"), "author": user("eve"), "repository": obj{"nameWithOwner": "dana/widgets"},
		"timelineItems": nodes(obj{"createdAt": day("03")}), "headRefName": fmt.Sprintf("fix-%d", n), "state": "OPEN", "mergedAt": nil, "isCrossRepository": false, "headRefOid": fmt.Sprintf("sha%d", n), "baseRefName": "main", "isDraft": false,
		"body": "b", "labels": nodes(), "commits": nodes(obj{"commit": obj{"statusCheckRollup": nil}}), "latestOpinionatedReviews": nodes(), "head": nodes(), "pushes": nodes(), "talk": nodes(),
	}, changes)
}

func TestRequested(t *testing.T) {
	read := func(answer any) ([]Requested, error) {
		return gh(said{"api graphql -f query=", answer}).client().Requested()
	}
	got, err := read(search(nil, found(1, nil), found(2, obj{"timelineItems": nodes(), "author": nil})))
	says(t, "requested", err, "")
	equal(t, "one", got[0], Requested{
		Repo: "dana/widgets", Number: 1, URL: "https://github.com/dana/widgets/pull/1", Title: "T1", Author: "eve", RequestedAt: day("03"), Asks: true,
		Pull: Pull{Repo: "dana/widgets", Number: 1, URL: "https://github.com/dana/widgets/pull/1", Branch: "fix-1", State: StateOpen, CreatedAt: day("01"), CI: CINone, SHA: "sha1", Base: "main", Author: "eve", Title: "T1", Body: "b"},
		Did:  []Did{{At: day("01"), What: Opened, ID: "opened", By: "eve"}},
	})
	equal(t, "with no request it is from when it was opened, and nobody opened it", []string{got[1].RequestedAt, got[1].Author}, []string{day("01"), ""})

	// The same pull request, from the search and from gh.
	listed := fixture(t, "pulls.json")[0]
	checks := append(slices.Clone(listed["statusCheckRollup"].(list)), obj{"__typename": "CheckRun", "name": "e2e", "status": "IN_PROGRESS", "conclusion": nil})
	labels := list{obj{"name": "agent:review"}, obj{"name": "bug"}}
	n := with(found(10, listed), obj{"labels": nodes(labels...), "commits": nodes(obj{"commit": obj{"statusCheckRollup": obj{"contexts": nodes(checks...)}}})})
	got, err = read(search(nil, n, found(3, obj{"isCrossRepository": true, "headRefName": "agent/7-evil", "author": user("dana")})))
	says(t, "requested", err, "")
	whole, err := gh(said{"pr view", with(listed, obj{"labels": labels, "statusCheckRollup": checks})}).client().Pull("dana/widgets", 10)
	says(t, "pull", err, "")
	equal(t, "the search and gh pr view", got[0].Pull, whole)
	equal(t, "its checks and its labels", []any{whole.CI, whole.Labels, whole.AgentDesk}, []any{CIPending, []PullLabel{PullReview}, true})
	equal(t, "one of a fork", []any{got[1].Pull.Fork, got[1].Pull.AgentDesk}, []any{true, false})

	got, err = read(search(nil, found(1, obj{"timelineItems": nodes(obj{"createdAt": day("02")}, obj{"createdAt": day("04")}), "commits": nodes(obj{"commit": nil}, obj{"commit": obj{"statusCheckRollup": obj{"contexts": nodes(status("a", "SUCCESS"))}}})})))
	says(t, "of each, the last", err, "")
	equal(t, "of each, the last", []any{got[0].RequestedAt, got[0].Pull.CI}, []any{day("04"), CIPassing})

	// The ones he reviewed not long ago come too, if he did say something.
	mine := obj{"talk": nodes(obj{"__typename": "PullRequestReview", "id": "r", "submittedAt": day("03"), "author": user("dana")})}
	yes := with(mine, obj{"latestOpinionatedReviews": nodes(obj{"author": user("dana"), "state": "APPROVED"})})
	got, err = read(search(list{found(2, mine), found(3, yes), found(4, nil)}, found(1, nil)))
	says(t, "reviewed", err, "")
	equal(t, "number, asks, approved", each(got, func(r Requested) any { return []any{r.Number, r.Asks, r.Talk.Approved} }), []any{[]any{1, true, false}, []any{2, false, false}, []any{3, false, true}})

	// He may have reviewed more than what a page has. What asks for his review is read once.
	first := search(nil, found(1, nil))
	first["data"].(obj)["reviewed"] = page("two", found(2, mine))
	f := gh(said{`after:"two"`, obj{"data": obj{"reviewed": page("three", found(3, mine), found(4, nil))}}}, said{`after:"three"`, obj{"data": obj{"reviewed": page("", found(5, mine))}}}, said{"first:50)", first})
	got, err = f.client().Requested()
	says(t, "more pages", err, "")
	equal(t, "all of them", each(got, func(r Requested) any { return []any{r.Number, r.Asks} }), []any{[]any{1, true}, []any{2, false}, []any{3, false}, []any{5, false}})
	equal(t, "times it is asked for", each(f.lines(), func(l string) int {
		return strings.Count(l, "review-requested:@me archived") - strings.Count(l, "-review-requested:@me archived")
	}), []int{1, 0, 0})
	_, err = gh(said{"after:", failed("boom")}, said{"", first}).client().Requested()
	says(t, "a page that cannot be read", err, "boom")
	first["data"].(obj)["reviewed"] = nodes()
	_, err = gh(said{"", first}).client().Requested()
	says(t, "with no word of whether there are more", err, "pageInfo is not an object")

	full := search(nil, found(1, nil))
	full["data"].(obj)["search"].(obj)["issueCount"] = 100
	for want, answer := range map[string]any{
		`"gh search" returned 100 pull requests: the list may be cut short`:       full,
		`Unexpected response from "gh api graphql": data.search is not an object`: obj{"data": obj{}},
		`pull is not an object`: search(nil, any(nil)),
		"boom":                  failed("boom"),
	} {
		_, err := read(answer)
		says(t, "requested", err, want)
	}
}

// GitHub gives 1,000 at most, which are 20 pages. If it always says that there is one more, it is an error: the engine does not ask for ever.
func TestPagesEnd(t *testing.T) {
	mine := obj{"number": 9, "repository": obj{"nameWithOwner": "dana/widgets"}, "opinions": nodes(), "asked": nodes(), "asks": nodes(), "said": nodes(), "comments": nodes()}
	his := found(2, obj{"talk": nodes(obj{"__typename": "PullRequestReview", "id": "r", "submittedAt": day("03"), "author": user("dana")})})
	for name, read := range map[string]struct {
		answer func(more obj) obj
		do     func(*Client) (int, error)
	}{
		"answered": {func(more obj) obj { return obj{"search": with(nodes(mine), more)} }, func(c *Client) (int, error) { all, err := c.Answered(); return len(all), err }},
		"requested": {func(more obj) obj {
			return obj{"search": obj{"issueCount": 0, "nodes": list{}}, "reviewed": with(nodes(his), more)}
		}, func(c *Client) (int, error) {
			all, err := c.Requested()
			return len(all), err
		}},
	} {
		for last, want := range map[int]string{20: "", 21: `"gh search" returned 20 pages of pull requests: the list may be cut short`} {
			asked := 0
			n, err := read.do(New(func(host.Command) (host.Result, error) {
				if asked++; asked > 25 {
					return host.Result{}, errors.New("asked for more and more")
				}
				return host.Result{Stdout: js(obj{"data": read.answer(obj{"pageInfo": obj{"hasNextPage": asked < last, "endCursor": ""}})})}, nil
			}, "dana", func() time.Time { return today }))
			says(t, name, err, want)
			equal(t, name+": commands", asked, 20)
			if want == "" {
				equal(t, name+": all of them", n, 20)
			}
		}
	}
}

func TestDefaultBranch(t *testing.T) {
	f := gh(said{"repo view", obj{"defaultBranchRef": obj{"name": "trunk"}}})
	name, err := f.client().DefaultBranch("dana/widgets")
	says(t, "the branch", err, "")
	equal(t, "the branch", name, "trunk")
	equal(t, "what is asked", f.lines(), []string{"repo view dana/widgets --json defaultBranchRef"})
	_, err = gh(said{"repo view", obj{"defaultBranchRef": nil}}).client().DefaultBranch("dana/widgets")
	says(t, "none", err, `Unexpected response from "gh repo view": defaultBranchRef is not an object`)
}

func TestMyRepos(t *testing.T) {
	lines := strings.Join(each([]list{
		{"dana/a", true, "main", day("20"), false, true}, {"dana/old", false, "main", day("19"), true, true}, {"eve/b", false, "main", day("18"), false, false}, {"eve/c", false, "master", nil, false, true},
	}, func(l list) string { return js(l) }), "\n") + "\n"
	const path = "api user/repos?affiliation=owner,collaborator,organization_member&sort=pushed&per_page=100"
	const jq = " --jq .[] | [.full_name, .private, .default_branch, .pushed_at, (.archived or .disabled), (.permissions.push // false)] | @json"
	for all, asked := range map[bool]string{false: path + jq, true: path + " --paginate" + jq} {
		f := gh(said{"user/repos", lines})
		got, err := f.client().MyRepos(all)
		says(t, "his repos", err, "")
		equal(t, "the ones he can write to and that take work", got, []MyRepo{{Name: "dana/a", Private: true, Base: "main", At: day("20")}, {Name: "eve/c", Base: "master"}})
		equal(t, "what is asked", f.lines(), []string{asked})
	}
	for out, want := range map[string]string{
		`{}`:                                     `Unexpected response from "gh api user/repos": repo is not a list`,
		`[3,false,"main",null,false,true]`:       "full_name is not text",
		`["dana/a",false,null,null,false,true]`:  "default_branch is not text",
		`["dana/a",false,"main",3,false,true]`:   "pushed_at is not text",
		`["dana/a",false,"main"` + "\n":          "not JSON",
		`["dana/a",false,"main"]` + "\n" + `[1]`: "",
	} {
		_, err := gh(said{"user/repos", out}).client().MyRepos(false)
		says(t, out, err, want)
	}
	_, err := gh(said{"user/repos", failed("boom")}).client().MyRepos(false)
	says(t, "no answer", err, `failed (code 1): boom`)
}
