// Package shots takes the pictures an agent asks for of the app it is changing, with the app and the browser closed in.
package shots

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"agent-desk/internal/text"
)

// What an agent may ask to see of its app: pages, steps in them and what the server answers, all made up by it. It is read here and nothing of it
// is run: there is no step for code, and no name of a file or address of another site comes from it.

// An answer is what the server says. url: a path of the app, or the whole address of another site its pages call. Neither is ever reached: the
// browser is answered here. method and body: "" is any.
type answer struct {
	url, method, body string
	status            int
	json              jsontext.Value
	cut               bool
}

// A step is something done in a page: see, click, type, key, wait or shot. text: what is seen, clicked or typed, the key or the title.
type step struct {
	do, text, css, into string
	nth, ms             int
}

type page struct {
	path   string
	widths []int
	steps  []step
}

type request struct {
	run              string // a command, instead of pages
	before           bool
	storage, cookies map[string]string
	answers          []answer
	pages            []page
}

const (
	shotsFile  = "shots.json"
	maxRequest = 200 << 10
	maxShots   = 6
	maxSteps   = 40
	maxAnswers = 60
	maxWait    = 5000
	maxCommand = 4000
)

var keys = []string{"Enter", "Escape", "Tab", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Backspace", "Space"}

// An object, with its names in the order they were written: the first one that is not known is the one that is said.
type object struct {
	names []string
	of    map[string]jsontext.Value
}

// A reading keeps the first thing that is wrong. What comes after it gets nothing, so it is not read further.
type reading struct{ why string }

func (r *reading) no(why string, args ...any) {
	if r.why == "" {
		r.why = fmt.Sprintf(why, args...)
	}
}

var lenient = []jsontext.Options{jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)}

func objectOf(v jsontext.Value) (object, bool) {
	o := object{of: map[string]jsontext.Value{}}
	if v.Kind() != '{' {
		return o, false
	}
	d := jsontext.NewDecoder(strings.NewReader(string(v)), lenient[0], lenient[1])
	if _, err := d.ReadToken(); err != nil {
		return o, false
	}
	for d.PeekKind() == '"' {
		name, err := d.ReadToken()
		if err != nil {
			return o, false
		}
		key := name.String() // before the next read, which takes its place
		value, err := d.ReadValue()
		if err != nil {
			return o, false
		}
		if _, had := o.of[key]; !had {
			o.names = append(o.names, key)
		}
		o.of[key] = value.Clone()
	}
	return o, true
}

func (o object) has(name string) bool { _, has := o.of[name]; return has }

func stringOf(v jsontext.Value) (s string, ok bool) {
	ok = v.Kind() == '"' && json.Unmarshal(v, &s, lenient[0], lenient[1]) == nil
	return s, ok
}

func (r *reading) object(v jsontext.Value, at string) object {
	o, ok := objectOf(v)
	if !ok {
		r.no(`"%s" must be an object`, at)
	}
	return o
}

func (r *reading) text(v jsontext.Value, at string, limit int) string {
	s, ok := stringOf(v)
	if !ok || s == "" || text.Units(s) > limit {
		r.no(`"%s" must be a text of up to %d letters`, at, limit)
	}
	return s
}

func (r *reading) only(o object, at string, names ...string) {
	for _, name := range o.names {
		if !slices.Contains(names, name) {
			r.no(`"%s" has "%s", which is not one of %s`, at, text.Cut(name, 40), strings.Join(names, ", "))
			return
		}
	}
}

func (r *reading) list(v jsontext.Value, at string, limit int) []jsontext.Value {
	var all []jsontext.Value
	if v.Kind() != '[' || json.Unmarshal(v, &all, lenient[0], lenient[1]) != nil || len(all) > limit {
		r.no(`"%s" must be a list of up to %d`, at, limit)
		return nil
	}
	return all
}

func (r *reading) texts(o object, name string) map[string]string {
	all := map[string]string{}
	if !o.has(name) {
		return all
	}
	values, ok := objectOf(o.of[name])
	for key, v := range values.of {
		s, is := stringOf(v)
		all[key], ok = s, ok && is
	}
	if !ok {
		r.no(`"%s" must be an object of texts`, name)
	}
	return all
}

