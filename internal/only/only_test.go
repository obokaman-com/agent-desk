package only

import (
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-desk/internal/claude"
	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/host"
	"agent-desk/internal/work"
)

const (
	repo   = "dana/widgets"
	path   = "/x/claude"
	commit = "0123456789012345678901234567890123456789"
)

// Whether a command is run, and with its own arguments.
func passes(t *testing.T, c host.Command) (ran bool) {
	t.Helper()
	_, err := Reads(func(got host.Command) (host.Result, error) {
		ran = true
		if got.Name != c.Name || !slices.Equal(got.Args, c.Args) {
			t.Errorf("%s %q was run as %s %q", c.Name, c.Args, got.Name, got.Args)
		}
		return host.Result{}, nil
	}, path)(c)
	if ran == (err != nil) {
		t.Errorf("%s %q: run: %v, and the error is %v", c.Name, c.Args, ran, err)
	}
	return ran
}

// fake keeps what it is asked to run, and answers what takes each method to its last command.
type fake struct {
	mu     sync.Mutex
	ran    []host.Command
	cursor string // of the next page of every search. "": there is none, and a search gives an error
}

func (f *fake) run(c host.Command) (host.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran = append(f.ran, c)
	out := `{"data":{}}`
	switch line := strings.Join(c.Args, " "); {
	case strings.HasSuffix(line, "viewerDefaultMergeMethod"):
		out = `{"viewerDefaultMergeMethod":"MERGE"}`
	case strings.Contains(line, "query{") && f.cursor != "":
		cursor, _ := json.Marshal(f.cursor)
		page := `{"issueCount":0,"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":` + string(cursor) + `}}`
		out = `{"data":{"search":` + page + `,"reviewed":` + page + `}}`
	case strings.Contains(line, "--head agent/7-x"):
		out = `[{"headRefName":"agent/7-x","isCrossRepository":false,"title":"old","body":"","number":9,"url":"https://github.com/dana/widgets/pull/9"}]`
	case strings.Contains(line, "issue list"):
		comments := strings.Repeat(`,{}`, 100)[1:]
		out = `[{"number":7,"labels":[{"name":"agent:implement"}],"author":{"login":"dana"},"assignees":[],"title":"","body":"","url":"","createdAt":"","comments":[` +
			strings.ReplaceAll(comments, "{}", `{"author":{"login":"eve"},"body":"","id":"","reactionGroups":[]}`) + `]}]`
	case strings.Contains(line, " list "):
		out = "[]"
	case strings.Contains(line, " view "):
		out = `{"comments":[],"reviews":[{"author":{"login":"dana"},"body":"","id":"","reactionGroups":[],"submittedAt":null}]}`
	case strings.Contains(line, "--slurp"):
		out = "[[]]"
	case strings.Contains(line, "ls-tree"):
		out = "go.mod\x00package.json\x00yarn.lock\x00requirements.txt\x00Makefile\x00in/go.mod\x00"
	case strings.Contains(line, "show"):
		out = `{"scripts":{"test":"t"}}`
	case line == "agents --json --all":
		out = "[]"
	}
	return host.Result{Stdout: out}, nil
}

func (f *fake) asked(do func(host.Run)) []host.Command {
	f.ran = nil
	do(f.run)
	return f.ran
}

func (f *fake) github(do func(*github.Client)) []host.Command {
	return f.asked(func(run host.Run) { do(github.New(run, "dana", time.Now)) })
}

// methods makes it an error that a type has one that the test does not know.
func methods[T any](t *testing.T, known ...string) {
	t.Helper()
	for m := range reflect.TypeFor[T]().Methods() {
		if !slices.Contains(known, m.Name) {
			t.Errorf("does %s of %v only read?", m.Name, reflect.TypeFor[T]())
		}
	}
}

