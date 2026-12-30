package shots

// The pictures an agent asks for, and the commands that a reviewer has run: it leaves a request in its temp folder and waits for the file to go; the answer is then in a folder it can read
// and not write. One at a time in the whole engine, and without holding its passes. The last one that worked out is kept for the owner.

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/host"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

const (
	requestTime = 2 * time.Minute
	runTime     = 5 * time.Minute // so that it is answered within the 10 minutes that a command of a session can last
	maxRequests = 10
	maxLog      = 2000
)

// Of is what some pictures are of: the change of an issue, or what the reviewer of a pull request looked at.
type Of struct {
	Repo   string
	Number int
	Review bool
}

// With the whole name of its repo: the engine before this one wrote it so in "doing".
func (o Of) key() string {
	if o.Review {
		return config.PullKey(o.Repo, o.Number)
	}
	return o.Repo + "#" + strconv.Itoa(o.Number)
}

// Working is a task whose session is at work.
type Working struct {
	Of
	Repo     config.Repo
	Attempt  int // or the round of the review
	At       work.Workspace
	Own, Out string // where the session writes, its $TMPDIR, and where it reads the answers
	Setup    string // the $TMPDIR of who prepared the worktree, where `setup` leaves what does not fit in it
	Commit   string // for a reviewer: the one that it reads, which has to be what the worktree has
	Not      string // why there can be none now. "": there can
	Fresh    bool   // nobody has prepared a worktree for it: its commit is taken from the copies of its review, and what its app needs is installed here
}

// Deps is what the pictures need of the engine.
type Deps struct {
	Root      string // where the pictures of the owner are kept
	Studio    string // where the copies of the worktrees are made
	Browser   string // "": there is none
	Home      string // of the user
	Path      string // the PATH the app gets
	Run       host.Run
	Worktrees interface {
		Changes(config.Repo, work.Workspace) (work.Changes, error)
		TakeOut(r config.Repo, base string, paths []string, to string) error
		Holds(r config.Repo, m work.Workspace, sha string) (unseen []string, err error)
	}
	Pulls interface {
		Changes(r config.Repo, n int, sha string) (dir string, c work.Changes, err error)
	}
	Now     func() time.Time
	Changed func()            // what the owner sees is another; it is called from any goroutine
	Log     func(line string) // from any goroutine
}

// Who takes them. room makes a folder where install leaves an app ready to start, and uninstall deletes it. prepare reads the worktree; shoot works on
// what it left; clear deletes it, and reset what an engine that is not there left.
type studio interface {
	room() (string, error)
	install(ctx context.Context, w Working, room string) error
	uninstall(room string) error
	problem() string
	prepare(w Working, before bool) (prepared, error)
	shoot(ctx context.Context, j job) (taken, error)
	run(ctx context.Context, j job) (ran, error)
	clear() error
	reset() error
}

// What is kept of the last one that worked out. print: of what the pictures show.
type kept struct {
	desk.Pictures
	Print string `json:"print"`

	Attached map[string]string `json:"attached,omitempty"` // where each file is on GitHub, once it is in the pull request
}

// What a copy of a worktree is of. unseen: what it has that is not in the pull request, for a reviewer.
type prepared struct {
	print  string
	unseen []string
}

// What is installed for a review, or is being: of a commit, and while its session is at work. why: it could not be done.
type installed struct {
	commit, room, why string
	stop              context.CancelCauseFunc
	done              chan struct{}
}

// Where the copy is in a room. Its other folder is what a worktree of an agent has in the $TMPDIR of its session.
func placeIn(room string) place {
	temp := filepath.Join(room, "temp")
	return place{filepath.Join(room, "copy"), temp, temp}
}

type current struct {
	key  string
	stop context.CancelCauseFunc
	done chan struct{}
}

