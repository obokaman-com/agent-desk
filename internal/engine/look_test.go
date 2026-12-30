package engine

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/only"
)

type (
	object = map[string]any
	list   = []any
)

// computer is all that a Look reads, invented: the home of dana, and what gh and claude answer there. Dana has an issue in the hands of an agent, a
// pull request that waits for a reviewer, and one of eve to review in a repo that is not configured.
type computer struct {
	*testing.T
	home   string
	temp   string
	config string

	mu       sync.Mutex
	issues   list
	pulls    list
	asks     list // the ones that ask for her review
	reviewed list // the ones of others that she reviewed
	answers  list // what others say on hers
	sessions list
	refs     map[string]string // the reservations, by their name whole
	fails    string            // a command that has this fails
	ran      []string          // the commands
}

const working = `{"repos":[{"name":"dana/widgets","path":"/w/widgets"}],"owner":"dana","model":"opus"}`

func newComputer(t *testing.T) *computer {
	c := &computer{T: t, home: t.TempDir(), config: working}
	temp, err := os.MkdirTemp(filepath.Dir(claude.TempRoot()), "w") // Claude Code takes no long one
	c.must(err)
	t.Cleanup(func() { os.RemoveAll(temp) })
	c.temp = temp
	c.issues = list{c.issue(7, "agent:implementing")}
	c.pulls = list{c.pull("dana/widgets", 9, "dana", object{"labels": list{object{"name": "agent:review"}}})}
	c.asks = list{c.asked(c.pull("eve/gears", 5, "eve", nil))}
	c.sessions = list{object{
		"id": "s1", "name": "desk widgets#7 i1", "state": "working", "status": "busy", "kind": "background", "sessionId": aUUID, "startedAt": opened.UnixMilli(),
	}}
	c.worktree(7)
	c.write("workspaces/widgets/7/a.go", "package a\n")
	c.event("widgets#7", "started", "")
	c.event("widgets!9", "review-requested", "c9")
	return c
}

// worktree writes what is known of the one of an issue, and not its folder.
func (c *computer) worktree(n int) {
	c.write(fmt.Sprintf("workspaces/widgets/%d.json", n), `{"issue":%d,"dir":"%s/workspaces/widgets/%[1]d","gitDir":"/w/widgets/.git/worktrees/%[1]d","gitFile":"x",`+
		`"branch":"agent/%[1]d-x","attempt":1,"startSha":"0123456789012345678901234567890123456789","createdAt":"%[3]s","published":null}`, n, c.data(), opened.Format(inJournal))
}

func (c *computer) data() string { return filepath.Join(c.home, ".agent-desk") }

func (c *computer) write(name, format string, args ...any) {
	c.Helper()
	path := filepath.Join(c.data(), name)
	c.must(os.MkdirAll(filepath.Dir(path), 0o755))
	c.must(os.WriteFile(path, fmt.Appendf(nil, format, args...), 0o644))
}

func (c *computer) must(err error) {
	c.Helper()
	if err != nil {
		c.Fatal(err)
	}
}

func (c *computer) event(key, what, detail string) {
	path := filepath.Join(c.data(), "journal.jsonl")
	before, _ := os.ReadFile(path)
	c.write("journal.jsonl", "%s"+`{"at":"%s","key":"%s","attempt":1,"what":"%s","detail":%q}`+"\n", before, opened.Add(time.Minute).Format(inJournal), key, what, detail)
}

func (c *computer) issue(n int, label string) object {
	return object{
		"number": n, "title": fmt.Sprintf("Issue %d", n), "body": "", "url": "", "author": object{"login": "dana"}, "createdAt": opened.Format(inJournal),
		"labels": list{object{"name": label}}, "assignees": list{}, "comments": list{},
	}
}

func (c *computer) pull(repo string, n int, author string, more object) object {
	p := object{
		"number": n, "url": fmt.Sprintf("https://github.com/%s/pull/%d", repo, n), "headRefName": "fix", "state": "OPEN", "mergedAt": nil, "createdAt": opened.Format(inJournal),
		"isCrossRepository": false, "statusCheckRollup": nil, "headRefOid": fmt.Sprintf("c%d", n), "baseRefName": "main", "isDraft": false, "author": object{"login": author},
		"title": fmt.Sprintf("Pull %d", n), "body": "", "labels": list{}, "repository": object{"nameWithOwner": repo},
	}
	maps.Copy(p, more)
	return p
}

