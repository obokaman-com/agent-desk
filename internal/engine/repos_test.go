package engine

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
)

// settled is an office with that config.json in its file, where the board changes it. She has a copy of dana/gadgets too, next to the other one, and on
// GitHub no labels yet.
func settled(t *testing.T, file string) (o *office, top string) {
	o = newOffice(t)
	o.reviewed, top = true, filepath.Dir(o.e.config.Repos[0].Path)
	o.copyOf("dana/gadgets", top+"/gadgets")
	o.trusts(top+"/repo", top+"/gadgets")
	labels := map[string]bool{}
	o.also = func(line string) (string, bool) {
		words := strings.Fields(line)
		switch {
		case strings.HasSuffix(line, "/repo remote get-url origin"): // what is asked of GitHub goes to a folder, and git would say that one
			return "https://github.com/dana/widgets.git\n", true
		case strings.HasPrefix(line, "git -C "+top) && strings.HasSuffix(line, " remote get-url origin"):
			out, err := exec.Command("git", "-C", words[2], "config", "remote.origin.url").Output()
			return string(out), err == nil
		case strings.HasPrefix(line, "gh repo view dana/"):
			return `{"defaultBranchRef":{"name":"main"}}`, true
		case strings.HasPrefix(line, "gh label list"):
			all := []string{}
			for name := range labels {
				all = append(all, `{"name":"`+name+`"}`)
			}
			return "[" + strings.Join(all, ",") + "]", true
		case strings.HasPrefix(line, "gh label create"):
			labels[words[3]] = true
			return "", true
		case strings.HasPrefix(line, "gh api user/repos"):
			out := `["dana/widgets",false,"main","2026-12-20T10:00:00Z",false,true]` + "\n" + `["dana/gadgets",true,"main","2026-12-19T10:00:00Z",false,true]` + "\n" +
				`["dana/pumps",false,"main",null,false,true]` + "\n"
			if strings.Contains(line, "--paginate") {
				out += `["eve/Widgets-old",false,"main",null,false,true]` + "\n" + `["eve/Gadgets",false,"main",null,false,true]` + "\n"
			}
			return out, true
		}
		return "", false
	}
	o.write("config.json", "%s", strings.ReplaceAll(file, "TOP", top))
	o.engine()
	o.e.starts.trying.Lock() // how an app starts is looked for only in the tests that are about it
	orders := o.e.orders
	go func() { // what is ordered is done while the test waits for it
		for {
			select {
			case order := <-orders:
				order()
			case <-t.Context().Done():
				return
			}
		}
	}()
	return o, top
}

// copyOf is a repo with a commit that GitHub has.
func (o *office) copyOf(name, dir string) {
	o.Helper()
	x := exec.Command("/bin/sh", "-ec", `git init -q -b main "$1"; cd "$1"; git remote add origin "git@github.com:$2.git"; git config "url.$3.insteadOf" "git@github.com:$2.git"; mkdir docs; echo '{"scripts":{"test":"node --test"}}' >package.json
echo '{}' >package-lock.json; echo x >docs/a.md; git add -A; git commit -qm init; git update-ref refs/remotes/origin/main HEAD`, "sh", dir, name, filepath.Dir(dir)+"/remote.git")
	if out, err := x.CombinedOutput(); err != nil {
		o.Fatalf("%v: %s", err, out)
	}
}

func (o *office) trusts(dirs ...string) {
	o.Helper()
	all := object{}
	for _, dir := range dirs {
		all[dir] = object{"hasTrustDialogAccepted": true}
	}
	raw, err := json.Marshal(object{"projects": all})
	o.must(err)
	o.must(os.WriteFile(filepath.Join(o.home, ".claude.json"), raw, 0o600))
}

func (o *office) file() string {
	o.Helper()
	raw, err := os.ReadFile(filepath.Join(o.data(), "config.json"))
	o.must(err)
	return string(raw)
}

func (o *office) refuses(err error, why string) {
	o.Helper()
	if refused, is := err.(Refused); !is || string(refused) != why {
		o.Errorf("it says %v\nwant     %s", err, why)
	}
}