// Desk takes the pictures, one request at a time, and keeps the ones of the owner.
type Desk struct {
	d      Deps
	studio studio

	// Of the goroutine that calls Look, Drop and Close.
	asked   map[string]struct{ attempt, n int }
	current *current
	ready   map[string]*installed
	closed  bool

	doing string // the file with the request that is being done
	cut   string // the one that an engine died with. Of who is doing a request

	mu   sync.Mutex // of what is kept, and of its files
	kept map[string]*kept
}

// New is the desk of the pictures of an engine.
func New(d Deps) *Desk { return newDesk(d, &realStudio{d: d}) }

func newDesk(d Deps, s studio) *Desk {
	cut, _ := os.ReadFile(filepath.Join(d.Root, "doing")) // none
	return &Desk{d: d, studio: s, doing: filepath.Join(d.Root, "doing"), cut: string(cut),
		asked: map[string]struct{ attempt, n int }{}, ready: map[string]*installed{}, kept: map[string]*kept{}}
}

// Ready says whether an agent of that repo can ask for them.
func (d *Desk) Ready(repo config.Repo) bool { return repo.App != nil && d.studio.problem() == "" }

// Reset deletes what an engine that died left in the studio.
func (d *Desk) Reset() error { return d.studio.reset() }

// Look takes the requests of the tasks whose session is at work, in each pass: what was being done for one that is not is over. It only copies the
// worktree; the rest goes on by itself.
func (d *Desk) Look(working []Working) {
	if d.current != nil {
		select {
		case <-d.current.done:
			d.current = nil
		default:
			if !slices.ContainsFunc(working, func(w Working) bool { return w.key() == d.current.key }) {
				d.current.stop(errEnded)
			}
		}
	}
	for key := range d.ready {
		if !slices.ContainsFunc(working, func(w Working) bool { return w.Fresh && w.key() == key }) {
			d.uninstall(key)
		}
	}
	for _, w := range working {
		if d.closed || w.Repo.App == nil && !w.Review || !w.Fresh && d.current != nil {
			continue
		}
		found := readRequest(filepath.Join(w.Own, shotsFile))
		if found == nil {
			continue
		}
		if !w.Fresh {
			d.begin(w, *found)
			continue
		}
		// While it is installed the request waits where it is, and those of others go on.
		i := d.install(w)
		if i == nil || d.current != nil {
			continue
		}
		p := placeIn(i.room)
		w.At.Dir, w.Setup, w.Not = p.dir, p.temp, cmp.Or(w.Not, i.why)
		d.begin(w, *found)
		if i.why != "" {
			d.uninstall(w.key()) // the next one tries again
		}
	}
}

// install gives what the app of a review needs, once it is there. nil: not yet.
func (d *Desk) install(w Working) *installed {
	key := w.key()
	if i := d.ready[key]; i != nil && i.commit != w.Commit {
		d.uninstall(key)
	}
	i := d.ready[key]
	if i == nil {
		ctx, stop := context.WithCancelCause(context.Background())
		i = &installed{commit: w.Commit, stop: stop, done: make(chan struct{})}
		d.ready[key] = i
		room, err := d.studio.room()
		i.room = room
		go func() {
			defer close(i.done)
			if err == nil {
				err = d.studio.install(ctx, w, room)
			}
			if err != nil {
				i.why = text.Cut(err.Error(), 2*maxLog) + "\nAsk again if it may be a matter of the moment. If it happens twice, finish without it."
			}
			d.d.Changed()
		}()
	}
	select {
	case <-i.done:
		return i
	default:
		return nil
	}
}

func (d *Desk) uninstall(key string) {
	i := d.ready[key]
	delete(d.ready, key)
	i.stop(errEnded)
	go func() {
		<-i.done
		if i.room == "" {
			return
		}
		if err := d.studio.uninstall(i.room); err != nil {
			d.d.Log("Could not delete what was installed for " + key + ": " + said(err))
		}
	}()
}

func (d *Desk) done() {
	d.cut = ""
	if err := os.Remove(d.doing); err != nil && !errors.Is(err, os.ErrNotExist) {
		d.d.Log(err.Error())
	}
}