func nodes(of ...any) object { return object{"nodes": append(list{}, of...)} }

// asked is a pull request as the search gives it.
func (c *computer) asked(p object) object {
	for _, name := range []string{"labels", "commits", "timelineItems", "latestOpinionatedReviews", "head", "talk", "pushes"} {
		p[name] = nodes()
	}
	return p
}

func (c *computer) run(x host.Command) (host.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	line := filepath.Base(x.Name) + " " + strings.Join(x.Args, " ")
	c.ran = append(c.ran, line)
	if c.fails != "" && strings.Contains(line, c.fails) {
		return host.Result{Code: 1, Stderr: "no luck"}, nil
	}
	var out any
	page := with(nodes(), object{"pageInfo": object{"hasNextPage": false, "endCursor": nil}})
	switch {
	case strings.HasPrefix(line, "claude agents"):
		out = c.sessions
	case strings.HasPrefix(line, "ps "):
		return host.Result{Stdout: "/sbin/launchd\n"}, nil
	case strings.HasPrefix(line, "gh issue list -R dana/widgets"):
		out = c.issues
	case strings.HasPrefix(line, "gh pr list -R dana/widgets"):
		out = c.pulls
	case strings.HasPrefix(line, "gh issue list"), strings.HasPrefix(line, "gh pr list"), strings.Contains(line, "/comments"):
		out = list{}
	case strings.Contains(line, "review-requested:@me"):
		out = object{"data": object{"search": with(nodes(c.asks...), object{"issueCount": len(c.asks)}), "reviewed": with(nodes(c.reviewed...), object{"pageInfo": page["pageInfo"]})}}
	case strings.Contains(line, "author:@me"):
		out = object{"data": object{"search": with(nodes(c.answers...), object{"pageInfo": page["pageInfo"]})}}
	case strings.Contains(line, "/git/matching-refs/"):
		all := list{}
		for ref, commit := range c.refs {
			if strings.HasPrefix(line, "gh api --paginate --slurp repos/dana/widgets/") && strings.HasPrefix(ref, "refs/"+line[strings.Index(line, "agent-desk/"):]) {
				all = append(all, object{"ref": ref, "object": object{"sha": commit}})
			}
		}
		out = list{all}
	case strings.HasPrefix(line, "gh repo view eve/gears"):
		out = object{"defaultBranchRef": object{"name": "trunk"}}
	case strings.HasPrefix(line, "gh pr view 6 -R eve/gears"):
		out = c.pull("eve/gears", 6, "eve", nil)
	case strings.Contains(line, "/events"):
		out = list{list{object{"event": "labeled", "label": object{"name": "agent:review"}, "actor": object{"login": "dana"}, "created_at": opened.Format(inJournal)}}}
	case strings.HasPrefix(line, "gh pr view"):
		out = object{"comments": list{}, "reviews": list{}}
	default:
		return host.Result{}, errors.New("nobody answers " + line)
	}
	raw, err := json.Marshal(out)
	return host.Result{Stdout: string(raw)}, err
}

func with(o, more object) object {
	maps.Copy(o, more)
	return o
}

func (c *computer) look() *Look {
	read := func() (config.Config, error) { return config.Parse([]byte(c.config), c.home) }
	first, err := read()
	c.must(err)
	return NewLook(Sources{
		Run: only.Reads(c.run, "/x/claude"), Claude: "/x/claude", Home: c.home, Temp: c.temp, Config: read,
		Now: func() time.Time { return opened.Add(5 * time.Minute) },
	}, first)
}

// shown is a board in short: its rows, each with its turn, and its problems but for the one that is always there.
func shown(t *testing.T, state []byte) (rows, problems []string) {
	t.Helper()
	var s struct {
		Problems []string
		Rows     []struct{ ID, Turn, Title string }
	}
	if err := json.Unmarshal(state, &s, json.MatchCaseInsensitiveNames(true)); err != nil || strings.Contains(string(state), "\n") {
		t.Fatalf("%v, of %s", err, state)
	}
	if len(s.Problems) == 0 || s.Problems[0] != "This board only looks. To do something, use the other one." {
		t.Errorf("it does not say that it only looks: %q", s.Problems)
	}
	for _, r := range s.Rows {
		rows = append(rows, r.ID+" "+r.Turn)
	}
	slices.Sort(rows)
	return rows, s.Problems[1:]
}