const (
	noRepos = `{"other":1,"repos":[],"owner":"dana","model":"opus"}`
	hasOne  = `{"owner":"dana","repos":[{"name":"dana/widgets","mine":{"b":1,"a":2},"path":"TOP/repo","base":"main"}],"model":"opus"}`
	busy    = "An agent, a review or a draft of this repo is not finished yet."
	unread  = "GitHub has not been read yet. Try again in a moment."
)

func TestReposToChooseFrom(t *testing.T) {
	if runtime.GOOS == "linux" && strings.HasPrefix(os.TempDir(), "/tmp") {
		t.Skip("no copy is looked for in /tmp: run it with TMPDIR in another folder")
	}
	o, top := settled(t, hasOne)
	o.event("pumps!3", "review-asked", `{"repo":"eve/pumps"}`)
	o.pass(0, true)
	list := func(search, want string) {
		t.Helper()
		all, err := o.e.Repos(search)
		o.must(err)
		var got []string
		for _, r := range all {
			line := fmt.Sprintf("%s %s %s %v", r.Name, r.State, strings.TrimPrefix(r.Path, top), r.Trusted)
			if r.Found != nil {
				line += fmt.Sprintf(" %q", r.Found.Checks)
			}
			got = append(got, line)
		}
		if strings.Join(got, "\n") != want {
			t.Errorf("%q gives\n%s\nwant\n%s", search, strings.Join(got, "\n"), want)
		}
	}
	list("", `dana/widgets added /repo true
dana/gadgets found /gadgets true ["npm test"]
dana/pumps taken  false`)
	list(" WIDGETS", "dana/widgets added /repo true\neve/Widgets-old missing  false")
	asked := len(o.ran)
	list(" gadgets", `dana/gadgets found /gadgets true ["npm test"]`+"\neve/Gadgets missing  false")
	if slices.ContainsFunc(o.ran[asked:], func(line string) bool { return strings.Contains(line, "user/repos") }) {
		t.Error("it asked GitHub again within the minute")
	}
}

func TestAddARepo(t *testing.T) {
	o, top := settled(t, noRepos)
	o.pass(0, true)
	if len(o.launches) != 0 || len(o.problems()) != 0 {
		t.Fatalf("with no repos: %v, %q", o.launches, o.problems())
	}
	f, err := o.e.RepoForm("dana/widgets", top+"/repo")
	o.must(err)
	if f.Added || f.Busy != "" || f.Clash != "" || f.Folder.Text != "Its origin is dana/widgets · Claude Code trusts it" || f.Base != "main" || f.Rounds != 3 || f.Agents != 1 || f.Found != nil {
		t.Errorf("the form of a new one is %+v", f)
	}
	if f, err = o.e.RepoForm("dana/gadgets", top+"/gadgets"); err != nil || !strings.HasPrefix(f.Setup, "npm ci") || !slices.Equal(f.Checks, []string{"npm test"}) || !slices.Equal(f.Domains, []string{"registry.npmjs.org"}) {
		t.Errorf("what was detected is not in the form: %q %q %q, %v", f.Setup, f.Checks, f.Domains, err)
	}
	o.ran = nil
	o.must(o.e.SaveRepo(RepoChange{
		Name: "dana/widgets", Path: top + "/repo", Setup: " npm ci ", Nuances: "Plain.\r\n", Checks: []string{"npm test", "", " npm test"}, Domains: []string{"Registry.npmjs.org"},
		Protected: []string{"vercel.json"}, Facts: []string{"Node 26"}, Agents: 2, Rounds: 4, App: AppForm{Start: "npm start", Env: []string{"A=b=c"}, Images: []string{"img.example.com"}},
	}))
	want := fmt.Sprintf(`{"other":1,"repos":[{"name":"dana/widgets","path":"%s/repo","setup":"npm ci","checks":["npm test"],"domains":["registry.npmjs.org"],"protected":["vercel.json"],"facts":["Node 26"],`+
		`"agents":2,"review":{"maxRounds":4},"app":{"start":"npm start","env":{"A":"b=c"},"images":["img.example.com"]}}],"owner":"dana","model":"opus"}`, top)
	if got := strings.ReplaceAll(strings.Join(strings.Fields(o.file()), " "), " ", ""); got != strings.ReplaceAll(want, " ", "") {
		t.Errorf("config.json is\n%s\nwant\n%s", got, want)
	}
	if !o.e.soon {
		t.Error("the engine would wait to have it")
	}
	o.pass(0, true)
	o.launched("widgets#7 i1")
	if f, err = o.e.RepoForm("Dana/widgets", ""); err != nil || !f.Added || f.Path != top+"/repo" || f.Nuances != "Plain." || f.Busy != "busy" || f.App.Start != "npm start" || !slices.Equal(f.App.Env, []string{"A=b=c"}) || f.Rounds != 4 || f.Agents != 2 {
		t.Errorf("the form of one that is there is %+v, %v", f, err)
	}
}

