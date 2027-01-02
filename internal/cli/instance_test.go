package cli_test

import (
	"testing"

	"github.com/theorigamicorporation/rso-cli/internal/fakerso"
)

func TestInstanceFirewall(t *testing.T) {
	h := signedIn(t)
	h.golden("instance-firewall", h.ok("instance", "firewall", "show", "build-1").stdout)

	h.ok("instance", "firewall", "enable", "build-1")
	if got := h.variables("setInstanceFirewallOptions"); got != `{"input":{"enabled":true},"vmid":4101}` {
		t.Errorf("the policies were not left alone: %s", got)
	}
	h.ok("instance", "firewall", "enable", "build-1", "--incoming", "reject", "--outgoing", "accept")
	if got := wire(t, h.input("setInstanceFirewallOptions")); got != `{"enabled":true,"policyIn":"REJECT","policyOut":"ACCEPT"}` {
		t.Errorf("enable: %s", got)
	}
	h.wantCode(h.run("instance", "firewall", "enable", "build-1", "--incoming", "maybe"), 2)

	h.ok("instance", "firewall", "rule", "add", "build-1", "--protocol", "tcp", "--port", "80,443", "--at", "1")
	if got := h.variables("addInstanceFirewallRule"); got != `{"rule":{"action":"ACCEPT","comment":null,"dest":null,"direction":"IN","dport":"80,443","enabled":true,"protocol":"TCP","source":null,"sport":null},"vmid":4101}` {
		t.Errorf("add: %s", got)
	}
	// Each change names the version of the list it was made from.
	if got := h.variables("moveInstanceFirewallRule"); got != `{"digest":"rules-2","pos":0,"to":1,"vmid":4101}` {
		t.Errorf("--at: %s", got)
	}
	h.ok("instance", "firewall", "rule", "move", "build-1", "2", "0")
	if got := h.variables("moveInstanceFirewallRule"); got != `{"digest":"rules-3","pos":2,"to":0,"vmid":4101}` {
		t.Errorf("move: %s", got)
	}
	h.refused("deleteInstanceFirewallRule", "instance", "firewall", "rule", "remove", "build-1", "1")
	contains(t, h.run("instance", "firewall", "rule", "remove", "build-1", "1").stderr, "SSH from the office")
	contains(t, h.ok("instance", "firewall", "rule", "remove", "build-1", "1", "--yes").stdout, "80,443")
	if got := h.variables("deleteInstanceFirewallRule"); got != `{"digest":"rules-4","pos":1,"vmid":4101}` {
		t.Errorf("remove: %s", got)
	}
	// A rule of an administrator cannot be changed, and an empty value does
	// not become "any".
	h.wantCode(h.run("instance", "firewall", "rule", "remove", "build-1", "2", "--yes"), 2)
	h.wantCode(h.run("instance", "firewall", "rule", "remove", "build-1", "9", "--yes"), 4)
	before := h.count("addInstanceFirewallRule")
	for _, args := range [][]string{{"--source", ""}, {"--port", "22"}, {"--port", "22", "--protocol", "icmp"}, {"--protocol", "sctp"}, {"--action", "allow"}, {"--at", "9"}, {"--at", "-1"}} {
		h.wantCode(h.run(append([]string{"instance", "firewall", "rule", "add", "build-1"}, args...)...), 2)
	}
	if h.count("addInstanceFirewallRule") != before {
		t.Error("a refused rule was added")
	}

	h.ok("instance", "firewall", "disable", "build-1")
	if got := wire(t, h.input("setInstanceFirewallOptions")); got != `{"enabled":false}` {
		t.Errorf("disable: %s", got)
	}
	h.api.Fixed("instanceFirewall", map[string]any{"enabled": true, "policyIn": "DROP", "policyOut": "ACCEPT", "rules": []any{}, "siteFirewallEnabled": false})
	r := h.ok("instance", "firewall", "show", "build-1")
	contains(t, r.stderr, "nobody can connect")
	contains(t, r.stderr, "does not apply the rules")
}