func (c *computer) shows(state []byte, rows string, problems ...string) {
	c.Helper()
	got, said := shown(c.T, state)
	if strings.Join(got, ", ") != rows || !slices.Equal(said, problems) {
		c.Errorf("got %q, with %q\nwant %s, with %q", got, said, rows, problems)
	}
}

const allRows = "gears!5 start, widgets!9 waiting, widgets#7 agent"

func TestLook(t *testing.T) {
	c := newComputer(t)
	c.shows(c.look().Pass(true), allRows)
}

func TestAReadThatFailsKeepsTheLast(t *testing.T) {
	for _, x := range []struct{ name, fails, says string }{
		{"a repo", "issue list", `Could not read dana/widgets on GitHub: "gh issue list" failed (code 1): no luck`},
		{"what is asked for", "review-requested:@me", `Could not read the review requests on GitHub: "gh api graphql" failed (code 1): no luck`},
		{"what others say", " author:@me", `Could not read the reviews of your pull requests on GitHub: "gh api graphql" failed (code 1): no luck`},
		{"the sessions", "claude agents", `Could not read the Claude sessions: "claude agents" failed (code 1): no luck`},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := newComputer(t)
			l := c.look()
			c.shows(l.Pass(true), allRows)
			c.fails = x.fails
			c.shows(l.Pass(true), allRows, x.says)
			c.fails = ""
			c.shows(l.Pass(true), allRows)
		})
	}
}

func TestADiskThatFailsKeepsTheLast(t *testing.T) {
	c := newComputer(t)
	l := c.look()
	c.shows(l.Pass(true), allRows)
	c.must(os.Rename(filepath.Join(c.data(), "journal.jsonl"), filepath.Join(c.data(), "kept")))
	c.write("journal.jsonl/a", "")
	c.write("workspaces/widgets/8.json", "{")
	rows, problems := shown(t, l.Pass(false))
	if strings.Join(rows, ", ") != allRows || len(problems) != 2 || !strings.HasPrefix(problems[0], "Could not read the journal: ") ||
		!strings.HasPrefix(problems[1], "Could not read the worktrees of dana/widgets: ") {
		t.Errorf("got %q, with %q", rows, problems)
	}
}

const twoRepos = `{"repos":[{"name":"dana/widgets","path":"/w/widgets"},{"name":"dana/gadgets","path":"/w/gadgets"}],"owner":"dana","model":"opus"}`

func TestARepoThatWasNeverRead(t *testing.T) {
	c := newComputer(t)
	c.config, c.fails = twoRepos, "issue list -R dana/gadgets"
	l := c.look()
	says := `Could not read dana/gadgets on GitHub: "gh issue list" failed (code 1): no luck`
	c.shows(l.Pass(true), allRows, says)
	c.shows(l.Pass(false), allRows, says)
}

func TestNothingBeforeARepoIsRead(t *testing.T) {
	c := newComputer(t)
	c.fails = "issue list -R dana/widgets"
	l := c.look()
	c.shows(l.Pass(true), "", `Could not read dana/widgets on GitHub: "gh issue list" failed (code 1): no luck`)
	c.fails = ""
	c.shows(l.Pass(true), allRows)
}

// Nobody asks for her review again, and she approved it: she is mentioned after that.
func TestAMentionBringsBackWhatSheApproved(t *testing.T) {
	c := newComputer(t)
	p := c.asked(c.pull("eve/gears", 5, "eve", nil))
	at := func(minute int) string { return opened.Add(time.Duration(minute) * time.Minute).Format(inJournal) }
	dana := object{"login": "dana", "__typename": "User"}
	p["latestOpinionatedReviews"] = nodes(object{"author": dana, "state": "APPROVED"})
	hers := object{"__typename": "PullRequestReview", "id": "r1", "url": "", "body": "", "submittedAt": at(1), "author": dana}
	p["talk"] = nodes(hers)
	c.asks, c.reviewed = nil, list{p}
	l := c.look()
	c.shows(l.Pass(true), "widgets!9 waiting, widgets#7 agent")
	p["talk"] = nodes(hers, object{"__typename": "MentionedEvent", "id": "m1", "createdAt": at(2), "actor": dana})
	c.shows(l.Pass(true), "gears!5 you, widgets!9 waiting, widgets#7 agent")
}

