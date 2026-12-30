package engine

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/journal"
)

const (
	own    = "widgets!9"  // a pull request of dana
	theirs = "widgets!21" // one of eve that asks for her review

	aLine   = `{"path":"a.go","line":2,"severity":"medium","category":"quality","title":"It has no test","body":"Nothing checks it.","post":"blocks"}`
	fine    = `"complexity":{"level":"low","reason":"small"},"matches_description":{"result":true,"reason":"ok"},"rollback":{"difficulty":"easy","reason":"revert"}`
	nothing = `{"mode":"full","findings":[],` + fine + `}`
	oneFind = `{"mode":"full","findings":[` + aLine + `],` + fine + `}`
)

// reviewed is an office with a repo whose pull requests are reviewed, and nothing else to do.
func reviewed(t *testing.T) *office {
	o := newOffice(t)
	o.reviewed = true
	o.engine()
	o.issues = list{}
	return o
}

// offers gives a pull request with a real commit, of a file with two lines more.
func (o *office) offers(n int, author string, more object) object {
	o.Helper()
	p := o.pull(aRepo, n, author, more)
	o.pushes(p)
	return p
}

// pushes adds a commit to one, with those files too.
func (o *office) pushes(p object, files ...string) {
	o.Helper()
	x := exec.Command("/bin/sh", "-ec", fmt.Sprintf(`git fetch -q origin refs/pull/%[1]v/head 2>/dev/null && git checkout -q --detach FETCH_HEAD || git checkout -q --detach origin/main
echo 'package a' >>a.go; echo '// more' >>a.go; for f in $FILES; do echo more >>$f; done; git add -A; git commit -qm more; git push -q origin HEAD:refs/pull/%[1]v/head; git rev-parse HEAD; git checkout -q main`, p["number"]))
	x.Dir, x.Env = o.e.config.Repos[0].Path, append(os.Environ(), "FILES="+strings.Join(files, " "))
	out, err := x.Output()
	o.must(err)
	p["headRefOid"] = strings.TrimSpace(string(out))
}

// mine has dana ask for a review of a pull request of hers, with its label.
func (o *office) mine(more object) object {
	p := o.offers(9, "dana", with(object{"labels": list{object{"name": "agent:review"}}, "comments": list{}}, more))
	o.pulls = list{p}
	return p
}

// eves has eve ask for one of hers, and dana for a reviewer from the board.
func (o *office) eves() object {
	p := o.computer.asked(o.offers(21, "eve", nil))
	o.asks = list{p}
	o.event(theirs, "review-asked", fmt.Sprintf(`{"sha":"%s","repo":"dana/widgets","from":"board"}`, p["headRefOid"]))
	return p
}

// leaves has the reviewer of one end, with that.
func (o *office) leaves(n int, result string) {
	o.Helper()
	o.leavesIn(aRepo, n, result)
}

func (o *office) leavesIn(repo string, n int, result string) {
	o.Helper()
	o.now = o.now.Add(second)
	temp, err := claude.ReviewTemp(o.temp, repo, n)
	o.must(err)
	path := filepath.Join(temp, config.ReviewFile)
	o.must(os.MkdirAll(temp, 0o700))
	o.must(os.WriteFile(path, []byte(result), 0o600))
	o.must(os.Chtimes(path, o.now, o.now))
	o.session(fmt.Sprint("s", len(o.launches)), "done", "")
}

// written is what the one who writes answers: the same for each note.
func writing(opening string, notes int) string {
	all := []string{}
	for i := range notes {
		all = append(all, fmt.Sprintf(`{"n":%d,"body":"Can you add a test?"}`, i+1))
	}
	return fmt.Sprintf(`{"opening":"%s","comments":[%s]}`, opening, strings.Join(all, ","))
}

func inputOf(x host.Command) string {
	if x.Input == nil {
		return ""
	}
	return *x.Input
}

