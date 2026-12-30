package brief

import (
	"encoding/json/v2"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func newHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	check(t, err)
	return home
}

// A folder with a skill in it.
func skillIn(t *testing.T, header string, path ...string) string {
	t.Helper()
	dir := filepath.Join(path...)
	put(t, filepath.Join(dir, "SKILL.md"), "---\n"+header+"\n---\n\nDo it.\n")
	return dir
}

func symlink(t *testing.T, to, path string) {
	t.Helper()
	check(t, os.Symlink(to, path))
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	check(t, err)
	return string(raw)
}

func readFor(home string, refs ...string) Skills {
	return ReadSkills(map[string][]string{"dana": refs}, "dana/widgets", home)
}

func names(s Skills) []string {
	var out []string
	for _, x := range s.Skills {
		out = append(out, x.Name)
	}
	return out
}

func TestSkillsOfARepo(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	at := func(name string) string { return skillIn(t, "description: x", home, name) }
	a, b, c := at("a"), at("b"), at("c")
	chosen := map[string][]string{"dana": {a, b}, "dana/widgets": {c, a}, "eve": {at("d")}, "dana/other": {at("e")}}
	for repo, want := range map[string][]string{"Dana/Widgets": {"c", "a", "b"}, "dana/unknown": {"a", "b"}, "eve/widgets": {"d"}, "mallory/x": nil} {
		if got := ReadSkills(chosen, repo, home); !slices.Equal(names(got), want) || got.Bad != nil || len(got.Fine) != len(want) {
			t.Errorf("%s: got %q, %q and %q", repo, names(got), got.Bad, got.Fine)
		}
	}
}

func TestSkillHeader(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	head := func(description string) string {
		return "---\nname: go-rules\ndescription: " + description + "\n---\n\n"
	}
	for source, want := range map[string]struct{ description, text string }{
		"---\nname: other\nversion: 1\ndescription: >\n  Use when writing\n  Go code.\n\n  Also in review.\nallowed-tools: Bash(gh *)\n---\n\nBody\n": {
			"Use when writing Go code. Also in review.", head(`"Use when writing Go code. Also in review."`) + "Body\n"},
		"---\nallowed-tools:\n  - Bash\ndescription: |-\n  One.\n  Two.\nhooks:\n  PreToolUse: x\n---\nBody": {"One. Two.", head(`"One. Two."`) + "Body"},
		"---\ndescription : \"Says \\\"hi\\\": a\\\\b\\n\"\n---\n":                                           {`Says "hi": a\b\n`, head(`"Says \"hi\": a\\b\\n"`)},
		"---\ndescription: 'It''s fine'\n---\n":                                                              {"It's fine", head(`"It's fine"`)},
		"---\ndescription: \"\n---\nx":                                                                       {`"`, head(`"\""`) + "x"},
		"---\ndescription: \"a\" b\n---\n":                                                                   {`"a" b`, head(`"\"a\" b"`)},
		"---\ndescription: Goes on\n  in\u00A0\t another line\nx: y\n---\n":                                  {"Goes on in another line", head(`"Goes on in another line"`)},
		"---\ndescription: noon\n---\n":                                                                      {"noon", head(`"noon"`)},
		"---\ndescription: >x\n---\n":                                                                        {">x", head(`">x"`)},
		"---\ndescription: a\x01\u2028b<é🎬\n---\n":                                                           {"a\x01 b<é🎬", head(`"a\u0001 b<é🎬"`)},
		"---\ndescription: one\ndescription: two\n---\n":                                                     {"one", head(`"one"`)},
		"---\nmetadata:\n  description: Not this one\n---\n\n# Title\n\nThe first line.":                     {"Title", head(`"Title"`) + "# Title\n\nThe first line."},
		"---\ndescription:\nname: x\n---\n\n \n##Body #\n":                                                   {"Body #", head(`"Body #"`) + " \n##Body #\n"},
		// What it says in its header never gets into the copy as one, however it is written.
		"---\r\ndescription: Windows.\r\nallowed-tools: Bash\r\n---\r\nBody\r\n": {"Windows.", head(`"Windows."`) + "Body\n"},
		"\uFEFF---\ndescription: Mark.\nallowed-tools: Bash\n---\nBody\n":        {"Mark.", head(`"Mark."`) + "Body\n"},
		"---\ndescription: Never closed\nallowed-tools: Bash\n":                  {"---", head(`"---"`) + "---\ndescription: Never closed\nallowed-tools: Bash\n"},
		"---   \n{description: x, allowed-tools: Bash}\n--- \nBody\n":            {"Body", head(`"Body"`) + "Body\n"},
		"---\n---\nBody": {"Body", head(`"Body"`) + "Body"},
		"---\na\n---":    {"", head(`""`)},
		"---\na\n--- b\ndescription: c\n---\t\nBody": {"c", head(`"c"`) + "Body"},
		"No header\xff at all\n":                     {"No header\uFFFD at all", head("\"No header\uFFFD at all\"") + "No header\uFFFD at all\n"},
		"":                                           {"", head(`""`)},
	} {
		dir := filepath.Join(home, "go-rules")
		put(t, filepath.Join(dir, "SKILL.md"), source)
		got := readFor(home, dir)
		if len(got.Skills) != 1 || got.Skills[0].Name != "go-rules" || got.Skills[0].Description != want.description || string(got.Skills[0].Files[0].Data) != want.text {
			t.Errorf("%q: got %+v", source, got)
		}
	}
}

