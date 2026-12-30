package brief

import (
	"fmt"
	"testing"
)

func TestParseProposal(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct{ answer, want string }{
		"with words around":    {"Here:\n```json\n" + `{"criteria":["- [ ] It adds\nup","It adds up","- It says so"," "],"missing":"Which   currency?"}` + "\n```", `{[It adds up It says so] Which currency?} <nil>`},
		"it cannot say":        {`{"criteria":[],"missing":"What is wrong?"}`, `{[] What is wrong?} <nil>`},
		"it says nothing":      {`{"criteria":[],"missing":""}`, `{[] } The session did not answer as it was asked.`},
		"it is something else": {"I cannot", `{[] } The session did not answer as it was asked.`},
	} {
		p, err := ParseProposal(x.answer)
		if got := fmt.Sprint(p, " ", err); got != x.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}
