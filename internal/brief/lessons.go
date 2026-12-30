package brief

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"unicode"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Lesson is what a session says that it learned from the owner, and that would serve in other work.
type Lesson struct {
	Text  string // the rule, in one line
	Said  string // his words
	About About
}

// About is what a lesson is about.
type About string

// What a lesson can be about.
const (
	AboutWriting About = "writing" // how what is published is written
	AboutRepo    About = "repo"    // the repository
)

// MaxLesson is how long a lesson can be.
const MaxLesson = 300

const (
	maxLessons = 3
	maxSaid    = 1000
)

// What a session is told about the lessons.
const learning = "If something that the user says would also be good for other jobs, and not only for this one, add `learned` to the result, with up to 3 lessons: " +
	"`[{\"lesson\":\"…\",\"said\":\"…\",\"about\":\"writing\"}]`. `lesson` is the rule, in one sentence of up to 300 characters, in the language they write to you in; `said`, their words, copied without changing or translating them. " +
	"Most times there is none: what they ask for this job is not a lesson. They decide whether it is kept, and it is not published. " +
	"`about` is `writing` if it is about how to write what is published, and `repo` if it is something to know or to look at in the repository."

// Lessons are those of a result, whether or not the rest is valid. One that cannot be used is left out, and spoils nothing.
func Lessons(result string) (all []Lesson) {
	raw, err := config.ReadObject([]byte(result))
	if err != nil {
		return nil
	}
	for _, v := range config.Field[[]any](raw, "learned") {
		o, _ := v.(config.Object)
		l := Lesson{LessonLine(config.Field[string](o, "lesson")), text.Trim(config.Field[string](o, "said")), About(config.Field[string](o, "about"))}
		if l.Text != "" && l.Said != "" && text.Units(l.Said) <= maxSaid && (l.About == AboutWriting || l.About == AboutRepo) && len(all) < maxLessons {
			all = append(all, l)
		}
	}
	return all
}

// LessonLine is a lesson as it is kept. "": it cannot be one.
func LessonLine(s string) string {
	s = text.Trim(text.OneLine(text.Valid(s)))
	if text.Units(s) > MaxLesson || strings.ContainsFunc(s, unicode.IsControl) {
		return ""
	}
	return s
}

// ErrFull is of nuances where nothing else fits: with more, a session would go without all of them.
var ErrFull = errors.New("the nuances are full")

// AddNuance puts a lesson at the end of the nuances of a repo, or of those for all the repos, but before what is only for humour. repo: "" is all.
func AddNuance(home, repo, lesson string) error {
	path, err := nuancesPath(home, repo)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	said, humour := unixLines(raw), ""
	if h := sectionOf(said, "Humour"); h != "" {
		i := strings.Index(said, h)
		said, humour = said[:i], "\n"+said[i:]
	}
	line := "- " + lesson + "\n"
	if said = strings.TrimRight(said, "\n "); said != "" {
		last := said[strings.LastIndexByte(said, '\n')+1:]
		if said += "\n"; !strings.HasPrefix(last, "- ") {
			said += "\n"
		}
	}
	if said += line + humour; len(said) > MaxNuances {
		return ErrFull
	}
	return config.WriteWhole(path, []byte(said))
}
