package claude

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
)

const (
	aSession = "0a1b2c3d-1111-4222-8333-444455556666"
	aTree    = "/h/ws/widgets/7"
)

var began = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) // of the session, as claude agents says it

func at(second int) time.Time {
	return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC).Add(time.Duration(second) * time.Second)
}

type (
	obj  = map[string]any
	list = []any
)

func line(v any) string {
	raw, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	return string(raw) + "\n"
}

func message(second int, content ...any) string {
	return line(obj{"type": "assistant", "isSidechain": false, "timestamp": at(second).Format("2006-01-02T15:04:05.000Z"), "message": obj{"content": content}})
}

func tool(id any, name string, input any) obj {
	return obj{"type": "tool_use", "id": id, "name": name, "input": input}
}

func bash(id, command string) obj { return tool(id, "Bash", obj{"command": command}) }

func result(second int, ids ...string) string {
	var all []any
	for _, id := range ids {
		all = append(all, obj{"type": "tool_result", "tool_use_id": id, "content": list{obj{"type": "text", "text": "SECRET OUTPUT"}}})
	}
	return message(second, all...)
}

// watched is the transcript of a session, which is written while it is read.
type watched struct {
	*Transcripts
	t    *testing.T
	path string
}

func newWatched(t *testing.T) *watched {
	t.Helper()
	projects := t.TempDir()
	check(t, os.Mkdir(filepath.Join(projects, "-h-ws-widgets-7"), 0o755))
	return &watched{NewTranscripts(projects), t, filepath.Join(projects, "-h-ws-widgets-7", aSession+".jsonl")}
}

func (w *watched) small(limit int64) *watched {
	w.first, w.later = limit, limit
	return w
}

func (w *watched) add(lines ...string) {
	w.t.Helper()
	f, err := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	check(w.t, err)
	_, err = f.WriteString(strings.Join(lines, ""))
	check(w.t, err)
	check(w.t, f.Close())
}

func (w *watched) read() *Activity { return w.Read(aSession, aTree, began) }

// What it finds, up to the end.
func (w *watched) whole() *Activity {
	w.t.Helper()
	for range 100 {
		if a := w.read(); a != nil {
			return a
		}
	}
	w.t.Fatal("it never catches up")
	return nil
}

func (a *Activity) texts() []string {
	if a == nil {
		return []string{"nothing to say"}
	}
	all := []string{}
	for _, s := range a.Steps {
		all = append(all, s.Text)
	}
	return all
}

func TestNoTranscript(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	outside := filepath.Join(filepath.Dir(filepath.Dir(w.path)), "x.jsonl")
	put(t, outside, message(1, bash("a", "ls")))
	for _, id := range []string{aSession, "../x", "da1be401", "", aSession + "x", "x" + aSession, aSession[1:], strings.Replace(aSession, "-", "/", 1)} {
		if a := w.Read(id, aTree, began); a != nil {
			t.Errorf("%q: got %+v", id, a)
		}
	}
	if a := NewTranscripts(filepath.Join(outside, "gone")).Read(aSession, aTree, began); a != nil {
		t.Errorf("no projects: got %+v", a)
	}
	w.add("")
	folder := filepath.Base(filepath.Dir(w.path))
	for _, id := range []string{"../" + folder + "/" + aSession, aSession + "/../" + aSession} {
		if a := w.Read(id, aTree, began); a != nil {
			t.Errorf("%q, which leads to one: got %+v", id, a)
		}
	}
	equal(t, "an empty one", w.read(), &Activity{StartedAt: began})
	// It is found in any project, under a name in capitals too, and a folder with its name is passed over.
	other := strings.ToUpper(strings.Replace(aSession, "0a", "0b", 1))
	projects := filepath.Dir(filepath.Dir(w.path))
	check(t, os.MkdirAll(filepath.Join(projects, "a", other+".jsonl"), 0o755))
	check(t, os.Mkdir(filepath.Join(projects, "b"), 0o755))
	put(t, filepath.Join(projects, "b", other+".jsonl"), message(1, bash("a", "ls")))
	equal(t, "in another", w.Read(other, aTree, began).texts(), []string{"ls"})
}

