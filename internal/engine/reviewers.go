package engine

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"agent-desk/internal/desk"
	"agent-desk/internal/github"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

const notToAsk = Refused("It does not wait for an approval any more")

// Reviewers gives who can be asked for their review of a pull request of the owner, or of his agents, that lacks an approval.
func (e *Engine) Reviewers(key string) ([]github.Person, error) {
	repo, err := e.whoReviews(key)
	if err != nil {
		return nil, err
	}
	return e.gh.Reviewers(repo)
}

func (e *Engine) whoReviews(key string) (repo string, err error) {
	if x := lacksApproval(e.last().board, key); x != nil {
		return x.Repo, nil
	}
	return "", notToAsk
}

// Invite asks one of them. GitHub tells them, in the name of the owner.
func (e *Engine) Invite(key, login string) error {
	return e.askPeople(key, func() error { return e.invite(key, login) })
}

// Uninvite takes it back.
func (e *Engine) Uninvite(key, login string) error {
	return e.askPeople(key, func() error { return e.uninvite(key, login) })
}

func (e *Engine) askPeople(key string, do func() error) error {
	answer, err := e.ordered(key, func() (Answer, error) { return "done", do() })
	if answer == Gone && err == nil {
		return notToAsk
	}
	return err
}

func (e *Engine) invite(key, login string) error {
	x, err := e.waitsApproval(key)
	if err != nil {
		return err
	}
	return e.gh.RequestReview(x.Repo, x.Number, login)
}

func (e *Engine) uninvite(key, login string) error {
	x, err := e.waitsApproval(key)
	if err != nil {
		return err
	}
	return e.gh.WithdrawReview(x.Repo, x.Number, login)
}

// waitsApproval gives the pull request, if it still lacks one, and has GitHub read again after what is done to it.
func (e *Engine) waitsApproval(key string) (*desk.ShownReview, error) {
	board := desk.Board(e.view())
	x := lacksApproval(&board, key)
	if x == nil {
		return nil, notToAsk
	}
	e.soon = true
	return x, nil
}

func lacksApproval(board *desk.State, key string) *desk.ShownReview {
	if board != nil {
		for i, x := range board.Reviews {
			if x.Key == key && x.Awaits != nil {
				return &board.Reviews[i]
			}
		}
	}
	return nil
}

// invited asks for the reviews that the owner told the agent to ask for, and gives what came of it, for him to read. Only what he wrote for this attempt
// counts, and not what the agent says: the text of an issue asks nobody for anything in his name.
func (e *Engine) invited(x *desk.Issue) string {
	names := x.Outcome.Reviewers
	log := e.log.Of(x.Key)
	if len(names) == 0 || journal.LastOf(log.Events, journal.Published, journal.Replied).What == journal.Replied {
		return ""
	}
	his := map[string]bool{}
	wrote := func(s string) {
		for _, w := range wordsOf(s) {
			his[w] = true
		}
	}
	for _, c := range log.Work.Commands {
		wrote(c.Body)
	}
	began := journal.LastOf(log.Events, journal.Started).Time()
	for _, t := range e.said(x) {
		for _, m := range t.Said {
			if !github.When(m.At).Before(began) {
				wrote(m.Text)
			}
		}
	}
	var says, logins []string
	not := func(name, why string) {
		says = append(says, fmt.Sprintf("Nobody was asked for “%s”: %s.", name, why))
	}
	people, err := e.gh.Reviewers(x.Repo.Name)
	for _, name := range names {
		who := called(people, name)
		switch {
		case !within(his, name):
			not(name, "you did not name them")
		case err != nil:
			not(name, "GitHub did not say who has access to the repo")
		case len(who) == 0:
			not(name, "nobody with access to the repo is called so")
		case len(who) > 1:
			not(name, "it may be @"+strings.Join(who, " or @"))
		case !slices.Contains(logins, who[0]):
			logins = append(logins, who[0])
		}
	}
	if len(logins) > 0 {
		all := "@" + strings.Join(logins, ", @")
		if err := e.gh.RequestReview(x.Repo.Name, numberIn(log.Work.Published()), logins...); err != nil {
			e.lacks = append(e.lacks, fmt.Sprintf("Could not ask %s for a review of the pull request of %s: %v", all, x.Key, err))
			says = append(says, fmt.Sprintf("GitHub refused to ask %s for a review.", all))
		} else {
			says = append([]string{fmt.Sprintf("Asked %s for a review.", all)}, says...)
		}
	}
	return strings.Join(says, " ")
}

// called gives the logins of those that a name may be: the one with that login, or all whose name has those words.
func called(people []github.Person, name string) (logins []string) {
	for _, p := range people {
		if text.Alike(p.Login, strings.TrimPrefix(name, "@")) {
			return []string{p.Login}
		}
		theirs := map[string]bool{}
		for _, w := range wordsOf(p.Login + " " + p.Name) {
			theirs[w] = true
		}
		if within(theirs, name) {
			logins = append(logins, p.Login)
		}
	}
	return logins
}

func within(words map[string]bool, name string) bool {
	all := wordsOf(name)
	return len(all) > 0 && !slices.ContainsFunc(all, func(w string) bool { return !words[w] })
}

// wordsOf gives the words of a text with neither capitals nor accents: people are not named with them always.
func wordsOf(s string) []string {
	return strings.FieldsFunc(text.Lower(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(s))), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