func (d *Desk) cleared() {
	if err := d.studio.clear(); err != nil {
		d.d.Log("Could not delete a copy made for the pictures: " + said(err))
	}
	d.done()
}

func said(err error) string { return text.Cut(err.Error(), 500) }

func (d *Desk) begin(w Working, found found) {
	key := w.key()
	tell := func(a any, pngs map[string][]byte) {
		if err := reply(filepath.Join(w.Own, shotsFile), w.Out, found.stamp, a, pngs); err != nil {
			d.d.Log("The pictures of " + key + ": " + said(err))
		}
	}
	no := func(why string) { tell(map[string]any{"ok": false, "why": why}, nil) }
	was, n := d.asked[key], 1
	if was.attempt == w.Attempt {
		n = was.n + 1
	}
	d.asked[key] = struct{ attempt, n int }{w.Attempt, n}
	request, invalid := request{}, found.why
	if found.why == "" {
		request, invalid = parseRequest(found.text)
	}
	problem, limit := "", runTime
	if request.run == "" {
		if problem, limit = d.studio.problem(), requestTime; w.Repo.App == nil {
			problem = "This repo does not say how its app starts, so there are no pictures. A command can be run."
		}
	}
	switch {
	case n > maxRequests:
		no(fmt.Sprintf("This was request number %d, and an attempt has %d. Finish with what you have.", n, maxRequests))
		return
	case cmp.Or(problem, w.Not) != "":
		no(cmp.Or(problem, w.Not))
		return
	case invalid != "":
		no("The request is not valid: " + invalid + ".")
		return
	}
	stamp := key + " " + strconv.FormatFloat(found.stamp, 'f', -1, 64)
	if d.cut == stamp {
		d.done()
		no("The engine stopped while it was doing this request. Ask again, and if it happens twice, finish without it.")
		return
	}
	// Written down while it is done: if the engine dies meanwhile, the next one does not die of the same request.
	err := os.MkdirAll(d.d.Root, 0o700)
	if err == nil {
		err = os.WriteFile(d.doing, []byte(stamp), 0o600)
	}
	if err != nil {
		no(said(err))
		return
	}
	ctx, stop := context.WithCancelCause(context.Background())
	deadline := time.Now().Add(limit)
	ready, err := d.studio.prepare(w, request.before)
	if err != nil {
		stop(nil)
		d.cleared()
		no(said(err))
		return
	}
	c := &current{key, stop, make(chan struct{})}
	d.current = c
	go func() {
		defer close(c.done)
		defer stop(nil)
		defer d.cleared()
		if request.run != "" {
			came, err := d.studio.run(ctx, job{agentTemp: w.Setup, request: request, deadline: deadline})
			switch {
			case ctx.Err() != nil: // as below
			case err != nil:
				no(said(err))
			default:
				came.OK, came.Unseen = came.Why == "", ready.unseen
				tell(came, nil)
			}
			return
		}
		t, err := d.studio.shoot(ctx, job{*w.Repo.App, w.Setup, request, deadline})
		if ctx.Err() != nil {
			return // the session is over, or the engine stops: nobody is answered
		}
		if err != nil {
			no(said(err))
			return
		}
		a, shown, pngs := answerOf(t, w.Out)
		if len(ready.unseen) > 0 {
			a["notInThePull"] = ready.unseen
		}
		tell(a, pngs)
		if a["ok"] == false || len(shown) == 0 {
			return
		}
		maps.DeleteFunc(pngs, func(name string, _ []byte) bool {
			return !slices.ContainsFunc(shown, func(p desk.Picture) bool { return p.After == name || string(p.Before) == name })
		})
		lines := []string{}
		for _, x := range request.answers {
			lines = append(lines, x.said())
		}
		at := d.d.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		k := &kept{Pictures: desk.Pictures{At: at, Pictures: shown, Answers: lines, NoBefore: desk.OrNull(t.noBefore)}, Print: ready.print}
		if err := d.keep(w.Of, k, pngs); err != nil {
			d.d.Log("The pictures of " + key + ": " + said(err))
			return
		}
		d.d.Changed()
	}()
}