func TestSteps(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add(
		message(1, tool("a", "Read", obj{"file_path": aTree + "/src/a.ts"})),
		result(3, "a"),
		message(4, tool("b", "Grep", obj{"pattern": "allRated", "path": aTree}), tool("c", "Glob", obj{"pattern": "src/**/*.ts"})),
		result(5, "c"),
		result(6, "b"),
		message(7, tool("d", "Edit", obj{"file_path": aTree + "/src/a.ts", "old_string": "x", "new_string": "y"})),
		result(8, "d"),
		result(9, "d"), // it was over
		message(9, tool("e", "Write", obj{"file_path": "/elsewhere/b.ts", "content": "SECRET"})),
		result(10, "e"),
		message(11, bash("f", "npm test\nsecond line")),
		message(12, tool("g", "TodoWrite", obj{"todos": list{}}), tool("h", "WebFetch", obj{"url": "https://x"})),
		message(13, tool("i", "Read", obj{"file_path": aTree + "2/x"}), tool("j", "Read", obj{"file_path": aTree})),
	)
	a := w.read()
	equal(t, "steps", a, &Activity{StartedAt: at(1), Total: 8, Files: []string{"src/a.ts", "/elsewhere/b.ts"}, Steps: []Step{
		{At: at(1), Until: at(3), Kind: "read", Text: "src/a.ts"},
		{At: at(4), Until: at(6), Kind: "read", Text: "allRated"},
		{At: at(4), Until: at(5), Kind: "read", Text: "src/**/*.ts"},
		{At: at(7), Until: at(8), Kind: "edit", Text: "src/a.ts"},
		{At: at(9), Until: at(10), Kind: "edit", Text: "/elsewhere/b.ts"},
		{At: at(11), Kind: "run", Text: "npm test"},
		{At: at(13), Kind: "read", Text: aTree + "2/x"},
		{At: at(13), Kind: "read", Text: aTree},
	}})
	if strings.Contains(fmt.Sprintf("%+v", a), "SECRET") {
		t.Error("it says more than what is done")
	}
}

func TestEditedFiles(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	file := func(name string) obj { return obj{"file_path": aTree + "/" + name} }
	w.add(message(1, tool("a", "Edit", file("x.ts"))), message(2, tool("b", "Edit", file("y.ts"))), message(3, tool("c", "Write", file("x.ts"))), message(4, tool("d", "Read", file("z.ts"))))
	equal(t, "files", w.read().Files, []string{"x.ts", "y.ts"})
}

func TestOpenedSkills(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add(message(1, tool("a", "Skill", obj{"skill": "desk:x", "args": "y"})), message(2, tool("b", "Skill", obj{"skill": "desk:x"})), message(3, tool("c", "Skill", obj{"other": 1}), bash("d", "ls")))
	a := w.read()
	equal(t, "skills", a.Skills, []string{"desk:x"})
	if len(a.Steps) != 1 {
		t.Errorf("a skill is shown as a step: %+v", a.Steps)
	}
}

func TestTexts(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	want := []string{}
	n := 0
	for _, c := range [][2]string{
		{"echo \x1b[31mhi\a\tthere " + strings.Repeat("x", 300), "echo [31mhi there " + strings.Repeat("x", 182)},
		{"\x00\x01", ""},
		{"", ""},
		{"\u202E a \u200B\u00A0b\uFEFF", "a b"},
		{strings.Repeat("🎬", 101), strings.Repeat("🎬", 100)},
		{"x" + strings.Repeat("🎬", 101), "x" + strings.Repeat("🎬", 99)},
		{"one\r\ntwo", "one"},
		{"\nls", ""},
		// Without the move to a folder that starts it.
		{"cd " + aTree + " && npm test", "npm test"},
		{"cd '/a b/c'; ls -la", "ls -la"},
		{"cd \"/a\nb\"\u00A0;\n\tls", "ls"},
		{"cd\u2003/x\u3000&&\uFEFFls", "ls"},
		{"cd /x&&ls", "ls"},
		{"cd /x", "cd /x"},
		{"cd /x && \n", "cd /x &&"},
		{"cd /x || ls", "cd /x || ls"},
		{"cd /x & ls", "cd /x & ls"},
		{"echo cd /x && ls", "echo cd /x && ls"},
		{" cd /x && ls", "cd /x && ls"},
		{"cdx /x && ls", "cdx /x && ls"},
	} {
		w.add(message(1, bash(fmt.Sprint(n), c[0])))
		want = append(want, c[1])
		n++
	}
	w.add(message(1, tool("read", "Read", obj{"file_path": aTree + "/a\tb\n" + strings.Repeat("y", 300)}), tool("grep", "Grep", obj{"pattern": "cd /x && ls\nx"})))
	equal(t, "texts", w.read().texts(), append(want, "a b "+strings.Repeat("y", 196), "cd /x && ls x"))
	for _, s := range w.read().Steps {
		if strings.ContainsFunc(s.Text, unicode.IsControl) {
			t.Errorf("got %q", s.Text)
		}
	}
}

