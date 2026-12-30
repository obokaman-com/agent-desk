package brief

import (
	"os"
	"path/filepath"
	"strings"

	agentdesk "agent-desk"
	"agent-desk/internal/text"
)

// Guides is what a reviewer looks for: the parts of the guide for GitHub that go into its brief. How a text is written is in the skill for it.
type Guides struct {
	Review  string
	Missing []string // each file that cannot be read and each section that is not there, `file#section`: they are the ones of agent-desk
}

// ReadGuides reads the guide in a folder. "": the one that comes with agent-desk.
func ReadGuides(dir string) Guides {
	var g Guides
	take := func(file string, titles ...string) string {
		base, err := agentdesk.Texts.ReadFile("guide/" + file)
		own := base
		if dir != "" {
			own, err = os.ReadFile(filepath.Join(dir, file))
		}
		if err != nil {
			g.Missing = append(g.Missing, file)
		}
		var parts []string
		for _, title := range titles {
			part := sectionOf(text.Valid(string(own)), title)
			if part == "" {
				part = sectionOf(string(base), title)
				if err == nil {
					g.Missing = append(g.Missing, file+"#"+title)
				}
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, "\n\n")
	}
	g.Review = take("references/review.md", "2. Look for what is wrong", "New commits after a review")
	return g
}
