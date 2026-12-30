package shots

// Takes the pictures: two copies of the worktree, one with the files of the base put back, and in each the app, a browser and the steps.

import (
	"bytes"
	"context"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/work"
)

const (
	readyPoll   = 200 * time.Millisecond
	readyTime   = time.Minute
	tellTime    = 2 * time.Second  // to say which step was waiting when the time was over
	setupTime   = 7 * time.Minute  // so that a request that waits for it is answered within the 10 minutes that a command of a session can last
	leastBefore = 10 * time.Second // with less than this left, there is no time for the version before
)

// What goes wrong that the agent is told, in the words it reads.
type failure string

func (f failure) Error() string { return string(f) }

const (
	errOver  = failure("The 2 minutes of a request were over.")
	errEnded = failure("The session is not at work any more.")
)

type side struct {
	seen    []visit
	refused []string
}

// What came of a request. why: it could not be done. noBefore: why there is nothing from before the change, when it was asked for. log: the last
// the app said.
type taken struct {
	why, noBefore, log string
	after              side
	before             *side
}

type job struct {
	app       config.App
	agentTemp string
	request   request
	deadline  time.Time
}

type realStudio struct {
	d    Deps
	dial func(ctx context.Context, network, address string) (net.Conn, error) // of the tests
	// Of the request that is being done: there is one at a time.
	dir   string
	paths []string
}

func (s *realStudio) problem() string {
	if s.d.Browser == "" {
		return "There is no browser on this computer to take pictures with: Chrome, Chromium, Edge or Brave."
	}
	return ""
}

func (s *realStudio) at(name ...string) string {
	return filepath.Join(append([]string{s.dir}, name...)...)
}

// Reads the worktree, so it is done within a pass of the engine. The print is of what there is: for a reviewer, the commit.
func (s *realStudio) prepare(w Working, before bool) (is prepared, err error) {
	s.dir, s.paths = "", nil
	if err := os.MkdirAll(s.d.Studio, 0o700); err != nil {
		return is, err
	}
	// A folder for each request: what an app left alive cannot touch the pictures of the next one, nor one that is not deleted stop them.
	dir, err := os.MkdirTemp(s.d.Studio, "r-")
	if err != nil {
		return is, err
	}
	if s.dir, err = filepath.EvalSymlinks(dir); err != nil {
		return is, err
	}
	if err := os.MkdirAll(s.at("temp"), 0o700); err != nil {
		return is, err
	}
	var c work.Changes
	if w.Fresh {
		_, c, err = s.d.Pulls.Changes(w.Repo, w.Number, w.Commit)
	} else {
		is.unseen, c, err = s.changes(w)
	}
	if err != nil {
		return is, err
	}
	s.paths = c.Paths
	if before && len(c.Paths) > 0 {
		if err := s.d.Worktrees.TakeOut(w.Repo, c.Base, c.Paths, s.at("temp", "base")); err != nil {
			return is, err
		}
	}
	if is.print = c.Print; w.Review {
		is.print = w.Commit
	}
	return is, copyTo(s.d.Run, w.At.Dir, s.at("after"))
}

// Of a worktree: also what it has that is not in the commit that a reviewer reads.
func (s *realStudio) changes(w Working) (unseen []string, c work.Changes, err error) {
	if w.Review {
		if unseen, err = s.d.Worktrees.Holds(w.Repo, w.At, w.Commit); err != nil {
			return nil, c, err
		}
	}
	c, err = s.d.Worktrees.Changes(w.Repo, w.At)
	return unseen, c, err
}

