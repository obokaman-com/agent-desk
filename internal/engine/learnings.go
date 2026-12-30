package engine

import (
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"agent-desk/internal/brief"
	"agent-desk/internal/config"
	"agent-desk/internal/desk"
	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// Learning is a lesson and where it stands. No session has it until he keeps it. They are in a file apart, as the journal is also of the engine of before,
// that does not know them.
type Learning struct {
	desk.Lesson
	Status string `json:"status"`
}

// Where a lesson stands. One that he rejected stays, so that it is not proposed again.
const (
	Proposed = "pending"
	Adopted  = "adopted"
	Rejected = "rejected"
)

func (e *Engine) learningsFile() string { return filepath.Join(e.config.Home, "learnings.json") }

func (e *Engine) learnings() (all []Learning, err error) {
	raw, err := os.ReadFile(e.learningsFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", e.learningsFile(), err)
	}
	return all, nil
}

// waiting are the lessons that he has not decided on.
func (e *Engine) waiting() (out []desk.Lesson, err error) {
	all, err := e.learnings()
	for _, l := range all {
		if l.Status == Proposed {
			out = append(out, l.Lesson)
		}
	}
	return out, err
}

func (e *Engine) writeLearnings(all []Learning) error {
	raw, err := json.Marshal(all, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return config.WriteWhole(e.learningsFile(), append(raw, '\n'))
}

// learn takes the lessons of the results that there are now. A result is looked at once: it stays there while its work goes on.
func (e *Engine) learn() {
	v := e.view()
	for _, x := range v.Issues {
		e.try(x.Key, func() error { return e.learnFrom(x.Key, x.Repo.Name, func() []journal.Exchange { return e.said(x) }) })
	}
	for _, x := range v.Reviews {
		e.try(x.Key, func() error {
			return e.learnFrom(x.Key, x.Repo.Name, func() []journal.Exchange { return x.Log.Talk.Exchanges })
		})
	}
}

func (e *Engine) learnFrom(key, repo string, told func() []journal.Exchange) error {
	result := e.reads.Results[key].Text
	if result == "" || result == e.learnt[key] {
		return nil
	}
	lessons := brief.Lessons(result)
	if len(lessons) > 0 {
		all, err := e.learnings()
		if err != nil {
			return err
		}
		was, told := len(all), told()
		for _, l := range lessons {
			if !e.heSaid(key, told, l.Said) {
				e.out.Log(fmt.Sprintf("%s proposed a lesson with words that are not yours, and it was left out: %s", key, text.Printable(l.Text)))
			} else if !slices.ContainsFunc(all, func(o Learning) bool { return o.Key == key && o.About == l.About && plainly(o.Said) == plainly(l.Said) }) {
				all = append(all, Learning{desk.Lesson{ID: rand.Text()[:8], Key: key, Repo: repo, At: e.Now().UTC().Format(time.RFC3339), Lesson: l.Text, Said: l.Said, About: l.About}, Proposed})
			}
		}
		if len(all) > was {
			if err := e.writeLearnings(all); err != nil {
				return err
			}
		}
	}
	e.learnt[key] = result
	return nil
}

// heSaid says whether those are words that he wrote there: on GitHub, on the board or inside the session. A session also reads what others write, and
// none of that is his.
func (e *Engine) heSaid(key string, told []journal.Exchange, words string) bool {
	var his []string
	for _, ev := range e.log.Of(key).Events {
		if ev.What == journal.Commanded {
			_, said, _ := strings.Cut(ev.Detail, "\n")
			his = append(his, said)
		}
	}
	for _, x := range told {
		for _, m := range x.Said {
			his = append(his, m.Text)
		}
	}
	return slices.ContainsFunc(his, func(said string) bool { return strings.Contains(plainly(said), plainly(words)) })
}

// A session tidies what it copies: spaces, capitals and quotes do not count.
func plainly(s string) string {
	return text.Lower(text.Trim(text.OneLine(strings.NewReplacer("“", `"`, "”", `"`, "«", `"`, "»", `"`, "’", "'", "‘", "'", "`", "").Replace(s))))
}

// Keep gives a lesson to the sessions from now on, with the words that he leaves it with. everywhere: in all the repos, only if it is about writing.
func (e *Engine) Keep(id, lesson string, everywhere bool) error {
	lesson = brief.LessonLine(lesson)
	if lesson == "" {
		return Refused(fmt.Sprintf("A lesson is one line of up to %d letters.", brief.MaxLesson))
	}
	return e.settled(id, func(l *Learning) error {
		l.Lesson.Lesson, l.Status = lesson, Adopted
		if l.About == brief.AboutRepo {
			if everywhere {
				return Refused("That is about one repo.")
			}
			return e.changes(func(c config.Config, file []byte) ([]byte, error) { return withFact(c, file, l.Repo, lesson, e.Home) })
		}
		repo := l.Repo
		if everywhere {
			repo = ""
		}
		err := brief.AddNuance(e.config.Home, repo, lesson)
		if errors.Is(err, brief.ErrFull) {
			return Refused("The nuances are at their 8 KB. Take something off them first.")
		}
		return err
	})
}

// Dismiss leaves a lesson out for good.
func (e *Engine) Dismiss(id string) error {
	return e.settled(id, func(l *Learning) error { l.Status = Rejected; return nil })
}

// settled ends one that waits for him. If what it needs cannot be done, it goes on waiting.
func (e *Engine) settled(id string, do func(*Learning) error) error {
	err := error(Refused("The engine is stopping. Nothing was saved."))
	e.Order(func() {
		var all []Learning
		if all, err = e.learnings(); err != nil {
			return
		}
		i := slices.IndexFunc(all, func(l Learning) bool { return l.ID == id && l.Status == Proposed })
		if i < 0 {
			err = Refused("That is no longer waiting for you.")
		} else if err = do(&all[i]); err == nil {
			err = e.writeLearnings(all)
		}
	})
	return err
}

func withFact(c config.Config, file []byte, name, fact, home string) ([]byte, error) {
	repo := configured(c, name)
	if repo == nil {
		return nil, Refused(fmt.Sprintf("%s is not one of your repos here: add it first.", name))
	}
	facts, err := lines(append(slices.Clone(repo.Facts), fact), "facts")
	if err != nil {
		return nil, err
	}
	return config.WithFacts(file, repo.Name, facts, home)
}
