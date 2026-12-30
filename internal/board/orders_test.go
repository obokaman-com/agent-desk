package board

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	agentdesk "agent-desk"
	"agent-desk/internal/brief"
	"agent-desk/internal/desk"
	"agent-desk/internal/engine"
	"agent-desk/internal/github"
	"agent-desk/internal/work"
)

// invented does nothing: it notes what it is asked for, and answers what a test says. It is the engine and the terminals.
type invented struct {
	asked  []string
	answer engine.Answer
	err    error
	seen   *engine.Protected
	chosen string // a folder
}

func (i *invented) note(what ...any) (engine.Answer, error) {
	i.asked = append(i.asked, strings.TrimSuffix(fmt.Sprintln(what...), "\n"))
	return i.answer, i.err
}

func (i *invented) is(yes engine.Answer, what ...any) (bool, error) {
	got, err := i.note(what...)
	return got == yes, err
}

func (i *invented) Hand(key, print string, criteria []string) (engine.Answer, error) {
	return i.note("hand", key, print, len(criteria), criteria)
}
func (i *invented) Criteria(key, print string) (brief.Proposal, error) {
	_, err := i.note("criteria", key, print)
	return brief.Proposal{Criteria: []string{"It adds up"}}, err
}
func (i *invented) Say(key, words string, how engine.How) (engine.Answer, error) {
	return i.note("say", key, words, how)
}
func (i *invented) Protected(key string) (*engine.Protected, error) {
	_, err := i.note("protected", key)
	return i.seen, err
}
func (i *invented) Picture(key, name string) []byte {
	if key != "widgets#7" || name != "1-after-390.png" {
		return nil
	}
	return []byte("png")
}
func (i *invented) Approve(key, print string) (engine.Answer, error) {
	return i.note("approve", key, print)
}
func (i *invented) Post(key, print string, event github.Event, closing []string) (engine.Answer, error) {
	return i.note("post", key, print, event, len(closing), closing)
}
func (i *invented) AskReview(key string) (engine.Answer, error)  { return i.note("ask", key) }
func (i *invented) MarkPosted(key string) (engine.Answer, error) { return i.note("mark", key) }
func (i *invented) Discard(key string) (engine.Answer, error)    { return i.note("discard", key) }
func (i *invented) AddPull(url string) (engine.Answer, error)    { return i.note("add", url) }
func (i *invented) RemovePull(key string) (engine.Answer, error) { return i.note("remove", key) }
func (i *invented) Merge(key, sha string) error                  { _, err := i.note("merge", key, sha); return err }
func (i *invented) Reviewers(key string) ([]github.Person, error) {
	_, err := i.note("reviewers", key)
	return []github.Person{{Login: "eve", Name: "Eve"}}, err
}
func (i *invented) Invite(key, login string) error {
	_, err := i.note("invite", key, login)
	return err
}
func (i *invented) Uninvite(key, login string) error {
	_, err := i.note("uninvite", key, login)
	return err
}
func (i *invented) TryNow() error                              { _, err := i.note("try now"); return err }
func (i *invented) HidePull(key string) (engine.Answer, error) { return i.note("hide", key) }
func (i *invented) ShowPull(key string) (engine.Answer, error) { return i.note("show", key) }
func (i *invented) Snooze(id string, until desk.Snooze) (engine.Answer, error) {
	return i.note("snooze", id, until)
}
func (i *invented) Wake(id string) (engine.Answer, error)      { return i.note("wake", id) }
func (i *invented) TakeHere(key string) (engine.Answer, error) { return i.note("take here", key) }
func (i *invented) Refresh() bool                              { yes, _ := i.is("refreshing", "refresh"); return yes }
func (i *invented) Attach(id string) (opened bool, err error)  { return i.is("opened", "attach", id) }
func (i *invented) OpenIn(dir string) error                    { _, err := i.note("open", dir); return err }