func (s *realStudio) room() (string, error) {
	if err := os.MkdirAll(s.d.Studio, 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(s.d.Studio, "i-")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

// Copies the commit that is reviewed, which nobody has run, and runs in the copy the setup of its repo, closed in and with a way out only to its
// domains. What it starts is over with it. The owner allows that only in the repos that say how their app starts: in others there is only the copy.
func (s *realStudio) install(ctx context.Context, w Working, room string) error {
	from, _, err := s.d.Pulls.Changes(w.Repo, w.Number, w.Commit)
	if err != nil {
		return err
	}
	p := placeIn(room)
	if err := os.MkdirAll(p.temp, 0o700); err != nil {
		return err
	}
	if err := copyTo(s.d.Run, from, p.dir); err != nil {
		return err
	}
	if w.Repo.App == nil {
		return nil
	}
	return s.setUp(ctx, p, w.Repo, maxLog)
}

// setUp runs the setup of the repo in its copy. most: how much of the last it said goes in the error.
func (s *realStudio) setUp(ctx context.Context, p place, repo config.Repo, most int) error {
	if repo.Setup == "" {
		return nil
	}
	proxy, err := startProxy(0, repo.Domains)
	if err != nil {
		return err
	}
	defer proxy.close()
	if s.dial != nil {
		proxy.dial = s.dial
	}
	setup, err := startSetup(p, proxy, repo.Setup, s.d.Path)
	if err != nil {
		return err
	}
	defer setup.close()
	why := ""
	select {
	case <-setup.ended:
		if setup.code == 0 {
			return nil
		}
	case <-time.After(setupTime):
		why = " in 7 minutes"
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	why = "What the repo needs could not be installed" + why + "."
	if no := proxy.refusals(); len(no) > 0 {
		why += " It asked for sites that are not in the domains of the repo: " + strings.Join(no[:min(len(no), 10)], ", ") + "."
	}
	return failure(why + " It said: " + tail(setup.log(), most))
}

// An end is what came of a command. why: it did not end by itself.
type end struct {
	Code    int    `json:"code"`
	Seconds int    `json:"seconds"`
	Said    string `json:"said"` // the last of it
	Cut     bool   `json:"cut,omitzero"`
	Why     string `json:"why,omitzero"`
}

// What came of a command in the commit that is reviewed, and in the repo as it was before.
type ran struct {
	OK bool `json:"ok"` // it could be run, however it ended
	end
	Before   *end     `json:"before,omitzero"`
	NoBefore string   `json:"noBefore,omitzero"`
	Unseen   []string `json:"notInThePull,omitempty"`
}

// run does it in the copy, which nobody uses after it.
func (s *realStudio) run(ctx context.Context, j job) (came ran, err error) {
	wants := j.request.before && len(s.paths) > 0
	if wants { // before the command writes in the first one
		if err := copyTo(s.d.Run, s.at("after"), s.at("before")); err != nil {
			return came, err
		}
	}
	if came.end, err = s.command(ctx, j, "after"); err != nil || !j.request.before {
		return came, err
	}
	switch {
	case !wants:
		came.NoBefore = "Nothing has changed."
	case time.Until(j.deadline) < leastBefore:
		came.NoBefore = "There was no time left for the version before."
	default:
		if err := putOver(s.d.Run, place{s.at("before"), s.at("temp"), j.agentTemp}, s.at("temp", "base"), s.paths); err != nil {
			came.NoBefore = err.Error()
			return came, nil
		}
		before, err := s.command(ctx, j, "before")
		came.Before = &before
		return came, err
	}
	return came, nil
}

func (s *realStudio) command(ctx context.Context, j job, in string) (e end, err error) {
	began := time.Now()
	a, err := startCommand(place{s.at(in), s.at("temp", in), j.agentTemp}, j.request.run, s.d.Path)
	if err != nil {
		return e, err
	}
	defer func() {
		a.close()
		e.Said, e.Cut = a.log(), a.over()
		e.Seconds = int(time.Since(began).Seconds())
	}()
	select {
	case <-a.ended:
		e.Code = a.code
	case <-time.After(time.Until(j.deadline)):
		e.Code, e.Why = -1, "It was still running after 5 minutes, and it was stopped."
	case <-ctx.Done():
		return e, context.Cause(ctx)
	}
	return e, nil
}

func (s *realStudio) uninstall(room string) error { return remove(s.d.Run, room) }

func (s *realStudio) shoot(ctx context.Context, j job) (t taken, err error) {
	wants := j.request.before && len(s.paths) > 0
	if wants { // before the app writes in the first one
		if err := copyTo(s.d.Run, s.at("after"), s.at("before")); err != nil {
			return t, err
		}
	}
	after, log, err := s.side(ctx, j, s.at("after"), false)
	if err != nil {
		return taken{why: err.Error(), log: log}, nil
	}
	t.after = after
	switch {
	case slices.ContainsFunc(after.seen, func(v visit) bool { return v.failed != "" }):
	case !wants:
		if j.request.before {
			t.noBefore = "Nothing has changed yet."
		}
	case time.Until(j.deadline) < leastBefore:
		t.noBefore = "There was no time left for the version before."
	default:
		err := putOver(s.d.Run, place{s.at("before"), s.at("temp"), j.agentTemp}, s.at("temp", "base"), s.paths)
		var before side
		if err == nil {
			before, t.log, err = s.side(ctx, j, s.at("before"), true)
		}
		if err != nil {
			t.noBefore = "The version before could not be seen: " + err.Error()
		} else {
			t.before = &before
		}
	}
	return t, nil
}

// Waits until the app answers on its port, whatever it says.
func answers(ctx context.Context, port int) (code int, err error) {
	client := &http.Client{
		Timeout:       readyTime,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for {
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("localhost", strconv.Itoa(port))+"/", nil)
		if err != nil {
			return 0, err
		}
		r, err := client.Do(q)
		if err == nil {
			return r.StatusCode, r.Body.Close()
		}
		if ctx.Err() != nil {
			if cause := context.Cause(ctx); cause != errOver {
				return 0, cause
			}
			return 0, failure("The app never answered on its port.")
		}
		pause(ctx, readyPoll)
	}
}

// whileUp gives a context that is over with the app, which is why, and with its time. more: what follows it.
func whileUp(ctx context.Context, a *app, deadline time.Time, more string) (context.Context, func()) {
	ctx, stop := context.WithCancelCause(ctx)
	ctx, done := context.WithDeadlineCause(ctx, deadline, errOver)
	watching := make(chan struct{})
	go func() {
		defer close(watching)
		select {
		case <-a.ended:
			stop(failure(a.how + more))
		case <-ctx.Done():
		}
	}()
	return ctx, func() { stop(nil); done(); <-watching }
}

// The app in that copy, and every page in it. It leaves nothing running, however it ends. log: what the app said, if it failed.
func (s *realStudio) side(ctx context.Context, j job, dir string, old bool) (seen side, log string, err error) {
	port, err := freePort()
	if err != nil {
		return seen, "", err
	}
	name := "after"
	if old {
		name = "before"
	}
	temp, profile := s.at("temp", name), s.at("temp", "browser-"+name)
	for _, folder := range []string{temp, profile} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return seen, "", err
		}
	}
	app, err := startApp(place{dir, temp, j.agentTemp}, port, j.app, s.d.Path)
	if err != nil {
		return seen, "", err
	}
	defer app.close()
	proxy, err := startProxy(port, j.app.Images)
	if err != nil {
		return seen, "", err
	}
	defer proxy.close()

	ctx, done := whileUp(ctx, app, j.deadline, ` See "log".`)
	defer done()
	// Whatever went wrong, what stopped it is what is said.
	defer func() {
		if cause := context.Cause(ctx); cause != nil && (err == nil || cause != errOver) {
			err = cause
		}
		if err != nil {
			seen, log = side{}, app.log()
		}
	}()

	if _, err := answers(ctx, port); err != nil {
		return seen, "", err
	}
	if ctx.Err() != nil {
		return seen, "", context.Cause(ctx)
	}
	browser, err := startBrowser(s.d.Browser, profile, proxy.port, s.d.Home)
	if err != nil {
		return seen, "", err
	}
	defer browser.close()
	defer context.AfterFunc(ctx, browser.kill)() // also one that does not read is left
	origin := "http://localhost:" + strconv.Itoa(port)
pages:
	for _, p := range j.request.pages {
		for _, width := range p.widths {
			v, err := browser.visit(ctx, p, width, j.request, origin, j.deadline.Add(-tellTime), old)
			if err != nil {
				return seen, "", err
			}
			seen.seen = append(seen.seen, v)
			// It has to be asked again: the agent does not wait for what would fail the same way.
			if v.failed != "" && !old {
				break pages
			}
		}
	}
	// The browser goes to sites of its own too, and that says nothing of the page.
	for _, at := range proxy.refusals() {
		if len(seen.refused) < 20 && slices.ContainsFunc(seen.seen, func(v visit) bool { return slices.Contains(v.went, at) }) {
			seen.refused = append(seen.refused, at)
		}
	}
	return seen, "", nil
}

func (s *realStudio) clear() error {
	dir := s.dir
	s.dir, s.paths = "", nil
	if dir == "" {
		return nil
	}
	return remove(s.d.Run, dir)
}

func (s *realStudio) reset() error { return remove(s.d.Run, s.d.Studio) }

// alike says whether two pictures look the same. What cannot be read is not.
func alike(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	one, err := png.Decode(bytes.NewReader(a))
	other, err2 := png.Decode(bytes.NewReader(b))
	if err != nil || err2 != nil || one.Bounds() != other.Bounds() {
		return false
	}
	const far = 24 << 8 // of 256: less than that is how the browser smooths an edge
	differ := func(x, y uint32) bool { return max(x, y)-min(x, y) > far }
	for y := one.Bounds().Min.Y; y < one.Bounds().Max.Y; y++ {
		for x := one.Bounds().Min.X; x < one.Bounds().Max.X; x++ {
			r, g, b, _ := one.At(x, y).RGBA()
			r2, g2, b2, _ := other.At(x, y).RGBA()
			if differ(r, r2) || differ(g, g2) || differ(b, b2) {
				return false
			}
		}
	}
	return true
}
