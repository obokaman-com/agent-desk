package work

import (
	"encoding/json/v2"
	"os"
	"strings"
	"testing"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
)

// A repository with those files in one commit.
func committed(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		put(t, dir+"/"+name, content)
	}
	_, err := script(dir, "git init -q --template= -b main; git add .; git commit -qm 'feat: start' --allow-empty")
	check(t, err)
	return dir
}

// The Go of whoever runs the tests does not count. "": there is none.
func withGo(version string) host.Run {
	return func(c host.Command) (host.Result, error) {
		if c.Name != "go" {
			return host.Exec(c)
		}
		if version == "" {
			return host.Result{}, os.ErrNotExist
		}
		return host.Result{Stdout: version + "\n"}, nil
	}
}

func detected(t *testing.T, version string, files map[string]string) Detected {
	t.Helper()
	got, err := Detect(withGo(version), committed(t, files), "main")
	check(t, err)
	if got == nil {
		t.Fatalf("nothing of %v", files)
	}
	return *got
}

// As JSON reads them, where an empty list and none are the same.
func same(t *testing.T, what string, got, want any) {
	t.Helper()
	plain := func(v any) string {
		raw, err := json.Marshal(v)
		check(t, err)
		return string(raw)
	}
	equal(t, what, plain(got), plain(want))
}

var (
	goSites = []string{"proxy.golang.org", "sum.golang.org", "storage.googleapis.com"}
	pySites = []string{"pypi.org", "files.pythonhosted.org"}
)

func TestDetectLanguages(t *testing.T) {
	t.Parallel()
	has := func(what string, notes []string, words string) {
		t.Helper()
		if !strings.Contains(strings.Join(notes, ","), words) {
			t.Errorf("%s: no %q in %q", what, words, notes)
		}
	}
	got := detected(t, "go1.27.4", map[string]string{"go.mod": "module x", "a_test.go": "package x"})
	same(t, "go", []any{got.Setup, got.Checks, got.More, got.Domains, got.From, len(got.Notes)}, []any{"go mod download", []string{"go vet ./...", "go test ./..."}, []string{}, goSites, []string{"go.mod"}, 1})
	has("go", got.Notes, "storage.googleapis.com")
	got = detected(t, "go1.26.3", map[string]string{"go.mod": "module x", "vendor/modules.txt": ""})
	same(t, "vendored", []any{got.Setup, got.Domains, got.Notes}, []any{"", []string{}, []string{}})
	for _, old := range []string{"go1.26.3", "devel", ""} {
		has(old, detected(t, old, map[string]string{"go.mod": "module x"}).Notes, "Go 1.27 or later")
	}
	equal(t, "new enough", len(detected(t, "go2.0", map[string]string{"go.mod": "module x"}).Notes), 1)

	same(t, "uv", detected(t, "", map[string]string{"pyproject.toml": "[dependency-groups]\ndev = [\"pytest\"]", "uv.lock": ""}),
		Detected{Setup: "uv sync --frozen", Checks: []string{"uv run --frozen pytest"}, Domains: append(pySites[:2:2], "releases.astral.sh"), From: []string{"uv.lock"}})
	same(t, "no pytest", detected(t, "", map[string]string{"pyproject.toml": "[project]", "uv.lock": ""}).Checks, []string{})
	same(t, "requirements", detected(t, "", map[string]string{"requirements.txt": "flask", "requirements-dev.txt": "-r requirements.txt\r\n  pytest>=8"}),
		Detected{Setup: `python3 -m venv "$TMPDIR/venv" && PIP_USE_DEPRECATED=legacy-certs "$TMPDIR/venv/bin/pip" install -r requirements.txt -r requirements-dev.txt`, Checks: []string{`"$TMPDIR/venv/bin/python" -m pytest`}, Domains: pySites, From: []string{"requirements.txt", "requirements-dev.txt"}})
	same(t, "not pytest", detected(t, "", map[string]string{"requirements.txt": "pytester\nx-pytest"}).Checks, []string{})

	got = detected(t, "go1.27.4", map[string]string{"go.mod": "module x", "package.json": `{"scripts":{"test":"t"}}`, "Makefile": "VAR := 1\ntest-js:\n\ttrue\ntest: build\n\ttrue\nlint :\n\ttrue\ncheck := no\ncheck::\n", "Cargo.toml": ""})
	same(t, "both", []any{got.Setup, got.Checks, got.More, got.Domains, got.From}, []any{`npm install --no-package-lock --cache "$TMPDIR/npm-cache" && go mod download`, []string{"npm test", "go vet ./...", "go test ./..."}, []string{"make test", "make lint"}, append([]string{"registry.npmjs.org"}, goSites...), []string{"package.json", "go.mod", "Makefile"}})
	has("both", got.Notes, "There is also Rust, and Agent Desk does not know how to check it: add it by hand.")
	got = detected(t, "", map[string]string{"Package.swift": "", "Gemfile": "", "app/x": "", "poetry.lock": ""})
	same(t, "what is not known", []any{got.Setup, got.Checks, got.From, got.Notes}, []any{"", []string{}, []string{}, []string{"There is also Swift, Ruby and Python without uv.lock or requirements.txt, and Agent Desk does not know how to check it: add it by hand."}})
	same(t, "only the first makefile", detected(t, "", map[string]string{"GNUmakefile": "lint:\n", "Makefile": "test:\n"}).More, []string{"make lint"})
	same(t, "a makefile that offers nothing", detected(t, "", map[string]string{"uv.lock": "", "pyproject.toml": "", "makefile": "build:\n"}).From, []string{"uv.lock"})
}