func TestStrangeLines(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	in := func(timestamp any, sidechain any, content any) string {
		return line(obj{"timestamp": timestamp, "isSidechain": sidechain, "message": obj{"content": content}})
	}
	w.add(
		in("2026-12-19T10:00:01.000Z", true, list{bash("z", "of another agent")}),
		"not json\n", "[]\n", "null\n", "7\n", "\n", "\"x\"\n", "{}\n", "{\"message\":5}\n", "{\"message\":{\"content\":\"text\"}}\n", "{\"timestamp\":\"2026-12-19T10:00:01.000Z\",\n", "\x00\xff\n",
		strings.TrimSpace(message(1, bash("z", "with more after it")))+" x\n", strings.TrimSpace(message(1, bash("z", "two in a line")))+message(1, bash("y", "the other")), message(1, bash("z", "not closed"))[:150]+"\n",
		in("yesterday", false, list{bash("q", "no time")}), in(5, false, list{bash("q", "no time")}),
		message(2, tool("n1", "Bash", obj{"command": 5}), tool("n2", "Read", nil), tool("n3", "Read", obj{}), tool(7, "Bash", obj{"command": "no id"}), tool("n4", "Read", list{}), tool("n5", "Edit", "x")),
		message(3, nil, 4, "x", list{}, obj{"type": "tool_use"}, obj{"type": "tool_result", "tool_use_id": 9}, obj{"type": "text", "id": "n6", "name": "Bash", "input": obj{"command": "said"}}),
		line(obj{"timestamp": "2026-12-19T10:00:03.000Z", "message": list{}}), line(obj{"timestamp": "2026-12-19T10:00:03.000Z", "message": obj{"content": obj{}}}),
		message(4, obj{"type": "tool_result", "tool_use_id": "unknown"}),
		message(5, tool("constructor", "toString", obj{"command": "x"}), bash("ok", "fine")),
		in("2026-12-19T12:00:06.1234567+02:00", "true", list{bash("ok2", "in another zone")}),
		"{\"timestamp\":\"x\",\"timestamp\":\"2026-12-19T10:00:07Z\",\"message\":{\"content\":[{\"type\":\"tool_use\",\"id\":\"ok3\",\"name\":\"Bash\",\"input\":{\"timeout\":1e999,\"command\":\"twice \\ud83c \xff\"}}]}}\r\n",
	)
	a := w.read()
	equal(t, "steps", a.Steps, []Step{
		{At: at(5), Kind: "run", Text: "fine"}, {At: at(6).Add(123 * time.Millisecond), Kind: "run", Text: "in another zone"}, {At: at(7), Kind: "run", Text: "twice \uFFFD \uFFFD"},
	})
	equal(t, "the first line with a time, whatever it says", a.StartedAt, at(2))
}

