package work

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/host"
)

// Detected is how a repo is prepared and checked, as far as it can be told.
type Detected struct {
	Setup   string   `json:"setup"`
	Checks  []string `json:"checks"` // the ones it starts with
	More    []string `json:"more"`   // others that he may want
	Domains []string `json:"domains"`
	From    []string `json:"from"`  // the files they come from; none when nothing is known of how the repo is worked on
	Notes   []string `json:"notes"` // what he should know before adding it
	Start   string   `json:"start"` // how its app starts, when it is known
	Env     []string `json:"env"`   // the variables of its app, with values made up: he may say himself how it starts
}

// What the branch has, read from git: all its files and the names in its root.
type tree struct {
	all  []string
	top  map[string]bool
	show func(name string) string
	run  host.Run
}

// What one language of a repo needs. test: the command that runs its tests, which are the ones that may open a port; files and opens: where they
// are and what says so.
type kind struct {
	from                  []string
	setup, test           string
	checks, more, domains []string
	files                 []string
	opens                 string
	without               func(open []string) string // the command that leaves out the tests of some folders, if it can be told to
	notes                 []string
	start                 string
}

var (
	nextServer = regexp.MustCompile(`\bnext (dev|start)\b`)
	viteServer = regexp.MustCompile(`\bvite\b`)
	digits     = regexp.MustCompile(`\d+`)
	noTest     = regexp.MustCompile(`no test specified`)
	yarn1      = regexp.MustCompile(lineStart + `# yarn lockfile v1` + lineEnd)
	usesPytest = regexp.MustCompile(`\bpytest\b`)
	hasPytest  = regexp.MustCompile(lineStart + space + `*pytest\b`)
	goModule   = regexp.MustCompile(`(?m)^module\s+"?([\w./~+-]+)`)
	goFolder   = regexp.MustCompile(`^[\w./~+-]+$`) // of others go says that they are not valid, and they would go in a command
	goVersion  = regexp.MustCompile(`go(\d+)\.(\d+)`)
	anExample  = regexp.MustCompile(`^\.env[\w.-]*\.?(example|sample|template|dist)$`)
	aVariable  = regexp.MustCompile(lineStart + space + `*(?:export +)?([A-Z][A-Z0-9_]*)=`)
	anAddress  = regexp.MustCompile(`(^|_)(URL|URI|ORIGIN|ENDPOINT)$`)
)

// The server of development of what is known, on the port it is given. The one of Next opens ports of its own to build with Turbopack, its default
// since 16, and an app has only one. It also has to look at its files by itself: an app is not told by macOS which ones change, as it would be told
// those of the whole computer, and without it Next sometimes answers before it knows its own pages.
func startOf(dev string, next any) string {
	switch {
	case nextServer.MatchString(dev):
		major := 16
		if next != nil {
			if found := digits.FindString(fmt.Sprint(next)); found != "" {
				major, _ = strconv.Atoi(found)
			}
		}
		webpack := ""
		if major >= 16 {
			webpack = " --webpack"
		}
		return `WATCHPACK_POLLING=true npx next dev` + webpack + ` -H localhost -p "$PORT"`
	case viteServer.MatchString(dev):
		return `npx vite --host localhost --port "$PORT" --strictPort`
	}
	return ""
}