func TestDetectPorts(t *testing.T) {
	t.Parallel()
	got := detected(t, "go1.27.4", map[string]string{"go.mod": "module x", "in/a_test.go": "s := httptest.NewServer(h)"})
	same(t, "go", []any{got.Checks, got.More}, []any{[]string{"go vet ./..."}, []string{"go test ./..."}})
	equal(t, "note", got.Notes[0], "Some tests open a port, and a session cannot: `go test ./...` is left out. Only your CI would run it.")
	// Go runs its tests by package: only those that open one are left out.
	got = detected(t, "go1.27.4", map[string]string{"go.mod": "// It is x.\nmodule example.com/x\n\ngo 1.27\n", "root_test.go": "net.Listen()\nfunc TestA(", "in/a_test.go": "s := httptest.NewServer(h)",
		"in/b_test.go": "func TestB(", "well/c_test.go": "func TestC(", "$(x)/d_test.go": "net.Listen()"})
	same(t, "go by packages", []any{got.Checks, got.More}, []any{[]string{"go vet ./...", "go test $(go list ./... | grep -vxF -e example.com/x -e example.com/x/in)"}, []string{"go test ./..."}})
	equal(t, "note", got.Notes[0], "Some tests open a port, and a session cannot: `go test` leaves out `.` and `in`. Only your CI would run them.")
	got = detected(t, "go1.27.4", map[string]string{"go.mod": "module x", "in/a_test.go": "net.Listen()\nfunc TestA(", "tools/go.mod": "module y", "tools/b_test.go": "func TestB("})
	same(t, "no other package has tests", got.Checks, []string{"go vet ./..."})
	got = detected(t, "", map[string]string{"package.json": `{"scripts":{"test":"t","lint":"l","build":"b"}}`, "test/a.test.ts": "server.listen(0)"})
	same(t, "js", []any{got.Checks, got.More}, []any{[]string{"npm run lint"}, []string{"npm test", "npm run build"}})
	got = detected(t, "", map[string]string{"pyproject.toml": "pytest", "uv.lock": "", "tests/test_a.py": `HTTPServer(("127.0.0.1", 0), H)`, "package.json": `{"scripts":{"test":"t"}}`, "a.spec.js": "x.listen(1)"})
	same(t, "both", []any{got.Checks, got.More}, []any{[]string{}, []string{"npm test", "uv run --frozen pytest"}})
	equal(t, "note", got.Notes[0], "Some tests open a port, and a session cannot: `npm test` and `uv run --frozen pytest` are left out. Only your CI would run them.")
	// Not in its tests, or in those of another project inside.
	got = detected(t, "", map[string]string{"package.json": `{"scripts":{"test":"t"}}`, "src/a.ts": "server.listen(0)", "tools/x/package.json": "{}", "tools/x/a.test.js": "server.listen(0)"})
	same(t, "not its own", got.Checks, []string{"npm test"})
}

