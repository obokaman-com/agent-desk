package shots

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
)

// finding looks for how an app starts in a repo with that setup, with one answer after another.
func finding(t *testing.T, setup string, answers ...string) (app *config.App, told []string, err error) {
	t.Helper()
	at, _ := scene(t)
	studio := filepath.Join(at, "studio")
	d := New(Deps{Root: filepath.Join(at, "shots"), Studio: studio, Path: nodePath(), Run: host.Exec, Log: func(line string) { t.Error(line) }})
	take := func(to string) error {
		put(t, filepath.Join(to, "app.mjs"), `
			import http from 'node:http'; import fs from 'node:fs'
			if (!fs.existsSync('ready')) { console.log('no packages'); process.exit(4) }
			http.createServer((q, r) => { r.statusCode = Number(process.env.CODE); r.end('x') }).listen(process.env.WHERE || process.env.PORT, 'localhost')`)
		return nil
	}
	app, err = d.Find(config.Repo{Name: "dana/album", Setup: setup}, take, func(dir string, tried *config.App, said string) (*config.App, error) {
		if !present(filepath.Join(dir, "app.mjs")) || present(filepath.Join(dir, "ready")) {
			t.Error("what is read is not the branch as it is")
		}
		start := ""
		if tried != nil {
			start = tried.Start
		}
		told = append(told, start+"|"+said)
		if len(told) > len(answers) {
			t.Fatal("it is asked too many times")
		}
		return &config.App{Start: answers[len(told)-1], Env: []string{"CODE=200"}}, nil
	})
	if left, _ := os.ReadDir(studio); len(left) > 0 {
		t.Errorf("it leaves %v", left)
	}
	return app, told, err
}

func TestFindsHowAnAppStarts(t *testing.T) {
	t.Parallel()
	const setup = "touch ready"
	for _, x := range []struct {
		name, setup string
		answers     []string
		start       string
		why, told   string
	}{
		{name: "at once", setup: setup, answers: []string{"node app.mjs"}, start: "node app.mjs"},
		{name: "at the second", setup: setup, answers: []string{"echo wrong flag; exit 2", "node app.mjs"}, start: "node app.mjs", told: "wrong flag"},
		{name: "with an error in its page", setup: setup, answers: []string{"CODE=500 node app.mjs", "node app.mjs"}, start: "node app.mjs", told: "It answers with an error (500)."},
		{name: "never", setup: setup, answers: []string{"exit 2", "echo no such file; exit 3"}, why: "It was tried with `echo no such file; exit 3`, and it did not start. The app ended by itself. It said: no such file"},
		{name: "without its setup", setup: "echo no luck; exit 1", answers: []string{"node app.mjs"}, why: "What the repo needs could not be installed. It said: no luck"},
	} {
		app, told, err := finding(t, x.setup, x.answers...)
		if x.why != "" {
			if err == nil || !strings.HasPrefix(err.Error(), x.why) {
				t.Errorf("%s: %+v, %v", x.name, app, err)
			}
			continue
		}
		if err != nil || app == nil || app.Start != x.start {
			t.Errorf("%s: %+v, %v", x.name, app, err)
		}
		if last := told[len(told)-1]; told[0] != "|" || x.told != "" && (!strings.HasPrefix(last, x.answers[0]+"|") || !strings.Contains(last, x.told)) {
			t.Errorf("%s: it is told %q", x.name, told)
		}
	}
}
