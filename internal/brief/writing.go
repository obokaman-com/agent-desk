package brief

import (
	"io/fs"
	"path"
	"slices"
	"strings"

	agentdesk "agent-desk"
	"agent-desk/internal/text"
)

// WritingSkill is the skill that comes with agent-desk, on how to write what is published. A session calls it WritingInSession.
const (
	WritingSkill     = "github-writing"
	WritingInSession = skillsPlugin + ":" + WritingSkill
)

const (
	skillPage   = "SKILL.md"
	reviewTexts = "references/review-opening-and-comments.md"
)

func writingFiles() (all []SkillFile, err error) {
	root := path.Join("skills", WritingSkill)
	err = fs.WalkDir(agentdesk.Texts, root, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := agentdesk.Texts.ReadFile(name)
		all = append(all, SkillFile{Path: strings.TrimPrefix(name, root+"/"), Data: data})
		return err
	})
	return all, err
}

// Writing gives that skill as the session of a repo has it: the one of agent-desk, and at its end the nuances of the owner, which add to it, without
// the ones on humour: no joke goes in what an implementer writes. bad: the ones that it goes without.
func Writing(home, repo string) (s Skill, bad []Unused, err error) {
	if s.Files, err = writingFiles(); err != nil {
		return s, nil, err
	}
	i := slices.IndexFunc(s.Files, func(f SkillFile) bool { return f.Path == skillPage })
	s.Name = WritingSkill
	var page string
	s.Description, page = cleaned(s.Name, string(s.Files[i].Data))
	n := readNuances(home, repo)
	if n.said != "" {
		page = strings.TrimRight(page, "\n") + n.said + "\n"
	}
	s.Files[i].Data = []byte(page)
	return s, n.bad, nil
}

// Voice is what whoever writes a review goes by.
type Voice struct {
	Guide  string
	Humour string // "": he has nothing on it
}

// WriterVoice gives the one for the reviews of a repo: what the same skill says of them and of every text, and the nuances of the owner.
func WriterVoice(home, repo string) (v Voice, bad []Unused, err error) {
	files, err := writingFiles()
	if err != nil {
		return v, nil, err
	}
	n := readNuances(home, repo)
	of := map[string]string{}
	for _, f := range files {
		of[f.Path] = string(f.Data)
	}
	return Voice{text.Trim(of[reviewTexts]) + "\n\n" + text.Trim(sectionOf(of[skillPage], "Always")) + n.said, n.humour}, n.bad, nil
}