// reviewing is what gh and claude answer of the reviews. It fails if something is changed on the pull request of another person before dana presses the
// button, or if what goes there has a mark.
func (o *office) reviewing(line string, x host.Command) (host.Result, bool) {
	input := inputOf(x)
	says := func(v any) (host.Result, bool) {
		raw, err := json.Marshal(v)
		o.must(err)
		return host.Result{Stdout: string(raw)}, true
	}
	words := strings.Fields(line)
	n, changes := "", strings.Contains(line, "--method") || strings.Contains(input, "mutation")
	switch {
	case strings.HasPrefix(line, "claude -p"):
		o.prompts = append(o.prompts, input)
		return host.Result{Stdout: o.writing}, true
	case strings.HasPrefix(line, "gh pr edit"), strings.HasPrefix(line, "gh pr comment"), strings.HasPrefix(line, "gh pr merge"):
		n, changes = words[3], true
	case strings.Contains(input, "mutation"):
		if n = "100"; len(o.asks) > 0 {
			n = "21"
		}
	case strings.Contains(line, "/pulls/"):
		_, rest, _ := strings.Cut(line, "/pulls/")
		n = strings.FieldsFunc(rest, func(c rune) bool { return c == '/' || c == ' ' })[0]
	}
	if changes && o.on(n)["author"].(object)["login"] != "dana" && (!o.posting || strings.Contains(line+input, "<!--") || strings.HasPrefix(line, "gh pr ")) {
		o.Errorf("this changes the pull request of another person: %s %s", line, input)
	}
	var given struct {
		CommitID    string `json:"commit_id"`
		Event, Body string
		Comments    list
		Variables   struct{ Review, Thread, Body string }
	}
	if input != "" && changes {
		o.must(json.Unmarshal([]byte(input), &given, json.MatchCaseInsensitiveNames(true)))
	}
	state := map[string]string{"": "PENDING", "COMMENT": "COMMENTED", "APPROVE": "APPROVED", "REQUEST_CHANGES": "CHANGES_REQUESTED"}[given.Event]
	switch {
	case strings.HasPrefix(line, "gh pr edit") && !strings.Contains(line, "--attach="):
		return host.Result{}, o.relabels(o.on(n), words)
	case strings.HasPrefix(line, "gh repo view") && strings.HasSuffix(line, "viewerDefaultMergeMethod"):
		return says(object{"viewerDefaultMergeMethod": "SQUASH"})
	case strings.HasPrefix(line, "gh pr merge"):
		if o.forbids != "" {
			return host.Result{Code: 1, Stderr: o.forbids}, true
		}
		p := o.on(n)
		p["state"], p["mergedAt"] = "MERGED", o.now.Format(inJournal)
		return host.Result{}, true
	case strings.HasPrefix(line, "gh pr view") && strings.Contains(line, "headRefOid"):
		p := with(object{}, o.on(words[3]))
		if _, searched := p["labels"].(object); searched {
			p["labels"] = list{}
		}
		return says(p)
	case strings.Contains(line, "MERGED_EVENT"):
		return says(object{"data": object{"repository": object{"pullRequest": o.on("21")}}})
	case strings.Contains(line, "reviewThreads"):
		counted := func(all list) object { return object{"totalCount": len(all), "nodes": append(list{}, all...)} }
		var reviews list
		for _, r := range o.reviews[regexp.MustCompile(`number=(\d+)`).FindStringSubmatch(line)[1]] {
			if r := r.(object); r["state"] != "PENDING" {
				reviews = append(reviews, object{"id": fmt.Sprint(r["id"]), "author": object{"__typename": "User", "login": r["user"].(object)["login"]}, "body": r["body"], "submittedAt": r["submitted_at"], "createdAt": r["submitted_at"], "state": r["state"], "url": ""})
			}
		}
		return says(object{"data": object{"repository": object{"pullRequest": object{"reviewThreads": counted(o.threads), "comments": counted(nil), "reviews": counted(reviews)}}}})
	case strings.Contains(input, "addPullRequestReviewThreadReply"):
		o.thread(given.Variables.Thread, "dana", given.Variables.Body)
		all := o.threads[slices.IndexFunc(o.threads, func(t any) bool { return t.(object)["id"] == given.Variables.Thread })].(object)["comments"].(object)["nodes"].(list)
		all[len(all)-1].(object)["state"] = "PENDING"
	case strings.Contains(input, "unresolveReviewThread"), strings.Contains(input, "resolveReviewThread"):
		for _, t := range o.threads {
			if t.(object)["id"] == given.Variables.Thread {
				with(t.(object), object{"isResolved": !strings.Contains(input, "unresolve"), "resolvedBy": object{"login": "dana"}})
			}
		}
	case strings.Contains(line, "/events --input"):
		o.replies("SUBMITTED")
		for _, r := range o.reviews[n] {
			if strings.Contains(line, fmt.Sprintf("/%v/events", r.(object)["id"])) {
				with(r.(object), object{"state": state, "body": given.Body, "submitted_at": o.now.Format(time.RFC3339)})
			}
		}
	case strings.Contains(line, "--method DELETE"):
		o.replies("")
		o.reviews[n] = slices.DeleteFunc(o.reviews[n], func(r any) bool { return strings.HasSuffix(line, fmt.Sprintf("/%v", r.(object)["id"])) })
	case o.noLines && len(given.Comments) > 0:
		return host.Result{Code: 1, Stderr: "HTTP 422"}, true
	case strings.Contains(line, "--method POST") && strings.Contains(line, "/reviews"):
		r := object{"id": 500 + len(o.reviews[n]), "node_id": "R", "user": object{"login": "dana"}, "state": state, "body": given.Body, "commit_id": given.CommitID, "comments": given.Comments}
		if state != "PENDING" {
			r["submitted_at"] = o.now.Format(time.RFC3339)
		}
		o.reviews[n] = append(o.reviews[n], r)
		return says(r)
	case strings.Contains(line, "/reviews"):
		return says(list{append(list{}, o.reviews[n]...)})
	default:
		return host.Result{}, false
	}
	return says(object{"data": object{}})
}

// replies has the ones of a review that is not submitted be in it, or go with it.
func (o *office) replies(state string) {
	for _, t := range o.threads {
		c := t.(object)["comments"].(object)
		c["nodes"] = slices.DeleteFunc(c["nodes"].(list), func(m any) bool {
			half := m.(object)["state"] == "PENDING"
			if half {
				m.(object)["state"] = state
			}
			return half && state == ""
		})
		c["totalCount"] = len(c["nodes"].(list))
	}
}

// thread has somebody write in one, which begins with the first message.
func (o *office) thread(id, by, body string) {
	i := slices.IndexFunc(o.threads, func(t any) bool { return t.(object)["id"] == id })
	if i < 0 {
		i = len(o.threads)
		o.threads = append(o.threads, object{"id": id, "isResolved": false, "resolvedBy": nil, "path": "a.go", "line": 2, "originalLine": 2, "opener": nodes(), "comments": object{"totalCount": 0, "nodes": list{}}})
	}
	c := o.threads[i].(object)["comments"].(object)
	all := c["nodes"].(list)
	with(c, object{"totalCount": len(all) + 1, "nodes": append(all, object{
		"id": fmt.Sprintf("%s-%d", id, len(all)), "url": "", "author": object{"__typename": "User", "login": by}, "body": body, "createdAt": o.now.Format(time.RFC3339), "state": "SUBMITTED",
	})})
}

// sent are the reviews that anybody can see on a pull request: what each says and its text.
func (o *office) sent(n string) (all []string) {
	for _, r := range o.reviews[n] {
		if r := r.(object); r["state"] != "PENDING" {
			body, _, _ := strings.Cut(r["body"].(string), "\n")
			all = append(all, fmt.Sprintf("%s %s (%d)", r["state"], body, len(r["comments"].(list))))
		}
	}
	return all
}

func (o *office) saysSent(n string, want ...string) {
	o.Helper()
	if got := o.sent(n); !slices.Equal(got, want) {
		o.Errorf("on the %s there is %q\nwant %q", n, got, want)
	}
}

