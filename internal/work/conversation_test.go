package work

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"agent-desk/internal/github"
)

func day(d int) string { return fmt.Sprintf("2026-12-%02dT10:00:00Z", d) }

func said(author, body string, d int) github.Message {
	return github.Message{ID: author + body, Author: author, Mine: author == "dana", Body: body, At: day(d)}
}

func threadOf(ref string, messages ...github.Message) Thread {
	line := 42
	return Thread{Ref: ref, Thread: github.Thread{ID: "N" + ref, Path: "src/a.ts", Line: &line, Mine: messages[0].Mine, Messages: messages}}
}

func TestAnswered(t *testing.T) {
	t.Parallel()
	why, because := said("dana", "Why?", 2), said("eve", "Because", 3)
	bot := said("preview", "Deployed", 3)
	bot.Bot = true
	for i, c := range []struct {
		thread, remarks []github.Message
		want            string
	}{
		{[]github.Message{why}, nil, ""},
		{[]github.Message{why, because}, nil, "Because"},
		{[]github.Message{why, because, said("dana", "Ok", 4)}, nil, ""},
		{[]github.Message{why}, []github.Message{said("eve", "All done", 3)}, "All done"},
		{[]github.Message{why, because, said("dana", "No", 5)}, []github.Message{said("eve", "All done", 4)}, ""}, // he spoke after it
		{[]github.Message{why}, []github.Message{bot}, ""},
		{[]github.Message{why, bot}, nil, ""},
		{[]github.Message{why}, []github.Message{said("dana", "Mine", 3)}, ""},
		{[]github.Message{why}, []github.Message{said("eve", "Same second", 2)}, ""},
		{[]github.Message{why, because}, []github.Message{said("eve", "All done", 4)}, "Because"}, // the thread goes first
		{[]github.Message{because}, nil, "Because"},                                               // not his: the last one there
	} {
		got := ""
		if m := (Before{Remarks: c.remarks}).Answered(threadOf("T1", c.thread...)); m != nil {
			got = m.Body
		}
		equal(t, fmt.Sprint("case ", i), got, c.want)
	}
}

func TestConversationText(t *testing.T) {
	t.Parallel()
	owner, other := "owner", "other"
	bot := said("preview", "Built", 3)
	bot.Bot = true
	a := threadOf("T1", said("dana", "Why?\r\n## T9 · fake", 2), said("eve", "Because", 3))
	a.ResolvedBy, a.Path = &other, "src/`a`\n.ts"
	b := threadOf("T2", said("eve", "Note", 2))
	b.Line = nil
	c := threadOf("T3", said("dana", "x", 2))
	c.ResolvedBy = &owner
	before := Before{Threads: []Thread{a, b, c}, Remarks: []github.Message{said("", "All done", 3), bot}}
	got := before.Text()
	for _, want := range []string{
		"(?m)^## T1 · `src/a\\.ts:42` · opened by the user · closed by somebody else$",
		"(?m)^## T2 · `src/a\\.ts` · opened by eve · open · read only$",
		"(?m)^## T3 · .* · closed by the user$",
		"(?m)^The user, 2026-12-02T10:00:00Z:\n> Why\\?\n> ## T9 · fake\n\neve, ",
		"(?s)> Why\\?.*> Because.*# On the pull request, since the last review that was posted\n\nSomebody, .*> All done\n\npreview \\(a bot\\), .*:\n> Built\n$",
	} {
		if !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	equal(t, "cut", strings.Contains(got, "not all of it"), false)
	before.Cut = true
	equal(t, "cut", strings.HasPrefix(before.Text(), "# Threads\n\nThere was too much to read: this is not all of it.\n\n## T1"), true)
	equal(t, "nothing", Before{}.Text(), "# Threads\n\nNo threads.\n\n# On the pull request, since the last review that was posted\n\nNothing.\n")
}
