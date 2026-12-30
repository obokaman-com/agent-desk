package github

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"iter"
	"math"
	"time"
)

// reader reads what gh answers. It keeps the first thing that is wrong, and what it gives after it is worth nothing: it asks for nothing else
// either, but whoever writes has to look at err before.
type reader struct {
	c     *Client
	what  string // the command, for the messages
	err   error
	turns int // the pages of a search that have been read
}

type object = map[string]any

func (c *Client) reader(what string) *reader { return &reader{c: c, what: what} }

func (r *reader) wrong(format string, args ...any) {
	if r.err == nil {
		r.err = unexpected(r.what, fmt.Sprintf(format, args...))
	}
}

func unexpected(what, why string) error {
	//lint:ignore ST1005 it starts a sentence on the board, which has it from the engine before this one
	return fmt.Errorf(`Unexpected response from "gh %s": %s`, what, why)
}

// ask runs gh and gives its answer, which is JSON.
func (r *reader) ask(args ...string) any {
	if r.err != nil {
		return nil
	}
	out, err := r.c.gh(args...)
	if err != nil {
		r.err = err
		return nil
	}
	v, err := decode(out)
	if err != nil {
		r.err = unexpected(args[0]+" "+args[1], "not JSON")
	}
	return v
}

func decode(s string) (v any, err error) {
	err = json.Unmarshal([]byte(s), &v, jsontext.AllowInvalidUTF8(true)) // half an emoji is no reason to read nothing
	return v, err
}

// pages gives what is in all the pages of a list of the API, up to where it is read.
func (r *reader) pages(path, item string) iter.Seq[object] {
	return func(yield func(object) bool) {
		for _, page := range r.list(r.ask("api", "--paginate", "--slurp", path), "the output") {
			for _, v := range r.list(page, "page") {
				if !yield(r.object(v, item)) {
					return
				}
			}
		}
	}
}

// whole makes it an error that a list is as long as was asked for: it may have more.
func (r *reader) whole(what string, n, limit int, of string) {
	if r.err == nil && n >= limit {
		r.err = fmt.Errorf(`"gh %s" returned %d %s: the list may be cut short`, what, limit, of)
	}
}

func (r *reader) object(v any, field string) object {
	o, ok := v.(object)
	if !ok {
		r.wrong("%s is not an object", field)
	}
	return o
}

func (r *reader) list(v any, field string) []any {
	l, ok := v.([]any)
	if !ok {
		r.wrong("%s is not a list", field)
	}
	return l
}

func (r *reader) text(v any, field string) string {
	s, ok := v.(string)
	if !ok {
		r.wrong("%s is not text", field)
	}
	return s
}

func (r *reader) number(v any, field string) int {
	n, ok := v.(float64)
	if !ok || n != math.Trunc(n) {
		r.wrong("%s is not a number", field)
	}
	return int(n)
}

func (r *reader) truth(v any, field string) bool {
	b, ok := v.(bool)
	if !ok {
		r.wrong("%s is not true or false", field)
	}
	return b
}

func (r *reader) login(v any, field string) string {
	return r.text(r.object(v, field)["login"], field+".login")
}

// nodes is a list as GraphQL gives it.
func (r *reader) nodes(v any, field string) []any {
	return r.list(r.object(v, field)["nodes"], field+".nodes")
}

// objects are the ones of a list of GraphQL, but for the null it gives for what the owner cannot read.
func (r *reader) objects(v any, field, item string) []object {
	var out []object
	for _, v := range r.nodes(v, field) {
		if v != nil {
			out = append(out, r.object(v, item))
		}
	}
	return out
}

// What a search says of whether there is more, and next is what asks for the page after that one, if there is one.
const (
	pageInfo  = "pageInfo{hasNextPage endCursor} "
	pageLimit = 20 // of 50: GitHub gives 1,000 at most
)

func (r *reader) next(search object) (after string, more bool) {
	page := r.object(search["pageInfo"], "pageInfo")
	r.turns++
	if r.truth(page["hasNextPage"], "pageInfo.hasNextPage") {
		r.whole("search", r.turns, pageLimit, "pages of pull requests")
		after = afterCursor(r.text(page["endCursor"], "pageInfo.endCursor"))
	}
	return after, after != "" && r.err == nil
}

func afterCursor(cursor string) string { return fmt.Sprintf(",after:%q", cursor) }

// loose is a text that may not be there.
func loose(v any) string {
	s, _ := v.(string)
	return s
}

// A user who was deleted leaves no login: "" is nobody, so never the owner.
func loginOrNobody(v any) string {
	o, _ := v.(object)
	return loose(o["login"])
}

// null says that a field is there and has nothing, which is not the same as not being there.
func null(o object, field string) bool {
	v, there := o[field]
	return there && v == nil
}

// When is a date of GitHub.
func When(at string) time.Time {
	t, _ := time.Parse(time.RFC3339, at)
	return t
}

// graphql is the command of a query, with its variables.
func graphql(query string, variables ...string) []string {
	return append([]string{"api", "graphql", "-f", "query=" + query}, variables...)
}

// Queries are all those of GraphQL that change nothing, word for word: the searches, with that day and that cursor in them, and those of one pull
// request, which have variables.
func Queries(since, cursor string) (searches, ofOne []string) {
	after := afterCursor(cursor)
	return []string{requestedQuery(since, ""), requestedQuery(since, after), answeredQuery(""), answeredQuery(after)}, []string{historyQuery, conversationQuery}
}