func TestReviewsAnOwnPull(t *testing.T) {
	o := reviewed(t)
	o.mine(nil)
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.launched("desk-review widgets#9 r1")
	if o.labels(9) != "reviewing" || !strings.Contains(o.launches[0].brief, config.ReviewFile) {
		t.Errorf("labels %q, and the brief is %.300s", o.labels(9), o.launches[0].brief)
	}
	o.leaves(9, oneFind)
	o.pass(5*second, false)
	o.wrote(own, "reviewing reviewed")
	o.saysSent("9")                            // GitHub is read first
	o.around = func(line string, run func()) { // she goes into its session once the sessions have been read
		if run(); strings.HasPrefix(line, "ps ") {
			o.inside = "s1"
		}
	}
	o.pass(time.Minute, true)
	o.saysSent("9")
	o.around, o.inside = nil, ""
	o.pass(time.Minute, true)
	o.pass(time.Minute, true)
	o.wrote(own, "reviewing reviewed review-posted")
	o.saysSent("9", "COMMENTED One thing. (1)")
	if o.labels(9) != "needs-you" && o.labels(9) != "automerge" {
		t.Errorf("labels %q", o.labels(9))
	}
	if len(o.notices) != 1 || len(o.problems()) != 0 {
		t.Errorf("it says %q, and the board %q", o.notices, o.problems())
	}
}

// Nothing is done on a label when nobody knows who put it.
func TestUnknownHand(t *testing.T) {
	o := reviewed(t)
	with(o.mine(nil), object{"author": object{"login": "eve"}})
	o.event(own, "review-ignored", "{}")
	o.fails = "/events"
	o.pass(0, true)
	if x := o.e.review(own); x.ByOwner || len(x.Due) > 0 {
		t.Errorf("got %+v", x)
	}
	o.launched()
	o.fails = ""
	o.pass(time.Minute, true)
	o.launched("desk-review widgets#9 r1")
}

// pushed has GitHub see what the engine pushed for its pull request, the 100.
func (o *office) pushed() {
	o.Helper()
	p := o.on("100")
	x := exec.Command("/bin/sh", "-ec", fmt.Sprintf("git push -q -f origin origin/%[1]s:refs/pull/100/head; git rev-parse origin/%[1]s", p["headRefName"]))
	x.Dir = o.e.config.Repos[0].Path
	out, err := x.Output()
	o.must(err)
	p["headRefOid"] = strings.TrimSpace(string(out))
}

// ofAnAgent is a pull request of the engine itself, the 100, whose first reviewer is at work.
func ofAnAgent(t *testing.T) *office {
	o := newOffice(t)
	o.reviewed = true
	o.engine()
	o.pass(0, true)
	o.works("one", doneText)
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "desk-review widgets#100 r1")
	return o
}

// works has the agent end the 7, with a change.
func (o *office) works(change, result string) {
	o.Helper()
	o.write("workspaces/widgets/7/a.go", "package a\n// %s\n", change)
	o.now = o.now.Add(second)
	o.left(result)
	o.session(fmt.Sprint("s", len(o.launches)), "done", "")
}

const seen = `"criteria":[{"text":"It expires","met":true,"reason":"seen"}],"screen":{"changes":false,"reason":"no"},`

func ofAgent(result string) string { return strings.Replace(result, `{"mode"`, "{"+seen+`"mode"`, 1) }

// typed has him say something inside the session of the 7.
func (o *office) typed(said string) {
	o.Helper()
	tree, err := filepath.EvalSymlinks(filepath.Join(o.data(), "workspaces/widgets/7"))
	o.must(err)
	folder := filepath.Join(o.home, ".claude", "projects", regexp.MustCompile("[^a-zA-Z0-9]").ReplaceAllString(tree, "-"))
	o.must(os.MkdirAll(folder, 0o700))
	o.now = o.now.Add(second)
	at := o.now.Format(inJournal)
	o.must(os.WriteFile(filepath.Join(folder, "a.jsonl"), []byte(`{"type":"user","timestamp":"`+at+`","origin":{"kind":"human"},"message":{"content":"`+brief.AloneAgain+` The brief"}}
{"type":"assistant","timestamp":"`+at+`","message":{"content":[{"type":"text","text":"In days or in months?"}]}}
{"type":"user","timestamp":"`+at+`","origin":{"kind":"human"},"message":{"content":"`+said+`"}}
`), 0o600))
}

