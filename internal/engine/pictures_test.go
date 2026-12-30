package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/shots"
)

// album takes no picture: it notes what it is asked, and has those that it is given.
type album struct {
	said []string
	has  *desk.Pictures

	at       map[string]string
	reviewed bool // so has the reviewer of the 100
	theirs   bool // and that of the 21
	asker    shots.Working
	studio   string // where Find puts the branch
}

func albumOf(o shots.Of) string {
	if o.Review {
		return fmt.Sprintf("%s!%d", o.Repo, o.Number)
	}
	return fmt.Sprintf("%s#%d", o.Repo, o.Number)
}

func (a *album) note(format string, args ...any) {
	a.said = append(a.said, fmt.Sprintf(format, args...))
}
func (a *album) Ready(r config.Repo) bool { return r.App != nil }
func (a *album) Reset() error             { return nil }
func (a *album) Close()                   {}
func (a *album) Find(r config.Repo, take func(string) error, propose func(string, *config.App, string) (*config.App, error)) (*config.App, error) {
	a.note("find %s %s %q %v", r.Name, r.Base, r.Setup, r.Domains)
	if err := take(a.studio); err != nil {
		return nil, err
	}
	app, err := propose(a.studio, nil, "")
	if err != nil {
		return nil, err
	}
	return propose(a.studio, app, "unknown flag")
}
func (a *album) Settle(o shots.Of, p string)                   { a.note("settle %s %s", albumOf(o), p) }
func (a *album) Attached(shots.Of) (string, map[string]string) { return "/shots", a.at }
func (a *album) Attach(_ shots.Of, at map[string]string)       { a.at, a.has.Attached = at, true }
func (a *album) Drop(o shots.Of)                               { a.note("drop %s", albumOf(o)) }
func (a *album) Look(working []shots.Working) {
	all := "look"
	for _, w := range working {
		all += fmt.Sprintf(" %s i%d %s %s%s", albumOf(w.Of), w.Attempt, filepath.Base(w.At.Dir), w.Out, w.Not)
		a.asker = w
	}
	a.said = append(a.said, all)
}
func (a *album) Seen(o shots.Of) *desk.Pictures {
	if albumOf(o) == aRepo+"#7" || a.reviewed && albumOf(o) == aRepo+"!100" || a.theirs && albumOf(o) == aRepo+"!21" {
		return a.has
	}
	return nil
}
func (a *album) File(o shots.Of, name string) []byte {
	if a.Seen(o) != nil && name == "1-after-390.png" {
		return []byte("png")
	}
	return nil
}

func (a *album) last(what string) string {
	for _, line := range slices.Backward(a.said) {
		if strings.HasPrefix(line, what) {
			return line
		}
	}
	return ""
}

func onePicture() *desk.Pictures {
	return &desk.Pictures{At: "2026-12-28T10:00:00.000Z", Pictures: []desk.Picture{{Title: "The list", Width: 390, After: "1-after-390.png"}}, Answers: []string{}}
}

func withAlbum(t *testing.T) (*office, *album) {
	o := newOffice(t)
	o.config = strings.Replace(o.config, `"protected":`, `"app":{"start":"serve","env":{},"images":[]},"protected":`, 1)
	o.engine()
	a := &album{has: onePicture()}
	o.e.pictures = a
	return o, a
}

