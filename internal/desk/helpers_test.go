package desk

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	inJournal = "2006-01-02T15:04:05.000Z"
	inGitHub  = "2006-01-02T15:04:05Z"
	criteria  = "## Acceptance criteria\n- [ ] It expires\n"
)

// plain is v as JSON reads it, as the page gets it.
func plain(t *testing.T, v any) (out any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Where two things of JSON are not the same, and what each says.
func differencesWithValues(at string, got, want any) (all []string) {
	if reflect.DeepEqual(got, want) {
		return nil
	}
	switch b := want.(type) {
	case map[string]any:
		a, _ := got.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(a)) {
			if _, is := b[key]; !is {
				all = append(all, fmt.Sprintf("%s.%s is new", at, key))
			}
		}
		for _, key := range slices.Sorted(maps.Keys(b)) {
			if _, is := a[key]; is {
				all = append(all, differencesWithValues(at+"."+key, a[key], b[key])...)
			} else if a != nil {
				all = append(all, fmt.Sprintf("%s.%s is missing", at, key))
			}
		}
	case []any:
		a, _ := got.([]any)
		if len(a) != len(b) {
			return []string{fmt.Sprintf("%s has %d, want %d: %.300s\n   want %.300s", at, len(a), len(b), names(a), names(b))}
		}
		for i := range a {
			all = append(all, differencesWithValues(fmt.Sprintf("%s[%d]", at, i), a[i], b[i])...)
		}
	}
	if len(all) == 0 {
		return []string{fmt.Sprintf("%s is %.300v, want %.300v", at, got, want)}
	}
	return all
}

// What each thing of a list is, in short.
func names(all []any) string {
	var out []string
	for _, x := range all {
		name := x
		if it, is := x.(map[string]any); is {
			for _, key := range []string{"key", "id", "what", "at", "title"} {
				if it[key] != nil {
					name = it[key]
					break
				}
			}
		}
		out = append(out, fmt.Sprintf("%.60v", name))
	}
	return strings.Join(out, ", ")
}