// What it finds goes back to its agent, and the second reviewer reads what changed.
func TestRoundsOfAnAgent(t *testing.T) {
	o := newOffice(t)
	o.reviewed = true
	o.engine()
	o.pass(0, true)
	// What he answers on the board is not on GitHub: who comes after that session knows it too.
	o.must(o.e.write(key, 1, journal.NeedsYou, "When does it expire?"))
	o.must(o.e.write(key, 1, journal.Said, `{"id":"0000000a","text":"In a year"}`))
	o.must(o.e.write(key, 1, journal.Heard, `{"ids":["0000000a"]}`))
	const talk = `{"asked":"When does it expire?","user":["In a year"],"agent":"Yes"}`
	o.comments("7", "A year of the shop") // and a reviewer is given no comment of the issue
	o.typed("Counted in days")            // what he says inside the session is only in its transcript
	o.works("one", doneText)
	o.goOn(2 * time.Minute)
	o.writing = writing("One thing.", 1)
	o.leaves(100, ofAgent(oneFind))
	o.thread("T1", "dana", "🔍 Can you add a test?\n\n"+github.Mark) // the one of its comment
	o.goOn(2 * time.Minute)
	o.wrote("widgets!100", "review-requested reviewing reviewed review-posted review-back")
	if l := o.launches; len(l) != 3 || l[2].name != "desk widgets#7 i2" || o.labels(7) != "implementing" || o.labels(100) != "" {
		t.Fatalf("labels %q and %q, and launched %d", o.labels(7), o.labels(100), len(l))
	}
	o.works("two", strings.Replace(doneText, `"answer":"Yes"`, `"threads":[{"id":"T1","fixed":true,"reply":"It has a test now."}]`, 1))
	o.goOn(30 * second)
	o.pushed()
	o.goOn(2 * time.Minute)
	if l := o.launches; len(l) != 4 || l[3].name != "desk-review widgets#100 r2" || !strings.Contains(l[3].brief, "It has no test") {
		t.Fatalf("launched %d: %q", len(l), o.log)
	}
	for _, l := range o.launches[1:] {
		if !strings.Contains(l.brief, talk) {
			t.Errorf("%s does not know what he said", l.name)
		}
		if !strings.Contains(l.brief, "A year of the shop") {
			t.Errorf("%s does not know what he wrote on GitHub", l.name)
		}
		if !strings.Contains(l.brief, `{"asked":"In days or in months?","user":["Counted in days"]}`) || strings.Contains(l.brief, "The brief") {
			t.Errorf("%s does not know what he said inside the session, and only that", l.name)
		}
	}
	o.writing = writing("All good.", 0)
	o.leaves(100, ofAgent(strings.Replace(nothing, `"full"`, `"incremental","changed":"It is tested now."`, 1)))
	o.goOn(2 * time.Minute)
	if o.labels(100) != "automerge" || len(o.notices) != 3 || o.notices[2].Title != "Ready to merge: widgets!100" {
		t.Errorf("labels %q, and he is told %q", o.labels(100), o.notices)
	}
	sha := o.on("100")["headRefOid"].(string)[:7]
	o.saysSent("100", "COMMENTED 🔍 One thing. (1)", "COMMENTED 🔧 Done in "+sha+". (0)", "COMMENTED 🔍 All good. (0)")
	for _, given := range []string{o.launches[2].brief, reads(o, "pull.md")} {
		if !strings.Contains(given, `{"by":"reviewer","text":"Can you add a test?"}`) {
			t.Errorf("it does not know what is on GitHub: %s", given)
		}
	}
	if last := o.prompts[len(o.prompts)-1]; !strings.Contains(last, "- It has no test\n<<<END SOLVED>>>") || !strings.Contains(last, "It is tested now.\n<<<END CHANGED>>>") {
		t.Errorf("what is new is not told: %s", last)
	}
	thread := o.threads[0].(object)
	var said []string
	for _, m := range thread["comments"].(object)["nodes"].(list) {
		said = append(said, strings.TrimSuffix(m.(object)["body"].(string), "\n\n"+github.Mark))
	}
	if want := []string{"🔍 Can you add a test?", "🔧 Done in " + sha + ". It has a test now."}; !slices.Equal(said, want) || thread["isResolved"] != true {
		t.Errorf("in the thread, closed: %v, there is %q", thread["isResolved"], said)
	}
	if body := o.reviews["100"][2].(object)["body"].(string); !strings.Contains(body, "What was checked") {
		t.Errorf("the first one had not told what was checked, and this one does not either: %s", body)
	}
}

// He writes on the pull request while its review sends the work back: the attempt answers both, and what it says is there once.
func TestAnswersAReviewAndHimAtOnce(t *testing.T) {
	o := ofAnAgent(t)
	o.writing = writing("One thing.", 1)
	o.leaves(100, ofAgent(oneFind))
	o.command("100", "/agent and rename it")
	o.goOn(2 * time.Minute)
	o.works("two", strings.Replace(doneText, `"answer":"Yes"`, `"reply":"Renamed, and it has a test."`, 1))
	o.goOn(2 * time.Minute)
	if got := o.written(100); len(got) != 2 || !strings.HasSuffix(got[1], "Renamed, and it has a test.") || !strings.HasPrefix(got[1], "🔧 Done in ") {
		t.Errorf("the pull request has %q", got)
	}
}

// What an engine from before published, with an answer that it only wrote down, is not published now.
func TestSaysNothingOfBefore(t *testing.T) {
	o := ofAnAgent(t)
	o.writing = writing("One thing.", 1)
	o.leaves(100, ofAgent(oneFind))
	o.goOn(2 * time.Minute)
	o.works("two", strings.Replace(doneText, `"answer":"Yes"`, `"reply":"It has a test."`, 1))
	o.goOn(time.Minute)
	if len(o.written(100)) != 1 {
		t.Fatalf("the pull request has %q", o.written(100))
	}
	for _, without := range []string{`"spoken"`, `"explained"`} {
		path := filepath.Join(o.data(), "journal.jsonl")
		raw, err := os.ReadFile(path)
		o.must(err)
		lines := slices.DeleteFunc(strings.SplitAfter(string(raw), "\n"), func(l string) bool { return strings.Contains(l, without) })
		o.must(os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600))
		o.engine()
		o.goOn(3 * time.Minute)
		if len(o.written(100)) != 1 || len(o.sent("100")) != 1 || slices.ContainsFunc(o.journal(), func(e journal.Event) bool { return e.What == journal.Spoken && without == `"spoken"` }) {
			t.Errorf("without %s, the pull request has %q and %q", without, o.written(100), o.sent("100"))
		}
	}
}

// reads gives a file of what the reviewer of the 100 is given.
func reads(o *office, name string) string {
	o.Helper()
	space, err := o.e.reviews.Read(o.e.config.Repos[0], 100)
	o.must(err)
	raw, err := os.ReadFile(filepath.Join(space.InputDir, name))
	o.must(err)
	return string(raw)
}