// Every file under a folder, with its permissions.
func filesUnder(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	check(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		check(t, err)
		info, err := d.Info()
		check(t, err)
		name, content := strings.TrimPrefix(path, dir), ""
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			check(t, err)
			content = " " + string(raw)
		}
		all[name] = info.Mode().String() + content
		return nil
	}))
	return all
}

func TestWriteSkills(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	real := skillIn(t, "description: Rules.", home, "dotfiles", "rules")
	put(t, filepath.Join(real, "references", "a.md"), "A")
	put(t, filepath.Join(real, "run.sh"), "echo\xff")
	check(t, os.Chmod(filepath.Join(real, "run.sh"), 0o755))
	check(t, os.Chmod(filepath.Join(real, "SKILL.md"), 0o755))
	put(t, filepath.Join(real, "ａ"), "")
	put(t, filepath.Join(real, "🎬"), "")
	check(t, os.Chmod(filepath.Join(real, "🎬"), 0o655)) // its owner cannot run it
	put(t, filepath.Join(home, "elsewhere", "b.md"), "B")
	symlink(t, filepath.Join(home, "elsewhere"), filepath.Join(real, "more"))
	symlink(t, filepath.Join(home, "dotfiles"), filepath.Join(home, "skills"))
	out := filepath.Join(home, "out", "plugin")
	s := readFor(home, filepath.Join(home, "skills", "rules"))
	check(t, WriteSkills(out, s.Skills))
	var paths []string
	for _, f := range s.Skills[0].Files {
		paths = append(paths, f.Path)
	}
	if want := []string{"SKILL.md", "more/b.md", "references/a.md", "run.sh", "🎬", "ａ"}; !slices.Equal(paths, want) {
		t.Errorf("got %q, want %q", paths, want)
	}
	want := map[string]string{
		"":                              "drwx------",
		"/.claude-plugin":               "drwx------",
		"/.claude-plugin/plugin.json":   `-rw------- {"name":"desk","description":"The skills chosen for this repository","version":"1.0.0"}`,
		"/skills":                       "drwx------",
		"/skills/rules":                 "drwx------",
		"/skills/rules/SKILL.md":        "-r-------- ---\nname: rules\ndescription: \"Rules.\"\n---\n\nDo it.\n",
		"/skills/rules/more":            "drwx------",
		"/skills/rules/more/b.md":       "-r-------- B",
		"/skills/rules/references":      "drwx------",
		"/skills/rules/references/a.md": "-r-------- A",
		"/skills/rules/run.sh":          "-r-x------ echo\xff",
		"/skills/rules/ａ":               "-r-------- ",
		"/skills/rules/🎬":               "-r-------- ",
	}
	if got := filesUnder(t, out); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if err := WriteSkills(filepath.Join(real, "run.sh"), nil); err == nil {
		t.Error("it says nothing when it cannot be written")
	}
}

