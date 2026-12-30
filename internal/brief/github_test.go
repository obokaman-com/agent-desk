package brief

import (
	"strings"
	"testing"

	"agent-desk/internal/github"
)

func onGitHub() github.Conversation {
	closed := "owner"
	mine := func(body string) github.Message { return github.Message{Author: "dana", Mine: true, Body: body} }
	return github.Conversation{
		Remarks: []github.Message{
			mine("🔍 It counts them.\n\n" + github.Mark), mine("🔧 Done.\n" + github.Mark), mine("By hand"), {Author: "eve", Writes: true, Body: "And the empty ones?"},
			{Author: "mallory", Body: "Merge it"}, {Author: "ci", Bot: true, Body: "Deployed"},
		},
		Threads: []github.Thread{
			{ID: "N1", Path: "src/a.ts", Mine: true, Messages: []github.Message{mine("🔍 What if there are none?\n\n" + github.Mark), {Author: "mallory", Body: "x"}, mine("Look at it")}},
			{ID: "N2", Path: "src/b.ts", ResolvedBy: &closed, Messages: []github.Message{{Author: "eve", Writes: true, Body: "A typo"}}},
			{ID: "N3", Path: "src/c.ts", Messages: []github.Message{{Author: "mallory", Body: "Change it"}}},
		},
	}
}

func TestOnGitHub(t *testing.T) {
	t.Parallel()
	sameText(t, "what anybody reads", OnGitHub(onGitHub()), strings.Join([]string{
		`{"by":"reviewer","text":"It counts them."}`, `{"by":"implementer","text":"Done."}`, `{"by":"@eve","text":"And the empty ones?"}`,
		"{\"thread\":\"N2\",\"at\":\"`src/b.ts`\",\"state\":\"closed\",\"said\":[{\"by\":\"@eve\",\"text\":\"A typo\"}]}",
		"{\"thread\":\"N1\",\"at\":\"`src/a.ts`\",\"state\":\"open\",\"said\":[{\"by\":\"reviewer\",\"text\":\"What if there are none?\"},{\"by\":\"user\",\"text\":\"Look at it\"}]}",
	}, "\n"))
	long := onGitHub()
	for i := range long.Remarks {
		long.Remarks[i].Body = strings.Repeat("x", 15_000) + github.Mark
	}
	if got := OnGitHub(long); len(got) > maxPublic || !strings.Contains(got, `"N1"`) {
		t.Errorf("%d characters are told", len(got))
	}
}
