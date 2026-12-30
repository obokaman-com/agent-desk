package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"agent-desk/internal/github"
	"agent-desk/internal/journal"
)

// withPeople gives the repo two people called Mara, and Eve. What it returns are those that were asked for a review.
func (o *office) withPeople() *[]string {
	var asked []string
	o.also = func(line string) (string, bool) {
		if strings.Contains(line, "assignableUsers") {
			return `{"data":{"repository":{"assignableUsers":{"pageInfo":{"hasNextPage":false},"nodes":[{"login":"dana","name":"Dana"},{"login":"eve-w","name":"Eve Núñez"},` +
				`{"login":"maral","name":"Mara López"},{"login":"marag","name":"Mara Gil"}]}}}}`, true
		}
		if _, who, is := strings.Cut(line, "--add-reviewer="); is {
			asked = append(asked, who)
			return "", true
		}
		if _, who, is := strings.Cut(line, "--remove-reviewer="); is {
			asked = slices.DeleteFunc(asked, func(x string) bool { return x == who })
			return "", true
		}
		return "", false
	}
	return &asked
}

// The agent is told whom he wants, and the engine asks them: only those that he named, and only if it is clear who they are.
func TestTheAgentAsksForReviewers(t *testing.T) {
	for _, x := range []struct{ name, wrote, reviewers, asked, says string }{
		{"by the name", "ask Eve for a review", `"Eve"`, "eve-w", "Asked @eve-w for a review."},
		{"without its accents", "ask eve nunez", `"Eve Nunez"`, "eve-w", "Asked @eve-w for a review."},
		{"by the login", "ask @maral", `"@maral"`, "maral", "Asked @maral for a review."},
		{"two of them", "ask Eve and Mara López", `"Eve","Mara López"`, "eve-w,maral", "Asked @eve-w, @maral for a review."},
		{"it is not clear who", "ask Mara", `"Mara"`, "", "Nobody was asked for “Mara”: it may be @maral or @marag."},
		{"nobody is called so", "ask Leo", `"Leo"`, "", "Nobody was asked for “Leo”: nobody with access to the repo is called so."},
		{"he did not name them", "fix it", `"Eve"`, "", "Nobody was asked for “Eve”: you did not name them."},
	} {
		t.Run(x.name, func(t *testing.T) {
			o := newOffice(t)
			asked := o.withPeople()
			o.pass(0, true)
			o.done(doneText)
			o.goOn(time.Minute)
			o.command("100", "/agent "+x.wrote)
			o.goOn(time.Minute)
			o.left(strings.Replace(doneText, `"commit"`, `"reply":"Yes.","reviewers":[`+x.reviewers+`],"commit"`, 1))
			o.session(o.newest(), "done", "idle") // and it touches no file
			o.goOn(2 * time.Minute)
			if got := strings.Join(*asked, " "); got != x.asked {
				t.Errorf("it asks %q", got)
			}
			if all := o.written(100); len(all) != 2 || !strings.HasSuffix(all[1], "Yes.\n\n"+strings.ReplaceAll(x.says, "@", "@\u200b")) {
				t.Errorf("he is told %q", all)
			}
		})
	}
}

// What he says to a session at work is no command, and the pull request may not be there yet.
func TestTheAgentAsksForReviewersAtFirst(t *testing.T) {
	o := newOffice(t)
	asked := o.withPeople()
	o.pass(0, true)
	o.say("and ask Eve for a review", Send)
	o.goOn(time.Minute)
	o.done(doneText)
	o.goOn(time.Minute) // now it is told
	o.done(strings.Replace(doneText, `"commit"`, `"reviewers":["Eve"],"commit"`, 1))
	o.goOn(2 * time.Minute)
	if !slices.Equal(*asked, []string{"eve-w"}) || o.last(journal.Answered) != "Asked @eve-w for a review." {
		t.Errorf("it asks %q, and he is told %q", *asked, o.last(journal.Answered))
		o.wrote(key, "")
	}
}

// He asks from the board, for a pull request of his that lacks an approval.
func TestHeAsksForAReview(t *testing.T) {
	o := reviewed(t)
	asked := o.withPeople()
	o.mine(nil)
	said := object{"number": 9, "repository": object{"nameWithOwner": aRepo}, "reviewDecision": nil, "opinions": nodes(), "asked": nodes(), "asks": nodes(), "said": nodes(), "comments": nodes()}
	o.answers = list{said}
	o.writing = writing("All good.", 0)
	o.pass(0, true)
	o.leaves(9, nothing)
	o.goOn(3 * time.Minute)
	if _, err := o.e.whoReviews(own); err != notToAsk {
		t.Errorf("GitHub asks for no approval: %v", err)
	}
	if err := o.e.invite(own, "eve-w"); err != notToAsk || len(*asked) != 0 {
		t.Errorf("GitHub asks for no approval: %v, and it asks %q", err, *asked)
	}
	said["reviewDecision"] = "REVIEW_REQUIRED"
	o.goOn(2 * time.Minute)
	repo, err := o.e.whoReviews(own)
	o.must(err)
	if people, err := o.e.gh.Reviewers(repo); err != nil || !slices.Equal(people, []github.Person{{Login: "eve-w", Name: "Eve Núñez"}, {Login: "maral", Name: "Mara López"}, {Login: "marag", Name: "Mara Gil"}}) {
		t.Errorf("there are %v, %v", people, err)
	}
	if err := o.e.invite(own, "eve-w"); err != nil || !slices.Equal(*asked, []string{"eve-w"}) || !o.e.soon {
		t.Errorf("%v, and it asks %q", err, *asked)
	}
	o.e.soon = false
	if err := o.e.uninvite(own, "eve-w"); err != nil || len(*asked) != 0 || !o.e.soon {
		t.Errorf("%v, and it still asks %q", err, *asked)
	}
	said["reviewDecision"] = "APPROVED"
	o.goOn(2 * time.Minute)
	if err := o.e.uninvite(own, "eve-w"); err != notToAsk {
		t.Errorf("it is approved: %v", err)
	}
}