func TestSkillsOfNoUse(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	at := func(path ...string) string { return skillIn(t, "description: x", append([]string{home}, path...)...) }
	good, big, round, odd, twin, shut, pipe, broken := at("good"), at("big"), at("round"), at("odd name"), at("x", "Good"), at("shut"), at("pipe"), at("broken")
	put(t, filepath.Join(big, "x"), strings.Repeat("x", maxSkill))
	symlink(t, round, filepath.Join(round, "again"))
	check(t, os.Mkdir(filepath.Join(home, "none"), 0o755))
	symlink(t, ".", filepath.Join(home, "none", "again")) // it is not looked into
	put(t, filepath.Join(home, "file"), "")
	put(t, filepath.Join(home, "small", "skill.md"), "x") // which on the disk of a Mac answers to the other name
	put(t, filepath.Join(home, "folder", "SKILL.md", "x"), "x")
	check(t, os.Chmod(filepath.Join(shut, "SKILL.md"), 0))
	check(t, os.Mkdir(filepath.Join(pipe, "in"), 0o755))
	check(t, syscall.Mkfifo(filepath.Join(pipe, "in", "p"), 0o600))
	symlink(t, "nowhere", filepath.Join(broken, "x"))
	bad := []Unused{
		{filepath.Join(home, "gone"), "the folder is not there"},
		{filepath.Join(home, "file"), "the folder is not there"},
		{filepath.Join(home, "file", "x"), "the folder is not there"},
		{filepath.Join(home, "none"), "it has no SKILL.md"},
		{filepath.Join(home, "small"), "it has no SKILL.md"},
		{filepath.Join(home, "folder"), "it has no SKILL.md"},
		{big, "it is over 1 MB"},
		{round, "it has a link that goes round in circles"},
		{odd, `the name of its folder can only have letters, digits, ".", "_" and "-"`},
		{home + "/x/..", `the name of its folder can only have letters, digits, ".", "_" and "-"`},
		{twin, "another skill of this repo is called Good"},
		{shut, "it cannot be read (permission denied)"},
		{pipe, "in/p is not a normal file"},
		{broken, "it cannot be read (no such file or directory)"},
		{"none:such", "the plugin none is not installed"},
	}
	refs := []string{good}
	for _, b := range bad {
		refs = append(refs, b.Ref)
	}
	got := readFor(home, refs...)
	if !slices.Equal(names(got), []string{"good"}) || !slices.Equal(got.Fine, []string{good}) {
		t.Errorf("got %q, with %q fine", names(got), got.Fine)
	}
	for i, b := range got.Bad {
		if b != bad[i] {
			t.Errorf("got %q, want %q", b, bad[i])
		}
	}
	if len(got.Bad) != len(bad) {
		t.Errorf("got %d of no use, want %d", len(got.Bad), len(bad))
	}
}

func TestSkillSize(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	dir := skillIn(t, "description: x", home, "s")
	info, err := os.Stat(filepath.Join(dir, "SKILL.md"))
	check(t, err)
	for extra, want := range []int{1, 0} {
		put(t, filepath.Join(dir, "x"), strings.Repeat("x", maxSkill-int(info.Size())+extra))
		if got := readFor(home, dir); len(got.Skills) != want {
			t.Errorf("with %d bytes more than 1 MB: got %q", extra, got.Bad)
		}
	}
}

type plugin struct {
	Scope string `json:"scope,omitempty"`
	Path  string `json:"installPath,omitempty"`
}

func install(t *testing.T, home string, plugins map[string][]plugin) {
	t.Helper()
	put(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), marshal(t, map[string]any{"version": 2, "plugins": plugins}))
}

func described(t *testing.T, home, ref string) string {
	t.Helper()
	s := readFor(home, ref)
	if len(s.Skills) != 1 {
		t.Fatalf("%s: got %q", ref, s.Bad)
	}
	return s.Skills[0].Description
}

func whyNot(t *testing.T, home, ref string) string {
	t.Helper()
	s := readFor(home, ref)
	if len(s.Bad) != 1 {
		t.Fatalf("%s can be used", ref)
	}
	return s.Bad[0].Why
}