// The real commands of every method that writes are refused, and those of the ones that look are not.
func TestOnlyReads(t *testing.T) {
	t.Parallel()
	review := github.Review{SHA: "abc", Event: github.Approve, Body: "Fine", Whole: "Fine", Own: true, Comments: []github.LineComment{{Path: "a.go", Line: 1, Body: "x"}}}
	looks := map[string]func(*github.Client){
		"Snapshot":      func(c *github.Client) { _, _ = c.Snapshot(repo) },
		"Requested":     func(c *github.Client) { _, _ = c.Requested() },
		"Answered":      func(c *github.Client) { _, _ = c.Answered() },
		"Pull":          func(c *github.Client) { _, _ = c.Pull(repo, 9) },
		"History":       func(c *github.Client) { _, _ = c.History(repo, 9) },
		"Feedback":      func(c *github.Client) { _, _ = c.Feedback(repo, 9) },
		"Conversation":  func(c *github.Client) { _, _ = c.Conversation(repo, 9) },
		"MyReviews":     func(c *github.Client) { _, _ = c.MyReviews(repo, 9) },
		"ReviewMarks":   func(c *github.Client) { _, _ = c.ReviewMarks(repo, 9) },
		"DefaultBranch": func(c *github.Client) { _, _ = c.DefaultBranch(repo) },
		"LabelEvent":    func(c *github.Client) { _, _ = c.LabelEvent(repo, 9, "agent:review") },
	}
	refused := map[string]func(*github.Client){
		"SetLabel": func(c *github.Client) {
			_ = c.SetLabel(repo, 7, github.LabelWorking, []github.Label{github.LabelReady}, false)
		},
		"SetPullLabel": func(c *github.Client) {
			_ = c.SetPullLabel(repo, 9, github.PullReviewing, []github.PullLabel{github.PullReview})
		},
		"AddReady":           func(c *github.Client) { _ = c.AddReady(repo, 7, nil) },
		"CreateLabels":       func(c *github.Client) { _ = c.CreateLabels(repo, []string{"agent:review"}) },
		"Assign":             func(c *github.Client) { _ = c.Assign(repo, 7) },
		"React":              func(c *github.Client) { _ = c.React("IC_1") },
		"Say":                func(c *github.Client) { _, _ = c.Say(repo, 9, "Hi") },
		"Comment":            func(c *github.Client) { _ = c.Comment(repo, 7, "Hi", github.OnIssue) },
		"Comment, on a pull": func(c *github.Client) { _ = c.Comment(repo, 9, "Hi", github.OnPull) },
		"EnsurePull": func(c *github.Client) {
			_, _ = c.EnsurePull(repo, github.NewPull{Base: "main", Branch: "agent/8-x", Title: "t"})
		},
		"EnsurePull, one there": func(c *github.Client) {
			_, _ = c.EnsurePull(repo, github.NewPull{Base: "main", Branch: "agent/7-x", Title: "t"})
		},
		"Attach":                func(c *github.Client) { _, _ = c.Attach(repo, "x/9", "Hi", "", nil) },
		"Merge":                 func(c *github.Client) { _ = c.Merge(repo, 9, "abc") },
		"RequestReview":         func(c *github.Client) { _ = c.RequestReview(repo, 9, "eve") },
		"WithdrawReview":        func(c *github.Client) { _ = c.WithdrawReview(repo, 9, "eve") },
		"Review":                func(c *github.Client) { _, _ = c.Review(repo, 9, review) },
		"StartReview":           func(c *github.Client) { _, _, _ = c.StartReview(repo, 9, review) },
		"ReplyIn":               func(c *github.Client) { _ = c.ReplyIn("PRR_7", "PRRT_1", "Right") },
		"SubmitReview":          func(c *github.Client) { _ = c.SubmitReview(repo, 9, 7, github.Approve, "Fine") },
		"DropReview":            func(c *github.Client) { _ = c.DropReview(repo, 9, 7) },
		"SettleThread":          func(c *github.Client) { _ = c.SettleThread("PRRT_1", true) },
		"SettleThread, open":    func(c *github.Client) { _ = c.SettleThread("PRRT_1", false) },
		"ComputerCommit":        func(c *github.Client) { _, _ = c.ComputerCommit(repo, "ab") },
		"Reserve":               func(c *github.Client) { _, _ = c.Reserve(repo, "issue-7", "abc") },
		"TakeOver":              func(c *github.Client) { _ = c.TakeOver(repo, "issue-7", "abc") },
		"Release":               func(c *github.Client) { _ = c.Release(repo, "issue-7", "abc") },
		"HolderOf, a read":      func(c *github.Client) { _, _ = c.HolderOf(repo, "issue-7") },
		"MissingLabels, a read": func(c *github.Client) { _, _ = c.MissingLabels(repo) }, // and one more, for what is only done by who acts
		"Reviewers, a read too": func(c *github.Client) { _, _ = c.Reviewers(repo) },
		"MyRepos, also a read":  func(c *github.Client) { _, _ = c.MyRepos(true) },
	}
	var known []string
	for _, all := range []map[string]func(*github.Client){looks, refused} {
		for name := range all {
			name, _, _ = strings.Cut(name, ",")
			known = append(known, name)
		}
	}
	methods[*github.Client](t, known...)
	methods[*claude.Client](t, "List", "Ask", "Read", "Launch", "LaunchReview", "Stop", "Remove", "Clean", "CleanReview")

	f := &fake{}
	var fine []host.Command
	for name, do := range looks {
		all := f.github(do)
		if want := map[string]int{"Snapshot": 5, "Feedback": 3}[name]; len(all) != max(want, 1) {
			t.Errorf("%s: %d commands", name, len(all))
		}
		fine = append(fine, all...)
	}
	// Of a method that writes, only what it reads before may pass, and only these two do.
	before := map[string][]string{"Say": nil, "Comment": {"issue view 7 -R dana/widgets --json comments"}, "Review": {"api --paginate --slurp repos/dana/widgets/pulls/9/reviews"}}
	for name, do := range refused {
		all := f.github(do)
		var passed []string
		for _, c := range all {
			if passes(t, c) {
				passed = append(passed, strings.Join(c.Args, " "))
			}
		}
		if !slices.Equal(passed, before[name]) || len(all) == len(passed) {
			t.Errorf("%s: %d commands, and these pass: %q", name, len(all), passed)
		}
	}
	fine = append(fine, f.github(func(c *github.Client) { _, _ = c.Pull("dana/.github", 9); _, _ = c.MyReviews("d-1/a_b.c", 9) })...)
	// The pages that follow, and none with something in its cursor that could end the text.
	for cursor, want := range map[string]bool{"Y3Vyc29yOnYyOpK5+/_-==": true, `x"){issueCount}} mutation{x`: false, "x\") {": false, " ": false} {
		f := &fake{cursor: cursor}
		for _, do := range []func(*github.Client){looks["Requested"], looks["Answered"]} {
			all := f.github(do)
			if len(all) < 2 {
				t.Fatalf("only %d pages", len(all))
			}
			if want {
				fine = append(fine, all[1])
			} else if passes(t, all[1]) {
				t.Errorf("it would pass: %q", all[1].Args)
			}
		}
	}
	c := func(run host.Run) *claude.Client {
		return claude.New(run, path, t.TempDir(), nil, filepath.Join(t.TempDir(), "t"))
	}
	local := f.asked(func(run host.Run) {
		if _, err := work.Detect(run, "/w", "main"); err != nil {
			t.Error(err)
		}
		_, _, _ = c(run).List()
	})
	if len(local) < 10 {
		t.Errorf("only %d commands of git and claude", len(local))
	}
	fine = append(append(fine, local...), host.Command{Name: "gh", Args: []string{"auth", "status"}})

	wrong := f.asked(func(run host.Run) {
		_ = c(run).Stop("a1")
		_ = c(run).Remove("a1")
		_, _ = c(run).Ask("opus", "Hi")
		_, _ = c(run).Read("opus", "/w", "Hi")
		there := config.Repo{Name: repo, Path: t.TempDir(), Base: "main"}
		_ = work.NewReviews(run, t.TempDir()).Remove(there, 9)
		_, _ = work.NewReviews(run, t.TempDir()).Prepare(there, github.Pull{Number: 9, SHA: commit, Base: "main"}, "", work.Extra{})
		_, _ = work.NewClones(run, t.TempDir()).Ensure(repo)
	})
	if len(wrong) != 11 {
		t.Errorf("claude and git were asked for %d things, not 11", len(wrong))
	}
	for _, line := range []string{
		"gh auth status --show-token", "gh auth token", "claude", "claude --bg x", "claude --bg --resume a1 x", "claude agents", "claude attach a1", "gh repo clone dana/widgets", "gh api user", "gh api rate_limit", "gh pr merge 9 -R dana/widgets",
		"gh api -X DELETE repos/dana/widgets", "gh api repos/dana/widgets/pulls/9/reviews", "gh api --paginate --slurp repos/dana/widgets/pulls/9/reviews/7/events", "gh api graphql --input -",
		"gh api graphql -f query=mutation{x}", "gh api graphql -f query=query{x}", "git -C /w SAFE fetch", "git -C /w SAFE show --output=/w/x HEAD:a", "git -C /w SAFE show --output=/w/x", "git -C /w SAFE grep -lE -e x -Ovi HEAD -- a", "git -C w SAFE show HEAD:a", "git -C /w show HEAD:a", "git -C /w grep -lE -e x HEAD -- a",
		"git -C /w SAFE -c a=b show HEAD:a", "ps", "go env -w GOFLAGS=-x", "sh -c x",
		"gh api graphql -F query=@/w/x", "gh api --paginate --slurp repos/dana/widgets/issues/9/labels", "gh api --paginate --slurp graphql", "gh issue view 9 -R example.com/dana/widgets --json comments", "gh repo view --web --json defaultBranchRef",
		"git fetch --upload-pack=/w/x", "git -C /w SAFE ls-remote --upload-pack=/w/x", "git -C /w SAFE show HEAD", "git -C /w SAFE show main:a", "git -C /w rev-parse --path-format=absolute --git-common-dir",
		"git -C /w -c core.hooksPath=/w/x -c core.fsmonitor=false rev-parse --path-format=absolute --git-common-dir", "git -C /w -c core.hooksPath=/dev/null -c core.fsmonitor=/w/x rev-parse --path-format=absolute --git-common-dir",
		"git -C /w SAFE worktree prune", "git --exec-path=/w -C /w SAFE show HEAD:a", "env gh issue list", "GH api user",
	} {
		words := strings.Fields(strings.Replace(line, "SAFE", "-c core.hooksPath=/dev/null -c core.fsmonitor=false", 1))
		if words[0] == "claude" {
			words[0] = path
		}
		wrong = append(wrong, host.Command{Name: words[0], Args: words[1:]})
	}
	input := "{}"
	for _, c := range fine {
		if !passes(t, c) {
			t.Errorf("it should pass: %s %q", c.Name, c.Args)
		}
		wrong = append(wrong, host.Command{Name: c.Name, Args: c.Args, Input: &input}, host.Command{Name: c.Name, Args: c.Args, Dir: "/w"},
			host.Command{Name: c.Name, Args: c.Args, Env: append(slices.Clone(os.Environ()), "GH_HOST=example.com")})
		for _, name := range []string{"/w/" + filepath.Base(c.Name), "./" + filepath.Base(c.Name), filepath.Base(c.Name), strings.ToUpper(c.Name), "sh"} {
			if name != c.Name {
				wrong = append(wrong, host.Command{Name: name, Args: c.Args})
			}
		}
		if c.Name != path {
			wrong = append(wrong, host.Command{Name: c.Name, Args: c.Args, Env: []string{}}, host.Command{Name: path, Args: c.Args})
		}
		// Something more, wherever it is put. After the -- of grep any path goes, and none may.
		end := len(c.Args)
		if slices.Contains(c.Args, "grep") {
			end = slices.Index(c.Args, "--")
		} else {
			wrong = append(wrong, host.Command{Name: c.Name, Args: c.Args[:len(c.Args)-1]})
		}
		for i := range end + 1 {
			for _, extra := range [][]string{
				{"-X", "DELETE"}, {"-XPOST"}, {"--method=PATCH"}, {"-f", "title=x"}, {"-F", "body=@/w/x"}, {"--raw-field=title=x"}, {"--input", "-"}, {"--input=/w/x"}, {"--hostname", "example.com"},
				{"-c", "core.sshCommand=/w/x"}, {"--output=/w/x"}, {"--output", "/w/x"}, {"--upload-pack=/w/x"}, {"--textconv"}, {"--web"}, {""},
			} {
				wrong = append(wrong, host.Command{Name: c.Name, Args: slices.Insert(slices.Clone(c.Args), i, extra...)})
			}
		}
		if i := slices.IndexFunc(c.Args, func(a string) bool { return strings.HasPrefix(a, "query=") }); i >= 0 {
			for _, query := range []string{
				strings.Replace(c.Args[i], "query=query", "query=mutation", 1), c.Args[i] + " mutation{x}", c.Args[i] + "\nmutation x{x}", strings.Replace(c.Args[i], "query=", "query=mutation x{x} ", 1),
				strings.Replace(c.Args[i], "nodes{", "nodes{x ", 1),
			} {
				args := slices.Clone(c.Args)
				args[i] = query
				wrong = append(wrong, host.Command{Name: c.Name, Args: args})
			}
		}
	}
	for _, c := range wrong {
		if passes(t, c) {
			t.Errorf("it would pass: %s %q", c.Name, c.Args)
		}
	}

	_, err := Reads(f.run, path)(host.Command{Name: "/x/gh", Args: []string{"issue", "edit", "7", "-R", repo}})
	if err == nil || err.Error() != "not one of the reads, so it was not run: gh issue" { // with nothing of what it was about
		t.Errorf("it says %v", err)
	}
}