// What was written stays as it was, and so does the branch.
func TestEditARepo(t *testing.T) {
	o, top := settled(t, strings.ReplaceAll(hasOne, `"base":"main"`, `"base":"trunk"`))
	change := RepoChange{Name: "Dana/Widgets", Path: top + "/repo", Agents: 1, Rounds: 3}
	o.must(o.e.SaveRepo(change))
	if got := o.file(); !strings.Contains(got, `"name": "dana/widgets"`) || !strings.Contains(got, `"b": 1,`) || !strings.Contains(got, `"base": "trunk"`) {
		t.Errorf("config.json is %s", got)
	}
	// A session could not read the git of a worktree that hangs from another folder.
	other := top + "/other"
	o.copyOf("dana/widgets", other)
	o.trusts(top+"/repo", other)
	change.Path = other
	o.refuses(o.e.SaveRepo(change), "The folder cannot change now. "+unread)
	o.write("config.json", "%s", strings.ReplaceAll(o.file(), "trunk", "main"))
	o.pass(0, true)
	o.launched("widgets#7 i1")
	o.refuses(o.e.SaveRepo(change), "The folder cannot change now. "+busy)
	o.refuses(o.e.StopRepo("dana/widgets"), busy)
	o.issues = list{}
	o.write("config.json", "%s", noRepos)
	o.pass(time.Minute, true)
	change.Name = "dana/widgets"
	kept := filepath.Join(o.data(), "workspaces/widgets/7")
	o.refuses(o.e.SaveRepo(change), fmt.Sprintf("There is work kept from %s/repo, in %s: choose that folder, or delete the work first.", top, config.Tilde(kept, o.home)))
}

