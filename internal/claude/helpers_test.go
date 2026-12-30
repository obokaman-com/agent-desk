package claude

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"agent-desk/internal/config"
	"agent-desk/internal/work"
)

const (
	tree     = "/h/.agent-desk/workspaces/widgets/7"
	reviewed = "/h/.agent-desk/reviews/widgets-9"
	aTemp    = sharedTemp + "/ad-501/0badcafe"
)

var (
	widgets = config.Repo{Name: "dana/widgets", Path: "/h/code/widgets", Base: "main", Domains: []string{"registry.npmjs.org"}}
	gitconf = []string{"/h/.gitconfig", "/h/dot/gitconfig"}
	space   = work.ReviewSpace{Dir: reviewed, BaseDir: reviewed + "/base", PullDir: reviewed + "/pull", InputDir: reviewed + "/input"}
)

func withApp(r config.Repo) config.Repo {
	r.App = &config.App{Start: "npm start"}
	return r
}

func written(t *testing.T, s settings) string {
	t.Helper()
	raw, err := json.Marshal(s, jsontext.WithIndent("  "))
	check(t, err)
	return string(raw)
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\ngot  %+v\nwant %+v", what, got, want)
	}
}

func firstDifference(got, want string) string {
	a, b := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return fmt.Sprintf("line %d: %s\nwant   %s", i+1, a[i], b[i])
		}
	}
	return fmt.Sprintf("%d lines, not %d", len(a), len(b))
}