func TestInstanceDisks(t *testing.T) {
	h := signedIn(t)
	h.api.Fixed("volumes", fakerso.InstanceDisks())
	h.golden("instance-disk-list", h.ok("instance", "disk", "list").stdout)
	absent(t, h.ok("instance", "disk", "list", "build-1").stdout, "4102")
	// They are not volumes of apps.
	volumes := h.ok("volume", "list").stdout
	contains(t, volumes, "uploads")
	absent(t, volumes, "disk-")

	h.ok("instance", "disk", "attach", "build-1", "--size", "50")
	if got := wire(t, h.input("attachInstanceVolume")); got != `{"sizeGb":50,"vmid":4101}` {
		t.Errorf("attach: %s", got)
	}
	h.wantCode(h.run("instance", "disk", "attach", "build-1"), 2)
	h.ok("instance", "disk", "detach", "build-1", "scsi1")
	if got := wire(t, h.input("detachInstanceVolume")); got != `{"device":"scsi1","vmid":4101}` {
		t.Errorf("detach: %s", got)
	}
	h.ok("instance", "disk", "move", "build-1", "unused0")
	if got := wire(t, h.input("moveInstanceVolume")); got != `{"device":"unused0","targetVmid":4101,"vmid":4101}` {
		t.Errorf("move: %s", got)
	}
	h.api.Fixed("instances", map[string]any{"items": []map[string]any{{"vmid": 4101, "name": "build-1"}, {"vmid": 4102, "name": "build-2"}}})
	h.ok("instance", "disk", "move", "build-1", "unused0", "--to", "build-2")
	if got := wire(t, h.input("moveInstanceVolume")); got != `{"device":"unused0","targetVmid":4102,"vmid":4101}` {
		t.Errorf("move: %s", got)
	}
	h.wantCode(h.run("instance", "disk", "move", "build-1", "unused0", "--to", "missing"), 4)

	h.refused("deleteInstanceVolume", "instance", "disk", "delete", "build-1", "unused0")
	contains(t, h.run("instance", "disk", "delete", "build-1", "unused0").stderr, "disk-4101-unused0, 20 GiB")
	h.wantCode(h.run("instance", "disk", "delete", "build-1", "scsi1", "--yes"), 2)
	h.wantCode(h.run("instance", "disk", "delete", "build-1", "unused7", "--yes"), 4)
	if h.count("deleteInstanceVolume") != 0 {
		t.Error("a disk was deleted that should not have been")
	}
	h.ok("instance", "disk", "delete", "build-1", "unused0", "--yes")
	if got := wire(t, h.input("deleteInstanceVolume")); got != `{"device":"unused0","vmid":4101}` {
		t.Errorf("delete: %s", got)
	}
}

func TestInstanceBackupSchedules(t *testing.T) {
	h := signedIn(t)
	h.golden("instance-backup-schedules", h.ok("instance", "backup-schedule", "list", "build-1").stdout)
	h.ok("instance", "backup-schedule", "create", "build-1", "weekly", "--cron", "0 4 * * 0", "--disabled")
	if got := wire(t, h.input("createInstanceBackupSchedule")); got != `{"enabled":false,"keepLast":7,"name":"weekly","schedule":"0 4 * * 0","vmid":4101}` {
		t.Errorf("create: %s", got)
	}
	// The platform replaces all settings, so the others are sent as they are.
	h.ok("instance", "backup-schedule", "update", "build-1", "nightly", "--keep", "3")
	if got := wire(t, h.input("updateInstanceBackupSchedule")); got != `{"enabled":true,"id":"bs-1","keepLast":3,"name":"nightly","schedule":"30 2 * * *","vmid":4101}` {
		t.Errorf("update: %s", got)
	}
	h.ok("instance", "backup-schedule", "update", "build-1", "bs-1", "--enabled=false")
	if got := wire(t, h.input("updateInstanceBackupSchedule")); got != `{"enabled":false,"id":"bs-1","keepLast":7,"name":"nightly","schedule":"30 2 * * *","vmid":4101}` {
		t.Errorf("switch off: %s", got)
	}
	h.wantCode(h.run("instance", "backup-schedule", "update", "build-1", "nightly"), 2)
	h.wantCode(h.run("instance", "backup-schedule", "update", "build-1", "nightly", "--keep", "0"), 2)
	h.wantCode(h.run("instance", "backup-schedule", "update", "build-1", "missing", "--keep", "3"), 4)
	h.wantCode(h.run("instance", "backup-schedule", "create", "build-1", "weekly"), 2)
	h.refused("deleteInstanceBackupSchedule", "instance", "backup-schedule", "delete", "build-1", "nightly")
	h.ok("instance", "backup-schedule", "delete", "build-1", "nightly", "--yes")
	if got := h.variables("deleteInstanceBackupSchedule"); got != `{"id":"bs-1","vmid":4101}` {
		t.Errorf("delete: %s", got)
	}
	h.api.Fixed("instanceBackupSchedules", map[string]any{"limit": 0, "items": []any{}})
	h.wantCode(h.run("instance", "backup-schedule", "list", "build-1"), 8)
}