func TestWhatCannotBeSaved(t *testing.T) {
	o, top := settled(t, hasOne)
	o.event("pumps!3", "review-asked", `{"repo":"eve/pumps"}`)
	o.pass(0, true)
	o.copyOf("dana/pumps", top+"/pumps")
	o.must(os.Mkdir(top+"/plain", 0o755))
	before, fiftyOne := o.file(), []string{}
	for i := range 51 {
		fiftyOne = append(fiftyOne, fmt.Sprint(i))
	}
	for why, change := range map[string]func(c *RepoChange){
		"That is not the name of a repo on GitHub.":                                                       func(c *RepoChange) { c.Name = "dana/.." },
		"Another repo here, dana/widgets, is also called widgets, and tasks and folders go by that name.": func(c *RepoChange) { c.Name = "eve/widgets" },
		"Another repo here, eve/pumps, is also called pumps, and tasks and folders go by that name.":      func(c *RepoChange) { c.Name = "dana/pumps" },
		"No copy found on this computer.":                                                                 func(c *RepoChange) { c.Path = "" },
		"That folder is not there.":                                                                       func(c *RepoChange) { c.Path = "gadgets" },
		"It is not a git repository with an origin.":                                                      func(c *RepoChange) { c.Path = top + "/plain" },
		"Its origin is dana/pumps, not dana/gadgets.":                                                     func(c *RepoChange) { c.Path = top + "/pumps" },
		"That is a worktree or a folder inside the repo: choose its main folder.":                         func(c *RepoChange) { c.Path = top + "/gadgets/docs" },
		"Claude Code does not trust this folder yet.":                                                     func(c *RepoChange) { c.Name, c.Path = "dana/pumps2", top+"/pumps2" },
		"The skill ~/none cannot be used: the folder is not there.":                                       func(c *RepoChange) { c.Skills = []string{o.home + "/none"} },
		"The nuances are over 8 KB.":                                                                      func(c *RepoChange) { c.Nuances = strings.Repeat("ñ", 4096) },
		"There are over 50 checks.":                                                                       func(c *RepoChange) { c.Checks = fiftyOne },
		"This is not one line of up to 1000 letters: a b…":                                                func(c *RepoChange) { c.Facts = []string{"a\r\nb"} },
		"This is not one line of up to 1000 letters: " + strings.Repeat("x", 60) + "…":                    func(c *RepoChange) { c.Setup = strings.Repeat("x", 1001) },
		"https://x.org is not the name of a site, like registry.npmjs.org.":                               func(c *RepoChange) { c.Domains = []string{"https://X.org"} },
		"../x is not a path of the repo.":                                                                 func(c *RepoChange) { c.Protected = []string{"docs/", "../x"} },
		"The review rounds go from 1 to 10.":                                                              func(c *RepoChange) { c.Rounds = 11 },
		"There can be from 1 to 5 agents at once.":                                                        func(c *RepoChange) { c.Agents = 6 },
		"This is not a variable, like NAME=value: 1A=x":                                                   func(c *RepoChange) { c.App = AppForm{Start: "x", Env: []string{"1A=x"}} },
		"Say how the app starts, or take off its variables and its images.":                               func(c *RepoChange) { c.App.Env = []string{"A=x"} },
		"Agent Desk cannot read its issues and pull requests: \"gh issue list\" failed (code 1): no luck": func(c *RepoChange) { o.fails = "gh issue list -R dana/gadgets" },
	} {
		c := RepoChange{Name: "dana/gadgets", Path: top + "/gadgets", Agents: 1, Rounds: 3}
		if change(&c); c.Name == "dana/pumps2" {
			o.copyOf(c.Name, c.Path)
		}
		err := o.e.SaveRepo(c)
		o.fails = ""
		o.refuses(err, why)
	}
	if o.file() != before || slices.ContainsFunc(o.ran, func(line string) bool { return strings.Contains(line, "label create") }) || present(o.data()+"/voices") {
		t.Error("something was written")
	}
	// The labels go first: with them missing, the engine would not start again.
	o.fails = "gh label create"
	if err := o.e.SaveRepo(RepoChange{Name: "dana/gadgets", Path: top + "/gadgets", Agents: 1, Rounds: 3}); err == nil || o.file() != before {
		t.Errorf("without its labels: %v", err)
	}
	o.write("config.json", "{")
	if _, err := o.e.RepoForm("dana/gadgets", ""); err == nil || !strings.HasPrefix(err.Error(), "config.json has a mistake, fix it first: ") {
		t.Errorf("of a file with a mistake it says %v", err)
	}
}

