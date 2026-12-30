package shots

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
	"agent-desk/internal/work"
)

type worktrees struct{ paths []string }

func (w worktrees) Changes(config.Repo, work.Workspace) (work.Changes, error) {
	return work.Changes{Base: "b", Paths: w.paths, Print: "p"}, nil
}

func (worktrees) Holds(_ config.Repo, _ work.Workspace, sha string) ([]string, error) {
	if sha != "abc" {
		return nil, errors.New("another commit")
	}
	return []string{".env"}, nil
}

func (worktrees) TakeOut(_ config.Repo, _ string, _ []string, to string) error {
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(to, "said"), []byte("<p>Nothing</p>"), 0o600)
}

// An app whose page says what is in a file: that is what the change is about.
type studied struct {
	s         *realStudio
	dir, work string
	agent     string
}

func studying(t *testing.T, changed bool) studied {
	t.Helper()
	sandboxed(t)
	if nodePath() == "" {
		lacks(t, "there is no node here")
	}
	path := browserPath(t)
	at := folder(t)
	x := studied{dir: filepath.Join(at, "studio"), work: filepath.Join(at, "work"), agent: filepath.Join(at, "agent")}
	check(t, os.Mkdir(x.agent, 0o700))
	put(t, filepath.Join(x.work, "app.mjs"), `import { createServer } from 'node:http'; import fs from 'node:fs'; createServer((q, r) => r.setHeader('content-type', 'text/html').end(fs.readFileSync('said', 'utf8'))).listen(process.env.PORT, 'localhost')`)
	put(t, filepath.Join(x.work, "said"), "<p>Not saved. <button>Retry</button></p>")
	var trees worktrees
	if changed {
		trees.paths = []string{"said"}
	}
	x.s = &realStudio{d: Deps{Studio: x.dir, Browser: path, Home: os.Getenv("HOME"), Path: nodePath(), Run: host.Exec, Worktrees: trees}}
	return x
}

func (x studied) prepare(t *testing.T, before bool) string {
	t.Helper()
	is, err := x.s.prepare(Working{At: work.Workspace{Dir: x.work}}, before)
	check(t, err)
	return is.print
}

// A request with one picture, of a page where a text is waited for.
type shooting struct {
	start, see, widths string
	limit              time.Duration
}

func (x studied) shoot(t *testing.T, ctx context.Context, o shooting) taken {
	t.Helper()
	if o.start == "" {
		o.start = "node app.mjs"
	}
	if o.see == "" {
		o.see = "Not saved"
	}
	if o.widths == "" {
		o.widths = "390"
	}
	if o.limit == 0 {
		o.limit = 40 * time.Second
	}
	q := read(t, `{"pages":[{"path":"/","widths":[`+o.widths+`],"steps":[{"see":"`+o.see+`"},{"click":"Retry"},{"shot":"The notice"}]}]}`)
	got, err := x.s.shoot(ctx, job{config.App{Start: o.start}, x.agent, q, time.Now().Add(o.limit)})
	check(t, err)
	return got
}

func (x studied) left(t *testing.T) int {
	t.Helper()
	all, err := os.ReadDir(x.dir)
	check(t, err)
	return len(all)
}

func TestThePicturesOfTheChangeAndOfTheVersionBefore(t *testing.T) {
	t.Parallel()
	x := studying(t, true)
	equal(t, "print", x.prepare(t, true), "p")
	r := x.shoot(t, context.Background(), shooting{})
	if len(r.after.seen) != 1 || r.before == nil || len(r.before.seen) != 1 {
		t.Fatalf("%q %q %q", r.why, r.noBefore, r.log)
	}
	after, before := r.after.seen[0], r.before.seen[0]
	equal(t, "after", []string{r.why, r.noBefore, string(after.failed), after.text}, []string{"", "", "", "Not saved. Retry"})
	equal(t, "before", []any{before.text, len(before.shots), string(before.failed)}, []any{"Nothing", 1, `steps[0]: the text "Not saved" never came up`})
	equal(t, "they are not alike", bytes.Equal(before.shots[0].png, after.shots[0].png), false)
	check(t, x.s.clear())
	equal(t, "left", x.left(t), 0)
}