func (i *invented) Repos(search string) ([]engine.ListedRepo, error) {
	_, err := i.note("repos", search)
	return nil, err
}
func (i *invented) RepoForm(name, path string) (engine.RepoForm, error) {
	_, err := i.note("form", name, path)
	return engine.RepoForm{Name: name}, err
}
func (i *invented) FindStart(name, path, setup string, domains []string) (engine.AppForm, error) {
	_, err := i.note("find", name, path, setup, domains)
	return engine.AppForm{Start: "x", Env: []string{"A=b"}}, err
}
func (i *invented) RepoTree(name, path, dir string) ([]work.Entry, error) {
	_, err := i.note("tree", name, path, dir)
	return []work.Entry{{Name: "docs", Dir: true}}, err
}
func (i *invented) IsCopy(name, path string) error {
	if name == "eve/widgets" {
		return engine.Refused("Its origin is another.")
	}
	return nil
}
func (i *invented) SaveRepo(r engine.RepoChange) error {
	_, err := i.note("save", fmt.Sprintf("%+v", r))
	return err
}
func (i *invented) StopRepo(name string) error { _, err := i.note("stop", name); return err }
func (i *invented) Settings() (engine.SettingsForm, error) {
	_, err := i.note("settings")
	return engine.SettingsForm{Nuances: "Plain."}, err
}
func (i *invented) SaveSettings(nuances, guides string, sessions int) error {
	_, err := i.note("save", nuances, guides, sessions)
	return err
}
func (i *invented) Keep(id, lesson string, everywhere bool) error {
	_, err := i.note("keep", id, lesson, everywhere)
	return err
}
func (i *invented) Dismiss(id string) error { _, err := i.note("dismiss", id); return err }
func (i *invented) ChooseFolder(prompt, at string) (string, error) {
	_, err := i.note("choose", prompt, at)
	return i.chosen, err
}

// atWork is a board that gives orders to an invented engine.
type atWork struct {
	*served
	*invented
	claude   bool  // the program that connects is a session
	unknown  error // or nobody knows
	mac, log []string
	stopped  int
}

func atDesk(t *testing.T) *atWork {
	t.Helper()
	w := &atWork{invented: &invented{}}
	s := New(agentdesk.Page, nil, refuse)
	s.Obey(Desk{
		Engine: w.invented, Terminals: w.invented, Quit: func() { w.stopped++ }, Start: "agent-desk --data '/x/a <b>'",
		Claude: func(int) (bool, error) { return w.claude, w.unknown },
		Notify: func(title, body, _ string) error { w.mac = append(w.mac, title+": "+body); return nil },
		Log:    func(line string) { w.log = append(w.log, line) },
	})
	w.served = serve(t, s)
	return w
}

// from are the headers of the page.
func (w *atWork) from(more ...string) []string {
	return append([]string{"Origin", "http://" + w.at, "X-Desk-Token", w.token}, more...)
}

var (
	aPrint = strings.Repeat("a", 64)
	both   = aPrint + "." + aPrint
)