// The small problems of a review go back to the agent too, once, before he is told anything. It may leave them as they are, and says why.
func TestSmallProblemsGoBackOnce(t *testing.T) {
	o := ofAnAgent(t)
	small := strings.Replace(oneFind, "medium", "low", 1)
	o.writing = writing("One thing.", 1)
	o.leaves(100, ofAgent(small))
	o.goOn(2 * time.Minute)
	l := o.launches[len(o.launches)-1]
	if l.name != "desk widgets#7 i2" || !strings.Contains(l.brief, "It has no test") || len(o.notices) != 1 {
		t.Fatalf("launched %q, and he is told %q", l.name, o.notices)
	}
	o.now = o.now.Add(second)
	o.left(strings.Replace(doneText, `"answer":"Yes"`, `"reply":"The test is in b_test.go."`, 1))
	o.session(o.newest(), "done", "idle")
	o.goOn(3 * time.Minute)
	if o.wrote(key, "started published started stopped published spoken explained"); o.last(journal.Explained) != "The test is in b_test.go." {
		t.Errorf("it explains %q", o.last(journal.Explained))
	}
	if got := o.written(100); len(got) != 1 || got[0] != "🔧 The test is in b_test.go." {
		t.Errorf("the pull request has %q", got)
	}
	given := reads(o, "issue.md")
	if l = o.launches[len(o.launches)-1]; l.name != "desk-review widgets#100 r2" || !strings.Contains(given, "The test is in b_test.go.") {
		t.Fatalf("launched %q, or it is not told the answer", l.name)
	}
	o.leaves(100, ofAgent(strings.Replace(small, "full", "incremental", 1)))
	o.goOn(2 * time.Minute)
	if o.labels(100) != "automerge" || o.labels(7) != "implemented" {
		t.Errorf("labels %q and %q", o.labels(100), o.labels(7))
	}
}

// The reviewer had a doubt that only he could settle. With his answer the code may stay as it is: the reviewer looks at it again knowing it, and he is
// not asked for anything else.
func TestAnswerThatChangesNoCode(t *testing.T) {
	o := ofAnAgent(t)
	o.writing = writing("One thing.", 1)
	o.leaves(100, ofAgent(oneFind))
	o.goOn(2 * time.Minute)
	o.question("In a year?")
	o.goOn(time.Minute)
	o.say("Yes, in a year", Send)
	o.goOn(time.Minute)
	o.now = o.now.Add(second)
	o.left(strings.Replace(doneText, `"answer":"Yes"`, `"answer":"It stays","reply":"The owner says a year."`, 1))
	o.session(o.newest(), "done", "idle")
	o.goOn(3 * time.Minute)
	o.wrote(key, "started published started asking stopped commented needs-you said heard resumed answered stopped published")
	o.wrote("widgets!100", "review-requested reviewing reviewed review-posted review-back review-requested reviewing")
	l := o.launches[len(o.launches)-1]
	if l.name != "desk-review widgets#100 r2" || o.labels(7) != "implemented" || o.labels(100) != "reviewing" {
		t.Fatalf("launched %q, with the labels %q and %q", l.name, o.labels(7), o.labels(100))
	}
	for _, knows := range []string{"Yes, in a year", "It has no test"} {
		if !strings.Contains(l.brief, knows) {
			t.Errorf("the reviewer is not told %q", knows)
		}
	}
	// With nothing new from him, the two of them do not go on alone.
	o.leaves(100, ofAgent(strings.Replace(oneFind, "full", "incremental", 1)))
	o.goOn(2 * time.Minute)
	o.now = o.now.Add(second)
	o.left(strings.Replace(doneText, `"answer":"Yes"`, `"reply":"It is a year."`, 1))
	o.session(o.newest(), "done", "idle")
	o.goOn(2 * time.Minute)
	if got := o.last(journal.NeedsYou); got != "The agent changed nothing after the review. Its reply:\n\nIt is a year." {
		t.Errorf("it asks %q", got)
	}
}

// One that would merge does not if the CI is red before it goes out.
func TestCIAfterTheVerdict(t *testing.T) {
	o := reviewed(t)
	p := o.mine(nil)
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	o.leaves(9, nothing)
	o.pass(5*second, false)
	if x := o.e.review(own); x.Record.Verdict != journal.Automerge {
		t.Fatalf("got %+v", x.Record)
	}
	p["statusCheckRollup"] = list{object{"__typename": "CheckRun", "name": "test", "status": "COMPLETED", "conclusion": "FAILURE"}}
	o.goOn(2 * time.Minute)
	if o.labels(9) != "needs-you" || len(o.launches) != 1 {
		t.Errorf("labels %q, and launched %d", o.labels(9), len(o.launches))
	}
	o.wrote(own, "reviewing reviewed reviewed review-posted")
}

// The first reviewer that leaves nothing of use is followed by another one, and the second by a notice.
func TestReviewerTriesTwice(t *testing.T) {
	for _, x := range []struct {
		name, journal, why string
		ends               func(o *office)
	}{
		{"it ends", "reviewing review-invalid reviewing reviewed", "The reviewer ended", func(o *office) {
			o.session(fmt.Sprint("s", len(o.launches)), "done", "")
		}},
		{"it is late", "reviewing review-invalid reviewing reviewed", "The reviewer", func(o *office) { o.goOn(31 * time.Minute) }},
		{"it is no result", "reviewing review-invalid reviewing review-invalid reviewed", "The reviewer wrote an invalid result", func(o *office) { o.leaves(9, "{}") }},
		{"its copies are gone", "reviewing review-invalid reviewing review-invalid reviewed", "The reviewer wrote an invalid result", func(o *office) {
			o.must(os.RemoveAll(filepath.Join(o.data(), "reviews")))
			o.leaves(9, nothing)
		}},
		{"it cannot be read", "reviewing review-invalid reviewing reviewed", desk.WhyUnreadable, func(o *office) {
			o.leaves(9, nothing)
			temp, err := claude.ReviewTemp(o.temp, aRepo, 9)
			o.must(err)
			o.must(os.Remove(filepath.Join(temp, config.ReviewFile)))
			o.must(os.Mkdir(filepath.Join(temp, config.ReviewFile), 0o700))
		}},
		{"it does not start", "reviewing error review-invalid reviewing error reviewed", "", func(o *office) {}},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := reviewed(t)
			o.mine(nil)
			if x.name == "it does not start" {
				o.fails = "claude --bg"
			}
			o.pass(0, true)
			for range 2 {
				o.goOn(30 * second)
				x.ends(o)
				o.goOn(time.Minute)
			}
			o.goOn(2 * time.Minute)
			o.wrote(own, x.journal+" review-posted")
			if o.labels(9) != "needs-you" || strings.Contains(fmt.Sprint(o.sessions), "working") || len(o.written(9)) != 1 || len(o.notices) != 1 || !strings.Contains(o.last(journal.Reviewed), x.why) {
				t.Errorf("labels %q, %d alive, it writes %q, tells %q and has %s", o.labels(9), o.alive(), o.written(9), o.notices, o.last(journal.Reviewed))
			}
		})
	}
}