func TestConfigIsReadWithGitHub(t *testing.T) {
	c := newComputer(t)
	l := c.look()
	l.Pass(true)
	c.config = `{"repos":[],"owner":"dana","model":"opus"}`
	c.shows(l.Pass(false), allRows)
	c.shows(l.Pass(true), "gears!5 start")
	c.config = "{"
	if rows, problems := shown(t, l.Pass(true)); len(rows) != 1 || len(problems) != 1 || !strings.HasPrefix(problems[0], "Could not read config.json: ") {
		t.Errorf("got %q, with %q", rows, problems)
	}
}

// Of what she said on the pull request of an issue nothing is known until it is read, and a review that asks for her says who put the label.
func TestWhatIsReadOfOne(t *testing.T) {
	c := newComputer(t)
	c.issues = list{c.issue(7, "agent:implemented")}
	c.pulls = list{c.pull("dana/widgets", 10, "dana", object{"headRefName": "agent/7-x", "labels": list{object{"name": "agent:review"}}})}
	c.event("widgets!10", "review-requested", "c10")
	l := c.look()
	l.Pass(true)
	if by := l.labelled["widgets!10"]; !l.heard["widgets#7"].Heard || by == nil || by.By != "dana" {
		t.Errorf("got %+v and %+v", l.heard, by)
	}
	c.fails = "pr view 10"
	c.shows(l.Pass(true), "gears!5 start, widgets#7 waiting", `Could not read PR #10 of widgets#7: "gh pr view" failed (code 1): no luck`)
	c.fails = "/events"
	c.shows(l.Pass(true), "gears!5 start, widgets#7 waiting", `Could not read who put agent:review on widgets!10: "gh api --paginate" failed (code 1): no luck`)
	if by := l.labelled["widgets!10"]; by == nil || by.By != "dana" {
		t.Errorf("once it cannot be read: got %+v", by)
	}
}

// One that she added to the board and that no search gives is read by itself.
func TestAddedPull(t *testing.T) {
	c := newComputer(t)
	c.event("gears!6", "review-added", `{"repo":"eve/gears","url":"https://github.com/eve/gears/pull/6"}`)
	l := c.look()
	c.shows(l.Pass(true), "gears!5 start, gears!6 start, widgets!9 waiting, widgets#7 agent")
	c.fails = "pr view 6"
	c.shows(l.Pass(true), "gears!5 start, gears!6 start, widgets!9 waiting, widgets#7 agent", `Could not read gears!6 on GitHub: "gh pr view" failed (code 1): no luck`)
}

// The journal says nothing of it: what was reviewed is only in its comments, and this engine does not bring it back.
func TestLostJournal(t *testing.T) {
	c := newComputer(t)
	c.pulls = append(c.pulls, c.pull("dana/widgets", 11, "dana", object{"labels": list{object{"name": "agent:needs-you"}}}))
	c.shows(c.look().Pass(true), allRows)
	if i := slices.IndexFunc(c.ran, func(line string) bool { return strings.Contains(line, "pr view") }); i >= 0 {
		t.Errorf("it asked for %s", c.ran[i])
	}
}

func TestResults(t *testing.T) {
	c := newComputer(t)
	c.event("widgets!9", "reviewing", `{"sha":"c9","round":1,"mode":"full"}`)
	temp, err := claude.ReviewTemp(c.temp, "dana/widgets", 9)
	c.must(err)
	c.must(os.MkdirAll(temp, 0o755))
	c.must(os.WriteFile(filepath.Join(temp, config.ReviewFile), []byte("a review"), 0o644))
	c.write("workspaces/widgets/7/"+config.OutcomeFile, "a result")
	l := c.look()
	l.Pass(true)
	if l.results["widgets#7"].Text != "a result" || l.results["widgets!9"].Text != "a review" {
		t.Errorf("got %+v", l.results)
	}

	// The other engine has the folder aside while it looks at what is in it.
	c.must(os.MkdirAll(filepath.Join(c.data(), "sealed/widgets"), 0o755))
	c.must(os.Rename(filepath.Join(c.data(), "workspaces/widgets/7"), filepath.Join(c.data(), "sealed/widgets/7")))
	l.Pass(false)
	l.Pass(false)
	if l.results["widgets#7"].Text != "a result" {
		t.Errorf("with its folder aside: %+v", l.results)
	}
}

