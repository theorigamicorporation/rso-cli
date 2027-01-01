package cli_test

import (
	"strings"
	"testing"
)

// Nothing a person can type names a cluster of the platform or passes a
// secret: no command may grow such a flag.
func TestNoFlagTakesASecret(t *testing.T) {
	h := signedIn(t)
	for _, args := range [][]string{{"worker", "create"}, {"cache", "create"}, {"alert", "channel", "create"}, {"ai", "key", "create"}, {"bucket", "key", "create"}, {"marketplace", "install"}, {"instance", "create"}} {
		help := h.ok(append(args, "--help")...).stdout
		for _, flag := range []string{"--password", "--secret ", "--token ", "--cluster"} {
			if strings.Contains(help, flag) {
				t.Errorf("rso %s offers %s", strings.Join(args, " "), flag)
			}
		}
	}
}