func TestCopiesThatFail(t *testing.T) {
	o := reviewed(t)
	o.mine(nil)
	o.fails = "fetch"
	o.pass(0, true)
	o.goOn(3 * time.Minute)
	o.launched()
	o.wrote(own, "error error error error")
	o.goOn(2 * time.Minute)
	o.wrote(own, "error error error error error reviewed review-posted")
	if len(o.notices) != 1 || !strings.Contains(o.last(journal.Reviewed), "no luck") {
		t.Errorf("he is told %q", o.notices)
	}
}

// Its branch got a commit after the lists were read: it is no failure.
func TestPullThatMoved(t *testing.T) {
	o := reviewed(t)
	p := o.mine(nil)
	before := p["headRefOid"]
	o.pushes(p)
	after := p["headRefOid"]
	p["headRefOid"] = before
	o.pass(0, true)
	o.wrote(own, "")
	if len(o.problems()) != 0 {
		t.Errorf("the board says %q", o.problems())
	}
	p["headRefOid"] = after
	o.pass(time.Minute, true)
	o.launched("desk-review widgets#9 r1")
}

// Whatever step it falls in, there is one review, one notice of it on GitHub and one reviewer.
func TestFallAroundAReview(t *testing.T) {
	for _, command := range []string{"claude --bg", "claude -p", "--method POST repos/dana/widgets/pulls/9/reviews", "pr edit 9 -R dana/widgets --add-label=agent:reviewing", "pr edit 9 -R dana/widgets --add-label=agent:needs-you"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, after it: %v", command, after), func(t *testing.T) {
				o := reviewed(t)
				o.mine(nil)
				o.writing = writing("One thing.", 1)
				o.falls(command, after)
				o.pass(0, true)
				if len(o.launches) > 0 {
					o.leaves(9, oneFind)
				}
				o.goOn(2 * time.Minute)
				o.goOnAfterFall(3 * time.Minute)
				if s := o.sessions[len(o.sessions)-1:]; len(s) > 0 && s[0].(object)["state"] == "working" {
					o.leaves(9, oneFind)
				}
				o.goOnAfterFall(2 * time.Minute)
				o.saysSent("9", "COMMENTED One thing. (1)")
				if o.labels(9) != "needs-you" {
					t.Errorf("labels %q", o.labels(9))
				}
			})
		}
	}
}

// With its journal lost, what was reviewed is known by its marks, and it is not reviewed again.
func TestReviewsOfALostJournal(t *testing.T) {
	o := reviewed(t)
	p := o.mine(nil)
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.leaves(9, oneFind)
	o.goOn(2 * time.Minute)
	posted := o.reviews["9"][0].(object)
	p["reviews"] = list{object{"author": object{"login": "dana"}, "body": posted["body"], "submittedAt": posted["submitted_at"]}}
	o.must(os.Remove(filepath.Join(o.data(), "journal.jsonl")))
	o.engine()
	o.fails = "gh pr view 9"
	o.pass(time.Minute, true)
	o.wrote(own, "")
	o.fails = ""
	o.goOn(3 * time.Minute)
	o.wrote(own, "reviewed")
	o.launched("desk-review widgets#9 r1")
	if x := o.e.review(own); x.Stage != desk.ReviewNeedsYou || len(x.Log.Review.Records[0].Open) != 1 {
		t.Errorf("got %+v", x)
	}
}

// Once it is merged nothing of it stays here, but what is written down.
func TestEndOfAReview(t *testing.T) {
	o := reviewed(t)
	p := o.mine(nil)
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	o.leaves(9, nothing)
	o.goOn(2 * time.Minute)
	x := o.e.review(own)
	if s, err := o.e.reviews.Read(x.Repo, 9); s == nil || err != nil {
		t.Fatalf("there are no copies: %v", err)
	}
	with(p, object{"state": "MERGED", "mergedAt": o.now.Format(time.RFC3339)})
	o.inside = "s1"
	o.goOn(2 * time.Minute)
	o.wrote(own, "reviewing reviewed review-posted") // she is still in its session
	o.inside = ""
	o.goOn(2 * time.Minute)
	o.wrote(own, "reviewing reviewed review-posted review-closed")
	if s, err := o.e.reviews.Read(x.Repo, 9); s != nil || err != nil {
		t.Errorf("there is %v, %v", s, err)
	}
	if d := o.last(journal.ReviewClosed); !strings.Contains(d, `"agreed":true`) || !strings.Contains(d, `"state":"MERGED"`) {
		t.Errorf("it writes %s", d)
	}
}

// Nothing is said of a review on one that was merged before it went out, nor does it count as one that the owner has seen.
func TestMergedBeforeItsReviewGoesOut(t *testing.T) {
	o := reviewed(t)
	p := o.mine(nil)
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	o.leaves(9, nothing)
	o.pass(5*second, false)
	with(p, object{"state": "MERGED", "mergedAt": o.now.Format(time.RFC3339)})
	o.goOn(2 * time.Minute)
	o.wrote(own, "reviewing reviewed review-closed")
	o.saysSent("9")
	if d := o.last(journal.ReviewClosed); len(o.notices) != 0 || !strings.Contains(d, `"agreed":null`) {
		t.Errorf("he is told %q, and it writes %s", o.notices, d)
	}
}

