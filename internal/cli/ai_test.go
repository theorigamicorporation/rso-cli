package cli_test

import (
	"testing"
	"time"
)

func TestAIKeys(t *testing.T) {
	h := signedIn(t)
	h.golden("ai-key-list", h.ok("ai", "key", "list").stdout)

	r := h.ok("ai", "key", "create", "ci", "--model", "small-model:latest", "--model", "large-model", "--expires", "2099-06-30", "--limit", "1000")
	contains(t, r.stdout, "test-inference-key")
	if got := wire(t, h.input("createAiApiKey")); got != `{"expiresAt":"2099-06-30T00:00:00Z","models":["small-model:latest","large-model"],"monthlyTokenLimit":1000,"name":"ci"}` {
		t.Errorf("createAiApiKey: %s", got)
	}
	h.ok("ai", "key", "create", "ci")
	if got := wire(t, h.input("createAiApiKey")); got != `{"name":"ci"}` {
		t.Errorf("what was not asked for was sent: %s", got)
	}
	h.ok("ai", "key", "create", "ci", "--expires", "30d")
	at, err := time.Parse(time.RFC3339, h.input("createAiApiKey")["expiresAt"].(string))
	if days := time.Until(at).Hours() / 24; err != nil || days < 29 || days > 31 {
		t.Errorf("--expires 30d is %v days away (%v)", days, err)
	}

	// Nothing that looks like a restriction may turn into a key without one.
	before := h.count("createAiApiKey")
	for _, args := range [][]string{{"--limit", "0"}, {"--limit", ""}, {"--limit", "-5"}, {"--limit", "1e6"}, {"--model", ""}, {"--expires", "soon"}, {"--expires", ""}, {"--expires", "2020-01-01"}} {
		h.wantCode(h.run(append([]string{"ai", "key", "create", "ci"}, args...)...), 2)
	}
	if h.count("createAiApiKey") != before {
		t.Error("a key was created from a flag that was refused")
	}
	absent(t, h.ok("ai", "key", "list", "-o", "json").stdout, "test-inference-key")
}

func TestAIKeyLimit(t *testing.T) {
	h := signedIn(t)
	// By name or by id; no limit is sent as null and is not zero.
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"shop", "5000"}, `{"id":"key-shop","limit":5000}`},
		{[]string{"key-free", "5000"}, `{"id":"key-free","limit":5000}`},
		{[]string{"shop", "--none"}, `{"id":"key-shop","limit":null}`},
	} {
		h.ok(append([]string{"ai", "key", "limit"}, c.args...)...)
		if got := h.variables("setAiApiKeyTokenLimit"); got != c.want {
			t.Errorf("%v: sent %s", c.args, got)
		}
	}
	before := h.count("setAiApiKeyTokenLimit")
	r := h.run("ai", "key", "limit", "shop", "0")
	h.wantCode(r, 2)
	contains(t, r.stderr, "revoke")
	h.wantCode(h.run("ai", "key", "limit", "shop"), 2)
	h.wantCode(h.run("ai", "key", "limit", "shop", ""), 2)
	h.wantCode(h.run("ai", "key", "limit", "shop", "5", "--none"), 2)
	h.wantCode(h.run("ai", "key", "limit", "missing", "5"), 4)
	if h.count("setAiApiKeyTokenLimit") != before {
		t.Error("a refused limit was sent")
	}

	h.refused("revokeAiApiKey", "ai", "key", "revoke", "shop")
	h.ok("ai", "key", "revoke", "shop", "--yes")
	if got := h.variables("revokeAiApiKey"); got != `{"id":"key-shop"}` {
		t.Errorf("revokeAiApiKey: %s", got)
	}
}

// For a model zero is a limit, the one that switches it off.
func TestAIModelLimits(t *testing.T) {
	h := signedIn(t)
	h.golden("ai-limit-list", h.ok("ai", "limit", "list").stdout)
	h.ok("ai", "limit", "set", "small-model", "200000")
	if got := h.variables("setAiModelTokenLimit"); got != `{"limit":200000,"model":"small-model"}` {
		t.Errorf("set: %s", got)
	}
	contains(t, h.ok("ai", "limit", "set", "small-model", "0").stderr, "switched off")
	if got := h.variables("setAiModelTokenLimit"); got != `{"limit":0,"model":"small-model"}` {
		t.Errorf("zero: %s", got)
	}
	h.ok("ai", "limit", "remove", "small-model")
	if got := h.variables("setAiModelTokenLimit"); got != `{"limit":null,"model":"small-model"}` {
		t.Errorf("remove: %s", got)
	}
	h.wantCode(h.run("ai", "limit", "set", "small-model", ""), 2)
	h.wantCode(h.run("ai", "limit", "set", "small-model", "-1"), 2)
}