// ---- what the owner sees ----

func (d *Desk) folder(o Of) string {
	name := strconv.Itoa(o.Number)
	if o.Review {
		name = "pull-" + name
	}
	return filepath.Join(d.d.Root, config.Short(o.Repo), name)
}

func (d *Desk) write(folder string, k *kept) error {
	raw, err := json.Marshal(k, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, "shown.json"), raw, 0o600)
}

// Puts it in the place of the one there was, once it is whole.
func (d *Desk) keep(o Of, k *kept, pngs map[string][]byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dir := d.folder(o)
	next := dir + ".new"
	err := fill(next, pngs)
	if err == nil {
		err = d.write(next, k)
	}
	if err == nil {
		err = os.RemoveAll(dir)
	}
	if err == nil {
		err = os.Rename(next, dir)
	}
	if err == nil {
		d.kept[o.key()] = k
	}
	return err
}

// With the lock held. nil: none, or half written.
func (d *Desk) keptOf(o Of) *kept {
	key := o.key()
	if k, read := d.kept[key]; read {
		return k
	}
	var k *kept
	if raw, err := os.ReadFile(filepath.Join(d.folder(o), "shown.json")); err == nil {
		if json.Unmarshal(raw, &k, lenient...) != nil {
			k = nil
		}
	}
	d.kept[key] = k
	return k
}

// Seen is what the owner sees of them. nil: nothing.
func (d *Desk) Seen(o Of) *desk.Pictures {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := d.keptOf(o)
	if k == nil {
		return nil
	}
	shown := k.Pictures
	shown.Attached = len(k.Attached) > 0
	return &shown
}

// Attached gives where they are on GitHub, by the name of their file, and the folder that has them here.
func (d *Desk) Attached(o Of) (folder string, at map[string]string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if k := d.keptOf(o); k != nil {
		at = k.Attached
	}
	return d.folder(o), at
}

// Attach notes that they are there, so that they are uploaded once.
func (d *Desk) Attach(o Of, at map[string]string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if k := d.keptOf(o); k != nil {
		k.Attached = at
		if err := d.write(d.folder(o), k); err != nil {
			d.d.Log(said(err))
		}
	}
}

var aPicture = regexp.MustCompile(`^\d-(after|before)-\d{3,4}\.png$`)

// File is one of the pictures, or nil. Only one of the list: the name comes from a page.
func (d *Desk) File(o Of, name string) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := d.keptOf(o)
	if k == nil || !aPicture.MatchString(name) || !slices.ContainsFunc(k.Pictures.Pictures, func(p desk.Picture) bool {
		return p.After == name || string(p.Before) == name
	}) {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(d.folder(o), name))
	if err != nil {
		return nil
	}
	return raw
}

// Settle is told what goes out now, by its print: other than the one of the pictures, they show something else.
func (d *Desk) Settle(o Of, print string) {
	changed := func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		k := d.keptOf(o)
		if k == nil || k.Stale == (k.Print != print) {
			return false
		}
		k.Stale = k.Print != print
		if err := d.write(d.folder(o), k); err != nil {
			d.d.Log(said(err))
		}
		return true
	}()
	if changed {
		d.d.Changed()
	}
}

// Drop deletes what there is.
func (d *Desk) Drop(o Of) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := os.RemoveAll(d.folder(o)); err != nil {
		d.d.Log(said(err))
	}
	key := o.key()
	d.kept[key] = nil
	delete(d.asked, key)
}

// Close stops what is being done, and waits for it.
func (d *Desk) Close() {
	d.closed = true
	for _, i := range d.ready {
		i.stop(errEnded)
		<-i.done
	}
	if d.current != nil {
		d.current.stop(errEnded)
		<-d.current.done
	}
}

// ---- the request and its answer ----

// What was found in the place of a request. why: it is not one. stamp: when it was written, in milliseconds.
type found struct {
	stamp     float64
	text, why string
}