// The usage limit of Claude, as Claude Code leaves it when a session reaches it.
func TestUsageLimit(t *testing.T) {
	t.Parallel()
	limit := func(second int, more obj) string {
		o := obj{"type": "assistant", "isSidechain": false, "timestamp": at(second).Format("2006-01-02T15:04:05.000Z"), "message": obj{"content": list{}},
			"isApiErrorMessage": true, "apiError": "usage_limit_reached", "error": "rate_limit"}
		for name, v := range more {
			o[name] = v
		}
		return line(o)
	}
	back := at(3 * 3600)
	for _, c := range []struct {
		name  string
		lines []string
		want  *Limit
	}{
		{"it says when it is over", []string{message(1, bash("a", "x")), limit(2, obj{"quotaLimits": obj{"resetsAt": back.Unix()}})}, &Limit{at(2), back}},
		{"in the other place", []string{limit(2, obj{"apiErrorParams": obj{"rate_limit_info": obj{"resetsAt": back.Unix()}}})}, &Limit{at(2), back}},
		{"it does not say", []string{limit(2, nil)}, &Limit{at(2), at(2 + 3600)}},
		{"it says something that cannot be", []string{limit(2, obj{"quotaLimits": obj{"resetsAt": 5}})}, &Limit{at(2), at(2 + 3600)}},
		{"he writes to it again", []string{limit(2, nil), line(obj{"type": "user", "timestamp": at(3).Format("2006-01-02T15:04:05.000Z"), "message": obj{"content": "go on"}})}, &Limit{at(2), at(2 + 3600)}},
		{"it goes on", []string{limit(2, nil), message(9, bash("a", "x"))}, nil},
		{"another error", []string{limit(2, obj{"apiError": "overloaded"})}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWatched(t)
			w.add(c.lines...)
			equal(t, "the limit", w.read().Limit, c.want)
		})
	}
}

func TestSameStepTwice(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add(message(1, bash("a", "ls")), result(2, "a"), message(3, bash("a", "ls")))
	equal(t, "steps", w.read().Steps, []Step{{At: at(1), Until: at(2), Kind: "run", Text: "ls"}})
}

func TestReadsWhatIsNew(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add(message(1, bash("a", "one")))
	first := w.read()
	equal(t, "first", first.texts(), []string{"one"})
	second := message(2, bash("b", "echo ñandú"))
	cut := strings.Index(second, "ñ") + 1 // half a letter
	w.add(second[:cut])
	equal(t, "a line that is not whole waits", w.read().texts(), []string{"one"})
	w.add(second[cut:], result(3, "a", "b"))
	equal(t, "whole", w.read().Steps, []Step{{At: at(1), Until: at(3), Kind: "run", Text: "one"}, {At: at(2), Until: at(3), Kind: "run", Text: "echo ñandú"}})
	equal(t, "what was given does not change", first.Steps, []Step{{At: at(1), Kind: "run", Text: "one"}})
	// What was read is not read again.
	raw := []byte(contents(t, w.path))
	copy(raw, strings.Repeat("x", 50))
	f, err := os.OpenFile(w.path, os.O_WRONLY, 0)
	check(t, err)
	_, err = f.Write(raw)
	check(t, err)
	check(t, f.Close())
	equal(t, "again", w.read().texts(), []string{"one", "echo ñandú"})
}

func TestAnotherFile(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add(message(1, tool("a", "Edit", obj{"file_path": "one"})), message(2, bash("b", "two")))
	equal(t, "before", w.read().texts(), []string{"one", "two"})
	put(t, w.path, message(9, bash("a", "fresh")))
	equal(t, "one that is shorter", w.read(), &Activity{StartedAt: at(9), Total: 1, Steps: []Step{{At: at(9), Kind: "run", Text: "fresh"}}})
	other := filepath.Join(filepath.Dir(w.path), "new")
	put(t, other, message(2, bash("a", "two"))+message(3, bash("c", strings.Repeat("three", 40))))
	check(t, os.Rename(other, w.path))
	equal(t, "one in its place, and longer", w.read(), &Activity{StartedAt: at(2), Total: 2, Steps: []Step{{At: at(2), Kind: "run", Text: "two"}, {At: at(3), Kind: "run", Text: strings.Repeat("three", 40)}}})
	// The names of the files are those of the folder that is asked for.
	put(t, w.path, "")
	w.add(message(1, tool("a", "Read", obj{"file_path": "/x/y/z"})))
	equal(t, "one folder", w.Read(aSession, "/x", began).texts(), []string{"y/z"})
	equal(t, "another", w.Read(aSession, "/x/y", began).texts(), []string{"z"})
}

func TestKeepsTheLast(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	for i := range 600 {
		w.add(message(i, tool(fmt.Sprint(i), "Edit", obj{"file_path": fmt.Sprintf("%s/f%d.ts", aTree, i)})))
	}
	w.add(result(700, "99", "100"))
	a := w.read()
	equal(t, "total", a.Total, 600)
	equal(t, "steps", []any{len(a.Steps), a.Steps[0], a.Steps[499].Text}, []any{500, Step{At: at(100), Until: at(700), Kind: "edit", Text: "f100.ts"}, "f599.ts"})
	equal(t, "files", []any{len(a.Files), a.Files[0], a.Files[199]}, []any{200, "f0.ts", "f199.ts"})
	// One that the list no longer has is a new one.
	w.add(message(701, bash("0", "again"), bash("599", "not again")))
	a = w.read()
	equal(t, "after", []any{a.Total, a.Steps[499].Text}, []any{601, "again"})
}