func TestPicturesOfAnIssue(t *testing.T) {
	o, a := withAlbum(t)
	o.pass(0, true)
	o.pass(5*second, false)
	at, _, _ := strings.Cut(strings.SplitN(o.launches[0].brief, `cat "`, 3)[1], "/answer.json")
	if want := "look dana/widgets#7 i1 7 " + at; a.last("look") != want || !strings.HasPrefix(at, o.temp) {
		t.Errorf("%q, and it wants %q", a.last("look"), want)
	}
	if !strings.Contains(o.state, `"shots":{"at":"2026-12-28T10:00:00.000Z","pictures":[{"title":"The list"`) {
		t.Errorf("they are not on the board: %s", o.state)
	}
	if string(o.e.Picture(key, "1-after-390.png")) != "png" || o.e.Picture("widgets#8", "1-after-390.png") != nil || o.e.Picture(key, "x") != nil {
		t.Error("they are not given, or others are")
	}
	o.done(doneText)
	o.goOn(time.Minute)
	if a.last("look") != "look" {
		t.Errorf("the session has ended: %q", a.last("look"))
	}
	if settled := a.last("settle"); len(settled) != len("settle dana/widgets#7 ")+64 || o.last(journal.Published) == "" {
		t.Errorf("%q", settled)
	}
	// What went out cannot be told: they are taken as old, and nothing waits for it.
	lost := *o.e.issue(key)
	lost.Worktree = new(*lost.Worktree)
	lost.Worktree.Dir = filepath.Join(o.temp, "gone")
	o.e.settlePictures(&lost)
	if a.last("settle") != "settle dana/widgets#7 " {
		t.Errorf("%q", a.last("settle"))
	}
	with(o.on("100"), object{"state": "MERGED", "mergedAt": o.now.Format(inJournal)})
	o.goOn(2 * time.Minute)
	if a.last("drop") != "drop dana/widgets#7" {
		t.Error("they are kept after the merge")
	}
}

// His words, 2026-12-29: the pictures were on the board and not in the pull request, "which was part of what we wanted".
func TestPicturesInThePullRequest(t *testing.T) {
	o, a := withAlbum(t)
	a.has.Pictures[0].Before, a.has.Answers = "1-before-390.png", []string{"ANY /x → 200"}
	o.pass(0, true)
	o.done(doneText)
	o.fails = "gh pr edit 100"
	o.goOn(time.Minute)
	bare := "Closes #7\n\nS\n"
	if o.on("100")["body"] != bare || !strings.Contains(o.state, "Could not add the pictures to the pull request of widgets#7: ") || o.last(journal.Published) == "" {
		t.Errorf("it goes out without them, and he is told: %q, %s", o.on("100")["body"], o.state)
	}
	o.fails = ""
	x := o.e.issue(key)
	p := github.NewPull{Branch: x.Worktree.Branch, Title: o.on("100")["title"].(string), Body: bare}
	var ran []string
	o.around = func(line string, run func()) { ran = append(ran, line); run() }
	describe := func() (did []string) {
		ran = nil
		_, err := o.e.describe(x, p)
		o.must(err)
		for _, line := range ran {
			if !strings.HasPrefix(line, "gh pr list") && !strings.HasPrefix(line, "gh pr view") {
				did = append(did, strings.Join(strings.Fields(line)[:4], " "))
			}
		}
		return did
	}
	if did := describe(); !slices.Equal(did, []string{"gh pr edit 100"}) {
		t.Errorf("did %q", did)
	}
	want := bare + "\n<!-- agent-desk pictures -->\n## Screenshots\n\nThe data in them is made up.\n\n**The list**, 390 px wide\n\n| Before | After |\n| --- | --- |\n" +
		"| ![The list, before](https://x/1/1-before-390.png) | ![The list, after](https://x/2/1-after-390.png) |\n"
	if got := o.on("100")["body"]; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if did := describe(); len(did) != 0 {
		t.Errorf("they are uploaded once, and it did %q", did)
	}
	a.has.Stale = true
	if describe(); !strings.Contains(o.on("100")["body"].(string), "The code changed after these were taken.") {
		t.Errorf("got %q", o.on("100")["body"])
	}
}

// A pull request that is already there can get them, or others, when he asks: the code is the same, and so is what the agent says of it.
func TestHeAsksForThePicturesLater(t *testing.T) {
	o, a := withAlbum(t)
	pictures := a.has
	a.has = nil
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)
	for _, title := range []string{"The list", "The list, wide"} {
		o.command("100", "/agent add the pictures")
		o.goOn(time.Minute)
		pictures.Pictures[0].Title, pictures.Attached = title, false
		a.has, a.at = pictures, nil
		o.left(doneText)
		o.session(o.newest(), "done", "idle") // and it touches no file
		o.goOn(2 * time.Minute)
		if got := o.on("100")["body"].(string); !strings.HasPrefix(got, "Closes #7\n\nS\n") || strings.Count(got, "## Screenshots") != 1 || !strings.Contains(got, "**"+title+"**") || o.labels(7) != "implemented" {
			t.Errorf("it says %q, and the issue has %q", got, o.labels(7))
		}
	}
}

