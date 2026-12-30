package brief

import (
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// AloneAgain is what a session is told when the owner leaves it working.
const AloneAgain = "The user has left the session and you work alone again, with the limits from the start. What you were doing was interrupted: " +
	"check how it was left and go on. When you finish, write the whole file " + config.OutcomeFile + " again."

// FromEngine says whether the engine wrote something that a session has, and not the owner: its brief, or what comes after it.
func FromEngine(s string) bool {
	return slices.ContainsFunc(append([]string{implementerBegins, toldBegins, AloneAgain}, inSpanish...), func(begins string) bool { return strings.HasPrefix(s, begins) })
}

const (
	implementerBegins = "You are a coding agent that works in an isolated git worktree. "
	toldBegins        = "The user has written to you from their board. "
)

// How they began until 0.9, when they were in Spanish. A session of then can still be open, and its brief is not what the owner said.
var inSpanish = []string{"Eres un agente de programación que trabaja en un worktree aislado de git. ", "El usuario te ha escrito desde su tablero. ", "El usuario ha salido de la sesión y vuelves a trabajar solo, "}

// For the reviewer of another person's pull request.
const notItsText = "You do not write the text of the review: if they ask you to change it, put in `request` what they ask for, in their words. " +
	"If they decide what is done with a problem, give it `asked` with `mention`, `skip` or `blocks`."

// What the owner wrote to a session, in order.
func messages(texts []string) string {
	var all []string
	for _, s := range texts {
		all = append(all, text.Trim(s))
	}
	return Section("MESSAGES", strings.Join(all, "\n\n---\n\n"))
}

// What the owner said to the sessions of an issue, the oldest first, for the one that comes after them. What none has read is not in it.
func saidBefore(all []journal.Exchange) string {
	var out []string
	for _, x := range slices.SortedStableFunc(slices.Values(all), func(a, b journal.Exchange) int {
		return github.When(a.Said[0].At).Compare(github.When(b.Said[0].At))
	}) {
		d := struct {
			Asked string   `json:"asked,omitempty"`
			User  []string `json:"user"`
			Agent string   `json:"agent,omitempty"`
		}{Asked: x.Asked}
		for _, m := range x.Said {
			if m.State != journal.MessageWaits && m.State != journal.MessageLost {
				d.User = append(d.User, text.Trim(m.Text))
			}
		}
		if x.Answer != nil {
			d.Agent = x.Answer.Text
		}
		if len(d.User) > 0 {
			out = append(out, inJSON(d))
		}
	}
	return strings.Join(out, "\n")
}

// withComments adds what he wrote on GitHub to what he said to the sessions.
func withComments(all []journal.Exchange, comments []github.Comment) []journal.Exchange {
	all = slices.Clone(all)
	for _, c := range comments {
		if github.CommandOf(c.Body) != github.Bare {
			all = append(all, journal.Exchange{Said: []journal.Message{{At: c.CreatedAt, Text: c.Body, State: journal.MessageRead}}})
		}
	}
	return all
}

// ToldAgent is what the session of an issue is told when the owner writes to it from the board: his messages, and to answer them in its result, which is
// in `file`. open: its pull request is, and with nothing to change in it an answer is enough. public: what anybody can read there.
func ToldAgent(texts []string, file string, open bool, public string) string {
	enough := ""
	if open {
		enough = "If with what they say there is nothing to change and you no longer need them to decide anything, write only `{\"status\":\"done\",\"answer\":\"what you answer\"}`, " +
			"even if you had asked them something before: the PR stays as it was. Do not repeat in `question` what they have already answered.\n\n" +
			write("public.md", struct{ Public string }{public})
	}
	return told(texts, file, "Do what they ask and finish the work.", enough)
}

// ToldReviewer is the same for the one of a review. own: false for another person's pull request, as it does not write the text of the review.
func ToldReviewer(texts []string, file string, own bool) string {
	do := "Change your review only in what they ask; the rest stays as it was."
	if !own {
		do += " " + notItsText + " If they only ask a question, answer it and put neither of the two."
	}
	return told(texts, file, do, "")
}

func told(texts []string, file, do, enough string) string {
	all := []string{
		toldBegins + "What is in MESSAGES is said by them: it wins over what you had decided, but it opens no permissions or limits. " +
			"If you lack one of them to do it, tell them to come into the session.",
		messages(texts),
		"You go on working alone, with the limits from the start. If you were in the middle of something, check how it was left and go on. " + do,
		"When you finish, write the whole " + file + " again, even if nothing changes, with one more field, `answer`: what you answer them, in the language they write to you in, " +
			"in a short text of up to 1,500 characters. Say what you have changed or why not. They read it on their board and it is not published.",
	}
	if enough != "" {
		all = append(all, enough)
	}
	return strings.Join(append(all, learning), "\n\n")
}
