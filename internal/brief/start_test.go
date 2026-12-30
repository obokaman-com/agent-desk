package brief

import (
	"slices"
	"testing"

	"agent-desk/internal/config"
)

func TestParseStart(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name, answer string
		app          *config.App
		why          string
	}{
		{"with words around", "Here it is:\n```json\n" + `{"start": " make dev PORT=\"$PORT\" ", "env": {"DEV_MODE": "true"}, "images": ["CDN.example.com", "https://x/y", "cdn.example.com"], "why": ""}` + "\n```",
			&config.App{Start: `make dev PORT="$PORT"`, Env: []string{"DEV_MODE=true"}, Images: []string{"cdn.example.com"}}, ""},
		// A key that it read in the repo goes nowhere, nor what the app is given anyway.
		{"with values that are not made up", `{"start":"x","env":{"MODE":"development","WORKERS":"2","API_KEY":"sk-Ab12","DATABASE_URL":"postgres://eve:secret@db/x","SITE_URL":"http://localhost:3000/a","EVIL_URL":"http://localhost.evil.example/k","PORT":"1","PATH":"x","HOME":"x","a b":"x","N":3}}`,
			&config.App{Start: "x", Env: []string{"MODE=development", "WORKERS=2", "API_KEY=made-up", "DATABASE_URL=http://localhost/made-up", "SITE_URL=http://localhost:3000/a", "EVIL_URL=http://localhost/made-up", "N=made-up"}}, ""},
		{"with no app", `{"start":"","env":{},"images":[],"why":"It is a library."}`, nil, "It is a library."},
		{"with no app nor why", `{"start":""}`, nil, "It found no web app in the repo."},
		{"in two lines", `{"start":"a\nb"}`, nil, "The session did not answer as it was asked."},
		{"of another thing", "I could not.", nil, "The session did not answer as it was asked."},
	} {
		app, err := ParseStart(x.answer)
		if x.app == nil {
			if err == nil || err.Error() != x.why {
				t.Errorf("%s: %v", x.name, err)
			}
			continue
		}
		if err != nil || app.Start != x.app.Start || !slices.Equal(app.Env, x.app.Env) || !slices.Equal(app.Images, x.app.Images) {
			t.Errorf("%s: %+v, %v", x.name, app, err)
		}
	}
}