func TestInstanceSnapshots(t *testing.T) {
	h := signedIn(t)
	h.golden("instance-snapshots", h.ok("instance", "snapshot", "list", "build-1").stdout)

	contains(t, h.ok("instance", "snapshot", "create", "build-1", "s1", "--description", "before").stdout, "task-2")
	if got := h.variables("createInstanceSnapshot"); got != `{"description":"before","id":4101,"name":"s1","ram":false}` {
		t.Errorf("create: %s", got)
	}
	h.refused("rollbackInstanceSnapshot", "instance", "snapshot", "rollback", "build-1", "s1")
	h.refused("deleteInstanceSnapshot", "instance", "snapshot", "delete", "build-1", "s1")
	r := h.ok("instance", "snapshot", "rollback", "build-1", "s1", "--start", "--wait", "--yes")
	contains(t, r.stderr, "is back at snapshot s1")
	if got := h.variables("rollbackInstanceSnapshot"); got != `{"id":4101,"name":"s1","start":true}` {
		t.Errorf("rollback: %s", got)
	}
	h.ok("instance", "snapshot", "delete", "build-1", "s1", "--yes")

	// A task that fails or does not end is not a success.
	h.api.Fixed("taskProgress", map[string]any{"taskId": "task-2", "status": "FAILED", "error": "Only the newest snapshot can be returned to"})
	r = h.run("instance", "snapshot", "rollback", "build-1", "s1", "--wait", "--yes")
	h.wantCode(r, 1)
	contains(t, r.stderr, "Only the newest")
	h.api.Fixed("taskProgress", map[string]any{"taskId": "task-2", "status": "RUNNING"})
	r = h.run("instance", "snapshot", "create", "build-1", "s1", "--wait", "--timeout", "30ms")
	h.wantCode(r, 1)
	contains(t, r.stderr, "still working on it after 30ms")
	h.api.Fixed("taskProgress", nil)
	r = h.run("instance", "snapshot", "create", "build-1", "s1", "--wait")
	h.wantCode(r, 1)
	contains(t, r.stderr, "whether it was done is not known")
	absent(t, r.stderr, "Took snapshot")

	h.api.Fixed("instanceSnapshots", map[string]any{"limit": 0, "items": []any{}})
	h.wantCode(h.run("instance", "snapshot", "list", "build-1"), 8)
}

func TestInstanceImages(t *testing.T) {
	h := signedIn(t)
	h.golden("instance-images", h.ok("instance", "image", "list").stdout)
	h.ok("instance", "image", "create", "build-1", "web-base", "--wait")
	if got := h.variables("createInstanceImage"); got != `{"description":null,"id":4101,"name":"web-base"}` {
		t.Errorf("create: %s", got)
	}
	h.refused("deleteInstanceImage", "instance", "image", "delete", "web-base")
	h.ok("instance", "image", "delete", "web-base", "--yes")
	if got := h.variables("deleteInstanceImage"); got != `{"id":9001}` {
		t.Errorf("delete: %s", got)
	}

	h.ok("instance", "create", "build-1", "--image", "web-base")
	in := h.input("createInstance")
	if _, sent := in["templateVmId"]; sent || in["imageVmid"] != float64(9001) {
		t.Errorf("createInstance: %v", in)
	}
	h.wantCode(h.run("instance", "create", "x", "--image", "web-base", "--template", "901"), 2)
	h.wantCode(h.run("instance", "create", "x", "--image", "missing"), 4)
}