// The folder is the session's: what is there may be anything, a link or a pipe included. nil: there is none.
func readRequest(file string) *found {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return &found{why: "it is a link"}
	}
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	if !info.Mode().IsRegular() {
		return &found{why: "it is not a file"}
	}
	stamp := float64(info.ModTime().Unix())*1e3 + float64(info.ModTime().Nanosecond())/1e6
	// It may grow while it is read.
	raw, err := io.ReadAll(io.LimitReader(f, maxRequest+1))
	if err != nil {
		return nil
	}
	if len(raw) > maxRequest {
		return &found{stamp: stamp, why: fmt.Sprintf("it is over %d KB", maxRequest>>10)}
	}
	return &found{stamp: stamp, text: text.Valid(string(raw))}
}

func fill(dir string, pngs map[string][]byte) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, png := range pngs {
		if err := os.WriteFile(filepath.Join(dir, name), png, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// The answer first and then the request goes, which is what the agent waits for. One it has written again meanwhile stays, for the next pass.
func reply(file, out string, stamp float64, answer any, pngs map[string][]byte) error {
	if err := fill(out, pngs); err != nil {
		return err
	}
	raw, err := json.Marshal(answer, jsontext.AllowInvalidUTF8(true), jsontext.WithIndent(" "), json.Deterministic(true))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "answer.json"), raw, 0o600); err != nil {
		return err
	}
	if now := readRequest(file); now == nil || now.stamp == stamp {
		return os.RemoveAll(file)
	}
	return nil
}

// The answer to the agent, with the pictures as the owner keeps them and their files. Each one goes with the one from before, which is of the same
// page, at the same width and in the same order. One that looks as it did is only for the agent, which is told: it shows nothing to anybody.
func answerOf(t taken, out string) (answer map[string]any, shown []desk.Picture, pngs map[string][]byte) {
	shown, pngs = []desk.Picture{}, map[string][]byte{}
	same := []string{}
	theirs, pages, why := []desk.Picture{}, []map[string]any{}, t.why // theirs: with the whole names
	for i, v := range t.after.seen {
		var past []shot
		if t.before != nil && i < len(t.before.seen) {
			past = t.before.seen[i].shots
		}
		for _, taken := range v.shots {
			n := len(theirs) + 1
			p := desk.Picture{Title: taken.title, Width: v.width, After: fmt.Sprintf("%d-after-%d.png", n, v.width)}
			pngs[p.After] = taken.png
			if old := slices.IndexFunc(past, func(x shot) bool { return x.step == taken.step }); old >= 0 {
				p.Before, p.BeforeFailed = desk.OrNull(fmt.Sprintf("%d-before-%d.png", n, v.width)), past[old].missed
				pngs[string(p.Before)] = past[old].png
			}
			if p.Before != "" && p.BeforeFailed == "" && alike(taken.png, pngs[string(p.Before)]) {
				same = append(same, fmt.Sprintf("%s, %d px", p.Title, p.Width))
			} else {
				shown = append(shown, p)
			}
			p.After = filepath.Join(out, p.After)
			if p.Before != "" {
				p.Before = desk.OrNull(filepath.Join(out, string(p.Before)))
			}
			theirs = append(theirs, p)
		}
		pages = append(pages, map[string]any{"path": v.path, "width": v.width, "failed": v.failed, "text": v.text,
			"clickable": v.clickable, "console": v.console})
		if v.failed != "" {
			why = cmp.Or(why, `Not every step could be done: see "failed" in "pages".`)
		}
	}
	answer = map[string]any{"ok": why == "", "pictures": theirs, "pages": pages, "refused": t.after.refused}
	if len(same) > 0 {
		answer["same"] = same
	}
	if t.noBefore != "" {
		answer["noBefore"] = t.noBefore
	}
	if why != "" {
		answer["why"], answer["log"] = why, tail(t.log, maxLog)
	}
	return answer, shown, pngs
}