// Of each order: what the page sends, what the engine is asked for and, by what it answers, what the page gets.
var all = []struct {
	path, body, asks string
	says             map[engine.Answer]string
}{
	{"/take", `{"key":"widgets#7","print":"ab","criteria":"One\nTwo"}`, "hand widgets#7 ab 2 [One Two]", map[engine.Answer]string{
		engine.Handed: `200 {"taken":true}`, engine.Gone: `404 {"error":"That issue is no longer open to hand over"}`,
		engine.Changed: `409 {"error":"The issue has changed since you looked at it. Read it again"}`, engine.Lacks: `409 {"error":"It needs at least one acceptance criterion"}`,
		"fails": `502 {"error":"GitHub did not accept the change"}`}},
	{"/criteria", `{"key":"widgets#7","print":"ab"}`, "criteria widgets#7 ab", map[engine.Answer]string{"": `200 {"criteria":["It adds up"],"missing":""}`, "fails": didNot}},
	{"/ask-review", `{"key":"widgets!9"}`, "ask widgets!9", map[engine.Answer]string{
		engine.Asked: `200 {"asked":true}`, engine.Gone: `404 {"error":"That pull request is no longer open to review"}`,
		engine.Busy: `409 {"error":"It is already being reviewed"}`, "fails": `502 {"error":"GitHub did not answer. Try again"}`}},
	{"/add-pull", `{"url":"https://github.com/dana/widgets/pull/9"}`, "add https://github.com/dana/widgets/pull/9", map[engine.Answer]string{
		engine.Added: `200 {"added":true}`, engine.Listed: `200 {"added":false,"message":"It is already in the list."}`,
		engine.Invalid:    `400 {"error":"That is not the link of a GitHub pull request."}`,
		engine.Unreadable: `404 {"error":"GitHub did not find that pull request, or your account cannot read it."}`,
		engine.Closed:     `409 {"error":"That pull request is closed."}`,
		engine.OfAnAgent:  `409 {"error":"That pull request is agent-desk's: it is reviewed on its own."}`,
		engine.NameTaken:  `409 {"error":"Another repo in agent-desk is also called widgets, so it cannot be reviewed here."}`,
		"fails":           `502 {"error":"GitHub did not answer. Try again."}`}},
	{"/remove-pull", `{"key":"widgets!9"}`, "remove widgets!9", map[engine.Answer]string{
		engine.Removed: `200 {"removed":true}`, engine.Gone: `404 {"error":"That pull request cannot be removed"}`, "fails": notWritten}},
	{"/hide-pull", `{"key":"widgets!9"}`, "hide widgets!9", map[engine.Answer]string{
		engine.Hidden: `200 {"hidden":true}`, engine.Gone: `404 {"error":"That pull request cannot be hidden"}`, "fails": notWritten}},
	{"/show-pull", `{"key":"widgets!9"}`, "show widgets!9", map[engine.Answer]string{
		engine.Shown: `200 {"shown":true}`, engine.Gone: `404 {"error":"That pull request is not hidden"}`, "fails": notWritten}},
	{"/snooze", `{"key":"widgets!9","until":"tomorrow"}`, "snooze widgets!9 tomorrow", map[engine.Answer]string{
		engine.Snoozed: `200 {"snoozed":true}`, engine.Gone: `404 {"error":"That cannot be snoozed now"}`, "fails": notWritten}},
	{"/wake", `{"key":"widgets!9"}`, "wake widgets!9", map[engine.Answer]string{
		engine.Woken: `200 {"woken":true}`, engine.Gone: `404 {"error":"That is not waiting"}`, "fails": notWritten}},
	{"/approve", `{"key":"widgets#7","print":"` + both + `"}`, "approve widgets#7 " + both, map[engine.Answer]string{
		engine.Approved: `200 {"approved":true}`, engine.Gone: `404 {"error":"There is nothing to approve in that task any more"}`,
		engine.Changed: `409 {"error":"The files changed since you looked at them. Look at them again"}`, "fails": `502 {"error":"Could not write the approval down"}`}},
	{"/say", `{"key":"widgets#7","text":"Use the other one","how":"stop"}`, "say widgets#7 Use the other one stop", map[engine.Answer]string{
		engine.Said: `200 {"said":true}`, engine.Gone: `404 {"error":"There is no session to tell it to any more"}`,
		engine.Inside: `409 {"error":"You are in this session in the terminal"}`, "fails": notWritten}},
	{"/post-review", `{"key":"widgets!9","print":"` + aPrint + `","event":"APPROVE","close":"T1,T12"}`, "post widgets!9 " + aPrint + " APPROVE 2 [T1 T12]", map[engine.Answer]string{
		engine.Posted: `200 {"posted":true}`, engine.Gone: `404 {"error":"There is no review to post on that pull request any more"}`,
		engine.Changed: `409 {"error":"The review changed since you read it. Read it again"}`,
		engine.Spoke:   `412 {"error":"Somebody wrote in a thread since this draft. Review it again"}`,
		engine.Early:   `425 {"error":"Its CI is still running. Approve it when it ends, or post it as a comment now"}`,
		engine.Pending: `423 {"error":"You have a review of that pull request started on GitHub. Submit it or discard it there, and post this one again"}`,
		"fails":        `502 {"error":"GitHub did not take the review"}`}},
	{"/mark-posted", `{"key":"widgets!9"}`, "mark widgets!9", map[engine.Answer]string{
		engine.Marked: `200 {"marked":true}`, engine.Gone: `404 {"error":"There is no draft to mark on that pull request any more"}`, "fails": notWritten}},
	{"/discard-review", `{"key":"widgets!9"}`, "discard widgets!9", map[engine.Answer]string{
		engine.Discarded: `200 {"discarded":true}`, engine.Gone: `404 {"error":"There is no review to discard on that pull request any more"}`,
		engine.Busy: `409 {"error":"Its session is in use. Leave it and try again"}`, "fails": `502 {"error":"The engine could not discard it. Try again."}`}},
	{"/take-here", `{"key":"widgets#7"}`, "take here widgets#7", map[engine.Answer]string{
		engine.TakenHere: `200 {"taken":true}`, engine.Gone: `404 {"error":"Your other computer does not have it any more"}`, "fails": `502 {"error":"GitHub did not accept the change"}`}},
	{"/attach", `{"key":"widgets#7"}`, "attach s7", map[engine.Answer]string{
		"opened": `200 {"opened":true}`, "no": `200 {"opened":false}`, "fails": `500 {"error":"Internal error"}`}},
	{"/open-claude", `{"key":"gears!3"}`, "open /x/clones/eve/gears", map[engine.Answer]string{
		"": `200 {"opened":true}`, "fails": `500 {"error":"Internal error"}`}},
	{"/refresh", "", "refresh", map[engine.Answer]string{"refreshing": `200 {"refreshing":true}`, "no": `200 {"refreshing":false}`}},
	{"/noticed", `{"id":"nobody made it"}`, "", map[engine.Answer]string{"": `200 {"confirmed":false}`}},
	{"/quit", "", "", map[engine.Answer]string{"": `200 {"stopping":true}`}},
	{"/try-now", "", "try now", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},

	{"/repos", `{"search":"al"}`, "repos al", map[engine.Answer]string{"": `200 {"repos":[]}`, "fails": didNot}},
	{"/repo-form", `{"name":"dana/album","path":"/x"}`, "form dana/album /x", map[engine.Answer]string{"": aForm, "fails": didNot}},
	{"/find-start", `{"name":"dana/album","path":"/x","setup":"npm ci","domains":["a.org"]}`, "find dana/album /x npm ci [a.org]", map[engine.Answer]string{"": `200 {"start":"x","env":["A=b"],"images":[]}`, "fails": didNot}},
	{"/repo-tree", `{"name":"dana/album","path":"/x","dir":"src/"}`, "tree dana/album /x src/", map[engine.Answer]string{"": `200 {"entries":[{"name":"docs","dir":true}]}`, "fails": didNot}},
	{"/choose-folder", `{"prompt":"Where?","at":"/x"}`, "choose Where? /x", map[engine.Answer]string{"": `200 {"path":null}`, "fails": didNot}},
	{"/trust-folder", `{"name":"dana/album","path":"/x"}`, "open /x", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
	{"/repo", aRepo, "save {Name:dana/album Path:/x Setup:npm ci Checks:[npm test] Domains:[] Protected:[a/] Facts:[] App:{Start:x Env:[A=b] Images:[]} Agents:2 Rounds:4 Skills:[] Nuances:Plain.}",
		map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
	{"/stop-repo", `{"name":"dana/album"}`, "stop dana/album", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
	{"/settings-form", "", "settings", map[engine.Answer]string{"": `200 {"voice":"Plain.","guides":"","shown":"","sessions":0}`, "fails": didNot}},
	{"/settings", `{"voice":"Plain.","guides":"/g","sessions":3}`, "save Plain. /g 3", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},

	{"/merge", `{"key":"widgets!9","sha":"cccccccccccccccccccccccccccccccccccccccc"}`, "merge widgets!9 cccccccccccccccccccccccccccccccccccccccc", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
	{"/reviewers", `{"key":"widgets!9"}`, "reviewers widgets!9", map[engine.Answer]string{"": `200 {"people":[{"login":"eve","name":"Eve"}]}`, "fails": didNot}},
	{"/invite", `{"key":"widgets!9","login":"eve"}`, "invite widgets!9 eve", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
	{"/uninvite", `{"key":"widgets!9","login":"eve"}`, "uninvite widgets!9 eve", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
	{"/keep-lesson", `{"id":"GVTQK6IM","lesson":"No jokes","where":"all"}`, "keep GVTQK6IM No jokes true", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
	{"/dismiss-lesson", `{"id":"GVTQK6IM"}`, "dismiss GVTQK6IM", map[engine.Answer]string{"": `200 {"done":true}`, "fails": didNot}},
}

const (
	didNot = `502 {"error":"It did not work: no luck"}`
	aRepo  = `{"name":"dana/album","path":"/x","setup":"npm ci","voice":"Plain.","checks":["npm test"],"domains":[],"protected":["a/"],"facts":[],"skills":[],"app":{"start":"x","env":["A=b"],"images":[]},"agents":2,"rounds":4}`
	// As the page reads it.
	aForm = `200 {"name":"dana/album","added":false,"path":"","shown":"","folder":{"kind":"","text":""},"clash":null,"found":null,"base":"","setup":"","checks":[],"domains":[],"protected":[],"facts":[],` +
		`"app":{"start":"","env":[],"images":[]},"agents":0,"rounds":0,"busy":null,"finding":false,"skills":[],"choices":[],"shared":[],"voice":""}`
)

const notWritten = `502 {"error":"The engine could not write it down. Try again."}`

// The board that the orders are about.
const shown = `{"tasks":[{"key":"widgets#7","sessionId":"s7"},{"key":"widgets#8","sessionId":null}],
	"reviews":[{"key":"widgets!9","sessionId":"s9"}],
	"requested":[{"key":"gears!3","state":"new","path":null},{"key":"gears!3","state":"untrusted","path":"/x/clones/eve/gears"},{"key":"gears!4","state":"new","path":"/x"}]}`

func TestOrders(t *testing.T) {
	w := atDesk(t)
	w.Show([]byte(shown))
	for _, x := range all {
		for answer, says := range x.says {
			w.asked, w.log, w.answer, w.err = nil, nil, answer, nil
			if answer == "fails" {
				w.err = errors.New("no luck")
			}
			if status, body := w.post(x.path, x.body, w.from()...); fmt.Sprint(status, " ", body) != says {
				t.Errorf("%s, %q: %d %s, and not %s", x.path, answer, status, body, says)
			}
			if got := strings.Join(w.asked, "; "); got != x.asks {
				t.Errorf("%s asks for %q", x.path, got)
			}
			if failed := strings.Contains(strings.Join(w.log, ""), "no luck"); failed != (answer == "fails") {
				t.Errorf("%s, %q: it says %q", x.path, answer, w.log)
			}
		}
	}
	paths := []string{}
	for _, x := range all {
		paths = append(paths, x.path)
	}
	if got := slices.Sorted(maps.Keys(w.orders)); !slices.Equal(got, slices.Sorted(slices.Values(paths))) {
		t.Errorf("the orders are %q", got)
	}
	w.answer, w.err = "something new", nil // nobody may take it for done
	if status, _ := w.post("/post-review", all[11].body, w.from()...); status != 502 {
		t.Errorf("an answer that the table does not have: %d", status)
	}
}

// refuses checks that nothing comes of an order.
func (w *atWork) refuses(why string, status int, path, body string, headers ...string) {
	w.t.Helper()
	w.asked, w.stopped = nil, 0
	if got, said := w.post(path, body, headers...); got != status || !strings.HasPrefix(said, `{"error":`) {
		w.t.Errorf("%s, %s: %d %s", path, why, got, said)
	}
	if w.asked != nil || w.stopped != 0 {
		w.t.Errorf("%s, %s: it was done", path, why)
	}
}

func TestOrdersOnlyFromThePage(t *testing.T) {
	w, other := atDesk(t), atDesk(t)
	w.Show([]byte(shown))
	ours := "http://" + w.at
	for _, x := range all {
		for why, headers := range map[string][]string{
			"without anything":     nil,
			"without its origin":   {"X-Desk-Token", w.token},
			"from another site":    {"X-Desk-Token", w.token, "Origin", "https://evil.example"},
			"from another program": {"X-Desk-Token", w.token, "Origin", "http://" + other.at},
			"from a frame":         {"X-Desk-Token", w.token, "Origin", "null"},
			"without the token":    {"Origin", ours},
			"with an old token":    {"Origin", ours, "X-Desk-Token", other.token},
			"with the run":         {"Origin", ours, "X-Desk-Token", w.run},
			"with another host":    w.from("Host", "evil.example"),
			"as another site":      w.from("Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"),
		} {
			w.refuses(why, http.StatusForbidden, x.path, x.body, headers...)
		}
		for _, method := range []string{"GET", "PUT", "OPTIONS"} {
			w.asked, w.stopped = nil, 0
			if res := w.send(method+" "+x.path, w.from()...); res.StatusCode != 405 || res.Header.Get("Allow") != "POST" || w.asked != nil || w.stopped != 0 {
				t.Errorf("%s %s: %d, and it asked for %q", method, x.path, res.StatusCode, w.asked)
			}
		}
	}
}

// Whatever it knows, a session of Claude does not do what is only for the owner; nor anybody, when it cannot be told who it is.
func TestOrdersOnlyFromHim(t *testing.T) {
	w := atDesk(t)
	w.Show([]byte(shown))
	var only []string
	for _, x := range all {
		if w.orders[x.path].him == (him{}) {
			continue
		}
		only = append(only, x.path)
		w.claude, w.unknown = true, nil
		w.refuses("from a session", http.StatusForbidden, x.path, x.body, w.from()...)
		w.claude, w.unknown = false, errors.New("lsof: timed out")
		w.refuses("from nobody knows whom", http.StatusBadGateway, x.path, x.body, w.from()...)
	}
	if want := []string{"/take", "/criteria", "/approve", "/say", "/post-review", "/mark-posted", "/discard-review", "/take-here", "/quit", "/try-now",
		"/repo-form", "/find-start", "/repo-tree", "/choose-folder", "/trust-folder", "/repo", "/stop-repo", "/settings-form", "/settings", "/merge", "/reviewers", "/invite", "/uninvite", "/keep-lesson", "/dismiss-lesson"}; !slices.Equal(only, want) {
		t.Errorf("only he can %q, and not %q", only, want)
	}
}

func TestSizes(t *testing.T) {
	w := atDesk(t)
	for _, x := range all {
		if x.body == "" {
			continue
		}
		size := 1024
		switch x.path {
		case "/take", "/say", "/repos", "/repo-form", "/find-start", "/repo-tree", "/choose-folder", "/trust-folder", "/stop-repo", "/keep-lesson":
			size = 8192
		case "/repo", "/settings":
			size = 32768
		}
		fill := func(n int) string { return x.body[:len(x.body)-1] + strings.Repeat(" ", n-len(x.body)) + "}" }
		w.refuses("too large", http.StatusRequestEntityTooLarge, x.path, fill(size+1), w.from()...)
		if status, _ := w.post(x.path, fill(size), w.from()...); status == http.StatusRequestEntityTooLarge || status == http.StatusBadRequest {
			t.Errorf("%s: %d with %d bytes", x.path, status, size)
		}
	}
	long := strings.Repeat("é", engine.MaxSaid)
	w.refuses("too long", 400, "/say", `{"key":"k","text":"`+long+`x","how":"send"}`, w.from()...)
	if status, _ := w.post("/say", `{"key":"k","text":"`+long+`","how":"send"}`, w.from()...); status == 400 {
		t.Error("a message as long as it may be is refused")
	}
}

func TestOrdersThatSayNothing(t *testing.T) {
	w := atDesk(t)
	for _, x := range all {
		if x.body == "" {
			continue
		}
		for _, body := range []string{"", "x", "null", "[]", "{}", `"key"`, x.body + "{}", strings.Replace(x.body, `":"`, `":["`, 1), `{"key":7,"id":7,"url":7}`} {
			w.refuses("with "+body, http.StatusBadRequest, x.path, body, w.from()...)
		}
	}
	for path, bodies := range map[string][]string{
		"/snooze":      {`{"key":"k","until":"for ever"}`},
		"/keep-lesson": {`{"id":"x","lesson":"y","where":"here"}`},
		"/approve":     {`{"key":"k","print":"x"}`, `{"key":"k","print":"` + aPrint + `"}`},
		"/say":         {`{"key":"k","text":" \n","how":"send"}`, `{"key":"k","text":"x","how":"shout"}`, `{"key":"k","text":"not an id","how":"again"}`},
		"/post-review": {
			`{"key":"k","print":"` + both + `","event":"APPROVE","close":""}`, `{"key":"k","print":"` + aPrint + `","event":"MERGE","close":""}`,
			`{"key":"k","print":"` + aPrint + `","event":"APPROVE","close":"T1,"}`, `{"key":"k","print":"` + aPrint + `","event":"APPROVE","close":"PRRT_x"}`},
	} {
		for _, body := range bodies {
			w.refuses("with "+body, http.StatusBadRequest, path, body, w.from()...)
		}
	}
	w.answer = engine.Posted
	if w.post("/post-review", `{"key":"k","print":"`+aPrint+`","event":"COMMENT","close":""}`, w.from()...); w.asked[len(w.asked)-1] != "post k "+aPrint+" COMMENT 0 []" {
		t.Errorf("with no thread it asks for %q", w.asked)
	}
}

func TestRepoOrders(t *testing.T) {
	w := atDesk(t)
	for _, wrong := range [][2]string{
		{`"checks":["npm test"]`, `"checks":"npm test"`}, {`"skills":[]`, `"skills":[1]`}, {`"facts":[],`, ``}, {`"rounds":4`, `"rounds":"4"`}, {`{"start":"x","env":["A=b"],"images":[]}`, `null`},
		{`"env":["A=b"]`, `"env":{}`}, {`"start":"x"`, `"start":1`},
	} {
		w.refuses("with "+wrong[1], http.StatusBadRequest, "/repo", strings.Replace(aRepo, wrong[0], wrong[1], 1), w.from()...)
	}
	w.err = engine.Refused("It is busy.")
	if status, body := w.post("/stop-repo", `{"name":"dana/album"}`, w.from()...); status != http.StatusConflict || body != `{"error":"It is busy."}` {
		t.Errorf("what he can put right: %d %s", status, body)
	}
	w.err, w.chosen = nil, "/x/album"
	w.refuses("which is not a copy", http.StatusConflict, "/trust-folder", `{"name":"eve/widgets","path":"/x"}`, w.from()...)
	if _, body := w.post("/choose-folder", `{"prompt":"`+strings.Repeat("x", 300)+`","at":""}`, w.from()...); body != `{"path":"/x/album"}` || w.asked[0] != "choose "+strings.Repeat("x", 200)+" " {
		t.Errorf("of a folder he chose: %s, and it asked for %q", body, w.asked)
	}
}

// Two dialogs at once would be one behind the other.
func TestOneDialogAtATime(t *testing.T) {
	open, choose := make(chan bool), make(chan bool)
	table := (&Server{}).table(Desk{Engine: &invented{}, Terminals: waiting{&invented{}, open, choose}})
	ask := func() (any, error) { return table["/choose-folder"].gives(asked{}, nil) }
	first := make(chan error)
	go func() { _, err := ask(); first <- err }()
	<-open
	if _, err := ask(); err != engine.Refused("A dialog to choose a folder is already open. Close it first.") {
		t.Errorf("the second one gives %v", err)
	}
	choose <- true
	if err := <-first; err != nil {
		t.Error(err)
	}
	go func() { <-open; choose <- true }()
	if _, err := ask(); err != nil {
		t.Errorf("once it is closed: %v", err)
	}
}

type waiting struct {
	*invented
	open, choose chan bool
}

func (w waiting) ChooseFolder(string, string) (string, error) {
	w.open <- true
	<-w.choose
	return "", nil
}

// Which session, and which folder, is what the board shows of that row: nothing in the request says it.
func TestOpensOnlyWhatIsShown(t *testing.T) {
	w := atDesk(t)
	w.refuses("with no board yet", http.StatusNotFound, "/attach", `{"key":"widgets#7"}`, w.from()...)
	w.Show([]byte(shown))
	for _, key := range []string{"widgets#8", "widgets#1", ""} {
		w.refuses(key, http.StatusNotFound, "/attach", `{"key":"`+key+`","sessionId":"s7"}`, w.from()...)
	}
	for _, key := range []string{"gears!4", "widgets#7"} {
		w.refuses(key, http.StatusNotFound, "/open-claude", `{"key":"`+key+`","path":"/x/clones/eve/gears"}`, w.from()...)
	}
	if w.post("/attach", `{"key":"widgets!9"}`, w.from()...); !slices.Equal(w.asked, []string{"attach s9"}) {
		t.Errorf("of a review it asks for %q", w.asked)
	}
}

func TestWhatHeApproves(t *testing.T) {
	w := atDesk(t)
	const none = `{"error":"There is nothing to approve in that task"}`
	w.wants(404, none, "GET /review?key=widgets%237")
	w.wants(400, `{"error":"Invalid request"}`, "GET /review")
	w.seen = &engine.Protected{Paths: []string{"vercel.json"}, Patch: "+<b>\n", Print: both}
	if status, body := w.ask("GET /review?key=widgets%237"); status != 200 || body != `{"paths":["vercel.json"],"patch":"+<b>\n","unmet":[],"print":"`+both+`"}` {
		t.Errorf("%d %s", status, body)
	}
	w.err = engine.CannotApprove("They cannot be shown.")
	w.wants(409, `{"error":"They cannot be shown."}`, "GET /review?key=widgets%237")
	w.err = errors.New("git: no luck")
	w.wants(500, `{"error":"Internal error"}`, "GET /review?key=widgets%237")
	w.asked = nil
	w.wants(403, notAllowed, "GET /review?key=widgets%237", "Sec-Fetch-Site", "cross-site")
	if w.asked != nil {
		t.Error("another site has it looked at")
	}
}

func TestPicture(t *testing.T) {
	w := atDesk(t)
	const asked = "GET /shot?key=widgets%237&file=1-after-390.png"
	w.wants(200, "png", asked)
	for _, query := range []string{"", "?key=widgets%237", "?key=widgets%238&file=1-after-390.png", "?key=widgets%237&file=../shown.json"} {
		w.wants(404, `{"error":"Not found"}`, "GET /shot"+query)
	}
	w.wants(403, notAllowed, asked, "Sec-Fetch-Site", "cross-site")
}

func TestQuit(t *testing.T) {
	w := atDesk(t)
	for range 2 { // the second one is for whoever stops it to leave aside
		if status, body := w.post("/quit", `{"key":"x"}`, w.from()...); status != 200 || body != `{"stopping":true}` {
			t.Errorf("%d %s", status, body)
		}
	}
	if w.stopped != 2 {
		t.Errorf("it stopped %d times", w.stopped)
	}
}

// What the browser keeps for when there is no engine. It has nothing of this run, and asks for nothing.
func TestOffline(t *testing.T) {
	w := atDesk(t)
	res := w.send("GET /offline.html")
	csp := res.Header.Get("Content-Security-Policy")
	_, page := w.read(res)
	for _, tag := range []string{"style", "script"} {
		_, text, _ := strings.Cut(page, "<"+tag+">")
		text, _, _ = strings.Cut(text, "</"+tag+">")
		if hash := sha256.Sum256([]byte(text)); text == "" || !strings.Contains(csp, tag+"-src 'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"';") {
			t.Errorf("its %s cannot run with %q", tag, csp)
		}
	}
	if !strings.HasPrefix(csp, "default-src 'none'; ") || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("%v", res.Header)
	}
	if !strings.Contains(page, `<code id="cmd">agent-desk --data &#39;/x/a &lt;b&gt;&#39;</code>`) || !strings.Contains(page, `src="data:image/svg+xml;base64,PHN2Zy`) {
		t.Error("it has not the command, or the picture")
	}
	if strings.Contains(page, w.token) || strings.Contains(page, w.run) || regexp.MustCompile(`__[A-Z]+__|src="/|url\(`).MatchString(page) {
		t.Error("it has something of this run, or asks for something")
	}

	res = w.send("GET /sw.js")
	_, worker := w.read(res)
	hash := sha256.Sum256([]byte(page))
	if name := fmt.Sprintf("'agent-desk-offline-%x'", hash[:6]); !strings.Contains(worker, name) || strings.Contains(worker, "__PAGE__") {
		t.Error("a worker that is not of that page")
	}
	if res.Header.Get("Content-Type") != "text/javascript; charset=utf-8" || res.Header.Get("Service-Worker-Allowed") != "/" {
		t.Errorf("%v", res.Header)
	}
	open(t).wants(404, notFound, "GET /sw.js")
}