// disk is everything in the home of the owner: what it is, when it changed and what it has.
func (c *computer) disk() (all []string) {
	c.Helper()
	c.must(filepath.WalkDir(c.home, func(path string, f fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := f.Info()
		if err != nil {
			return err
		}
		what := fmt.Sprint(path, " ", info.Mode(), " ", info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			c.must(err)
			what += " " + string(raw)
		}
		all = append(all, what)
		return nil
	}))
	return all
}

func TestLookWritesNothing(t *testing.T) {
	c := newComputer(t)
	c.write("config.json", "%s", working)
	c.write("workspaces/widgets/7/"+config.OutcomeFile, "a result")
	c.worktree(8)
	c.write("sealed/widgets/8/a.go", "package a\n") // the other engine has it aside
	before := c.disk()
	l := c.look()
	for _, github := range []bool{true, false, true} {
		c.shows(l.Pass(github), allRows+", widgets#8 done")
	}
	if after := c.disk(); !slices.Equal(after, before) {
		t.Errorf("the disk changed:\n%q\n%q", before, after)
	}
}

// GitHub at once, and then two and a half minutes after the last time; the rest every five seconds; and the board only when it is another one.
func TestWatch(t *testing.T) {
	c := newComputer(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		l := c.look()
		start, states := time.Now(), 0
		l.Now = time.Now
		ended := make(chan struct{})
		var last []byte
		go func() {
			l.Watch(ctx, func(state []byte) {
				if slices.Equal(state, last) {
					t.Error("the same board twice")
				}
				last = state
				states++
			})
			close(ended)
		}()
		time.Sleep(6*time.Minute + time.Second)
		stop()
		<-ended
		count := func(what string) (n int) {
			for _, line := range c.ran {
				if strings.HasPrefix(line, what) {
					n++
				}
			}
			return n
		}
		if gh, claude := count("gh issue list"), count("claude agents"); gh != 3 || claude != 73 || time.Since(start) != 6*time.Minute+time.Second {
			t.Errorf("in six minutes GitHub was read %d times, and the sessions %d", gh, claude)
		}
		c.shows(last, allRows)
	})
}

// One after another, a few repos and pull requests take a quarter of a minute, and the engine does nothing else.
func TestGitHubIsReadAtOnce(t *testing.T) {
	c := newComputer(t)
	c.config = strings.Replace(working, `[{`, `[{"name":"dana/gadgets","path":"/w/gadgets"},{`, 1)
	c.issues = list{c.issue(7, "agent:implementing"), c.issue(8, "agent:implementing")}
	c.pulls = list{c.pull("dana/widgets", 17, "dana", object{"headRefName": "agent/7-x"}), c.pull("dana/widgets", 18, "dana", object{"headRefName": "agent/8-x"})}
	c.worktree(8)
	c.event("widgets#8", "started", "")
	l := c.look()
	run := l.Run
	var mu sync.Mutex
	came, both := map[string]int{}, map[string]chan bool{"gh issue list": make(chan bool), "gh pr view": make(chan bool)}
	l.Run = func(x host.Command) (host.Result, error) {
		line := filepath.Base(x.Name) + " " + strings.Join(x.Args, " ")
		for what, two := range both {
			if !strings.HasPrefix(line, what) {
				continue
			}
			mu.Lock()
			if came[what]++; came[what] == 2 {
				close(two)
			}
			mu.Unlock()
			select {
			case <-two:
			case <-time.After(5 * time.Second):
				t.Errorf("%s waits for the one before", line)
			}
		}
		return run(x)
	}
	l.Pass(true)
	if came["gh issue list"] != 2 || came["gh pr view"] != 2 {
		t.Errorf("it read %v", came)
	}
}
