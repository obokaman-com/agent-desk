package brief

import (
	"slices"
	"strings"

	"agent-desk/internal/config"
	"agent-desk/internal/text"
)

// CriteriaBrief is what the session that proposes the criteria of an issue goes by.
type CriteriaBrief struct{ Title, Text string }

// Criteria is its brief.
func Criteria(b CriteriaBrief) string { return write("criteria.md", b) }

const (
	maxCriteria  = 8
	maxCriterion = 400
)

// Proposal is what it answers: the criteria, and what the issue leaves for a person to decide.
type Proposal struct {
	Criteria []string `json:"criteria"`
	Missing  string   `json:"missing"`
}

// ParseProposal reads it.
func ParseProposal(answer string) (Proposal, error) {
	p := Proposal{Criteria: []string{}}
	from, to := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	if from < 0 || to < from {
		return p, errNotAsAsked
	}
	raw, err := config.ReadObject([]byte(answer[from : to+1]))
	if err != nil {
		return p, errNotAsAsked
	}
	for _, v := range config.Field[[]any](raw, "criteria") {
		s, _ := v.(string)
		if s = text.Cut(BareCriterion(s), maxCriterion); s != "" && !slices.Contains(p.Criteria, s) && len(p.Criteria) < maxCriteria {
			p.Criteria = append(p.Criteria, s)
		}
	}
	p.Missing = text.Cut(text.Trim(text.OneLine(config.Field[string](raw, "missing"))), maxCriterion)
	if len(p.Criteria) == 0 && p.Missing == "" {
		return p, errNotAsAsked
	}
	return p, nil
}

// BareCriterion is one in its line, without the box or the dash that it may come with.
func BareCriterion(s string) string {
	s = text.Trim(text.OneLine(s))
	return text.Trim(strings.TrimPrefix(checkbox.ReplaceAllString(s+" ", ""), "- "))
}