func (r *reading) whole(v jsontext.Value, at string, from, to int) int {
	n, err := strconv.ParseFloat(string(v), 64)
	if v.Kind() != '0' || err != nil || n != math.Trunc(n) || n < float64(from) || n > float64(to) {
		r.no(`"%s" must be a whole number from %d to %d`, at, from, to)
		return 0
	}
	return int(n)
}

var newlines = strings.NewReplacer("\t", "", "\n", "", "\r", "")

// Of the app and of nowhere else: what a browser makes of it has to be on the same site. It takes \ for /, and drops tabs and ends of line.
func (r *reading) path(v jsontext.Value, at string) string {
	p := r.text(v, at, 2000)
	read := strings.ReplaceAll(newlines.Replace(p), `\`, "/")
	if !strings.HasPrefix(p, "/") || !strings.HasPrefix(read, "/") || strings.HasPrefix(read, "//") {
		r.no(`"%s" must be a path of the app, like "/settings"`, at)
	}
	return p
}

var (
	aSite   = regexp.MustCompile(`^https?://`)
	encoded = regexp.MustCompile(`[\x00-\x20"<>'\x7f-\x{10FFFF}]+`) // in the query of an address
)

// The address as a browser writes it, which is what it is compared with.
func (r *reading) address(v jsontext.Value, at string) string {
	s, ok := stringOf(v)
	if ok && text.Units(s) <= 2000 && aSite.MatchString(s) {
		if u, err := url.Parse(strings.ReplaceAll(s, `\`, "/")); err == nil && u.Hostname() != "" {
			u.Host, u.Path = hostOf(u), cmp.Or(u.Path, "/")
			u.RawQuery = encoded.ReplaceAllStringFunc(u.RawQuery, url.PathEscape)
			return u.String()
		}
	}
	return r.path(v, at)
}

// The host of an address as it is in its origin: in lower case, and with its port if it is not the one of its scheme.
func hostOf(u *url.URL) string {
	return strings.TrimSuffix(strings.ToLower(u.Host), map[string]string{"http": ":80", "https": ":443"}[u.Scheme])
}

func (r *reading) answer(v jsontext.Value, at string) answer {
	o := r.object(v, at)
	r.only(o, at, "url", "method", "body", "status", "json", "cut")
	a := answer{url: r.address(o.of["url"], at+".url"), status: 200, json: jsontext.Value("null"), cut: string(o.of["cut"]) == "true"}
	if o.has("method") {
		a.method = strings.ToUpper(r.text(o.of["method"], at+".method", 10))
	}
	if o.has("body") {
		a.body = r.text(o.of["body"], at+".body", 500)
	}
	if o.has("status") {
		a.status = r.whole(o.of["status"], at+".status", 200, 599)
	}
	if o.has("json") {
		a.json = o.of["json"]
		_ = a.json.Compact(lenient...) // it was read as part of the request
	}
	return a
}

func (r *reading) step(v jsontext.Value, at string) step {
	o := r.object(v, at)
	switch {
	case o.has("see"):
		r.only(o, at, "see")
		return step{do: "see", text: r.text(o.of["see"], at+".see", 500)}
	case o.has("click") || o.has("css"):
		r.only(o, at, "click", "css", "nth")
		s := step{do: "click"}
		if o.has("click") {
			s.text = r.text(o.of["click"], at+".click", 500)
		}
		if o.has("css") {
			s.css = r.text(o.of["css"], at+".css", 500)
		}
		if o.has("nth") {
			s.nth = r.whole(o.of["nth"], at+".nth", 0, 500)
		}
		return s
	case o.has("type"):
		r.only(o, at, "type", "into")
		return step{do: "type", text: r.text(o.of["type"], at+".type", 500), into: r.text(o.of["into"], at+".into", 500)}
	case o.has("key"):
		r.only(o, at, "key")
		key, _ := stringOf(o.of["key"])
		if !slices.Contains(keys, key) {
			r.no(`"%s.key" must be one of %s`, at, strings.Join(keys, ", "))
		}
		return step{do: "key", text: key}
	case o.has("wait"):
		r.only(o, at, "wait")
		return step{do: "wait", ms: r.whole(o.of["wait"], at+".wait", 0, maxWait)}
	case o.has("shot"):
		r.only(o, at, "shot")
		title := strings.Trim(text.Printable(r.text(o.of["shot"], at+".shot", 120)), " ")
		if title == "" {
			r.no(`"%s.shot" is empty`, at)
		}
		return step{do: "shot", text: title}
	}
	r.no(`"%s" must be one of see, click, css, type, key, wait or shot`, at)
	return step{}
}

func (r *reading) page(v jsontext.Value, at string) page {
	o := r.object(v, at)
	r.only(o, at, "path", "widths", "steps")
	p := page{widths: []int{390}}
	if o.has("widths") {
		p.widths = nil
		for i, w := range r.list(o.of["widths"], at+".widths", 3) {
			if n := r.whole(w, fmt.Sprintf("%s.widths[%d]", at, i), 200, 2000); !slices.Contains(p.widths, n) {
				p.widths = append(p.widths, n)
			}
		}
	}
	p.path = r.path(o.of["path"], at+".path")
	for i, s := range r.list(o.of["steps"], at+".steps", maxSteps) {
		p.steps = append(p.steps, r.step(s, fmt.Sprintf("%s.steps[%d]", at, i)))
	}
	return p
}

// parseRequest reads a request. why is "" if it can be done.
func parseRequest(raw string) (q request, why string) {
	r := &reading{}
	v := jsontext.Value(raw)
	if !v.IsValid(lenient...) {
		return q, "it is not JSON"
	}
	v = jsontext.Value(strings.Trim(raw, " \t\r\n"))
	o, ok := objectOf(v)
	if !ok {
		return q, "it must be an object"
	}
	if o.has("run") {
		if q.run = strings.TrimSpace(r.text(o.of["run"], "run", maxCommand)); q.run == "" {
			r.no(`"run" must have a command`)
		}
		if slices.ContainsFunc(o.names, func(name string) bool { return name != "run" && name != "before" }) {
			r.no(`"run" goes alone, or with "before"`)
		}
		q.before = string(o.of["before"]) == "true"
		return q, r.why
	}
	r.only(o, "the request", "before", "storage", "cookies", "answers", "pages")
	pictures := 0
	for i, x := range r.list(o.of["pages"], "pages", maxShots) {
		p := r.page(x, fmt.Sprintf("pages[%d]", i))
		for _, s := range p.steps {
			if s.do == "shot" {
				pictures += len(p.widths)
			}
		}
		q.pages = append(q.pages, p)
	}
	if pictures == 0 {
		r.no(`there is no "shot" step, so there would be no picture`)
	}
	if pictures > maxShots {
		r.no("it asks for %d pictures, counting each width, and the most is %d", pictures, maxShots)
	}
	q.before = string(o.of["before"]) != "false"
	q.storage, q.cookies = r.texts(o, "storage"), r.texts(o, "cookies")
	if o.has("answers") {
		for i, a := range r.list(o.of["answers"], "answers", maxAnswers) {
			q.answers = append(q.answers, r.answer(a, fmt.Sprintf("answers[%d]", i)))
		}
	}
	return q, r.why
}

// The one that is used for a request: the first that fits, or nil. at: its path when it is of the app, and its whole address when it is not.
// sent: what the page sent.
func answerTo(answers []answer, method, at, sent string) *answer {
	for i, a := range answers {
		where := at
		if !strings.Contains(a.url, "?") {
			where, _, _ = strings.Cut(at, "?")
		}
		if where == a.url && (a.method == "" || a.method == method) && strings.Contains(sent, a.body) {
			return &answers[i]
		}
	}
	return nil
}

// What was made up, a line each, for the owner.
func (a answer) said() string {
	method, body, gives := a.method, "", "cut off"
	if method == "" {
		method = "ANY"
	}
	if a.body != "" {
		quoted, _ := json.Marshal(a.body, jsontext.AllowInvalidUTF8(true)) // a text can always be written
		body = " with " + string(quoted)
	}
	if !a.cut {
		gives = fmt.Sprintf("%d %s", a.status, a.json)
	}
	return fmt.Sprintf("%s %s%s → %s", method, a.url, body, gives)
}
