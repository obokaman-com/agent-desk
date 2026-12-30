package brief

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
	"agent-desk/internal/work"
)

// StartBrief is what the session that finds out how the app of a repo starts goes by.
type StartBrief struct {
	Setup string
	Names []string // the variables that the repo names
	Tried string   // what it said before, and did not work: the command, and each variable in its line
	Said  string   // what came of it
}

// Start is its brief.
func Start(b StartBrief) string { return write("start.md", b) }

var (
	errNotAsAsked = errors.New("The session did not answer as it was asked.") //lint:ignore ST1005 the owner reads it
	aPlainValue   = regexp.MustCompile(`^(?:[A-Za-z][a-z-]{0,19}|[0-9]{1,6}|http://localhost(?::[0-9]{1,5})?(?:/[\w/.-]*)?)$`)
	// What an app is given anyway.
	given = []string{"PORT", "HOST", "HOSTNAME", "HOME", "TMPDIR", "PATH"}
)

// ParseStart reads how that session says that an app starts. No value that could be a key of somebody comes out of it: only a word like true or
// development, a number, or an address of this computer. The error says why there is no app.
func ParseStart(answer string) (*config.App, error) {
	from, to := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	if from < 0 || to < from {
		return nil, errNotAsAsked
	}
	raw, err := config.ReadObject([]byte(answer[from : to+1]))
	if err != nil {
		return nil, errNotAsAsked
	}
	app := &config.App{Start: text.Trim(config.Field[string](raw, "start"))}
	if app.Start == "" {
		if why := text.OneLine(config.Field[string](raw, "why")); why != "" {
			return nil, errors.New(text.Cut(why, 300))
		}
		return nil, errors.New("It found no web app in the repo.") //lint:ignore ST1005 the owner reads it
	}
	if strings.ContainsFunc(app.Start, unicode.IsControl) {
		return nil, errNotAsAsked
	}
	for _, m := range config.Field[config.Object](raw, "env") {
		if !config.IsVariable(m.Name) || slices.Contains(given, m.Name) {
			continue
		}
		value, _ := m.Value.(string)
		if !aPlainValue.MatchString(value) {
			value = work.MadeUp(m.Name)
		}
		app.Env = append(app.Env, m.Name+"="+value)
	}
	for _, v := range config.Field[[]any](raw, "images") {
		s, _ := v.(string)
		if s = text.Lower(s); config.IsSite(s) && !slices.Contains(app.Images, s) {
			app.Images = append(app.Images, s)
		}
	}
	return app, nil
}
