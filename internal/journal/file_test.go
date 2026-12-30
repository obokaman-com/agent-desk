package journal

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Written by the engine this one takes the place of, but for the kinds that only this one has: one event of each.
const allKinds = "testdata/all-kinds.jsonl"

func event(e Event) Event {
	if e.At == "" {
		e.At = "2026-12-19T10:00:00.000Z"
	}
	if e.Key == "" {
		e.Key = "widgets#7"
	}
	if e.What == "" {
		e.What = Started
	}
	return e
}

func temp(t *testing.T) File {
	return File{Path: filepath.Join(t.TempDir(), "home", "journal.jsonl")}
}

func read(t *testing.T, f File) []Event {
	t.Helper()
	events, err := f.Read()
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func add(t *testing.T, f File, events ...Event) {
	t.Helper()
	for _, e := range events {
		if err := f.Append(e); err != nil {
			t.Fatal(err)
		}
	}
}

// Every line comes back as an event, and written again gives the same bytes. It never shows the text of a line, which may be private.
func readsBackAll(t *testing.T, path string) []Event {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	events := read(t, File{Path: path})
	n := 0
	for i, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		if n == len(events) {
			t.Fatalf("line %d and maybe others were skipped", i+1)
		}
		e := events[n]
		n++
		got, err := json.Marshal(e.Trimmed())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, line) {
			t.Errorf("line %d (%s, %s) does not come back the same", i+1, e.Key, e.What)
		}
	}
	return events
}

func TestReadsBackEveryKind(t *testing.T) {
	seen := map[Kind]bool{}
	for _, e := range readsBackAll(t, allKinds) {
		seen[e.What] = true
	}
	for k := range kinds {
		if !seen[k] {
			t.Errorf("there is no %s", k)
		}
	}
}

func TestOwnersJournal(t *testing.T) {
	path := os.Getenv("AGENT_DESK_JOURNAL")
	if path == "" {
		t.Skip("AGENT_DESK_JOURNAL is not set")
	}
	t.Logf("%d events", len(readsBackAll(t, path)))
}

func TestReadsNoFile(t *testing.T) {
	if got := read(t, temp(t)); len(got) != 0 {
		t.Errorf("got %d events", len(got))
	}
}

func TestTrims(t *testing.T) {
	long := strings.Repeat("ñ", 30_000)
	for _, c := range []struct {
		name string
		what Kind
		in   string
		want int
	}{
		{"most of them", Failed, long, 2000},
		{"a question", Asking, long, 20_000},
		{"a request", Commanded, long, 20_000},
		{"a review", Reviewed, long, 30_000},
		{"what the owner says", Said, long, 30_000},
		{"what was handed over", Heard, long, 30_000},
		{"what others did", Theirs, long, 30_000},
		{"an emoji counts as two", Failed, strings.Repeat("🎬", 1500), 1000},
		{"an emoji on the limit goes whole", Failed, "a" + strings.Repeat("🎬", 1500), 1000},
		{"as long as the limit", Failed, long[:2*2000], 2000},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := temp(t)
			add(t, f, event(Event{What: c.what, Detail: c.in}))
			got := read(t, f)[0].Detail
			if n := len([]rune(got)); n != c.want || !strings.HasPrefix(c.in, got) {
				t.Errorf("got %d characters, want %d", n, c.want)
			}
		})
	}
}

func TestSkipsWhatIsNotAnEvent(t *testing.T) {
	const good = `{"at":"2026-12-19T10:00:00.000Z","key":"widgets#7","attempt":0,"what":"started","detail":""}`
	without := func(field string) string {
		var o map[string]any
		if err := json.Unmarshal([]byte(good), &o); err != nil {
			t.Fatal(err)
		}
		delete(o, field)
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, c := range []struct {
		name, line string
		want       int
	}{
		{"empty values are values", good, 1},
		{"a field that is not known", strings.Replace(good, "{", `{"more":1,`, 1), 1},
		{"half an emoji, as the engine before this one could leave", strings.Replace(good, `"detail":"`, `"detail":"\ud83c`, 1), 1},
		{"not JSON", "nothing", 0},
		{"a cut line", good[:30], 0},
		{"a list", "[]", 0},
		{"null", "null", 0},
		{"no at", without("at"), 0},
		{"no key", without("key"), 0},
		{"no attempt", without("attempt"), 0},
		{"no what", without("what"), 0},
		{"no detail", without("detail"), 0},
		{"a kind that is not known", strings.Replace(good, "started", "review-unknown", 1), 0},
		{"an attempt that is text", strings.Replace(good, "0,", `"0",`, 1), 0},
		{"a date that is not one", strings.Replace(good, "2026-12-19T10:00:00.000Z", "today", 1), 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := temp(t)
			add(t, f, event(Event{What: Merged}))
			if err := os.WriteFile(f.Path, []byte(c.line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := read(t, f); len(got) != c.want {
				t.Errorf("got %d events, want %d", len(got), c.want)
			}
		})
	}
}

func TestReadsALongLine(t *testing.T) {
	f, long := temp(t), strings.Repeat("x", 200_000)
	add(t, f, event(Event{What: Reviewed, Detail: long}), event(Event{What: Merged}))
	if got := read(t, f); len(got) != 2 || got[0].Detail != long {
		t.Errorf("got %d events", len(got))
	}
}

func TestACutLineDoesNotSwallowTheNext(t *testing.T) {
	f := temp(t)
	add(t, f, event(Event{}))
	whole, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.Path, append(whole, `{"at":"2026`...), 0o600); err != nil {
		t.Fatal(err)
	}
	add(t, f, event(Event{What: Published}))
	if got := read(t, f); len(got) != 2 || got[1].What != Published {
		t.Errorf("got %v", got)
	}
}

// The output of a program can hold anything, and the engine before this one wrote it all the same.
func TestWritesBrokenText(t *testing.T) {
	f := temp(t)
	add(t, f, event(Event{What: Failed, Detail: "no \xff route"}))
	if got := read(t, f); len(got) != 1 || got[0].Detail != "no \uFFFD route" {
		t.Errorf("got %v", got)
	}
}

func TestPermissions(t *testing.T) {
	f := temp(t)
	check := func() {
		t.Helper()
		add(t, f, event(Event{}))
		for path, want := range map[string]os.FileMode{f.Path: 0o600, filepath.Dir(f.Path): 0o700} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s is %o, want %o", filepath.Base(path), got, want)
			}
		}
	}
	check()
	// Also when they were there with others.
	for path, mode := range map[string]os.FileMode{f.Path: 0o644, filepath.Dir(f.Path): 0o755} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	check()
}