// kept leaves what a session was told where Claude Code keeps it.
func (o *office) kept(session int, told string) {
	o.Helper()
	folder := filepath.Join(o.home, ".claude", "projects", "x")
	o.must(os.MkdirAll(folder, 0o700))
	line := new(bytes.Buffer)
	to := json.NewEncoder(line)
	to.SetEscapeHTML(false)
	o.must(to.Encode(object{"type": "user", "message": object{"content": told}}))
	o.must(os.WriteFile(filepath.Join(folder, o.sessions[session].(object)["sessionId"].(string)+".jsonl"), line.Bytes(), 0o600))
}

// The brief of a session may be of before its repo had an app: what wakes it says how to ask for pictures, and only if it was not told.
func TestAWokenSessionIsToldOfPictures(t *testing.T) {
	for name, x := range map[string]struct{ app, knows, told bool }{
		"it can now":        {true, false, true},
		"its brief says it": {true, true, false},
		"it cannot":         {false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			o, a := withAlbum(t)
			o.asked()
			if x.knows {
				o.kept(0, o.launches[0].brief)
			}
			o.say("Take them", Send)
			if !x.app {
				o.e.pictures = blind{a}
			}
			o.pass(5*second, false)
			o.launched("widgets#7 i1", "widgets#7 i1 1")
			told := o.launches[1].brief
			if !strings.Contains(told, "Take them") || strings.Contains(told, `mv "$TMPDIR/shots.new"`) != x.told || strings.Contains(told, brief.SinceYourBrief) != x.told {
				t.Errorf("it was told %q", told)
			}
		})
	}
}

// The same for a reviewer, which can have commands run where there are no pictures.
func TestAWokenReviewerIsToldWhatItCanAskFor(t *testing.T) {
	for name, x := range map[string]struct{ app, knows, pictures, runs bool }{
		"it can now":        {true, false, true, true},
		"its brief says it": {true, true, false, false},
		"with no pictures":  {false, false, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			o, a := withAlbum(t)
			o.reviewed, o.issues = true, list{}
			o.eves()["comments"] = list{}
			o.engine()
			o.e.pictures = a
			if !x.app {
				o.e.pictures = blind{a}
			}
			o.pass(0, true)
			if x.knows {
				o.kept(0, o.launches[0].brief)
			}
			_, err := o.e.say("widgets!21", "Run the tests", Now)
			o.must(err)
			o.pass(5*second, false)
			if len(o.launches) != 2 {
				t.Fatalf("%d launches", len(o.launches))
			}
			told := o.launches[1].brief
			if !strings.Contains(told, "Run the tests") || strings.Contains(told, "How to try the app") != x.pictures || strings.Contains(told, `{"run":`) != x.runs || strings.Contains(told, brief.SinceYourBrief) != x.runs {
				t.Errorf("it was told %q", told)
			}
		})
	}
}

// The reviewer of what an agent did asks for its own, of the worktree of the agent.
func TestPicturesOfAReviewer(t *testing.T) {
	o, a := withAlbum(t)
	o.reviewed = true
	o.engine()
	o.e.pictures = a
	o.pass(0, true)
	o.works("one", doneText)
	o.goOn(2 * time.Minute)
	o.launched("widgets#7 i1", "desk-review widgets#100 r1")
	told := o.launches[1].brief
	if !strings.Contains(told, "How to try the app") || !strings.Contains(told, "`notInThePull`") || strings.Contains(told, "How to see what you do") {
		t.Errorf("it was told %q", told)
	}
	o.pass(5*second, false)
	at, _, _ := strings.Cut(strings.SplitN(told, `cat "`, 3)[1], "/answer.json")
	if want := "look dana/widgets!100 i1 7 " + at; a.last("look") != want {
		t.Errorf("%q, and it wants %q", a.last("look"), want)
	}
	x := o.e.review("widgets!100")
	if a.asker.Commit != x.Pull.SHA || a.asker.Setup == a.asker.Own || a.asker.Setup == "" {
		t.Errorf("of %q, with the setup in %q", a.asker.Commit, a.asker.Setup)
	}
	a.reviewed = true
	o.pass(5*second, false)
	if a.last("settle dana/widgets!100") != "settle dana/widgets!100 "+x.Pull.SHA || string(o.e.Picture("widgets!100", "1-after-390.png")) != "png" || strings.Count(o.state, `"shots":{`) != 2 {
		t.Errorf("they are not on the board: %s", o.state)
	}
	with(o.on("100"), object{"state": "MERGED", "mergedAt": o.now.Format(inJournal)})
	o.session("s2", "done", "")
	o.goOn(2 * time.Minute)
	if a.last("drop dana/widgets!100") == "" {
		t.Error("they are kept after the merge")
	}
}

