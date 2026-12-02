package cli_test

import (
	"encoding/json"
	"testing"

	"github.com/theorigamicorporation/rso-cli/internal/config"
	"github.com/theorigamicorporation/rso-cli/internal/fakerso"
)

const signInAgain = "sign in again"

func savedSettings(t *testing.T, h *harness) config.Settings {
	t.Helper()
	settings, err := config.Store{Dir: h.env["RSO_CONFIG_DIR"]}.Settings()
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

func countCalls(h *harness, field string) int {
	n := 0
	for _, call := range h.api.Calls() {
		if call.Field == field {
			n++
		}
	}
	return n
}

func TestTenantCreateKeepsTheTenantInUse(t *testing.T) {
	h := signedIn(t)
	r := h.ok("tenant", "create", "initech")
	h.golden("tenant-create", r.stdout)
	h.golden("tenant-create-remarks", r.stderr)

	call, _ := h.api.LastCall("createTenant")
	in := call.Variables["input"].(map[string]any)
	if _, sent := in["region"]; in["name"] != "initech" || sent {
		t.Errorf("createTenant input: %v (no region was asked for)", in)
	}
	// A choice made earlier is not replaced.
	if settings := savedSettings(t, h); settings.Tenant != fakerso.TenantA || settings.TenantName != "acme" {
		t.Errorf("the tenant in use changed: %+v", settings)
	}
	// The saved sign-in was renewed, so its token lists the new tenant.
	set, _ := config.Store{Dir: h.env["RSO_CONFIG_DIR"]}.Credentials()
	if set.AccessToken != fakerso.RefreshedToken {
		t.Errorf("the sign-in was not renewed: %q", set.AccessToken)
	}
	absent(t, r.stderr, signInAgain)
	h.golden("tenant-list-after-create", h.ok("tenant", "list").stdout)
	h.ok("tenant", "use", fakerso.TenantNew)
}

func TestTenantCreateAsJSONInARegion(t *testing.T) {
	h := signedIn(t)
	r := h.ok("tenant", "create", "initech", "--region", "EU_WEST_1", "-o", "json")
	var got struct {
		ID, Name, Region string
		MyRoles          []string
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("%v in %s", err, r.stdout)
	}
	if got.ID != fakerso.TenantNew || got.Name != "initech" || got.Region != "EU_WEST_1" || len(got.MyRoles) != 1 {
		t.Errorf("printed %+v", got)
	}
	call, _ := h.api.LastCall("createTenant")
	if in := call.Variables["input"].(map[string]any); in["region"] != "EU_WEST_1" {
		t.Errorf("createTenant input: %v", in)
	}
	contains(t, h.ok("tenant", "create", "hooli", "-o", "yaml").stdout, "name: hooli")
	h.wantCode(h.run("tenant", "create"), 2)
}

func TestTenantCreateWithUse(t *testing.T) {
	h := signedIn(t)
	r := h.ok("tenant", "create", "initech", "--region", "EU_WEST_1", "--use")
	contains(t, r.stderr, "Using tenant initech ("+fakerso.TenantNew+").")
	if settings := savedSettings(t, h); settings.Tenant != fakerso.TenantNew || settings.TenantName != "initech" || settings.Region != "EU_WEST_1" {
		t.Errorf("after --use: %+v", settings)
	}
	h.ok("quota")
	if call, _ := h.api.LastCall("quota"); call.Tenant != fakerso.TenantNew {
		t.Errorf("the next command went to tenant %q", call.Tenant)
	}
}

func TestTenantCreateChoosesTheOnlyTenant(t *testing.T) {
	// No tenant chosen and none to choose from: the new one is it, as after
	// a sign-in with one tenant.
	h := signedIn(t)
	if err := (config.Store{Dir: h.env["RSO_CONFIG_DIR"]}).SaveSettings(config.Settings{}); err != nil {
		t.Fatal(err)
	}
	h.api.LeaveOnlyTenant()
	r := h.ok("tenant", "create", "initech")
	contains(t, r.stderr, "Using tenant initech")
	if settings := savedSettings(t, h); settings.Tenant != fakerso.TenantNew {
		t.Errorf("the only tenant was not chosen: %+v", settings)
	}

	// No tenant chosen, but others to choose from: nobody chooses for the
	// person.
	h = signedIn(t)
	if err := (config.Store{Dir: h.env["RSO_CONFIG_DIR"]}).SaveSettings(config.Settings{}); err != nil {
		t.Fatal(err)
	}
	r = h.ok("tenant", "create", "initech")
	contains(t, r.stderr, "rso tenant use "+fakerso.TenantNew)
	if settings := savedSettings(t, h); settings.Tenant != "" {
		t.Errorf("a tenant was chosen without asking: %+v", settings)
	}
}

func TestTenantCreatedWithATokenThatCannotBeRenewed(t *testing.T) {
	h := newHarness(t)
	h.env["RSO_ACCESS_TOKEN"] = fakerso.AccessToken
	h.env["RSO_TENANT"] = fakerso.TenantA
	r := h.ok("tenant", "create", "initech", "--wait")
	contains(t, r.stderr, signInAgain)
	// The token does not list the tenant, the platform knows it all the same.
	absent(t, h.ok("tenant", "list").stdout, "initech")
	r = h.ok("tenant", "status", fakerso.TenantNew)
	h.golden("tenant-status-not-usable", r.stdout)
	contains(t, r.stderr, signInAgain)
	// Nor can that token delete it.
	r = h.run("tenant", "delete", fakerso.TenantNew, "--confirm", "initech")
	h.wantCode(r, 5)
	contains(t, r.stderr, signInAgain)
}

func TestTenantCreateWithAServiceAccount(t *testing.T) {
	h := newHarness(t)
	h.env["RSO_SERVICE_ACCOUNT_NAME"] = fakerso.ServiceAccount
	h.env["RSO_SERVICE_ACCOUNT_SECRET"] = fakerso.ServiceSecret
	r := h.ok("tenant", "create", "initech", "--wait")
	absent(t, r.stderr, signInAgain)
}

func TestTenantCreateWaits(t *testing.T) {
	h := signedIn(t)
	h.api.TenantSetupPolls = 3
	r := h.ok("tenant", "create", "initech", "--wait")
	contains(t, r.stdout, fakerso.TenantNew)
	contains(t, r.stderr, "Waiting for tenant initech")
	contains(t, r.stderr, "is ready.")
	if n := countCalls(h, "tenantStatus"); n < 4 {
		t.Errorf("the status was asked %d times, want at least 4", n)
	}
	// Without --wait nobody asks.
	h = signedIn(t)
	h.ok("tenant", "create", "initech")
	if n := countCalls(h, "tenantStatus"); n != 0 {
		t.Errorf("the status was asked %d times without --wait", n)
	}
}

func TestTenantCreateReportsAFailedSetup(t *testing.T) {
	h := signedIn(t)
	h.api.TenantSetupPolls = 1
	h.api.TenantSetupFailure = "the network could not be made"
	r := h.run("tenant", "create", "initech", "--wait", "--use")
	h.wantCode(r, 1)
	// The id is printed all the same: the tenant exists.
	contains(t, r.stdout, fakerso.TenantNew)
	contains(t, r.stderr, "the setup of tenant "+fakerso.TenantNew+" failed: the network could not be made")
	if settings := savedSettings(t, h); settings.Tenant != fakerso.TenantA {
		t.Errorf("a tenant whose setup failed was chosen: %+v", settings)
	}

	r = h.ok("tenant", "status", fakerso.TenantNew)
	h.golden("tenant-status-failed", r.stdout)
	r = h.run("tenant", "status", fakerso.TenantNew, "--wait")
	h.wantCode(r, 1)
	contains(t, r.stdout, "FAILED")
}

func TestTenantCreateGivesUpWaiting(t *testing.T) {
	h := signedIn(t)
	h.api.TenantSetupPolls = 1 << 30
	r := h.run("tenant", "create", "initech", "--wait", "--timeout", "30ms")
	h.wantCode(r, 1)
	contains(t, r.stdout, fakerso.TenantNew)
	contains(t, r.stderr, "still being set up after 30ms")
	contains(t, r.stderr, "rso tenant status "+fakerso.TenantNew)
}

func TestTenantStatus(t *testing.T) {
	h := signedIn(t)
	// Of the tenant in use, of another by name, and for programs.
	h.golden("tenant-status", h.ok("tenant", "status").stdout)
	h.ok("tenant", "status", "globex")
	if call, _ := h.api.LastCall("tenantStatus"); call.Variables["id"] != fakerso.TenantB {
		t.Errorf("tenantStatus: %v", call.Variables)
	}
	var got struct {
		ID, State  string
		Ready      bool
		Selectable bool
		Parts      []struct{ Part, State string }
	}
	if err := json.Unmarshal([]byte(h.ok("tenant", "status", "-o", "json").stdout), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != fakerso.TenantA || got.State != "READY" || !got.Ready || !got.Selectable || len(got.Parts) != 2 {
		t.Errorf("status as JSON: %+v", got)
	}

	h.api.TenantSetupPolls = 2
	h.ok("tenant", "create", "initech")
	h.golden("tenant-status-setting-up", h.ok("tenant", "status", "initech").stdout)
	r := h.ok("tenant", "status", fakerso.TenantNew, "--wait")
	contains(t, r.stdout, "READY")

	h.wantCode(h.run("tenant", "status", "nobody"), 2)
	h.wantCode(h.run("tenant", "status", "a", "b"), 2)
}

func TestTenantStatusNeedsATenant(t *testing.T) {
	h := newHarness(t)
	h.env["RSO_ACCESS_TOKEN"] = fakerso.AccessToken
	r := h.run("tenant", "status")
	h.wantCode(r, 2)
	contains(t, r.stderr, "rso tenant use")
}

func TestTenantDeleteNeedsTheName(t *testing.T) {
	h := signedIn(t)
	r := h.run("tenant", "delete", "globex")
	h.wantCode(r, 2)
	contains(t, r.stderr, "--confirm")
	r = h.run("tenant", "delete", "globex", "--confirm", "acme")
	h.wantCode(r, 2)
	contains(t, r.stderr, `"acme" is not the name of tenant globex`)
	h.wantCode(h.run("tenant", "delete", "globex", "--confirm", "Globex"), 2)
	h.wantCode(h.run("tenant", "delete", "nobody", "--confirm", "nobody"), 2)
	if n := countCalls(h, "deleteTenant"); n != 0 {
		t.Errorf("the platform was asked to delete %d times", n)
	}
}

func TestTenantDelete(t *testing.T) {
	h := signedIn(t)
	r := h.ok("tenant", "delete", "globex", "--confirm", "globex")
	contains(t, r.stderr, "Deleted tenant globex ("+fakerso.TenantB+").")
	// The request is made in the tenant that goes, not in the one in use.
	call, _ := h.api.LastCall("deleteTenant")
	if call.Tenant != fakerso.TenantB || call.Variables["id"] != fakerso.TenantB || call.Variables["confirm"] != "globex" {
		t.Errorf("deleteTenant: tenant %q, %v", call.Tenant, call.Variables)
	}
	absent(t, h.ok("tenant", "list").stdout, "globex")
	if settings := savedSettings(t, h); settings.Tenant != fakerso.TenantA {
		t.Errorf("the tenant in use changed: %+v", settings)
	}

	// Deleting the tenant in use leaves none chosen.
	r = h.ok("tenant", "delete", fakerso.TenantA, "--confirm", "acme")
	contains(t, r.stderr, "It was the tenant in use")
	if settings := savedSettings(t, h); settings.Tenant != "" || settings.TenantName != "" || settings.Region != "" {
		t.Errorf("the deleted tenant is still the one in use: %+v", settings)
	}
	h.wantCode(h.run("tenant", "current"), 2)
}

func TestTenantDeleteRefusesASharedName(t *testing.T) {
	h := signedIn(t)
	h.ok("tenant", "create", "globex")
	r := h.run("tenant", "delete", "globex", "--confirm", "globex")
	h.wantCode(r, 2)
	contains(t, r.stderr, `2 tenants are called "globex": use the id`)
	if n := countCalls(h, "deleteTenant"); n != 0 {
		t.Errorf("the platform was asked to delete %d times", n)
	}
	h.ok("tenant", "delete", fakerso.TenantNew, "--confirm", "globex")
	contains(t, h.ok("tenant", "list").stdout, fakerso.TenantB)
}

func TestTenantDeleteListsWhatIsInTheWay(t *testing.T) {
	h := signedIn(t)
	h.golden("tenant-delete-dry-run-clear", h.ok("tenant", "delete", "globex", "--dry-run").stdout)

	h.api.BlockTenant(fakerso.TenantB,
		map[string]any{"kind": "INSTANCES", "count": 2, "names": []string{"build-1", "build-2"}, "message": "2 instances"},
		map[string]any{"kind": "BUCKETS", "count": nil, "names": []string{}, "message": "the buckets could not be counted"},
	)
	r := h.run("tenant", "delete", "globex", "--confirm", "globex")
	h.wantCode(r, 6)
	h.golden("tenant-delete-blocked", r.stderr)
	contains(t, h.ok("tenant", "list").stdout, "globex")

	// The same list without trying, which needs no confirmation.
	r = h.ok("tenant", "delete", "globex", "--dry-run")
	h.golden("tenant-delete-dry-run", r.stdout)
	if call, _ := h.api.LastCall("tenantDeletionBlockers"); call.Tenant != fakerso.TenantB {
		t.Errorf("the blockers were asked of tenant %q", call.Tenant)
	}
	var got []struct {
		Kind  string
		Count *int
		Names []string
	}
	if err := json.Unmarshal([]byte(h.ok("tenant", "delete", "globex", "--dry-run", "-o", "json").stdout), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Kind != "INSTANCES" || got[0].Count == nil || *got[0].Count != 2 || len(got[0].Names) != 2 || got[1].Count != nil {
		t.Errorf("blockers as JSON: %+v", got)
	}
	if n := countCalls(h, "deleteTenant"); n != 1 {
		t.Errorf("--dry-run asked the platform to delete (%d calls)", n)
	}

	// With the things gone the deletion goes through.
	h.api.BlockTenant(fakerso.TenantB)
	h.ok("tenant", "delete", "globex", "--confirm", "globex")
}

func TestTenantDeleteSwitchedOff(t *testing.T) {
	h := signedIn(t)
	h.api.TenantDeletionOff = true
	r := h.run("tenant", "delete", "globex", "--confirm", "globex")
	h.wantCode(r, 8)
	contains(t, r.stderr, "Deleting tenants is switched off on this platform.")
	contains(t, h.ok("tenant", "list").stdout, "globex")
}

func TestTenantDeleteThatStoppedHalfWay(t *testing.T) {
	h := signedIn(t)
	h.api.Fail("deleteTenant", "TENANT_DELETE_INCOMPLETE", "The tenant was only partly deleted")
	r := h.run("tenant", "delete", "acme", "--confirm", "acme")
	h.wantCode(r, 1)
	contains(t, r.stderr, "run the command again")
	// Nothing was finished, so the tenant in use stays.
	if settings := savedSettings(t, h); settings.Tenant != fakerso.TenantA {
		t.Errorf("the tenant in use was cleared: %+v", settings)
	}
}