func TestDraftOfOneThatWasClosed(t *testing.T) {
	o := reviewed(t)
	p := o.eves()
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.leaves(21, oneFind)
	o.pass(5*second, false)
	p["state"] = "CLOSED"
	o.asks, o.closed = list{}, list{p}
	o.goOn(2 * time.Minute)
	o.wrote(theirs, "review-asked theirs reviewing reviewed review-closed")
	if len(o.notices) != 0 {
		t.Errorf("he is told %q", o.notices)
	}
}

// With one session at a time, a review goes before an issue that is to begin. With two, both go.
func TestAReviewGoesFirst(t *testing.T) {
	o := newOffice(t)
	o.reviewed = true
	two := o.config
	o.config = strings.Replace(two, `"owner"`, `"sessions":1,"owner"`, 1)
	o.engine()
	o.mine(nil)
	o.goOn(2 * time.Minute)
	o.launched("desk-review widgets#9 r1")
	if o.labels(7) != "implement" {
		t.Errorf("the issue has %q", o.labels(7))
	}
	o.write("config.json", "%s", two)
	o.pass(time.Minute, true)
	o.pass(5*second, true)
	o.launched("desk-review widgets#9 r1", "widgets#7 i1")
}

// A list may still have no label just after the engine puts one: the owner has not taken it off.
func TestLateListOfPulls(t *testing.T) {
	o := newOffice(t)
	o.reviewed = true
	o.engine()
	o.pass(0, true)
	o.works("one", doneText)
	for o.last(journal.ReviewRequested) == "" {
		o.pass(15*second, true)
	}
	with(o.on("100"), object{"labels": list{}})
	o.pass(15*second, true)
	o.wrote("widgets!100", "review-requested reviewing")
}

// A reviewer of which nothing is known is stopped, if it is of a repo that is set up here.
func TestStrayReviewers(t *testing.T) {
	o := reviewed(t)
	for id, name := range map[string]string{"s1": "desk-review widgets#30 r1", "s2": "desk-review gears#30 r1"} {
		o.sessions = append(o.sessions, object{"id": id, "name": name, "state": "working", "status": "busy", "kind": "background", "sessionId": "0a1b2c3d-1111-4222-8333-00000000000" + id[1:], "startedAt": o.now.UnixMilli()})
	}
	o.goOn(2 * time.Minute)
	for _, s := range o.sessions {
		if s := s.(object); (s["state"] == "stopped") != (s["id"] == "s1") {
			t.Errorf("%s is %s", s["name"], s["state"])
		}
	}
}

// A text that cannot go out is asked for once more, with why. If that one cannot either, the review counts all the same.
func TestTextThatCannotGoOut(t *testing.T) {
	o := reviewed(t)
	o.mine(nil)
	o.writing = "{}"
	o.write("nuances/default.md", "%s", strings.Repeat("x", 9000))
	o.pass(0, true)
	o.leaves(9, oneFind)
	o.goOn(2 * time.Minute)
	if len(o.prompts) != 2 || o.prompts[1] == o.prompts[0] || o.labels(9) != "needs-you" {
		t.Errorf("it is asked %d times, and the labels are %q", len(o.prompts), o.labels(9))
	}
	if p := o.problems(); len(p) != 1 || !strings.Contains(p[0], "are over 8 KB") {
		t.Errorf("of the nuances that are of no use the board says %q", p)
	}
	o.launched("desk-review widgets#9 r1")
	o.wrote(own, "reviewing reviewed review-posted")
	o.saysSent("9")

	o.eves()
	o.goOn(time.Minute)
	o.leaves(21, oneFind)
	o.goOn(2 * time.Minute)
	if x := o.e.onBoard(theirs); x.Draft != nil || x.Unposted == "" {
		t.Errorf("the board has %+v", x)
	}
	o.is(Gone)(o.e.postDraft(theirs, "x", github.CommentOnly, nil))
	o.is(Gone)(o.e.mark(theirs))
}

// When the reviewer of another person's pull request gives up, only the board says so.
func TestGivesUpOnAnother(t *testing.T) {
	o := reviewed(t)
	o.eves()
	o.pass(0, true)
	for range 2 {
		o.leaves(21, "{}")
		o.goOn(time.Minute)
	}
	o.goOn(2 * time.Minute) // `reviewing` fails if something is changed there
	o.wrote(theirs, "review-asked theirs reviewing review-invalid reviewing review-invalid reviewed")
	if len(o.notices) != 1 || len(o.launches) != 2 {
		t.Errorf("he is told %q", o.notices)
	}
	o.pushes(o.on("21"))
	o.goOn(time.Minute)
	o.is(Asked)(o.e.askReview(theirs))
	o.goOn(time.Minute)
	o.launched("desk-review widgets#21 r1", "desk-review widgets#21 r1", "desk-review widgets#21 r2")
	if d := o.last(journal.Reviewing); !strings.Contains(d, `"full"`) { // nobody has read what there was
		t.Errorf("it writes %s", d)
	}
}

// One that he asks for again after its second round could not be done is of that round, and goes on from the first.
func TestAsksAgainAfterAGiveUp(t *testing.T) {
	o := talked(t)
	for range 2 {
		o.leaves(21, "{}")
		o.goOn(time.Minute)
	}
	o.is(Asked)(o.e.askReview(theirs))
	o.goOn(time.Minute)
	if d := o.last(journal.Reviewing); len(o.launches) != 4 || o.launches[3].name != "desk-review widgets#21 r2" || !strings.Contains(d, `"incremental"`) {
		t.Errorf("launched %d, and it writes %s", len(o.launches), d)
	}
}