func TestPluginSkills(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	version := func(v string) string {
		at := filepath.Join(home, "cache", "tools", v)
		skillIn(t, "description: Of "+v+".", at, "skills", "rules")
		put(t, filepath.Join(at, "hooks", "hooks.json"), "{}")
		install(t, home, map[string][]plugin{"other@m": {{Path: "/x"}}, "tools2@m": {{Path: "/x"}}, "tools@m": {{Scope: "user", Path: at}}})
		return at
	}
	version("1.0.0")
	if got := described(t, home, "tools:rules"); got != "Of 1.0.0." {
		t.Errorf("got %q", got)
	}
	at := version("2.0.0")
	s := readFor(home, "tools:rules")
	if got := s.Skills[0]; got.Name != "rules" || got.Description != "Of 2.0.0." || len(got.Files) != 1 {
		t.Errorf("got %+v", got)
	}
	if got := whyNot(t, home, "tools:none"); got != "the plugin tools has no skill called none" {
		t.Errorf("got %s", got)
	}
	rules := filepath.Join(at, "skills", "rules")
	put(t, filepath.Join(at, "shared", "ok.md"), "ok")
	symlink(t, filepath.Join(at, "shared", "ok.md"), filepath.Join(rules, "ok.md"))
	described(t, home, "tools:rules")
	// Its links stay inside the plugin: a folder that starts like it is another one.
	put(t, at+"-secret/id", "secret")
	symlink(t, at+"-secret/id", filepath.Join(rules, "notes.md"))
	if got := whyNot(t, home, "tools:rules"); got != "it has a link that leaves the plugin" {
		t.Errorf("got %s", got)
	}
}

func TestPluginInTwoPlaces(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	a, b := filepath.Join(home, "a"), filepath.Join(home, "b")
	skillIn(t, "description: A.", a, "skills", "rules")
	skillIn(t, "description: B.", b, "skills", "rules")
	skillIn(t, "description: Only A.", a, "skills", "more")
	// The one of the user goes first, and one with no folder is none.
	install(t, home, map[string][]plugin{"tools@m": {{Scope: "project", Path: a}, {Scope: "user"}, {Scope: "user", Path: b}}})
	if got := described(t, home, "tools:rules"); got != "B." {
		t.Errorf("got %q", got)
	}
	if got := described(t, home, "tools:more"); got != "Only A." {
		t.Errorf("got %q", got)
	}
	install(t, home, map[string][]plugin{"tools@m": {{Scope: "user"}}})
	if got := whyNot(t, home, "tools:rules"); got != "the plugin tools is not installed" {
		t.Errorf("got %s", got)
	}
	put(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), "{")
	if got := whyNot(t, home, "tools:rules"); !strings.HasPrefix(got, "it cannot be read (") {
		t.Errorf("got %s", got)
	}
}

func TestLocalMarketplace(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	copied, market := filepath.Join(home, "cache"), filepath.Join(home, "market")
	skillIn(t, "description: Old.", copied, "skills", "rules")
	skillIn(t, "description: Old.", copied, "skills", "gone")
	skillIn(t, "description: New.", market, "plugins", "tools", "skills", "rules")
	sources := filepath.Join(market, ".claude-plugin", "marketplace.json")
	put(t, sources, `{"name":"mine","plugins":[{"name":"tools","source":"./plugins/tools"},{"name":"far","source":{"source":"github","repo":"o/r"}}]}`)
	put(t, filepath.Join(home, ".claude", "plugins", "known_marketplaces.json"),
		marshal(t, map[string]any{"mine": map[string]any{"source": map[string]any{"source": "directory", "path": market}, "installLocation": market}, "web": map[string]any{"source": map[string]any{"source": "github"}, "installLocation": market}}))
	kept := []plugin{{Scope: "user", Path: copied}}
	install(t, home, map[string][]plugin{"tools@mine": kept, "far@mine": kept, "none@mine": kept})
	for ref, want := range map[string]string{"tools:rules": "New.", "far:rules": "Old.", "none:rules": "Old."} {
		if got := described(t, home, ref); got != want {
			t.Errorf("%s: got %q, want %q", ref, got, want)
		}
	}
	if got := whyNot(t, home, "tools:gone"); got != "the plugin tools has no skill called gone" {
		t.Errorf("got %s", got)
	}
	// The ones installed for the owner go first, and nothing says it of that folder.
	install(t, home, map[string][]plugin{"tools@mine": kept, "tools@web": kept})
	if got := described(t, home, "tools:rules"); got != "Old." {
		t.Errorf("got %q", got)
	}
	// One that is not a folder of this computer has only the copy.
	install(t, home, map[string][]plugin{"tools@web": kept})
	if got := described(t, home, "tools:rules"); got != "Old." {
		t.Errorf("got %q", got)
	}
	install(t, home, map[string][]plugin{"tools@mine": kept})
	check(t, os.Remove(sources))
	if got := described(t, home, "tools:rules"); got != "Old." {
		t.Errorf("without its list: got %q", got)
	}
	put(t, sources, "{")
	if got := whyNot(t, home, "tools:rules"); !strings.HasPrefix(got, "it cannot be read (") {
		t.Errorf("got %s", got)
	}
}