func junk(size int) string { return message(1, obj{"type": "text", "text": strings.Repeat("x", size)}) }

func TestLimits(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	equal(t, "limits", []int64{w.first, w.later}, []int64{32 << 20, 4 << 20})
	w.first, w.later = 1000, 500
	w.add(junk(700), message(2, bash("a", "first")), junk(300), message(4, bash("b", "second")))
	var got [][]string
	for range 5 {
		got = append(got, w.read().texts())
	}
	behind := []string{"nothing to say"}
	equal(t, "while there is more than what it reads at once", got, [][]string{behind, behind, behind, {"first", "second"}, {"first", "second"}})
	// As much as it reads at once is not behind.
	w = newWatched(t)
	whole := message(1, bash("a", "one"))
	w.small(int64(len(whole))).add(whole)
	equal(t, "just that", w.read().texts(), []string{"one"})
	w.add(message(2, bash("b", "two")))
	equal(t, "and once more", w.read().texts(), []string{"one", "two"})
}

func TestLongLines(t *testing.T) {
	t.Parallel()
	line := junk(1000)
	exact := newWatched(t).small(int64(len(line) - 1))
	exact.add(line, message(2, bash("a", "after")))
	equal(t, "one whose end starts what is read next", exact.whole().texts(), []string{"after"})
	w := newWatched(t).small(1000)
	big := func(id string) string {
		return `{"type":"user","timestamp":"2026-12-19T10:00:09.000Z","message":{"content":[{"type": "tool_result","tool_use_id": ` + "\u00A0\t" + `"` + id + `","content":"` + strings.Repeat("x", 2500) + "\"}]}}\n"
	}
	// Its id has to be at the start of the line.
	late := `{"pad":"` + strings.Repeat("x", 1000) + `","type":"tool_result","tool_use_id":"b"}` + "\n"
	other := `{"tool_use_id":"b","type":"tool_use","pad":"` + strings.Repeat("x", 1000) + `"}` + "\n"
	seen := time.Date(2026, 12, 20, 0, 0, 0, 123_456_789, time.UTC)
	w.add(message(1, bash("a", "long"), bash("b", "other"), bash("c", "done")), result(2, "c"), big("a"), big("c"), big("nobody"), late, other, junk(3000), message(10, bash("d", "after")))
	check(t, os.Chtimes(w.path, seen, seen))
	a := w.whole()
	equal(t, "steps", a.Steps, []Step{
		{At: at(1), Until: time.Date(2026, 12, 20, 0, 0, 0, 123_000_000, time.UTC), Kind: "run", Text: "long"},
		{At: at(1), Kind: "run", Text: "other"},
		{At: at(1), Until: at(2), Kind: "run", Text: "done"},
		{At: at(10), Kind: "run", Text: "after"},
	})
	// One that is still being written.
	w = newWatched(t).small(300)
	w.add(message(1, bash("a", "before")), strings.Repeat("y", 300))
	equal(t, "at its start", w.whole().texts(), []string{"before"})
	w.add(strings.Repeat("y", 100))
	equal(t, "in the middle", w.whole().texts(), []string{"before"})
	w.add("y\n" + message(3, bash("b", "after"))[:20])
	equal(t, "at its end", w.whole().texts(), []string{"before"})
	w.add(message(3, bash("b", "after"))[20:])
	equal(t, "after it", w.whole().texts(), []string{"before", "after"})
	// Its end is dropped, even if it would be a line of its own.
	w = newWatched(t).small(300)
	w.add(strings.Repeat("y", 300)+message(1, bash("a", "inside")), message(2, bash("b", "after")))
	equal(t, "the end of a long line", w.whole().texts(), []string{"after"})
}