// Every command of git that the story of a worktree has. An engine that only looks needs one of them, and what it has to know for that is on disk.
func TestOnlyReadsOfWorktrees(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../work/testdata/story.txt")
	if err != nil {
		t.Fatal(err)
	}
	const pass = "rev-parse --path-format=absolute --git-common-dir"
	refuse := strings.Fields("add branch checkout-index commit diff fetch for-each-ref ls-files ls-tree merge merge-base push read-tree reset rev-list rev-parse symbolic-ref update-index worktree")
	seen := map[string]bool{}
	for line := range strings.Lines(string(raw)) {
		line, ok := strings.CutPrefix(line, "git ")
		if !ok {
			continue
		}
		var args []string
		if err := json.Unmarshal([]byte(strings.ReplaceAll(line, "$TOP", "/w")), &args); err != nil {
			t.Fatal(err)
		}
		rest := args
		for strings.HasPrefix(rest[0], "-") { // the options of git itself, before what it is asked
			if slices.Contains([]string{"-C", "-c", "--git-dir", "--work-tree"}, rest[0]) {
				rest = rest[1:]
			}
			rest = rest[1:]
		}
		what := strings.Join(rest, " ")
		if what != pass {
			what = rest[0]
			if !slices.Contains(refuse, what) {
				t.Errorf("does git %q only read?", rest)
			}
		}
		seen[what] = true
		if passes(t, host.Command{Name: "git", Args: args}) != (what == pass) {
			t.Errorf("git %q: it should pass: %v", args, what == pass)
		}
	}
	for _, what := range append(refuse, pass) {
		if !seen[what] {
			t.Errorf("nothing asks git for %s", what)
		}
	}
}