// A session writes only in its temp folder: here, the cache of each one is put there. Those of Go and uv are in its environment, which the checks
// need too.
func javascript(t tree) *kind {
	if !t.top["package.json"] || t.top["bun.lock"] || t.top["bun.lockb"] {
		return nil
	}
	p, err := config.ReadObject([]byte(t.show("package.json")))
	if err != nil {
		return nil
	}
	scripts := config.Field[config.Object](p, "scripts")
	script := func(name string) string { // the engine before this one reads as text whatever is there
		if v, _ := scripts.Get(name); v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	next, there := config.Field[config.Object](p, "devDependencies").Get("next")
	if !there {
		next, _ = config.Field[config.Object](p, "dependencies").Get("next")
	}
	k := &kind{from: []string{"package.json"}, domains: []string{"registry.npmjs.org"}, opens: `\.listen\(`, start: startOf(script("dev")+" "+script("start"), next)}
	tool := "npm"
	switch {
	case t.top["pnpm-lock.yaml"]:
		tool, k.setup = "pnpm", `pnpm install --frozen-lockfile --store-dir "$TMPDIR/pnpm-store"`
	case t.top["yarn.lock"]:
		kept := "--immutable"
		if yarn1.MatchString(t.show("yarn.lock")) {
			kept = "--frozen-lockfile"
		}
		tool, k.setup, k.domains = "yarn", `YARN_CACHE_FOLDER="$TMPDIR/yarn-cache" yarn install `+kept, []string{"registry.yarnpkg.com"}
	case t.top["package-lock.json"] || t.top["npm-shrinkwrap.json"]:
		k.setup = `npm ci --cache "$TMPDIR/npm-cache"`
	default:
		k.setup = `npm install --no-package-lock --cache "$TMPDIR/npm-cache"`
	}
	// What `npm init` writes for `test` always fails.
	having := func(names ...string) (commands []string) {
		for _, name := range names {
			v, _ := scripts.Get(name)
			if s, ok := v.(string); ok && !noTest.MatchString(s) {
				command := tool + " run " + name
				if name == "test" {
					command = tool + " test"
				}
				commands = append(commands, command)
			}
		}
		return commands
	}
	k.checks, k.more = having("test", "lint"), having("typecheck", "build")
	if test := having("test"); len(test) > 0 {
		k.test = test[0]
	}
	for _, x := range []string{"js", "mjs", "cjs", "jsx", "ts", "mts", "tsx"} {
		k.files = append(k.files, "*.test."+x, "*.spec."+x)
	}
	return k
}

func golang(t tree) *kind {
	if !t.top["go.mod"] {
		return nil
	}
	k := &kind{from: []string{"go.mod"}, test: "go test ./...", checks: []string{"go vet ./...", "go test ./..."}, files: []string{"*_test.go"}, opens: `httptest\.New(TLS|Unstarted)?Server|net\.Listen|ListenAndServe`}
	if module := goModule.FindStringSubmatch(t.show("go.mod")); module != nil {
		k.without = func(open []string) string {
			var b strings.Builder
			b.WriteString("go test $(go list ./... | grep -vxF")
			for _, folder := range open {
				b.WriteString(" -e " + path.Join(module[1], folder))
			}
			return b.String() + ")"
		}
	}
	if slices.Contains(t.all, "vendor/modules.txt") { // it carries what it needs
		return k
	}
	k.setup, k.domains = "go mod download", []string{"proxy.golang.org", "sum.golang.org", "storage.googleapis.com"}
	// A session cannot ask macOS whether a certificate is good. From 1.27 on, Go can read them from a file.
	r, err := t.run(host.Command{Name: "go", Args: []string{"env", "GOVERSION"}})
	version := goVersion.FindStringSubmatch(r.Stdout)
	old := err != nil || version == nil
	if !old {
		major, _ := strconv.Atoi(version[1])
		minor, _ := strconv.Atoi(version[2])
		old = major*1000+minor < 1027
	}
	if old {
		k.notes = append(k.notes, "Go 1.27 or later has to be on this Mac: with an earlier one a session cannot download anything.")
	}
	k.notes = append(k.notes, "Go downloads the big modules from storage.googleapis.com, where anybody can have files: a session could also send something there.")
	return k
}

func python(t tree) *kind {
	k := &kind{domains: []string{"pypi.org", "files.pythonhosted.org"}, files: []string{"*test*.py"}, opens: `HTTPServer\(|\.bind\(\(|\.listen\(`}
	if t.top["uv.lock"] {
		if usesPytest.MatchString(t.show("pyproject.toml")) {
			k.test = "uv run --frozen pytest"
		}
		k.from, k.setup, k.domains = []string{"uv.lock"}, "uv sync --frozen", append(k.domains, "releases.astral.sh")
	} else {
		pytest, install := false, ""
		for _, list := range []string{"requirements.txt", "requirements-dev.txt"} {
			if !t.top[list] {
				continue
			}
			pytest = hasPytest.MatchString(t.show(list)) || pytest
			k.from, install = append(k.from, list), install+" -r "+list
		}
		if k.from == nil {
			return nil
		}
		// Outside the repo, whose .gitignore may not know of it. pip asks macOS about certificates unless told otherwise, and it has to be told
		// with a variable: an option does not reach the pip that builds a package.
		k.setup = `python3 -m venv "$TMPDIR/venv" && PIP_USE_DEPRECATED=legacy-certs "$TMPDIR/venv/bin/pip" install` + install
		if pytest {
			k.test = `"$TMPDIR/venv/bin/python" -m pytest`
		}
	}
	if k.test != "" {
		k.checks = []string{k.test}
	}
	return k
}

// The variables that the examples of the root name. What they say there is not read: it could be a key of somebody.
func variables(t tree) []string {
	var names, all []string
	for _, path := range t.all {
		if !anExample.MatchString(path) {
			continue
		}
		for _, found := range aVariable.FindAllStringSubmatch(t.show(path), -1) {
			name := found[1]
			if name == "PORT" || name == "NODE_ENV" || slices.Contains(names, name) { // the first two are for who starts it to say
				continue
			}
			names, all = append(names, name), append(all, name+"="+MadeUp(name))
		}
	}
	return all
}

// MadeUp is a value for a variable that says nothing of anybody.
func MadeUp(name string) string {
	if anAddress.MatchString(name) {
		return "http://localhost/made-up"
	}
	return "made-up"
}

var languages = []struct {
	name string
	of   func(tree) *kind // nil: the repo has none of it
}{{"JavaScript", javascript}, {"Go", golang}, {"Python", python}}

// What is recognised and not known how to prepare.
var others = []struct {
	name string
	file *regexp.Regexp
}{
	{"Bun", regexp.MustCompile(`^bun\.lockb?$`)}, {"Deno", regexp.MustCompile(`^deno\.jsonc?$`)}, {"Rust", regexp.MustCompile(`^Cargo\.toml$`)},
	{"Swift", regexp.MustCompile(`^Package\.swift$|\.xcodeproj$`)}, {"PHP", regexp.MustCompile(`^composer\.json$`)}, {"Ruby", regexp.MustCompile(`^Gemfile$`)},
	{"Java or Kotlin", regexp.MustCompile(`^(pom\.xml|build\.gradle(\.kts)?)$`)}, {".NET", regexp.MustCompile(`\.(sln|csproj)$`)},
	{"Elixir", regexp.MustCompile(`^mix\.exs$`)}, {"Dart", regexp.MustCompile(`^pubspec\.yaml$`)},
}

var (
	pythonElse = regexp.MustCompile(`^(pyproject\.toml|poetry\.lock|Pipfile|setup\.py)$`)
	ofProject  = regexp.MustCompile(`/(package\.json|go\.mod|pyproject\.toml)$`)
)

func and(all []string) string {
	last := len(all) - 1
	if last == 0 {
		return all[0]
	}
	return strings.Join(all[:last], ", ") + " and " + all[last]
}

// Detect says how a repo is prepared and checked, with what each of its languages needs. nil: there is nothing to say of it, and he fills it in.
// It reads what the trusted branch has, as the copy knows it: an agent starts from there, so a file that is only on this computer does not count.
// A branch that was never fetched there is read from what is checked out.
func Detect(run host.Run, dir, base string) (*Detected, error) {
	var failed error // the first git that did not run
	git := func(args ...string) host.Result {
		r, err := run(host.Command{Name: "git", Args: slices.Concat([]string{"-C", dir}, safe, args)})
		failed = cmp.Or(failed, err)
		return r
	}
	out := func(args ...string) string { return git(args...).Stdout } // what a git that fails says does not matter here
	ref, err := refOf(run, dir, base)
	if err != nil {
		return nil, err
	}
	t := tree{all: strings.Split(out("ls-tree", "-r", "-z", "--full-tree", "--name-only", ref), "\x00"), top: map[string]bool{}, run: run}
	t.show = func(name string) string { return out("show", ref+":"+name) }
	// The tests of another project inside the repo are not run by those of the root.
	var inner []string
	for _, path := range t.all {
		name, _, _ := strings.Cut(path, "/")
		t.top[name] = true
		if ofProject.MatchString(path) {
			inner = append(inner, ":(exclude,literal)"+path[:strings.LastIndex(path, "/")])
		}
	}

	d := Detected{Env: variables(t)}
	var setups, left, apart []string
	known := map[string]bool{}
	for _, language := range languages {
		k := language.of(t)
		if k == nil {
			continue
		}
		known[language.name] = true
		if k.setup != "" {
			setups = append(setups, k.setup)
		}
		d.Domains = append(d.Domains, k.domains...) // no two languages name one twice
		d.From = append(d.From, k.from...)
		d.Start = cmp.Or(d.Start, k.start)
		foldersWith := func(what string) (all []string) {
			for _, file := range strings.Split(out(slices.Concat([]string{"grep", "-lE", "-e", what, ref, "--"}, k.files, inner)...), "\n") {
				if _, name, is := strings.Cut(file, ":"); is {
					all = append(all, path.Dir(name))
				}
			}
			slices.Sort(all)
			return slices.Compact(all)
		}
		// A session cannot open a port, and a check that can never pass would keep the agent from finishing.
		var open []string
		if k.test != "" {
			open = foldersWith(k.opens)
		}
		test := k.test
		if len(open) > 0 {
			d.More = append(d.More, k.test)
			test = ""
			named := slices.DeleteFunc(slices.Clone(open), func(folder string) bool { return !goFolder.MatchString(folder) })
			others := func(folder string) bool { return !slices.Contains(open, folder) }
			if k.without != nil && len(named) > 0 && slices.ContainsFunc(foldersWith("^func Test"), others) {
				test = k.without(named)
				for _, folder := range named {
					apart = append(apart, "`"+folder+"`")
				}
			} else {
				left = append(left, k.test)
			}
		}
		for _, check := range k.checks {
			if check == k.test {
				check = test
			}
			if check != "" {
				d.Checks = append(d.Checks, check)
			}
		}
		d.More = append(d.More, k.more...)
		d.Notes = append(d.Notes, k.notes...)
	}
	d.Setup = strings.Join(setups, " && ")
	if len(apart) > 0 {
		d.Notes = slices.Insert(d.Notes, 0, "Some tests open a port, and a session cannot: `go test` leaves out "+and(apart)+". Only your CI would run them.")
	}
	if len(left) > 0 {
		quoted := make([]string, len(left))
		for i, command := range left {
			quoted[i] = "`" + command + "`"
		}
		verb, them := "is", "it"
		if len(left) > 1 {
			verb, them = "are", "them"
		}
		d.Notes = slices.Insert(d.Notes, 0, fmt.Sprintf("Some tests open a port, and a session cannot: %s %s left out. Only your CI would run %s.", and(quoted), verb, them))
	}
	for _, name := range []string{"GNUmakefile", "makefile", "Makefile"} {
		if !t.top[name] {
			continue
		}
		targets := t.show(name)
		var offered []string
		for _, target := range []string{"test", "lint", "check"} {
			if regexp.MustCompile(lineStart + target + space + `*:(?:$|[^:=])`).MatchString(targets) {
				offered = append(offered, "make "+target)
			}
		}
		if offered != nil {
			d.More, d.From = append(d.More, offered...), append(d.From, name)
		}
		break
	}
	has := func(file *regexp.Regexp) bool {
		for name := range t.top {
			if file.MatchString(name) {
				return true
			}
		}
		return false
	}
	var unknown []string
	for _, other := range others {
		if has(other.file) {
			unknown = append(unknown, other.name)
		}
	}
	if !known["Python"] && has(pythonElse) {
		unknown = append(unknown, "Python without uv.lock or requirements.txt")
	}
	if unknown != nil {
		d.Notes = append(d.Notes, "There is also "+and(unknown)+", and Agent Desk does not know how to check it: add it by hand.")
	}
	if failed != nil {
		return nil, failed
	}
	if len(d.From)+len(d.Notes) == 0 {
		return nil, nil
	}
	return &d, nil
}

// What the copy knows of the trusted branch. One that was never fetched there is read from what is checked out.
func refOf(run host.Run, dir, base string) (string, error) {
	ref := onGitHub(base)
	r, err := run(host.Command{Name: "git", Args: slices.Concat([]string{"-C", dir}, safe, []string{"rev-parse", "--verify", "--quiet", ref + "^{commit}"})})
	if r.Code != 0 {
		ref = "HEAD"
	}
	return ref, err
}

// Entry is what there is in a folder of a repo.
type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

const maxEntries = 1000

// Tree gives what there is in a folder of the trusted branch, as the copy knows it, the folders first. "": the root. nil: there is no such folder.
func Tree(run host.Run, dir, base, folder string) ([]Entry, error) {
	ref, err := refOf(run, dir, base)
	if err != nil {
		return nil, err
	}
	r, err := run(host.Command{Name: "git", Args: slices.Concat([]string{"-C", dir}, safe, []string{"ls-tree", "-z", "--full-tree", ref + ":" + strings.TrimSuffix(folder, "/")})})
	if err != nil || r.Code != 0 {
		return nil, err
	}
	all := []Entry{}
	for line := range strings.SplitSeq(strings.TrimSuffix(r.Stdout, "\x00"), "\x00") {
		if about, name, is := strings.Cut(line, "\t"); is {
			all = append(all, Entry{name, strings.Contains(about, " tree ")})
		}
	}
	slices.SortFunc(all, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name))
	})
	return all[:min(len(all), maxEntries)], nil
}
