package brief

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// Skills are the ones the owner chose for the sessions of a repo.
type Skills struct {
	Skills []Skill
	Bad    []Unused // the ones the session goes without, for an alarm
	Fine   []string // the ones that go, as config.json names them
}

// Skill is one of them, whole.
type Skill struct {
	Name, Description string
	Files             []SkillFile
}

// SkillFile is a file of a skill, by its path in it.
type SkillFile struct {
	Path string
	Data []byte
	Exec bool
}

// Offer is a skill that can be chosen, by the name it would have in config.json. Why: the reason it cannot be used.
type Offer struct {
	Ref         string `json:"ref"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Why         string `json:"why"`
}

const (
	maxSkill     = 1 << 20 // bytes
	skillsPlugin = "desk"  // a session sees each one as `desk:<name>`
)

// useless is why a skill is of no use, as the owner reads it.
type useless string

func (u useless) Error() string { return string(u) }

func reason(err error) string {
	if u, ok := errors.AsType[useless](err); ok {
		return u.Error()
	}
	return fmt.Sprintf("it cannot be read (%s)", inShort(err))
}

// ReadSkills reads the ones chosen for a repo, and then those for all the ones of its owner. `home`: the folder of the owner of the computer.
func ReadSkills(chosen map[string][]string, repo, home string) Skills {
	key := text.Lower(repo)
	owner, _, _ := strings.Cut(key, "/")
	var out Skills
	for _, ref := range unique(slices.Concat(chosen[key], chosen[owner])) {
		skill, err := readSkill(ref, home)
		if err == nil && strings.EqualFold(skill.Name, WritingSkill) {
			err = useless("agent-desk has one of its own that is called " + WritingSkill)
		}
		// Two names that only differ in their case are the same folder on a Mac.
		if err == nil && slices.ContainsFunc(out.Skills, func(s Skill) bool { return strings.EqualFold(s.Name, skill.Name) }) {
			err = useless("another skill of this repo is called " + skill.Name)
		}
		if err != nil {
			out.Bad = append(out.Bad, Unused{ref, reason(err)})
			continue
		}
		out.Skills = append(out.Skills, skill)
		out.Fine = append(out.Fine, ref)
	}
	return out
}

func unique(all []string) []string {
	var out []string
	for _, s := range all {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func readSkill(ref, home string) (Skill, error) {
	dir, within := ref, ""
	if m := config.PluginSkill.FindStringSubmatch(ref); m != nil {
		var err error
		if dir, within, err = inPlugin(home, m[1], m[2]); err != nil {
			return Skill{}, err
		}
	}
	name := filepath.Base(dir)
	if !config.IsFolder(name) {
		return Skill{}, useless(`the name of its folder can only have letters, digits, ".", "_" and "-"`)
	}
	if info, err := stat(dir); err != nil {
		return Skill{}, err
	} else if info == nil || !info.IsDir() {
		return Skill{}, useless("the folder is not there")
	}
	// By its name in the folder: on the disk of a Mac, `skill.md` answers to SKILL.md.
	all, err := namesIn(dir)
	if err != nil {
		return Skill{}, err
	}
	if !slices.Contains(all, "SKILL.md") {
		return Skill{}, useless("it has no SKILL.md")
	}
	c := copier{within: within}
	if err := c.add(dir, "", nil); err != nil {
		return Skill{}, err
	}
	i := slices.IndexFunc(c.files, func(f SkillFile) bool { return f.Path == "SKILL.md" })
	if i < 0 { // it is a folder
		return Skill{}, useless("it has no SKILL.md")
	}
	description, clean := cleaned(name, unixLines(bytes.TrimPrefix(c.files[i].Data, []byte("\uFEFF"))))
	c.files[i] = SkillFile{Path: "SKILL.md", Data: []byte(clean)}
	return Skill{name, description, c.files}, nil
}

// What there is at a path, and nil if there is nothing.
func stat(path string) (fs.FileInfo, error) {
	info, err := os.Stat(path)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	return info, err
}

func namesIn(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.SortFunc(names, text.Compare)
	return names, err
}

// copier takes every file of a folder by its content, links followed.
type copier struct {
	within string // the folder that no link may leave, if any
	files  []SkillFile
	bytes  int64
}

func (c *copier) add(at, path string, above []string) error {
	real, err := filepath.EvalSymlinks(at)
	if err != nil {
		return err
	}
	if c.within != "" && real != c.within && !strings.HasPrefix(real, c.within+"/") {
		return useless("it has a link that leaves the plugin")
	}
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if slices.Contains(above, real) {
			return useless("it has a link that goes round in circles")
		}
		names, err := namesIn(real)
		if err != nil {
			return err
		}
		for _, name := range names {
			if err := c.add(filepath.Join(real, name), filepath.Join(path, name), append(above, real)); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return useless(path + " is not a normal file")
	}
	if c.bytes += info.Size(); c.bytes > maxSkill {
		return useless("it is over 1 MB")
	}
	data, err := os.ReadFile(real)
	c.files = append(c.files, SkillFile{path, data, info.Mode()&0o100 != 0})
	return err
}

var (
	header      = regexp.MustCompile(`^---[ \t]*\n(?:((?s:.*?))\n)?---[ \t]*(?:\n|$)`)
	describes   = regexp.MustCompile(`^description[ \t]*:`)
	block       = regexp.MustCompile(`^[>|][-+\d]*$`)
	escapedChar = regexp.MustCompile(`\\(["\\])`)
)

// The header is written again with only the name and the description: any other field, like `allowed-tools` or `hooks`, could give the session
// what it does not have. What is not a header for this stays in the body, where it is only text.
func cleaned(name, source string) (description, clean string) {
	fields, body := "", source
	if m := header.FindStringSubmatch(source); m != nil {
		fields, body = m[1], source[len(m[0]):]
	}
	description = descriptionIn(strings.Split(fields, "\n"))
	for line := range strings.SplitSeq(body, "\n") {
		if description != "" {
			break
		}
		if text.Trim(line) != "" {
			description = text.Trim(strings.TrimLeft(line, "#"))
			break
		}
	}
	quoted, _ := json.Marshal(description) // a text can always be written
	return description, fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s", name, quoted, strings.TrimLeft(body, "\n"))
}

// The value of `description` as one line of text. Only what skills use of YAML: plain, in quotes, or a block (`>`, `|`).
func descriptionIn(header []string) string {
	at := slices.IndexFunc(header, describes.MatchString)
	if at < 0 {
		return ""
	}
	_, first, _ := strings.Cut(header[at], ":")
	if block.MatchString(text.Trim(first)) {
		first = ""
	}
	words := strings.FieldsFunc(first, text.Space)
	for _, line := range header[at+1:] {
		if line != "" && strings.TrimLeftFunc(line, text.Space) == line {
			break
		}
		words = append(words, strings.FieldsFunc(line, text.Space)...)
	}
	s := strings.Join(words, " ")
	if len(s) < 2 || s[0] != s[len(s)-1] {
		return s
	}
	switch inside := s[1 : len(s)-1]; s[0] {
	case '"':
		return escapedChar.ReplaceAllString(inside, "$1")
	case '\'':
		return strings.ReplaceAll(inside, "''", "'")
	}
	return s
}

// AvailableSkills is what there is to choose from: the skills of the owner, the ones of the plugins there are, and the chosen ones that are
// neither.
func AvailableSkills(home string, chosen []string) []Offer {
	folders := func(dir string) []string {
		names, _ := namesIn(dir)
		var out []string
		for _, name := range names {
			if strings.HasPrefix(name, ".") {
				continue
			}
			if info, err := stat(filepath.Join(dir, name, "SKILL.md")); info != nil || err != nil { // one that cannot be looked at says why when it is read
				out = append(out, name)
			}
		}
		return out
	}
	own := filepath.Join(home, ".claude", "skills")
	var refs []string
	for _, name := range folders(own) {
		refs = append(refs, filepath.Join(own, name))
	}
	ids, _ := installed(home) // without that file there are only the others
	var plugins []string
	for _, p := range ids {
		plugin, _, _ := strings.Cut(p.Name, "@")
		plugins = append(plugins, plugin)
	}
	slices.SortFunc(plugins, text.Compare)
	for _, plugin := range unique(plugins) {
		places, err := foldersOf(home, plugin)
		if err != nil {
			continue
		}
		for _, place := range places {
			for _, name := range folders(filepath.Join(place, "skills")) {
				if ref := plugin + ":" + name; config.PluginSkill.MatchString(ref) {
					refs = append(refs, ref)
				}
			}
		}
	}
	var out []Offer
	for _, ref := range unique(append(refs, chosen...)) {
		o := Offer{Ref: ref, Name: ref}
		if !config.PluginSkill.MatchString(ref) {
			o.Name = filepath.Base(ref)
		}
		if skill, err := readSkill(ref, home); err != nil {
			o.Why = reason(err)
		} else {
			o.Description = skill.Description
		}
		out = append(out, o)
	}
	return out
}

// WriteSkills writes them in a folder that is not there yet, as a plugin with nothing but skills: no hooks and no MCP servers. A file can be
// read and run, never more: whoever writes in it is not the session.
func WriteSkills(dir string, skills []Skill) error {
	about := filepath.Join(dir, ".claude-plugin")
	if err := os.MkdirAll(about, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(about, "plugin.json"), []byte(`{"name":"`+skillsPlugin+`","description":"The skills chosen for this repository","version":"1.0.0"}`), 0o600); err != nil {
		return err
	}
	for _, s := range skills {
		for _, f := range s.Files {
			to, mode := filepath.Join(dir, "skills", s.Name, f.Path), fs.FileMode(0o400)
			if f.Exec {
				mode = 0o500
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(to, f.Data, mode); err != nil {
				return err
			}
		}
	}
	return nil
}

// The part of a brief about the skills of a repo, by the names the session sees. Its limits are in its settings: this saves it from trying.
func chosenSkills(skills []Skill) string {
	if len(skills) == 0 {
		return ""
	}
	var all []string
	for _, s := range skills {
		all = append(all, fmt.Sprintf("`%s:%s`: %s", skillsPlugin, s.Name, s.Description))
	}
	return "The user has chosen the skills in SKILLS for this repository. Before you start on something that the description of one covers, load it with the `Skill` tool and follow it. " +
		"The rules of this brief win over what a skill says: it does not change the format of the result, what is published or your limits. " +
		"If it asks you to ask in a chat, publish, connect to something or use what you do not have, skip that step and go on with the rest.\n\n" +
		Section("SKILLS", bullets(all))
}
