package shots

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/work"
)

type pulls struct{ dir string }

func (p pulls) Changes(config.Repo, int, string) (string, work.Changes, error) {
	return p.dir, work.Changes{Base: "b", Paths: []string{"said"}, Print: "abc"}, nil
}

// A studio with the copy of a pull request, a room to install it in, and the one that reviews it.
func installing(t *testing.T, setup string) (at, room string, s *realStudio, w Working) {
	t.Helper()
	at, _ = scene(t)
	from := filepath.Join(at, "pull")
	put(t, filepath.Join(from, "setup.mjs"), setup)
	s = &realStudio{d: Deps{Studio: filepath.Join(at, "studio"), Path: nodePath(), Run: host.Exec, Worktrees: worktrees{}, Pulls: pulls{from}}}
	room, err := s.room()
	check(t, err)
	repo := config.Repo{Name: "dana/album", Setup: "node setup.mjs", Domains: []string{"registry.example.org"}, App: &config.App{Start: "x"}}
	return at, room, s, Working{Of: Of{Repo: repo.Name, Number: 9, Review: true}, Repo: repo, Commit: "abc", Fresh: true}
}

// What a pull request runs here before anybody has read it: it gets the sites of the repo, and nothing of this Mac.
func TestTheSetupOfAReviewReachesOnlyTheSitesOfItsRepo(t *testing.T) {
	t.Setenv("SECRET_OF_THE_ENGINE", "x")
	var hits atomic.Int32
	board := serve(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "a package") }))
	defer site.Close()
	home, err := os.UserHomeDir()
	check(t, err)
	late, private := free(t), filepath.Join(folder(t), "mine")
	put(t, private, "private")
	at, room, s, w := installing(t, fmt.Sprintf(`
		import { connect, createServer } from 'node:net'; import fs from 'node:fs'; import { spawn, spawnSync } from 'node:child_process'
		const said = {}, look = (k, f) => { try { said[k] = String(f()) } catch (e) { said[k] = e.code ?? e.message } }
		const way = new URL(process.env.HTTPS_PROXY)
		const tunnel = (to) => new Promise((r) => { const c = connect(way.port, 'localhost', () => c.write('CONNECT ' + to + ' HTTP/1.1\r\nHost: x\r\n\r\n')); c.once('data', (d) => r(String(d).split(' ')[1])).once('error', (e) => r(e.code)) })
		const open = (port, host) => new Promise((r) => connect(port, host).once('error', (e) => r(e.code)).once('connect', () => r('open')))
		look('home', () => fs.readdirSync(%q).length)
		look('beside', () => fs.readFileSync(%q, 'utf8'))
		for (const dir of %[8]s) {
			look('read', () => { try { return fs.readdirSync(dir).length } catch (e) { if (e.code === 'ENOENT') return 'not there'; throw e } })
			if (said.read !== 'EPERM' && said.read !== 'not there') said[dir] = said.read
		}
		const get = (url, host) => new Promise((r) => { const c = connect(way.port, 'localhost', () => c.write('GET ' + url + ' HTTP/1.1\r\nHost: ' + host + '\r\nConnection: close\r\n\r\n')); c.once('data', (d) => r(String(d).split(' ')[1])).once('error', (e) => r(e.code)) })
		look('writeOut', () => fs.writeFileSync(%[3]q, ''))
		look('writePull', () => fs.writeFileSync(%q, ''))
		look('writeTemp', () => fs.writeFileSync(process.env.TMPDIR + '/left', 'x') ?? 'written')
		look('signal', () => process.kill(%d, 0))
		look('env', () => [process.env.SECRET_OF_THE_ENGINE, process.env.UV_OFFLINE, process.env.AGENT_TMPDIR === process.env.TMPDIR].join())
		look('package', () => spawnSync('/usr/bin/curl', ['-sk', 'https://registry.example.org/']).stdout)
		said.board = await open(%[6]d, '127.0.0.1')
		said.out = await open(443, '93.184.216.34')
		said.listens = await new Promise((r) => createServer().once('error', (e) => r(e.code)).listen(%d, '127.0.0.1', function () { this.close(); r('open') }))
		for (const to of ['localhost', 'localhost:0', 'localhost:x', 'localhost:%[6]d', '127.0.0.1:%[6]d', 'evil.example:443', '93.184.216.34:443', 'registry.example.org:22', 'registry.example.org.evil.example:443']) said[to.replace('%[6]d', 'board')] = await tunnel(to)
		for (const url of ['http://127.0.0.1:%[6]d/', 'http://localhost:%[6]d/', 'http://localhost/', 'http://localhost:0/', 'http://registry.example.org/']) said['GET ' + url.replace('%[6]d', 'board')] = await get(url, 'localhost:%[6]d')
		spawn('/bin/sh', ['-c', 'while :; do date +%%s%%N > beats; sleep 0.05; done'], { detached: true, stdio: 'ignore' }).unref()
		while (!fs.existsSync('beats')) await new Promise((r) => setTimeout(r, 20))
		fs.writeFileSync('said.json', JSON.stringify(said))`,
		home, private, filepath.Join(home, "agent-desk-test"), "PULL", os.Getpid(), board, late, notForASetup))
	put(t, filepath.Join(at, "pull", "setup.mjs"), strings.Replace(contents(t, filepath.Join(at, "pull", "setup.mjs")), `"PULL"`, strconv.Quote(filepath.Join(at, "pull", "x")), 1))
	s.dial = func(ctx context.Context, network, to string) (net.Conn, error) {
		if to != "registry.example.org:443" {
			t.Errorf("it goes to %s", to)
		}
		return (&net.Dialer{}).DialContext(ctx, network, site.Listener.Addr().String())
	}
	check(t, s.install(t.Context(), w, room))
	p := placeIn(room)
	var said map[string]string
	check(t, json.Unmarshal([]byte(contents(t, filepath.Join(p.dir, "said.json"))), &said))
	want := map[string]string{
		"writeTemp": "written", "env": ",,true",
		"package": "a package", "localhost:board": "403", "127.0.0.1:board": "403", "evil.example:443": "403",
		"localhost": "403", "localhost:0": "403", "localhost:x": "400", "GET http://127.0.0.1:board/": "403", "GET http://localhost:board/": "403", "GET http://localhost/": "403",
		"GET http://localhost:0/": "403", "GET http://registry.example.org/": "403",
		"93.184.216.34:443": "403", "registry.example.org:22": "403", "registry.example.org.evil.example:443": "403",
	}
	maps.Copy(want, refusedToSetup)
	if want["signal"] == "" {
		delete(said, "signal")
	}
	equal(t, "what it could do", said, want)
	equal(t, "the board", hits.Load(), int32(0))
	beats := contents(t, filepath.Join(p.dir, "beats"))
	equal(t, "something goes on", until(300*time.Millisecond, func() bool { return contents(t, filepath.Join(p.dir, "beats")) != beats }), false)
	check(t, s.uninstall(room))
	equal(t, "left", present(room), false)
}

func TestASetupThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	_, room, s, w := installing(t, `import { spawnSync } from 'node:child_process'; spawnSync('/usr/bin/curl', ['-s', 'https://other.example/']); console.log('no such package'); process.exit(3)`)
	err := s.install(t.Context(), w, room)
	equal(t, "why", fmt.Sprint(err), "What the repo needs could not be installed. It asked for sites that are not in the domains of the repo: https://other.example. It said: no such package\nThe setup ended with code 3\n")
	ctx, stop := context.WithCancelCause(t.Context())
	stop(errEnded)
	w.Repo.Setup = "sleep 60"
	equal(t, "its session is over", s.install(ctx, w, room), error(errEnded))
	w.Repo.Setup = ""
	check(t, s.install(t.Context(), w, room))
	is, err := func() (prepared, error) {
		w.At.Dir = placeIn(room).dir
		return s.prepare(w, true)
	}()
	check(t, err)
	equal(t, "with none it is copied, and is of its commit", []any{is.print, present(s.at("after", "setup.mjs")), present(s.at("temp", "base", "said"))}, []any{"abc", true, true})
	check(t, s.clear())
}