func TestAvailableSkills(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	own := filepath.Join(home, ".claude", "skills")
	skillIn(t, "description: Mine.", own, "mine")
	skillIn(t, "description: Hidden.", own, ".hidden")
	check(t, os.Mkdir(filepath.Join(own, "empty"), 0o755))
	put(t, filepath.Join(own, "a-file"), "")
	put(t, filepath.Join(own, "big", "SKILL.md"), "x")
	put(t, filepath.Join(own, "big", "data"), strings.Repeat("x", maxSkill))
	tools, other := filepath.Join(home, "cache", "tools"), filepath.Join(home, "cache", "a-other")
	skillIn(t, "description: Rules.", tools, "skills", "rules")
	skillIn(t, "description: Odd.", tools, "skills", "odd name")
	skillIn(t, "description: Other.", other, "skills", "x")
	install(t, home, map[string][]plugin{"tools@m": {{Scope: "user", Path: tools}}, "tools@n": {{Path: tools}}, "a-other@m": {{Path: other}}, "z@m": {{Path: "/nowhere"}}})
	far, gone := skillIn(t, "description: Far.", home, "else", "far"), filepath.Join(home, "gone")
	want := []Offer{
		{filepath.Join(own, "big"), "big", "", "it is over 1 MB"},
		{filepath.Join(own, "mine"), "mine", "Mine.", ""},
		{"a-other:x", "a-other:x", "Other.", ""},
		{"tools:rules", "tools:rules", "Rules.", ""},
		{far, "far", "Far.", ""},
		{gone, "gone", "", "the folder is not there"},
	}
	if got := AvailableSkills(home, []string{far, gone, "tools:rules", far}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := AvailableSkills(filepath.Join(home, "nobody"), nil); len(got) != 0 {
		t.Errorf("got %q", got)
	}
	// Without the list of the plugins there are only the others.
	put(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), "{")
	if got := AvailableSkills(home, []string{far}); !reflect.DeepEqual(got, []Offer{want[0], want[1], want[4]}) {
		t.Errorf("got %q", got)
	}
	// Neither does a plugin that is not known where it is hide the others.
	market := filepath.Join(home, "market")
	put(t, filepath.Join(market, ".claude-plugin", "marketplace.json"), "{")
	put(t, filepath.Join(home, ".claude", "plugins", "known_marketplaces.json"), marshal(t, map[string]any{"bad": map[string]any{"source": map[string]any{"source": "directory", "path": market}, "installLocation": market}}))
	install(t, home, map[string][]plugin{"a-other@bad": {{Path: other}}, "tools@m": {{Path: tools}}})
	if got := AvailableSkills(home, nil); !reflect.DeepEqual(got, []Offer{want[0], want[1], want[3]}) {
		t.Errorf("got %q", got)
	}
	// One that cannot be looked at says so, and the rest are there: also in a plugin.
	const why = "it cannot be read (permission denied)"
	install(t, home, map[string][]plugin{"tools@m": {{Scope: "user", Path: tools}}})
	for _, dir := range []string{own, filepath.Join(tools, "skills")} {
		check(t, os.Mkdir(filepath.Join(dir, "shut"), 0))
	}
	if got := AvailableSkills(home, nil); !reflect.DeepEqual(got, []Offer{want[0], want[1], {filepath.Join(own, "shut"), "shut", "", why}, want[3], {"tools:shut", "tools:shut", "", why}}) {
		t.Errorf("got %q", got)
	}
}