// What was found in a commit that is not the last one does not go out: the new one is reviewed, from what was found.
func TestCommitDuringAReview(t *testing.T) {
	o := reviewed(t)
	p := o.mine(nil)
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.pushes(p)
	o.leaves(9, oneFind)
	o.goOn(2 * time.Minute)
	o.saysSent("9")
	o.launched("desk-review widgets#9 r1", "desk-review widgets#9 r2")
	if b := o.launches[1].brief; !strings.Contains(b, "It has no test") || o.labels(9) != "reviewing" {
		t.Errorf("labels %q, and it is told %s", o.labels(9), b)
	}
}

// Whatever the reviewer says, one that changes what is protected, or the rules of the reviews, is for the owner to merge.
func TestProtectedPathsAskForHim(t *testing.T) {
	for _, path := range []string{"vercel.json", "REVIEW.md"} {
		t.Run(path, func(t *testing.T) {
			o := reviewed(t)
			o.pushes(o.mine(nil), path)
			o.writing = writing("All good.", 0)
			o.pass(0, true)
			o.leaves(9, nothing)
			o.goOn(2 * time.Minute)
			if o.labels(9) != "needs-you" || !strings.Contains(o.last(journal.Reviewed), "`"+path+"`") {
				t.Errorf("labels %q, and it writes %s", o.labels(9), o.last(journal.Reviewed))
			}
		})
	}
}

// With no more rounds a red CI is for him, and nobody reviews it.
func TestRedCIInTheLastRound(t *testing.T) {
	o := newOffice(t)
	o.reviewed = true
	o.config = strings.Replace(o.config, `"protected":`, `"review":{"maxRounds":1},"protected":`, 1)
	o.engine()
	o.pass(0, true)
	o.works("one", doneText)
	for len(o.pulls) == 0 {
		o.pass(15*second, true)
	}
	o.on("100")["statusCheckRollup"] = list{object{"__typename": "CheckRun", "name": "lint", "status": "COMPLETED", "conclusion": "FAILURE"}}
	o.goOn(3 * time.Minute)
	o.launched("widgets#7 i1")
	if all := o.written(100); o.labels(100) != "needs-you" || len(all) != 1 || !strings.Contains(all[0], "CI is failing: lint, so the pull request was not reviewed") {
		t.Errorf("labels %q, and it says %q", o.labels(100), all)
	}
}

// One of an agent whose CI is red goes back to it with no review.
func TestBackForARedCI(t *testing.T) {
	o := newOffice(t)
	o.reviewed = true
	o.engine()
	o.pass(0, true)
	o.works("one", doneText)
	for len(o.pulls) == 0 {
		o.pass(15*second, true)
	}
	o.on("100")["statusCheckRollup"] = list{object{"__typename": "CheckRun", "name": "lint", "status": "COMPLETED", "conclusion": "FAILURE"}}
	o.goOn(3 * time.Minute)
	if o.launched("widgets#7 i1", "widgets#7 i2"); t.Failed() {
		t.FailNow()
	}
	if !strings.Contains(o.launches[1].brief, "lint") || !strings.Contains(o.last(journal.ReviewBack), `"ci"`) {
		t.Errorf("it writes %s, and the brief is %s", o.last(journal.ReviewBack), o.launches[1].brief)
	}
}

// He merges from the board what he sees there and nothing else, and with what GitHub lets.
func TestMergesFromTheBoard(t *testing.T) {
	o := ofAnAgent(t)
	o.leaves(100, ofAgent(nothing))
	o.goOn(2 * time.Minute)
	pull := o.on("100")
	refuses := func(what, sha, why string) {
		t.Helper()
		if err := o.e.merge("widgets!100", sha); err != Refused(why) || pull["state"] != "OPEN" {
			t.Errorf("%s: %v, and it is %s", what, err, pull["state"])
		}
	}
	saw := pull["headRefOid"].(string)
	refuses("another commit", strings.Repeat("a", 40), "There is a new commit since you looked at it")
	o.forbids = "X Pull request dana/widgets#100 is not mergeable: the base branch policy prohibits the merge.\nAdd the `--admin` flag."
	refuses("a rule of its branch", saw, "GitHub does not merge it: the base branch policy prohibits the merge")
	pull["statusCheckRollup"] = list{object{"__typename": "CheckRun", "name": "test", "status": "COMPLETED", "conclusion": "FAILURE"}}
	refuses("its CI went red", saw, "Its CI is red")
	pull["statusCheckRollup"], o.forbids = list{}, ""
	pull["mergeable"] = "CONFLICTING"
	refuses("something merged before it touches the same", saw, "It has conflicts with main")
	pull["mergeable"] = "MERGEABLE"
	o.goOn(2 * time.Minute)
	// GitHub did it, and the answer was lost.
	o.breaks = func(line string) (bool, bool) { return strings.HasPrefix(line, "gh pr merge"), true }
	if err := o.e.merge("widgets!100", saw); err != nil || pull["state"] != "MERGED" {
		t.Errorf("%v, and it is %s", err, pull["state"])
	}
	o.breaks = nil
	o.goOn(time.Minute)
	if r := o.e.onBoard("widgets!100"); r != nil {
		t.Errorf("it is still there: %+v", r)
	}
}

// He merges it with what the board says, before the review goes out to GitHub: he saw it, and they agree.
func TestMergesAtOnce(t *testing.T) {
	o := ofAnAgent(t)
	o.leaves(100, ofAgent(nothing))
	for range 20 {
		if o.pass(5*second, false); o.e.offersMerge("widgets!100") {
			break
		}
	}
	if o.last(journal.ReviewPosted) != "" {
		t.Fatal("it is out already")
	}
	o.must(o.e.merge("widgets!100", o.on("100")["headRefOid"].(string)))
	o.goOn(2 * time.Minute)
	if d := o.last(journal.ReviewClosed); !strings.Contains(d, `"agreed":true`) {
		t.Errorf("it writes %s", d)
	}
}

func TestMergesNothingOfOthers(t *testing.T) {
	o := drafted(t)
	if err := o.e.merge(theirs, o.on("21")["headRefOid"].(string)); err != Refused("It is not ready to merge any more") {
		t.Errorf("one of another person: %v", err)
	}
}