func TestWhatGoesWrongSaysWhichAndLeavesNothing(t *testing.T) {
	t.Parallel()
	x := studying(t, false)
	x.prepare(t, true)
	ended := x.shoot(t, context.Background(), shooting{start: `echo "no such module"; exit 1`})
	for _, c := range []struct{ got, want string }{{ended.why, "ended by itself"}, {ended.log, "no such module"},
		{x.shoot(t, context.Background(), shooting{start: "sleep 30", limit: 900 * time.Millisecond}).why, "never answered|2 minutes"}} {
		if !regexp.MustCompile(c.want).MatchString(c.got) {
			t.Errorf("got %q, want %s", c.got, c.want)
		}
	}
	ctx, stop := context.WithCancelCause(context.Background())
	time.AfterFunc(300*time.Millisecond, func() { stop(errEnded) })
	equal(t, "session over", x.shoot(t, ctx, shooting{start: "sleep 30"}).why, errEnded.Error())
	same := x.shoot(t, context.Background(), shooting{})
	equal(t, "nothing changed", []any{same.why, same.before == nil, same.noBefore}, []any{"", true, "Nothing has changed yet."})
	check(t, x.s.clear())
}

func TestWithAStepThatFailsThereIsNoMore(t *testing.T) {
	t.Parallel()
	x := studying(t, true)
	x.prepare(t, true)
	r := x.shoot(t, context.Background(), shooting{see: "Never", widths: "390,1440", limit: 30 * time.Second})
	if len(r.after.seen) != 1 {
		t.Fatalf("%d seen, %q", len(r.after.seen), r.why)
	}
	equal(t, "no more", []any{string(r.after.seen[0].failed), r.before == nil, r.noBefore}, []any{`steps[0]: the text "Never" never came up`, true, ""})
	check(t, x.s.clear())
}

func TestAReviewerOnlySeesTheCommitThatItReads(t *testing.T) {
	t.Parallel()
	x := studying(t, true)
	w := Working{Of: Of{Review: true}, At: work.Workspace{Dir: x.work}, Commit: "abc"}
	is, err := x.s.prepare(w, true)
	check(t, err)
	equal(t, "of", is, prepared{"abc", []string{".env"}})
	w.Commit = "def"
	_, err = x.s.prepare(w, true)
	equal(t, "another", err != nil && err.Error() == "another commit", true)
	check(t, x.s.clear())
}

func TestEachRequestHasAFolderOfItsOwn(t *testing.T) {
	t.Parallel()
	x := studying(t, false)
	put(t, filepath.Join(x.work, "cache", "x"), "x")
	check(t, os.Chmod(filepath.Join(x.work, "cache"), 0o555))
	x.prepare(t, false)
	first := x.s.dir
	check(t, x.s.clear())
	equal(t, "left", x.left(t), 0)
	x.prepare(t, false)
	equal(t, "another", x.s.dir == first, false)
	check(t, x.s.reset())
	equal(t, "what was left", present(x.dir), false)
}

func TestACommandRunsInACopyOfTheCommit(t *testing.T) {
	t.Parallel()
	sandboxed(t)
	at := folder(t)
	x := studied{dir: filepath.Join(at, "studio"), work: filepath.Join(at, "work"), agent: filepath.Join(at, "agent")}
	check(t, os.Mkdir(x.agent, 0o700))
	put(t, filepath.Join(x.work, "said"), "new\n")
	x.s = &realStudio{d: Deps{Studio: x.dir, Path: systemPath, Run: host.Exec, Worktrees: worktrees{[]string{"said"}}}}
	run := func(command string, before bool, limit time.Duration) ran {
		t.Helper()
		x.prepare(t, before)
		got, err := x.s.run(context.Background(), job{agentTemp: x.agent, request: request{run: command, before: before}, deadline: time.Now().Add(limit)})
		check(t, err)
		check(t, x.s.clear())
		equal(t, "left", x.left(t), 0)
		return got
	}
	got := run(`cat said; echo mine > said; echo mine > other; exit 3`, true, 20*time.Second)
	equal(t, "after", []any{got.Code, got.Said}, []any{3, "new\nThe command ended with code 3\n"})
	equal(t, "before", []any{got.Before != nil && got.Before.Code == 3, got.Before != nil && strings.HasPrefix(got.Before.Said, "<p>Nothing</p>")}, []any{true, true})
	equal(t, "what it read is as it was", []any{contents(t, filepath.Join(x.work, "said")), present(filepath.Join(x.work, "other"))}, []any{"new\n", false})

	got = run(`ls "`+x.work+`" 2>&1; echo x > "`+at+`/out"; /usr/bin/nc -z -w 1 1.1.1.1 443 && echo out; true`, false, 20*time.Second)
	equal(t, "closed in", []any{strings.Contains(got.Said, unseen), strings.Contains(got.Said, "out\n"), present(filepath.Join(at, "out"))}, []any{true, false, false})

	got = run(`echo begins; sleep 30`, false, 900*time.Millisecond)
	equal(t, "too long", []any{got.Why, got.Said}, []any{"It was still running after 5 minutes, and it was stopped.", "begins\n"})
	equal(t, "cut", run(`yes | head -c 20000`, false, 20*time.Second).Cut, true)
}