func TestPipeInItsPlace(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	pipe := func() {
		t.Helper()
		_ = os.Remove(w.path)
		check(t, exec.Command("mkfifo", w.path).Run())
	}
	// Nobody writes in it: to open it would be to wait for ever.
	read := func() *Activity {
		t.Helper()
		got := make(chan *Activity, 1)
		go func() { got <- w.read() }()
		select {
		case a := <-got:
			return a
		case <-time.After(10 * time.Second):
			t.Fatal("it waits")
			return nil
		}
	}
	pipe()
	equal(t, "a pipe", read(), (*Activity)(nil))
	check(t, os.Remove(w.path))
	w.add(message(1, bash("a", "one")))
	equal(t, "a file", read().texts(), []string{"one"})
	pipe()
	equal(t, "a pipe, after it was found", read(), (*Activity)(nil))
	check(t, os.Remove(w.path))
	equal(t, "nothing", read(), (*Activity)(nil))
	check(t, os.Mkdir(w.path, 0o755))
	equal(t, "a folder", read(), (*Activity)(nil))
	check(t, os.Remove(w.path))
	w.add(message(1, bash("a", "one")))
	equal(t, "the same file again", read().texts(), []string{"one"})
	check(t, os.Chmod(w.path, 0))
	equal(t, "one that cannot be read", read(), (*Activity)(nil))
}

func TestOneReadAtATime(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add(message(1, bash("a", "one")))
	first := w.read()
	w.add(message(2, bash("b", "two")))
	// As if another one were reading it.
	w.sessions[aSession].busy = true
	equal(t, "meanwhile", w.read(), first)
	w.Keep(nil)
	equal(t, "one that is being read is not forgotten", w.read(), first)
	w.sessions[aSession].busy = false
	equal(t, "after", w.read().texts(), []string{"one", "two"})
	other := strings.Replace(aSession, "0a", "0b", 1)
	w.sessions[other] = &reading{busy: true}
	equal(t, "nothing was found yet", w.Read(other, aTree, began), (*Activity)(nil))
}

// Many at once, while it is written: each step is seen once, and nobody waits for another.
func TestReadFromMany(t *testing.T) {
	t.Parallel()
	w := newWatched(t).small(400)
	var all sync.WaitGroup
	stop := make(chan bool)
	for i := range 8 {
		all.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if a := w.read(); a != nil && a.Total != len(a.Steps) {
					t.Errorf("%d steps, and it says %d", len(a.Steps), a.Total)
				}
				if i == 0 {
					w.Keep([]string{aSession})
				}
			}
		})
	}
	want := []string{}
	for i := range 200 {
		w.add(message(i, bash(fmt.Sprint(i), fmt.Sprint(i))))
		want = append(want, fmt.Sprint(i))
	}
	close(stop)
	all.Wait()
	for range 200 {
		if a := w.read(); a != nil && a.Total == 200 {
			equal(t, "steps", a.texts(), want)
			return
		}
	}
	t.Error("some are missing")
}

func TestKeep(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add(message(1, bash("a", "one")))
	equal(t, "before", w.read().texts(), []string{"one"})
	w.Keep([]string{"other", aSession})
	raw := contents(t, w.path)
	rewrite := func(from, to string) { // in the same file, and as long
		t.Helper()
		raw = strings.Replace(raw, from, to, 1)
		f, err := os.OpenFile(w.path, os.O_WRONLY, 0)
		check(t, err)
		_, err = f.WriteString(raw)
		check(t, err)
		check(t, f.Close())
	}
	rewrite("one", "two")
	equal(t, "kept", w.read().texts(), []string{"one"})
	w.Keep([]string{"other"})
	equal(t, "forgotten, so it is read from the start", w.read().texts(), []string{"two"})
	check(t, os.Remove(w.path))
	w.Keep(nil)
	equal(t, "gone", w.read(), (*Activity)(nil))
	w.Keep(nil)
	equal(t, "what it holds", len(w.sessions), 0)
	if !slices.Equal(namesIn(t, filepath.Dir(w.path)), []string{}) {
		t.Error("it writes")
	}
}

func TestStartedAt(t *testing.T) {
	t.Parallel()
	w := newWatched(t)
	w.add("{}\n", message(3, obj{"type": "text", "text": "hi"}))
	equal(t, "the first time in it", w.read().StartedAt, at(3))
	w.add(message(1, bash("a", "x")))
	equal(t, "and not a later line", w.read().StartedAt, at(3))
}