// The owner allowed it on 2026-12-29 for the pull requests of others, "ok to how you propose to let the app be started": in a repo that says how
// its app starts, and never the code of a fork. On 2026-12-30 he asked for its reviewer to run commands too, which needs no app.
func TestPicturesOfThePullRequestOfAnother(t *testing.T) {
	for name, x := range map[string]struct {
		change func(o *office, p object)
		asks   bool // for pictures
		runs   bool
	}{
		"a branch of the repo": {func(*office, object) {}, true, true},
		"a fork":               {func(_ *office, p object) { p["isCrossRepository"] = true }, false, false},
		"a repo with no app": {func(o *office, _ object) {
			o.config = strings.Replace(o.config, `"app":{"start":"serve","env":{},"images":[]},`, "", 1)
		}, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			o, a := withAlbum(t)
			o.reviewed, o.issues = true, list{}
			p := o.eves()
			p["comments"] = list{}
			x.change(o, p)
			o.engine()
			o.e.pictures = a
			o.pass(0, true)
			o.launched("desk-review widgets#21 r1")
			o.pass(5*second, false)
			if told := o.launches[0].brief; strings.Contains(told, "How to try the app") != x.asks || strings.Contains(told, "installs what the app needs") != x.asks || strings.Contains(told, `{"run":`) != x.runs || strings.HasPrefix(a.last("look"), "look dana/widgets!21 i1") != x.runs {
				t.Fatalf("%q, and it was told %q", a.last("look"), told)
			}
			if w := a.asker; x.runs && (!w.Fresh || w.Commit != p["headRefOid"] || w.At.Dir != "") {
				t.Errorf("it asks as %+v", w)
			}
			// They are on the board, and nowhere else.
			a.theirs = x.asks
			o.pass(5*second, false)
			if x.asks && (a.last("settle dana/widgets!21") != fmt.Sprint("settle dana/widgets!21 ", p["headRefOid"]) || !strings.Contains(o.state, `"shots":{`)) || len(o.written(21)) != 0 {
				t.Errorf("%q, and it writes %q: %s", a.last("settle"), o.written(21), o.state)
			}
		})
	}
}

type blind struct{ *album }

func (blind) Ready(config.Repo) bool { return false }

// They count for the verdict only if they are of what is on the pull request.
func TestPicturesInTheVerdict(t *testing.T) {
	for _, x := range []struct {
		name string
		do   func(o *office, a *album)
		says string
	}{
		{"of what went out", func(*office, *album) {}, "see the pictures"},
		{"old ones", func(_ *office, a *album) { a.has.Stale = true }, "nobody yet"},
		{"somebody else has pushed over it", func(o *office, _ *album) {
			path := filepath.Join(o.data(), "workspaces/widgets/7.json")
			raw, err := os.ReadFile(path)
			o.must(err)
			o.must(os.WriteFile(path, regexp.MustCompile(`"sha":\s*"[0-9a-f]{40}"`).ReplaceAll(raw, []byte(`"sha":"`+strings.Repeat("e", 40)+`"`)), 0o600))
		}, "nobody yet"},
		{"none", func(_ *office, a *album) { a.has = nil }, "nobody yet"},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := ofAnAgent(t)
			a := &album{has: onePicture()}
			o.e.pictures = a
			x.do(o, a)
			o.writing = writing("All good.", 0)
			o.leaves(100, strings.Replace(ofAgent(nothing), `"changes":false`, `"changes":true`, 1))
			o.goOn(time.Minute)
			if got := o.last(journal.Reviewed); !strings.Contains(got, `"short":"`+x.says+`"`) {
				t.Errorf("got %s", got)
			}
		})
	}
}