func TestDetectPackageManagers(t *testing.T) {
	t.Parallel()
	all := `{"scripts":{"build":"b","typecheck":"t","lint":"l","test":"node --test","dev":"d"}}`
	npm := []string{"registry.npmjs.org"}
	same(t, "npm ci", detected(t, "", map[string]string{"package.json": all, "package-lock.json": "{}"}),
		Detected{Setup: `npm ci --cache "$TMPDIR/npm-cache"`, Checks: []string{"npm test", "npm run lint"}, More: []string{"npm run typecheck", "npm run build"}, Domains: npm, From: []string{"package.json"}})
	equal(t, "shrinkwrap", detected(t, "", map[string]string{"package.json": "{}", "npm-shrinkwrap.json": "{}"}).Setup, `npm ci --cache "$TMPDIR/npm-cache"`)
	same(t, "pnpm", detected(t, "", map[string]string{"package.json": `{"scripts":{"test":"x"}}`, "pnpm-lock.yaml": "", "yarn.lock": ""}),
		Detected{Setup: `pnpm install --frozen-lockfile --store-dir "$TMPDIR/pnpm-store"`, Checks: []string{"pnpm test"}, Domains: npm, From: []string{"package.json"}})
	equal(t, "yarn 1", detected(t, "", map[string]string{"package.json": "{}", "yarn.lock": "# THIS IS AN AUTOGENERATED FILE.\r\n# yarn lockfile v1\r\n"}).Setup, `YARN_CACHE_FOLDER="$TMPDIR/yarn-cache" yarn install --frozen-lockfile`)
	same(t, "yarn", detected(t, "", map[string]string{"package.json": `{"scripts":{"lint":"l"}}`, "yarn.lock": "# not a yarn lockfile v1\n__metadata:\n  version: 8\n"}),
		Detected{Setup: `YARN_CACHE_FOLDER="$TMPDIR/yarn-cache" yarn install --immutable`, Checks: []string{"yarn run lint"}, Domains: []string{"registry.yarnpkg.com"}, From: []string{"package.json"}})
	got := detected(t, "", map[string]string{"package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1","lint":7}}`})
	same(t, "bare", []any{got.Setup, got.Checks}, []any{`npm install --no-package-lock --cache "$TMPDIR/npm-cache"`, []string{}})
	for _, odd := range []string{"null", "[]", `{"scripts":null}`} {
		same(t, odd, detected(t, "", map[string]string{"package.json": odd}).From, []string{"package.json"})
	}
	for _, lock := range []string{"bun.lock", "bun.lockb"} {
		got := detected(t, "", map[string]string{"package.json": all, lock: ""})
		same(t, lock, []any{got.Checks, got.From}, []any{[]string{}, []string{}})
		equal(t, lock, strings.Contains(got.Notes[0], "Bun"), true)
	}

	nothing := func(what, dir, base string) {
		t.Helper()
		got, err := Detect(host.Exec, dir, base)
		check(t, err)
		equal(t, what, got, (*Detected)(nil))
	}
	nothing("no files", committed(t, nil), "main")
	nothing("broken", committed(t, map[string]string{"package.json": "broken"}), "main")
	// What is only on this Mac does not reach an agent, which starts from the branch: the one of GitHub, if it is known.
	dir := committed(t, map[string]string{"package.json": `{"scripts":{"test":"x"}}`})
	put(t, dir+"/package-lock.json", "{}")
	put(t, dir+"/package.json", "{}")
	got = detectedIn(t, dir, "main")
	same(t, "committed", []any{got.Setup, got.Checks}, []any{`npm install --no-package-lock --cache "$TMPDIR/npm-cache"`, []string{"npm test"}})
	_, err := script(dir, "git update-ref refs/remotes/origin/trunk HEAD; git rm -qf package.json; touch go.sum; git add go.sum; git commit -qm gone")
	check(t, err)
	same(t, "of GitHub", detectedIn(t, dir, "trunk").From, []string{"package.json"})
	nothing("of what is checked out", dir, "main")
	_, err = Detect(func(host.Command) (host.Result, error) { return host.Result{}, os.ErrPermission }, dir, "main")
	equal(t, "git that does not run", err, os.ErrPermission)
}

func detectedIn(t *testing.T, dir, base string) Detected {
	t.Helper()
	got, err := Detect(host.Exec, dir, base)
	check(t, err)
	return *got
}

func TestDetectStart(t *testing.T) {
	t.Parallel()
	for pkg, want := range map[string]string{
		`{"scripts":{"dev":"next dev"},"dependencies":{"next":"^16.1.0"}}`:                          `WATCHPACK_POLLING=true npx next dev --webpack -H localhost -p "$PORT"`,
		`{"scripts":{"start":"next start"}}`:                                                        `WATCHPACK_POLLING=true npx next dev --webpack -H localhost -p "$PORT"`,
		`{"scripts":{"dev":"next dev"},"dependencies":{"next":"latest"}}`:                           `WATCHPACK_POLLING=true npx next dev --webpack -H localhost -p "$PORT"`,
		`{"scripts":{"dev":"next dev --turbopack"},"dependencies":{"next":"15.2.0"}}`:               `WATCHPACK_POLLING=true npx next dev -H localhost -p "$PORT"`,
		`{"scripts":{"dev":"next dev"},"dependencies":{"next":"16"},"devDependencies":{"next":15}}`: `WATCHPACK_POLLING=true npx next dev -H localhost -p "$PORT"`,
		`{"scripts":{"dev":"vite"},"devDependencies":{"vite":"7"}}`:                                 `npx vite --host localhost --port "$PORT" --strictPort`,
		`{"scripts":{"dev":"node server.js"}}`:                                                      "",
		`{"scripts":{"dev":"invite next development"}}`:                                             "",
	} {
		equal(t, pkg, detected(t, "", map[string]string{"package.json": pkg}).Start, want)
	}
	both := detected(t, "", map[string]string{"package.json": `{"scripts":{"dev":"vite"}}`, "go.mod": "module x", "uv.lock": "", "pyproject.toml": ""})
	equal(t, "with other languages", both.Start, `npx vite --host localhost --port "$PORT" --strictPort`)
}

// The names are those of the example that the branch has, with values made up: what the example says could be a real key.
func TestDetectVariables(t *testing.T) {
	t.Parallel()
	next := `{"scripts":{"dev":"next dev"}}`
	got := detected(t, "", map[string]string{"package.json": next, ".env.local.example": `# Copy it
SUPABASE_URL=https://real.example.com
export API_KEY="sk-live-1" # his
  EMPTY=
# OPTIONAL_KEY=x
API_KEY=again
APP_ORIGIN='x'
PORT=3000
NODE_ENV=production
lower=1
not a line
`, "app/.env.example": "INNER=1"})
	same(t, "variables", got.Env, []string{"SUPABASE_URL=http://localhost/made-up", "API_KEY=made-up", "EMPTY=made-up", "APP_ORIGIN=http://localhost/made-up"})
	for _, name := range []string{".env.example", ".env.template", ".env.sample", ".env.dist"} {
		same(t, name, detected(t, "", map[string]string{"package.json": next, name: "A=1"}).Env, []string{"A=made-up"})
	}
	same(t, "a real one is not read", detected(t, "", map[string]string{"package.json": next, ".env": "A=1", ".env.local": "B=1", ".env.production": "C=1"}).Env, []string{})
}

// What the branch has, and nothing above the repo nor of what is only in the folder.
func TestTree(t *testing.T) {
	t.Parallel()
	dir := committed(t, map[string]string{"package.json": "{}", "b.md": "", "supabase/config.toml": ""})
	put(t, dir+"/new.txt", "")
	for in, want := range map[string][]Entry{
		"": {{"supabase", true}, {"b.md", false}, {"package.json", false}}, "supabase/": {{"config.toml", false}}, "supabase": {{"config.toml", false}},
	} {
		got, err := Tree(host.Exec, dir, "main", in)
		check(t, err)
		same(t, in, got, want)
	}
	if got, err := Tree(host.Exec, dir, "main", "nothing"); got != nil || err != nil {
		t.Errorf("of a folder that is not there: %v, %v", got, err)
	}
}

func TestTakeBranch(t *testing.T) {
	t.Parallel()
	dir := committed(t, map[string]string{"src/a.ts": "a", "README.md": "hi"})
	put(t, dir+"/.env", "KEY=his")
	put(t, dir+"/README.md", "being changed")
	to := t.TempDir() + "/read"
	w := &Workspaces{run: host.Exec}
	check(t, w.TakeBranch(config.Repo{Path: dir, Base: "main"}, to))
	equal(t, "what there is", namesIn(t, to), []string{"README.md", "src"})
	equal(t, "as it is in the branch", contents(t, to+"/README.md")+contents(t, to+"/src/a.ts"), "hia")
}