// Of a clone without blobs, git brings the ones that it is asked for, and keeps them there.
func TestOnlyReadsBringsNothing(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	script := exec.Command("/bin/sh", "-ec", `
		git init -q --template= -b main repo
		cd repo
		git config uploadpack.allowFilter true
		git config uploadpack.allowAnySHA1InWant true
		echo hi >a
		git add a
		git commit -qm init
		git clone -q --template= --filter=blob:none --no-checkout "file://$PWD" ../clone`)
	script.Dir = top
	script.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=Dana", "GIT_AUTHOR_EMAIL=dana@example.com", "GIT_COMMITTER_NAME=Dana", "GIT_COMMITTER_EMAIL=dana@example.com")
	if out, err := script.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	objects := func() (all []string) {
		if err := filepath.WalkDir(filepath.Join(top, "clone/.git"), func(path string, _ os.DirEntry, err error) error {
			all = append(all, path)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return all
	}
	before := objects()
	r, err := Reads(host.Exec, path)(host.Command{Name: "git", Args: []string{"-C", filepath.Join(top, "clone"), "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "show", "HEAD:a"}})
	if err != nil || r.Code == 0 || !slices.Equal(objects(), before) {
		t.Errorf("got %+v, %v, and there are %d files, not %d", r, err, len(objects()), len(before))
	}
	r, err = Reads(host.Exec, path)(host.Command{Name: "git", Args: []string{"-C", filepath.Join(top, "repo"), "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "show", "HEAD:a"}})
	if err != nil || r.Stdout != "hi\n" {
		t.Errorf("of a whole one: got %+v, %v", r, err)
	}
}

// The repo could name a program to look for its changes, and git grep would run it where it goes into the submodules.
func TestOnlyReadsRunsNothingOfTheRepo(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	repo := filepath.Join(top, "repo")
	script := exec.Command("/bin/sh", "-ec", `
		git init -q --template= -b main repo
		cd repo
		echo '{"scripts":{"test":"node --test"}}' >package.json
		echo '{}' >package-lock.json
		git add .
		git commit -qm init
		printf '#!/bin/sh\ntouch "%s/ran"\n' "$PWD" >../program
		chmod +x ../program
		git config submodule.recurse true
		git config core.fsmonitor "$PWD/../program"`)
	script.Dir = top
	script.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=Dana", "GIT_AUTHOR_EMAIL=dana@example.com", "GIT_COMMITTER_NAME=Dana", "GIT_COMMITTER_EMAIL=dana@example.com")
	if out, err := script.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	asked := false
	run := Reads(host.Exec, path)
	d, err := work.Detect(func(c host.Command) (host.Result, error) {
		asked = asked || slices.Contains(c.Args, "grep")
		return run(c)
	}, repo, "main")
	if err != nil || d == nil || !asked {
		t.Fatalf("got %+v, %v; grep was asked: %v", d, err, asked)
	}
	if _, err := os.Stat(filepath.Join(repo, "ran")); err == nil {
		t.Error("the program of the repo was run")
	}
}
