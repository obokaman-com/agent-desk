package github

import (
	"slices"
	"strings"
	"testing"
)

const (
	missing = failed("gh: Not Found (HTTP 404)")
	exists  = failed("gh: Reference already exists (HTTP 422)")
	pointer = "git/ref/agent-desk/dana/issue-7"
)

func ref(name, commit string) obj { return obj{"ref": name, "object": obj{"sha": commit}} }

func TestReservationsInASnapshot(t *testing.T) {
	reserved := func(answer any) *fake {
		return gh(said{"matching-refs", answer}, said{"issue list", list{}}, said{"pr list", list{}})
	}
	// It is looked for by how it begins, so somebody whose login is longer comes too.
	s := snapshot(t, reserved(list{list{ref("refs/agent-desk/dana/issue-7", "a"), ref("refs/agent-desk/dana/pull-9", "b"), ref("refs/agent-desk/dana2/issue-7", "c")}}))
	equal(t, "what is reserved", s.Reserved, map[string]string{"issue-7": "a", "pull-9": "b"})
	equal(t, "of a repo with no commits", snapshot(t, reserved(failed("gh: Git Repository is empty. (HTTP 409)"))).Reserved, map[string]string{})
	_, err := reserved(failed("boom")).client().Snapshot("dana/widgets")
	says(t, "one that cannot be read", err, "boom")

	upper := reserved(list{list{}})
	_, err = New(upper.run, "Dana", nil).Snapshot("dana/widgets")
	says(t, "a login with capitals", err, "")
	if !slices.ContainsFunc(upper.lines(), func(l string) bool { return strings.HasSuffix(l, "agent-desk/dana") }) {
		t.Errorf("two computers could write the login in two ways: %q", upper.lines())
	}
}

func TestReserve(t *testing.T) {
	const post = "--method POST repos/dana/widgets/git/refs"
	for _, c := range []struct {
		name         string
		made, reads  any
		holder, says string
	}{
		{"it is made", obj{}, missing, "mine", ""},
		{"another computer has it", exists, ref("x", "other"), "other", ""},
		{"it was made, and the answer was lost", failed("timeout"), ref("x", "mine"), "mine", ""},
		{"it was not made", failed("gh: Resource not accessible (HTTP 403)"), missing, "", "HTTP 403"},
		{"nobody can tell", failed("no network"), failed("nor now"), "", "no network"},
	} {
		f := gh(said{post, c.made}, said{pointer, c.reads})
		holder, err := f.client().Reserve("dana/widgets", "issue-7", "mine")
		says(t, c.name, err, c.says)
		equal(t, c.name, holder, c.holder)
		equal(t, c.name+": what is sent", *f.calls[0].Input, `{"ref":"refs/agent-desk/dana/issue-7","sha":"mine"}`)
	}
}

func TestTakeOver(t *testing.T) {
	const patch, post = "--method PATCH repos/dana/widgets/git/refs/agent-desk/dana/issue-7", "--method POST repos/dana/widgets/git/refs"
	for _, c := range []struct {
		name               string
		moved, reads, made any
		says               string
	}{
		{"it is moved", obj{}, nil, nil, ""},
		{"it was, and the answer was lost", failed("timeout"), ref("x", "mine"), nil, ""},
		{"it was not", failed("boom"), ref("x", "other"), nil, "boom"},
		{"the other one let it go", failed("gh: Reference does not exist (HTTP 422)"), missing, obj{}, ""},
	} {
		err := gh(said{patch, c.moved}, said{pointer, c.reads}, said{post, c.made}).client().TakeOver("dana/widgets", "issue-7", "mine")
		says(t, c.name, err, c.says)
	}
}

// One that another computer has taken meanwhile is not its own to delete.
func TestRelease(t *testing.T) {
	for commit, deletes := range map[string]bool{"mine": true, "other": false} {
		f := gh(said{"--method DELETE", ""}, said{pointer, ref("x", commit)})
		says(t, commit, f.client().Release("dana/widgets", "issue-7", "mine"), "")
		equal(t, commit+": how many commands", len(f.calls) == 2, deletes)
	}
	says(t, "one that is gone", gh(said{pointer, missing}).client().Release("dana/widgets", "issue-7", "mine"), "")
}

func TestComputerCommit(t *testing.T) {
	f := gh(said{"git/trees", obj{"sha": "t1"}}, said{"git/commits", obj{"sha": "c1"}})
	commit, err := f.client().ComputerCommit("dana/widgets", "ab12")
	says(t, "commit", err, "")
	equal(t, "commit", commit, "c1")
	if in := *f.calls[1].Input; !strings.Contains(in, `"message":"Agent Desk on the computer ab12","tree":"t1"`) || strings.Contains(in, "parents") {
		t.Errorf("it sends %s", in)
	}
}
