package proxy

import (
	"strings"
	"testing"
)

// The sandbox now holds repo tokens in its environment. If an agent ever
// echoes one (`env`, a failed push printing the remote, …) it must not reach
// the model provider.

func TestEchoedGitTokensAreRedacted(t *testing.T) {
	for _, tok := range []string{
		"ghp_" + strings.Repeat("A1b2", 9),
		"github_pat_" + strings.Repeat("x", 82),
		"glpat-" + strings.Repeat("Zz9_", 5),
	} {
		text := "$ env | grep TOKEN\nALCATRAZ_GIT_TOKEN=" + tok + "\nGH_TOKEN=" + tok
		got, _, _ := sanitizePipeline(text, nil, nil, false)
		if strings.Contains(got, tok) {
			t.Errorf("token leaked: %q", got)
		}
	}
}
