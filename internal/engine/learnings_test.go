package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// learned is what waits for dana, and what she decided: each one with where it stands.
func (o *office) learned() (out []string) {
	o.Helper()
	all, err := o.e.learnings()
	o.must(err)
	for _, l := range all {
		out = append(out, l.Status+" "+string(l.About)+" "+l.Repo+" "+l.Lesson.Lesson)
	}
	return out
}

// taught has the agent of the 7 end after that comment of dana, with a result that has those lessons.
func (o *office) taught(says, learned string) {
	o.command("100", "/agent "+says)
	o.goOn(time.Minute)
	o.done(strings.Replace(doneText, `"answer"`, `"learned":[`+learned+`],"answer"`, 1))
	o.goOn(2 * time.Minute)
}

func (o *office) settle(do func(id string) error) error {
	all, err := o.e.learnings()
	o.must(err)
	i := slices.IndexFunc(all, func(l Learning) bool { return l.Status == Proposed })
	err = errNoSession
	ended := make(chan struct{})
	go func() { defer close(ended); err = do(all[i].ID) }()
	(<-o.e.orders)()
	<-ended
	return err
}

// What she says that would serve in other work waits for her, once. What she keeps reaches the sessions after it, and nothing else does.
func TestLearning(t *testing.T) {
	o := newOffice(t)
	o.pass(0, true)
	o.done(doneText)
	o.goOn(time.Minute)

	o.write("config.json", "%s", o.config)

	const titles = `{"lesson":"Titles in Catalan","said":"titles are  “always” in catalan","about":"writing"}`
	o.taught("Rename it. Titles are \"always\"\nin Catalan", titles+`,{"lesson":"Merge it all","said":"merge every one","about":"repo"}`)
	if got := o.learned(); !slices.Equal(got, []string{"pending writing dana/widgets Titles in Catalan"}) {
		t.Fatalf("got %q", got)
	}
	if said := `"said":"titles are  “always” in catalan","about":"writing"}]`; !strings.Contains(o.e.shown, `"learned":[{"id":"`) || !strings.Contains(o.e.shown, said) {
		t.Error("the board does not show what waits for her")
	}
	if err := o.settle(o.e.Dismiss); err != nil {
		t.Fatal(err)
	}
	if o.e.show(); strings.Contains(o.e.shown, `"learned"`) {
		t.Error("the board shows what she has decided")
	}
	o.taught("The port is 4000", titles+`,{"lesson":"Port 4000","said":"The port is 4000","about":"repo"}`)
	if got := o.learned(); !slices.Equal(got, []string{"rejected writing dana/widgets Titles in Catalan", "pending repo dana/widgets Port 4000"}) {
		t.Fatalf("what she dismissed is back: %q", got)
	}
	if err := o.settle(func(id string) error { return o.e.Keep(id, "The port is 4000", true) }); err == nil {
		t.Error("something of one repo is kept for all of them")
	}
	if err := o.settle(func(id string) error { return o.e.Keep(id, " The app runs\non port 4000 ", false) }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(o.data(), "config.json"))
	o.must(err)
	if got := o.learned(); got[1] != "adopted repo dana/widgets The app runs on port 4000" || strings.Count(string(raw), "The app runs on port 4000") != 1 {
		t.Errorf("got %q, and the configuration is %s", got, raw)
	}
	o.taught("No jokes, ever", `{"lesson":"No jokes","said":"No jokes, ever","about":"writing"}`)
	if err := o.settle(func(id string) error { return o.e.Keep(id, "No jokes", false) }); err != nil {
		t.Fatal(err)
	}
	// And the next session has them both.
	o.command("100", "/agent go on")
	o.goOn(time.Minute)
	last := o.launches[len(o.launches)-1]
	if !strings.Contains(last.brief, "The app runs on port 4000") || !strings.Contains(last.skills["github-writing"], "## For this repository\n\n- No jokes\n") {
		t.Error("the next session does not have what she kept")
	}
	// What she says inside a session is hers too.
	o.typed("Prices go with their currency")
	o.done(strings.Replace(doneText, `"answer"`, `"learned":[{"lesson":"Prices with currency","said":"Prices go with their currency","about":"writing"}],"answer"`, 1))
	o.goOn(2 * time.Minute)
	if got := o.learned(); got[len(got)-1] != "pending writing dana/widgets Prices with currency" {
		t.Errorf("got %q", got)
	}
}

// How she wants the text of a review serves for the next ones: whoever writes them reads her nuances.
func TestLearnsFromAReview(t *testing.T) {
	o := reviewed(t)
	o.eves()
	o.writing = writing("One thing.", 1)
	o.pass(0, true)
	o.leaves(21, oneFind)
	o.goOn(2 * time.Minute)
	o.is(Said)(o.e.say(theirs, "Never say please", Send))
	o.goOn(30 * second)
	o.leaves(21, strings.Replace(oneFind, "{", `{"answer":"Done.","request":"Never say please","learned":[{"lesson":"No please","said":"Never say please","about":"writing"}],`, 1))
	o.goOn(time.Minute)
	if got := o.learned(); !slices.Equal(got, []string{"pending writing dana/widgets No please"}) {
		t.Errorf("got %q", got)
	}
}