func present(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestStopFollowing(t *testing.T) {
	o, _ := settled(t, hasOne)
	o.issues = list{o.issue(8, "bug")}
	o.refuses(o.e.StopRepo("dana/widgets"), unread)
	o.pass(0, true)
	o.refuses(o.e.StopRepo("dana/gadgets"), unread)
	if is := o.e.busy("dana/widgets"); is != "" {
		t.Errorf("with an issue that nobody took it is %q", is)
	}
	o.must(o.e.StopRepo("Dana/Widgets"))
	if strings.Contains(o.file(), "widgets") {
		t.Errorf("it is still in config.json: %s", o.file())
	}
	o.write("config.json", "%s", o.config)
	o.pass(time.Second, true)
	o.issues = append(o.issues, with(o.issue(7, "agent:implement"), object{"body": theBody}))
	// It is taken off between the reading that sees an issue for an agent and its start: nothing starts.
	ordered := false
	o.around = func(line string, run func()) {
		if run(); strings.HasPrefix(line, "claude agents") && !ordered {
			ordered = true
			orders := make(chan func(), 1)
			orders <- func() {
				o.must(o.e.changes(func(_ config.Config, file []byte) ([]byte, error) {
					return config.WithoutRepo(file, "DANA/widgets", o.home)
				}))
			}
			o.e.orders = orders
		}
	}
	o.pass(time.Minute, true)
	o.launched()
	if got := strings.Join(strings.Fields(o.file()), ""); got != `{"owner":"dana","repos":[],"model":"opus"}` {
		t.Errorf("config.json is %s", got)
	}
	o.pass(time.Second, true)
	if len(o.problems()) != 0 || !strings.Contains(o.state, `"rows":[]`) {
		t.Errorf("something of it is left: %s", o.state)
	}
}

// An agent, its question, a review and a draft hold a repo. An issue that nobody took and a pull request that nobody reviews do not.
func TestBusyRepo(t *testing.T) {
	is := func(o *office, want string) {
		o.Helper()
		if got := o.e.busy("Dana/widgets"); string(got) != want {
			o.Errorf("it is %q, want %q", got, want)
		}
	}
	t.Run("agent", func(t *testing.T) {
		o, _ := settled(t, hasOne)
		is(o, "reading")
		o.pass(0, true)
		is(o, "busy")
		o.now = o.now.Add(second)
		o.left(`{"status":"needs-you","question":"Which?","tried":""}`)
		o.session("s1", "done", "")
		o.goOn(time.Minute)
		is(o, "busy")
	})
	t.Run("review", func(t *testing.T) {
		o, _ := settled(t, hasOne)
		o.issues = list{o.issue(8, "bug")}
		p := o.computer.asked(o.offers(21, "eve", nil))
		o.asks = list{p}
		o.pass(0, true)
		is(o, "")
		o.is(Asked)(o.e.askReview(theirs))
		o.goOn(time.Minute)
		is(o, "busy")
		o.leaves(21, nothing)
		o.goOn(time.Minute)
		is(o, "busy")
	})
}

// The review of a pull request of a repo that he adds meanwhile began in the clone of the engine, and ends.
func TestReviewGoesOnWhenItsRepoIsAdded(t *testing.T) {
	const its = "gadgets!5"
	o, top := settled(t, hasOne)
	o.issues = list{}
	from := top + "/remote.git"
	o.asks = list{o.computer.asked(o.offers(5, "eve", object{"repository": object{"nameWithOwner": "dana/gadgets"}, "url": "https://github.com/dana/gadgets/pull/5"}))}
	o.clone = func(to string) {
		if out, err := exec.Command("git", "clone", "-q", "--no-checkout", from, to).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	path, err := o.e.clones.PathOf("dana/gadgets")
	o.must(err)
	o.trusts(top+"/repo", top+"/gadgets", path)
	o.pass(0, true)
	o.is(Asked)(o.e.askReview(its))
	o.goOn(time.Minute)
	o.launched("desk-review gadgets#5 r1")
	o.must(o.e.SaveRepo(RepoChange{Name: "dana/gadgets", Path: top + "/gadgets", Agents: 1, Rounds: 3}))
	o.goOn(time.Minute)
	o.launched("desk-review gadgets#5 r1")
	o.leavesIn("dana/gadgets", 5, nothing)
	o.goOn(time.Minute)
	if x := o.e.review(its); x == nil || x.Stage != "draft" || len(o.problems()) != 0 {
		t.Errorf("its review is %+v, with %q", x, o.problems())
	}
}

func TestFilesOfARepo(t *testing.T) {
	o, top := settled(t, hasOne)
	got, err := o.e.RepoTree("dana/gadgets", top+"/gadgets", "")
	if o.must(err); fmt.Sprint(got) != "[{docs true} {package-lock.json false} {package.json false}]" {
		t.Errorf("got %v", got)
	}
	for dir, why := range map[string]string{
		"../": "That is not a folder of the repo.", "/etc": "That is not a folder of the repo.", "docs//": "That is not a folder of the repo.", "none/": "That folder of the repo cannot be read.",
	} {
		_, err := o.e.RepoTree("dana/gadgets", top+"/gadgets", dir)
		o.refuses(err, why)
	}
	o.must(o.e.IsCopy("dana/gadgets", top+"/gadgets"))
	o.refuses(o.e.IsCopy("dana/gadgets", top+"/repo"), "Its origin is dana/widgets, not dana/gadgets.")
}

func TestSettings(t *testing.T) {
	o, top := settled(t, hasOne)
	o.must(o.e.SaveSettings("For all.", "", 2))
	mine := top + "/mine"
	for _, refused := range []struct{ guides, nuances, why string }{
		{mine, "", "The folder of the guide is not there."},
		{top + "/gadgets", "", "That folder has no guide: it needs references/review.md."},
		{"", strings.Repeat("x", 8192), "The nuances are over 8 KB."},
	} {
		o.refuses(o.e.SaveSettings(refused.nuances, refused.guides, 2), refused.why)
	}
	o.refuses(o.e.SaveSettings("", "", 0), "There can be from 1 to 5 sessions at once.")
	o.must(os.MkdirAll(mine+"/references", 0o755))
	o.must(os.WriteFile(mine+"/references/review.md", []byte("# R\n"), 0o644))
	o.must(o.e.SaveSettings("For all.", mine, 3))
	got, err := o.e.Settings()
	if err != nil || got.Nuances != "For all." || got.Guides != mine || got.Shown != mine || got.Sessions != 3 {
		t.Errorf("got %+v, %v", got, err)
	}
	o.must(o.e.SaveSettings("", "", 2))
	if got, err = o.e.Settings(); err != nil || got.Nuances != "" || got.Guides != "" || strings.Contains(o.file(), "guides") {
		t.Errorf("without them: %+v, %v", got, err)
	}
}

func TestNothingIsSavedWhenItStops(t *testing.T) {
	o, _ := settled(t, hasOne)
	o.e.orders = nil
	close(o.e.ended)
	o.refuses(o.e.SaveSettings("", "", 2), "The engine is stopping. Nothing was saved.")
}

// Opening the list asks for the latest ones, and writing for all of them: the second does not wait for the first.
func TestAllTheReposDoNotWaitForTheLatest(t *testing.T) {
	var m myRepos
	started, let, done := make(chan bool), make(chan bool), make(chan bool)
	read := func(all bool) ([]github.MyRepo, error) {
		if !all {
			close(started)
			<-let
		}
		return nil, nil
	}
	go func() { _, _ = m.list(time.Now(), false, read); close(done) }()
	<-started
	whole := make(chan bool)
	go func() { _, _ = m.list(time.Now(), true, read); close(whole) }()
	select {
	case <-whole:
	case <-time.After(5 * time.Second):
		t.Error("it waits")
	}
	close(let)
	<-done
}

func TestReposByOwner(t *testing.T) {
	names := []string{"zoo/a", "eve/x", "Dana/b", "zoo/c", "dana/d"}
	for n := range 10 {
		names = append(names, fmt.Sprintf("eve/old-%d", n))
	}
	var mine []github.MyRepo
	for _, name := range names {
		mine = append(mine, github.MyRepo{Name: name})
	}
	kept, more := byOwner(mine, "dana")
	var got []string
	for _, r := range kept {
		got = append(got, r.Name)
	}
	if want := slices.Concat([]string{"Dana/b", "dana/d", "zoo/a", "zoo/c"}, []string{"eve/x"}, names[5:14]); !slices.Equal(got, want) {
		t.Errorf("hers go first, then the owner of the latest one, and ten of each\n%q\n%q", got, want)
	}
	if !more["eve"] || more["dana"] || more["zoo"] {
		t.Errorf("there are more of %v", more)
	}
}

// The engine reads GitHub for seconds each minute, and nothing of a form is worth that wait.
func TestTheFormsDoNotWaitForTheEngine(t *testing.T) {
	o, top := settled(t, hasOne)
	o.event("pumps!3", "review-asked", `{"repo":"eve/pumps"}`)
	o.pass(0, true)
	o.e.orders = make(chan func()) // it is at something, and answers nobody
	done := make(chan bool)
	go func() {
		defer close(done)
		if f, err := o.e.RepoForm("dana/widgets", ""); err != nil || f.Path != top+"/repo" || f.Busy != "busy" {
			t.Errorf("the form is %+v, %v", f, err)
		}
		if f, err := o.e.RepoForm("dana/pumps", top+"/gadgets"); err != nil || f.Clash != "eve/pumps" {
			t.Errorf("it has the name of another, and the form says %q, %v", f.Clash, err)
		}
		if all, err := o.e.Repos(""); err != nil || len(all) != 3 || all[2].State != "taken" {
			t.Errorf("the list is %+v, %v", all, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Error("they wait")
	}
}

func TestFindStart(t *testing.T) {
	o, top := settled(t, hasOne)
	a := &album{studio: t.TempDir() + "/read"}
	o.e.pictures = a
	o.e.starts.trying.Unlock()
	o.writing = `{"start":"npm run dev","env":{"KEY":"sk-1"},"images":["cdn.example.com"]}`
	f, err := o.e.FindStart("dana/gadgets", top+"/gadgets", "npm ci", []string{"registry.npmjs.org"})
	if o.must(err); fmt.Sprint(f) != "{npm run dev [KEY=made-up] [cdn.example.com]}" || !slices.Equal(a.said, []string{`find dana/gadgets main "npm ci" [registry.npmjs.org]`}) {
		t.Errorf("got %v, with %q", f, a.said)
	}
	if !present(a.studio + "/package.json") {
		t.Error("the branch is not there to be read")
	}
	if p := o.prompts; len(p) != 2 || strings.Contains(p[0], "unknown flag") || !strings.Contains(p[1], "npm run dev\nKEY=made-up\n") || !strings.Contains(p[1], "unknown flag") {
		t.Errorf("it was told %q", p)
	}
	o.writing = `{"start":"","why":"It is a library."}`
	o.e.starts.drop("dana/gadgets", nil) // what was found stays until she saves it
	_, err = o.e.FindStart("dana/gadgets", top+"/gadgets", "", nil)
	o.refuses(err, "It is a library.")
	for path, why := range map[string]string{top + "/repo": "Its origin is dana/widgets, not dana/gadgets.", top + "/none": "That folder is not there."} {
		_, err = o.e.FindStart("dana/gadgets", path, "", nil)
		o.refuses(err, why)
	}
	n := len(o.prompts)
	o.trusts(top + "/repo") // and no more the other one
	_, err = o.e.FindStart("dana/gadgets", top+"/gadgets", "", nil)
	o.refuses(err, "Claude Code does not trust this folder yet.")
	if len(o.prompts) != n {
		t.Error("a session was asked all the same")
	}
}

// Nobody has to ask for it, nor to wait for it: it is there when she opens the repo, until she saves it.
func TestFindsStartOfWhatIsAdded(t *testing.T) {
	o, top := settled(t, hasOne)
	a := &album{studio: t.TempDir() + "/read"}
	o.e.pictures = a
	o.e.starts.trying.Unlock()
	o.writing = `{"start":"npm run dev","env":{},"images":[]}`
	gadgets := RepoChange{Name: "dana/gadgets", Path: top + "/gadgets", Setup: "npm ci", Agents: 1, Rounds: 3}
	finds := func(is bool) {
		t.Helper()
		if f, err := o.e.RepoForm("dana/gadgets", ""); err != nil || f.Finding != is || f.App.Start != "" {
			t.Errorf("got %v, %q and %v", f.Finding, f.App.Start, err)
		}
	}
	told := func(all ...Notice) {
		t.Helper()
		o.e.searches.Wait()
		if !slices.Equal(o.notices, all) {
			t.Errorf("she was told %+v", o.notices)
		}
		o.notices = nil
	}
	before := o.file()
	o.must(o.e.SaveRepo(gadgets))
	told(Notice{"Agent Desk knows how gadgets starts", "npm run dev. Check it and save it, and the agents can take pictures of it.", "repo", "dana/gadgets"})
	finds(true)
	n := len(o.prompts)
	f, err := o.e.FindStart("dana/gadgets", top+"/gadgets", "npm ci", nil)
	if o.must(err); f.Start != "npm run dev" || len(o.prompts) != n {
		t.Errorf("got %q, and it was looked for again: %v", f.Start, len(o.prompts) != n)
	}
	o.must(o.e.SaveRepo(gadgets))
	finds(false)
	told()

	o.writing = `{"start":"","why":"It is a library."}`
	o.write("config.json", "%s", before)
	o.must(o.e.SaveRepo(gadgets))
	told(Notice{"No pictures of gadgets yet", "Start the app is still empty. It is a library.", "repo", "dana/gadgets"})
	finds(true)
	_, err = o.e.FindStart("dana/gadgets", top+"/gadgets", "npm ci", nil)
	o.refuses(err, "It is a library.")
	finds(false) // she has read why, and can have it looked for again

	o.write("config.json", "%s", before)
	gadgets.App.Start = "npm start"
	o.must(o.e.SaveRepo(gadgets))
	told()
}
