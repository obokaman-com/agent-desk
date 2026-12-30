package shots

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"agent-desk/internal/config"
)

const (
	maxTries = 2
	maxSaid  = 300 // of the last that an app that did not start said, for the owner
)

// Find gives how the app of a repo starts, once it has started here: closed in as for its pictures, and in the time that they have. take writes the
// branch in a folder. propose says how it may start, from what is there; from the second time on, with the one that was tried and what came of it.
func (d *Desk) Find(repo config.Repo, take func(to string) error, propose func(dir string, tried *config.App, said string) (*config.App, error)) (*config.App, error) {
	s := &realStudio{d: d.d}
	room, err := s.room()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := s.uninstall(room); err != nil {
			d.d.Log(err.Error()) // it is deleted when the engine starts
		}
	}()
	// What is read is apart from where it runs: nothing that the repo runs can change it.
	read, p := filepath.Join(room, "read"), placeIn(room)
	if err := take(read); err != nil {
		return nil, err
	}
	var tried *config.App
	said, last := "", ""
	for n := range maxTries {
		app, err := propose(read, tried, said)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			if err := copyTo(d.d.Run, read, p.dir); err != nil {
				return nil, err
			}
			if err := s.setUp(context.Background(), p, repo, maxSaid); err != nil {
				return nil, err
			}
		}
		log, why := s.starts(place{p.dir, filepath.Join(room, fmt.Sprint("app-", n)), p.temp}, *app)
		if why == nil {
			return app, nil
		}
		tried, said, last = app, why.Error()+" It said: "+log, why.Error()+" It said: "+tail(log, maxSaid)
	}
	return nil, failure(fmt.Sprintf("It was tried with `%s`, and it did not start. %s", tried.Start, last))
}

// starts says why an app does not answer, or answers with an error, and the last it said.
func (s *realStudio) starts(p place, conf config.App) (log string, err error) {
	port, err := freePort()
	if err != nil {
		return "", err
	}
	a, err := startApp(p, port, conf, s.d.Path)
	if err != nil {
		return "", err
	}
	defer a.close()
	ctx, done := whileUp(context.Background(), a, time.Now().Add(readyTime), "")
	defer done()
	code, err := answers(ctx, port)
	if err == nil && code >= 500 {
		err = failure(fmt.Sprintf("It answers with an error (%d).", code))
	}
	return a.log(), err
}
