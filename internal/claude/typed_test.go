package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What he says inside a session is what a person typed there, whatever way it got in: nothing of the engine, of the agent or of its tools.
func TestTyped(t *testing.T) {
	t.Parallel()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(real, "ws", "my.repo", "7")
	projects := t.TempDir()
	put := func(name, cwd string, lines ...obj) {
		all := ""
		for _, l := range lines {
			l["cwd"] = cwd
			all += line(l)
		}
		folder := filepath.Join(projects, notInFolder.ReplaceAllString(tree, "-"))
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, name+".jsonl"), []byte(all+"not JSON\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	when := func(second int) string { return at(second).Format("2006-01-02T15:04:05.000Z") }
	human := obj{"kind": "human"}
	said := func(second int, content any) obj {
		return obj{"type": "user", "timestamp": when(second), "origin": human, "message": obj{"content": content}}
	}
	agent := func(second int, s string) obj {
		return obj{"type": "assistant", "timestamp": when(second), "message": obj{"content": list{obj{"type": "text", "text": s}}}}
	}
	first := []obj{
		said(1, "ENGINE the brief"), agent(2, "Which currency?"),
		said(0, "before this issue"),
		said(3, " Euros "),
		{"type": "user", "timestamp": when(4), "message": obj{"content": "<command-name>/model</command-name>"}},
		{"type": "user", "timestamp": when(4), "message": obj{"content": list{obj{"type": "tool_result", "content": "output"}}}},
		{"type": "user", "timestamp": when(4), "isSidechain": true, "origin": human, "message": obj{"content": "to another agent"}},
	}
	put("a", tree, first...)
	put("b", tree, append(slices.Clone(first), // it goes on in a copy
		said(5, "ENGINE he wrote on the board"),
		obj{"type": "attachment", "timestamp": when(7), "attachment": obj{"type": "queued_command", "origin": human, "prompt": list{obj{"type": "text", "text": "With two decimals"}}}},
		obj{"type": "attachment", "timestamp": when(7), "attachment": obj{"type": "queued_command", "origin": obj{"kind": "task-notification"}, "prompt": "a task ended"}},
		obj{"type": "user", "timestamp": when(8), "toolUseResult": obj{"answers": obj{"Which day?": "Monday"}}, "message": obj{"content": list{obj{"type": "tool_result", "content": "x"}}}},
	)...)
	put("c", filepath.Join(real, "ws", "my-repo", "7"), said(9, "of another repo, whose folder has the same name"))

	got, err := NewTranscripts(projects).Typed(tree, at(0), func(s string) bool { return strings.HasPrefix(s, "ENGINE") })
	want := []Typed{
		{at(3), "Which currency?", "Euros"}, {at(7), "Which currency?", "With two decimals"}, {at(8), "Which day?", "Monday"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	// Each session begins with something of the engine: without it, what is kept is not as it was.
	if _, err := NewTranscripts(projects).Typed(tree, at(0), func(string) bool { return false }); err == nil {
		t.Error("it does not say that it cannot read them")
	}
}
