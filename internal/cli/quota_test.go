package cli_test

import (
	"testing"
)

func TestQuotaRequests(t *testing.T) {
	h := signedIn(t)
	h.golden("quota-requests", h.ok("quota", "requests").stdout)

	r := h.ok("quota", "request", "queues", "40", "--reason", "one queue per shop")
	contains(t, r.stderr, "Applied at once: the limit of queues is now 40.")
	if got := wire(t, h.input("requestQuotaChange")); got != `{"limit":40,"name":"queues","reason":"one queue per shop"}` {
		t.Errorf("requestQuotaChange: %s", got)
	}
	contains(t, h.ok("quota", "request", "pgclusters", "100", "--reason", "x").stderr, "waits for approval")
	if in := h.input("requestQuotaChange"); in["name"] != "pgClusters" {
		t.Errorf("the key was not found in another case: %v", in)
	}
	h.wantCode(h.run("quota", "request", "queues", "40"), 2)
	h.wantCode(h.run("quota", "request", "queues", "many", "--reason", "x"), 2)

	// A dry run asks for nothing, and a refusal is not a success.
	before := h.count("requestQuotaChange")
	contains(t, h.ok("quota", "request", "queues", "40", "--dry-run").stdout, "applies at once")
	h.api.Fixed("quotaChangePreview", map[string]any{"outcome": "NEEDS_APPROVAL", "problem": nil})
	contains(t, h.ok("quota", "request", "queues", "100", "--dry-run").stdout, "waits for approval")
	h.api.Fixed("quotaChangePreview", map[string]any{"outcome": nil, "problem": "2 queues are in use"})
	r = h.run("quota", "request", "queues", "1", "--dry-run")
	h.wantCode(r, 2)
	contains(t, r.stderr, "2 queues are in use")
	if h.count("requestQuotaChange") != before {
		t.Error("--dry-run asked for the limit")
	}

	contains(t, h.ok("quota", "withdraw", "qc-2").stdout, "WITHDRAWN")
	if got := h.variables("withdrawQuotaChange"); got != `{"id":"qc-2"}` {
		t.Errorf("withdrawQuotaChange: %s", got)
	}
	h.wantCode(h.run("quota", "nonsense"), 2)
}
