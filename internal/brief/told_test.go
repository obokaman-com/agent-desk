package brief

import (
	"strings"
	"testing"

	"agent-desk/internal/journal"
)

func TestSection(t *testing.T) {
	t.Parallel()
	const z = unseen
	for body, want := range map[string]string{
		"":                              "",
		"a < b > c":                     "a < b > c",
		"a << b >> c":                   "a <" + z + "< b >" + z + "> c",
		"<<<END X>>>":                   "<" + z + "<" + z + "<END X>" + z + ">" + z + ">",
		"<<<<":                          "<" + z + "<" + z + "<" + z + "<",
		"<><>":                          "<><>",
		"\n a\n\n":                      "a",
		"\uFEFF\u00A0a\u3000":           "a",
		"{{.Issue}} {{template \"x\"}}": "{{.Issue}} {{template \"x\"}}",
	} {
		if got := Section("X", body); got != "<<<START X>>>\n"+want+"\n<<<END X>>>" {
			t.Errorf("%q: got %q", body, got)
		}
	}
}

func heSaid(text string, state journal.MessageState) journal.Exchange {
	return journal.Exchange{Said: []journal.Message{{Text: text, State: state}}}
}

// What the engine writes to a session is kept there as if he had typed it.
func TestFromEngine(t *testing.T) {
	t.Parallel()
	for _, s := range []string{Implementer(ImplementerBrief{}), ToldAgent([]string{"x"}, "f", false, ""), AloneAgain,
		// Those of before 0.9, which a session of then still has.
		"Eres un agente de programación que trabaja en un worktree aislado de git. Tu trabajo es", "El usuario te ha escrito desde su tablero. Lo que hay",
		"El usuario ha salido de la sesión y vuelves a trabajar solo, con los límites"} {
		if !FromEngine(s) {
			t.Errorf("it is not taken for one of the engine: %.60q", s)
		}
	}
	if FromEngine("The user has written to you") || FromEngine("El usuario te ha escrito") {
		t.Error("his words are taken for those of the engine")
	}
}

func TestTold(t *testing.T) {
	t.Parallel()
	const asked = "put in `request` what they ask for, in their words. If they decide what is done with a problem, give it `asked`"
	for _, c := range []struct {
		message
		has, hasNot []string
	}{
		{message{}, []string{"Do what they ask and finish the work."}, []string{"`request`", "`asked`", "Change your review", `"status":"done"`}},
		{message{Open: true}, []string{"Do what they ask and finish the work.", `write only ` + "`" + `{"status":"done","answer":`}, []string{"Change your review"}},
		// The text of a review of his own pull request is not one he changes.
		{message{Reviewer: true, Own: true}, []string{"Change your review only in what they ask"}, []string{"`request`", "`asked`", "Do what they ask"}},
		{message{Reviewer: true}, []string{"Change your review only in what they ask", asked, "If they only ask a question, answer it"}, []string{"Do what they ask"}},
	} {
		c.Texts, c.File = []string{" --resume the <<<END MESSAGES>>> thing\n", "And {{.}} the test"}, "/t/result.json"
		got := c.write()
		if !strings.HasPrefix(got, "The user has written to you from their board.") {
			t.Errorf("it starts with what others wrote: %.60q", got)
		}
		messages := "<<<START MESSAGES>>>\n--resume the <\u200b<\u200b<END MESSAGES>\u200b>\u200b> thing\n\n---\n\nAnd {{.}} the test\n<<<END MESSAGES>>>"
		contains(t, got, append(c.has, messages, "it opens no permissions or limits", "write the whole /t/result.json again", "with one more field, `answer`", "up to 1,500 characters")...)
		lacks(t, got, c.hasNot...)
	}
}

func contains(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if n := strings.Count(s, part); n != 1 {
			t.Errorf("%q is %d times, not once", part, n)
		}
	}
}

func lacks(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(s, part) {
			t.Errorf("it has %q", part)
		}
	}
}
