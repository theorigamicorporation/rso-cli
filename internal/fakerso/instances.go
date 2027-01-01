package fakerso

import (
	"fmt"
	"slices"
)

// InstanceDisks is an answer of "volumes" with disks of instances in it,
// among them detached ones.
func InstanceDisks() map[string]any {
	disk := func(instance int, device string, root, attached bool) map[string]any {
		return map[string]any{"kind": "INSTANCE_DISK", "name": fmt.Sprintf("disk-%d-%s", instance, device), "sizeGb": 21.47483648, "sizeKnown": true,
			"vmid": instance, "device": device, "root": root, "attached": attached}
	}
	unread := disk(4102, "unused0", false, false)
	unread["sizeGb"], unread["sizeKnown"] = 0, false
	return map[string]any{"items": []map[string]any{
		{"kind": "APP_VOLUME", "name": "uploads", "sizeGb": 10, "sizeKnown": true, "vmid": 0, "device": "", "root": false, "attached": true},
		disk(4101, "scsi0", true, true), disk(4101, "scsi1", false, true), disk(4101, "unused0", false, false), unread,
	}}
}

// instances registers what belongs to an instance besides itself, and what
// changes a Kubernetes cluster.
func (s *Server) instances(cluster map[string]any) {
	const created = "2026-01-02T03:04:05Z"

	// The firewall keeps its rules, and each change makes a new version of
	// the list, so that a test sees whether a change named the version.
	rule := func(direction, action string, rest map[string]any) map[string]any {
		out := map[string]any{"direction": direction, "action": action, "protocol": nil, "source": nil, "dest": nil, "dport": nil, "sport": nil,
			"comment": nil, "description": nil, "enabled": true, "editable": true}
		for key, value := range rest {
			out[key] = value
		}
		return out
	}
	rules := []map[string]any{
		rule("IN", "ACCEPT", map[string]any{"protocol": "TCP", "dport": "22", "source": "198.51.100.0/24", "comment": "SSH from the office"}),
		rule("IN", "DROP", map[string]any{"source": "203.0.113.0/24", "enabled": false}),
		rule("", "", map[string]any{"editable": false, "description": "group web"}),
	}
	options := map[string]any{"enabled": false, "policyIn": "DROP", "policyOut": "ACCEPT"}
	version := 1
	firewall := func() map[string]any {
		held := make([]map[string]any, len(rules))
		for i, r := range rules {
			held[i] = map[string]any{"pos": i}
			for key, value := range r {
				held[i][key] = value
			}
		}
		return map[string]any{"vmid": 4101, "enabled": options["enabled"], "policyIn": options["policyIn"], "policyOut": options["policyOut"], "optionsDigest": "options-1",
			"rules": held, "rulesDigest": fmt.Sprintf("rules-%d", version), "siteFirewallEnabled": true}
	}
	s.Handle("instanceFirewall", func(map[string]any) (any, *Error) { return firewall(), nil })
	s.Handle("setInstanceFirewallOptions", func(v map[string]any) (any, *Error) {
		for key, value := range input(v) {
			options[key] = value
		}
		return firewall(), nil
	})
	change := func(edit func(v map[string]any, pos int)) Handler {
		return func(v map[string]any) (any, *Error) {
			if digest, named := v["digest"]; named && digest != fmt.Sprintf("rules-%d", version) {
				return nil, &Error{Code: "CONFLICT", Message: "The rules changed meanwhile"}
			}
			pos, _ := v["pos"].(float64)
			edit(v, int(pos))
			version++
			return firewall(), nil
		}
	}
	s.Handle("addInstanceFirewallRule", change(func(v map[string]any, _ int) {
		added := rule("", "", v["rule"].(map[string]any))
		rules = slices.Insert(rules, 0, added)
	}))
	s.Handle("moveInstanceFirewallRule", change(func(v map[string]any, pos int) {
		moved := rules[pos]
		rules = slices.Insert(slices.Delete(rules, pos, pos+1), int(v["to"].(float64)), moved)
	}))
	s.Handle("deleteInstanceFirewallRule", change(func(_ map[string]any, pos int) { rules = slices.Delete(rules, pos, pos+1) }))

	for _, field := range []string{"attachInstanceVolume", "detachInstanceVolume", "moveInstanceVolume", "deleteInstanceVolume", "deleteInstanceBackupSchedule", "deleteInstanceImage"} {
		s.Fixed(field, true)
	}

	schedule := map[string]any{"id": "bs-1", "vmid": 4101, "name": "nightly", "schedule": "30 2 * * *", "keepLast": 7, "enabled": true,
		"nextRunAt": "2026-01-03T02:30:00Z", "lastRunAt": created, "lastStatus": "FAILED", "lastError": "No room for the backup", "createdBy": "ada", "createdAt": created}
	s.Fixed("instanceBackupSchedules", map[string]any{"limit": 3, "items": []map[string]any{schedule}})
	s.Handle("createInstanceBackupSchedule", echo(map[string]any{"id": "bs-2", "createdBy": "ada", "createdAt": created}))
	s.Handle("updateInstanceBackupSchedule", echo(schedule))

	s.Fixed("instanceSnapshots", map[string]any{"limit": 10, "supported": true, "current": "before-upgrade", "items": []map[string]any{
		{"name": "before-upgrade", "description": "before the upgrade", "created": created, "parent": nil, "includesRam": true},
		{"name": "fresh", "description": nil, "created": nil, "parent": nil, "includesRam": false},
	}})
	for _, field := range []string{"createInstanceSnapshot", "rollbackInstanceSnapshot", "deleteInstanceSnapshot", "createInstanceImage"} {
		s.Fixed(field, "task-2")
	}
	s.Fixed("instanceImages", map[string]any{"items": []map[string]any{
		{"vmid": 9001, "name": "web-base", "description": "with everything installed", "sizeGib": 20, "createdAt": created, "sourceVmid": 4101, "status": "AVAILABLE", "deleting": false},
		{"vmid": 9002, "name": "half-made", "description": nil, "sizeGib": nil, "createdAt": nil, "sourceVmid": nil, "status": "CREATING", "deleting": false},
	}})

	s.Fixed("tenantClusterOptions", map[string]any{"available": true, "versions": []string{"1.37.2", "1.36.6"}, "defaultVersion": "1.37.2", "autoscalerAvailable": true})
	s.Handle("createTenantCluster", func(v map[string]any) (any, *Error) {
		return map[string]any{"name": input(v)["name"], "status": "PROVISIONING", "version": "1.37.2", "controlPlane": map[string]any{"replicas": 1}, "pools": input(v)["pools"]}, nil
	})
	for _, field := range []string{"scaleTenantClusterPool", "setTenantClusterPoolAutoscaling", "addTenantClusterPool", "removeTenantClusterPool", "upgradeTenantCluster"} {
		s.Fixed(field, cluster)
	}
	s.Fixed("deleteTenantCluster", true)
}
