package cli_test

import (
	"testing"
)

func TestMarketplace(t *testing.T) {
	h := signedIn(t)
	h.golden("marketplace-apps", h.ok("marketplace", "apps").stdout)
	h.golden("marketplace-list", h.ok("marketplace", "list").stdout)
	h.golden("marketplace-get", h.ok("marketplace", "get", "acme-files").stdout)

	h.ok("marketplace", "install", "files", "--plan", "team", "--admin-email", "ada@example.com", "--name", "acme-files", "--wait")
	if got := wire(t, h.input("installMarketplaceApp")); got != `{"adminEmail":"ada@example.com","app":"files","plan":"team","slug":"acme-files"}` {
		t.Errorf("install: %s", got)
	}
	h.wantCode(h.run("marketplace", "install", "files", "--plan", "team"), 2)
	h.api.Fixed("marketplaceInstance", map[string]any{"id": "ef56ab78", "state": "FAILED", "statusMessage": "The install did not finish"})
	r := h.run("marketplace", "install", "files", "--plan", "team", "--admin-email", "ada@example.com", "--wait")
	h.wantCode(r, 1)
	contains(t, r.stderr, "did not finish")

	// By name or id, the call goes to the instance's id.
	h.ok("marketplace", "plan", "acme-files", "large")
	h.ok("marketplace", "domain", "attach", "ab12cd34", "Files.example.org")
	h.refused("detachMarketplaceInstanceDomain", "marketplace", "domain", "detach", "acme-files", "files.example.org")
	h.ok("marketplace", "domain", "detach", "acme-files", "files.example.org", "--yes")
	h.ok("marketplace", "restore", "acme-files")
	for field, want := range map[string]string{
		"changeMarketplaceInstancePlan": `{"id":"ab12cd34","plan":"large"}`, "restoreMarketplaceInstance": `{"id":"ab12cd34"}`,
		"attachMarketplaceInstanceDomain": `{"host":"files.example.org","id":"ab12cd34"}`, "detachMarketplaceInstanceDomain": `{"host":"files.example.org","id":"ab12cd34"}`,
	} {
		if got := h.variables(field); got != want {
			t.Errorf("%s: %s", field, got)
		}
	}

	h.refused("terminateMarketplaceInstance", "marketplace", "terminate", "acme-files")
	contains(t, h.run("marketplace", "terminate", "acme-files").stderr, "no backup is taken")
	r = h.ok("marketplace", "terminate", "acme-files", "--yes")
	contains(t, r.stderr, "until 2026-02-01 03:04 UTC")
	contains(t, r.stderr, "There is no backup.")
	h.wantCode(h.run("marketplace", "terminate", "missing", "--yes"), 4)
}
