package shots

import (
	"fmt"
	"strings"
	"testing"

	"agent-desk/internal/brief"
)

// An agent copies the example of its brief, and counts on the limits it says.
func TestTheExampleOfTheBriefIsValid(t *testing.T) {
	for who, told := range map[string]string{
		"attempt": brief.Implementer(brief.ImplementerBrief{Shots: "/private/tmp/ad-1/ab/shots"}),
		"review":  brief.Reviewer(brief.ReviewerBrief{Shots: "/private/tmp/ad-1/ab/shots", Sees: true}),
	} {
		theExample(t, who, told)
	}
}

func theExample(t *testing.T, who, told string) {
	t.Helper()
	if at := strings.Index(told, `{"run"`); at >= 0 { // what is run goes first
		example, after, _ := strings.Cut(told[at:], "\nEND\n")
		if q, why := parseRequest(example); why != "" || q.run == "" {
			t.Errorf("%q: %s", why, example)
		}
		if limit := fmt.Sprintf("It has %.0f minutes", runTime.Minutes()); !strings.Contains(after, limit) {
			t.Errorf("it does not say %q", limit)
		}
		told = after
	}
	_, example, _ := strings.Cut(told, "<<'END'\n")
	example, _, _ = strings.Cut(example, "\nEND\n")
	q, why := parseRequest(example)
	if why != "" || len(q.pages) != 1 {
		t.Fatalf("%q: %s", why, example)
	}
	if a := answerTo(q.answers, "POST", "/api/items", `{"title":"oak"}`); a == nil || !a.cut {
		t.Error("one of its answers hides the ones after it")
	}
	for _, says := range []string{fmt.Sprintf("%d pictures for each request", maxShots), fmt.Sprintf("%.0f minutes and %d requests for each %s", requestTime.Minutes(), maxRequests, who), `cat "/private/tmp/ad-1/ab/shots/answer.json"`} {
		if !strings.Contains(told, says) {
			t.Errorf("it does not say %q", says)
		}
	}
}
