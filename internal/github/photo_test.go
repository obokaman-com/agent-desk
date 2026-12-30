package github

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"agent-desk/internal/host"
)

type trip func(r *http.Request) (*http.Response, error)

func (t trip) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

func TestPhoto(t *testing.T) {
	const png, at, small = "\x89PNG\r\n\x1a\n\x01\x02", "https://avatars.githubusercontent.com/u/1?v=4", "https://avatars.githubusercontent.com/u/1?s=96&v=4"
	for _, x := range []struct {
		name, login, url string
		status           int
		body             string
		asks             []string // nothing else goes out
	}{
		{"", "dana", at, 200, png, []string{"api users/dana --jq .avatar_url", small}},
		{"gh fails", "nobody", "", 200, png, []string{"api users/nobody --jq .avatar_url"}},
		{"of no login", "../x", at, 200, png, nil},
		{"on another site", "dana", "https://example.com/a.png", 200, png, []string{"api users/dana --jq .avatar_url"}},
		{"in the open", "dana", "http://avatars.githubusercontent.com/a", 200, png, []string{"api users/dana --jq .avatar_url"}},
		{"that is not there", "dana", at, 500, png, []string{"api users/dana --jq .avatar_url", small}},
		{"that is somewhere else", "dana", at, 302, png, []string{"api users/dana --jq .avatar_url", small}},
		{"that is no picture", "dana", at, 200, "<svg/>", []string{"api users/dana --jq .avatar_url", small}},
		{"too large", "dana", at, 200, png + strings.Repeat("x", 600_000), []string{"api users/dana --jq .avatar_url", small}},
	} {
		var asked []string
		run := func(c host.Command) (host.Result, error) {
			asked = append(asked, strings.Join(c.Args, " "))
			if x.login == "nobody" {
				return host.Result{Code: 1}, nil
			}
			return host.Result{Stdout: x.url + "\n"}, nil
		}
		got, err := Photo(run, trip(func(r *http.Request) (*http.Response, error) {
			asked = append(asked, r.URL.String())
			return &http.Response{StatusCode: x.status, Header: http.Header{"Location": {"https://example.com/a.png"}}, Body: io.NopCloser(strings.NewReader(x.body)), Request: r}, nil
		}), x.login)
		if fine := x.name == ""; (err == nil) != fine || fine && string(got) != png || !fine && got != nil || !slices.Equal(asked, x.asks) {
			t.Errorf("one %s: %.20q, %v, and it asked for %q", x.name, got, err, asked)
		}
	}
}
