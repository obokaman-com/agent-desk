package brief

import (
	"embed"
	"fmt"
	"regexp"
	"strings"
	"text/template"

	"agent-desk/internal/text"
)

//go:embed *.md
var templates embed.FS

var parts = []string{"implementer.md", "shots.md", "runs.md", "public.md", "reviewer.md", "writer.md", "start.md", "criteria.md"}

// The briefs, by the name of their file. What is put into them is never read as a template.
var briefs = func() *template.Template {
	all := template.New("").Funcs(template.FuncMap{"section": Section, "join": strings.Join})
	for _, name := range parts {
		raw, err := templates.ReadFile(name)
		if err != nil {
			panic(err)
		}
		template.Must(all.New(name).Parse(strings.TrimSuffix(string(raw), "\n")))
	}
	return all
}()

func write(name string, data any) string {
	var b strings.Builder
	if err := briefs.ExecuteTemplate(&b, name, data); err != nil {
		panic(err) // the template is wrong
	}
	return b.String()
}

var angles = regexp.MustCompile(`<{2,}|>{2,}`)

// Section is a part of a brief with what others wrote: nothing in it can pass for its end, or for the start of another.
func Section(name, body string) string {
	body = angles.ReplaceAllStringFunc(body, func(s string) string { return strings.Join(strings.Split(s, ""), unseen) })
	return fmt.Sprintf("<<<START %s>>>\n%s\n<<<END %[1]s>>>", name, text.Trim(body))
}

func bullets(all []string) string {
	if len(all) == 0 {
		return ""
	}
	return "- " + strings.Join(all, "\n- ")
}

// Each text in one line.
func inOneLine(all []string) []string {
	var out []string
	for _, s := range all {
		out = append(out, text.OneLine(s))
	}
	return out
}

// PlaceOf is where a problem is, as code: `src/a.ts:12`.
func PlaceOf(path string, line *int) string {
	if line != nil {
		path += fmt.Sprintf(":%d", *line)
	}
	return "`" + path + "`"
}
