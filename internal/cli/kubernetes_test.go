package cli_test

import (
	"testing"
)

func TestKubernetesClusters(t *testing.T) {
	h := signedIn(t)
	h.golden("kubernetes-options", h.ok("kubernetes", "options").stdout)

	h.ok("kubernetes", "create", "production", "--pool", "name=workers,nodes=2,cpus=4,memory=8,disk=50", "--wait")
	if got := wire(t, h.input("createTenantCluster")); got != `{"name":"production","pools":[{"diskGb":50,"name":"workers","ramGb":8,"replicas":2,"vcpu":4}]}` {
		t.Errorf("what was not asked for was sent: %s", got)
	}
	h.ok("kubernetes", "create", "production", "--version", "1.36.6", "--control-plane-nodes", "3", "--pool", "name=batch,min=1,max=5,cpus=8,memory=16,disk=100")
	if got := wire(t, h.input("createTenantCluster")); got != `{"controlPlane":{"replicas":3},"name":"production","pools":[{"autoscaling":{"maxReplicas":5,"minReplicas":1},"diskGb":100,"name":"batch","ramGb":16,"replicas":1,"vcpu":8}],"version":"1.36.6"}` {
		t.Errorf("create: %s", got)
	}
	for _, pool := range []string{"", "nodes=2,cpus=4,memory=8,disk=50", "name=a,nodes=2", "name=a,cpus=4,memory=8,disk=50", "name=a,nodes=x,cpus=4,memory=8,disk=50", "name=a,size=2",
		"name=a,min=5,max=2,cpus=4,memory=8,disk=50", "name=a,min=2,cpus=4,memory=8,disk=50", "name=a,nodes=1,nodes=2,cpus=4,memory=8,disk=50"} {
		h.wantCode(h.run("kubernetes", "create", "production", "--pool", pool), 2)
	}
	h.wantCode(h.run("kubernetes", "create", "production"), 2)

	h.ok("kubernetes", "upgrade", "production", "1.37.2")
	if got := h.variables("upgradeTenantCluster"); got != `{"cluster":"production","version":"1.37.2"}` {
		t.Errorf("upgrade: %s", got)
	}
	h.ok("kubernetes", "pool", "add", "production", "gpu", "--nodes", "0", "--cpus", "4", "--memory", "8", "--disk", "50")
	if got := h.variables("addTenantClusterPool"); got != `{"cluster":"production","pool":{"diskGb":50,"name":"gpu","ramGb":8,"replicas":0,"vcpu":4}}` {
		t.Errorf("pool add: %s", got)
	}
	h.wantCode(h.run("kubernetes", "pool", "add", "production", "gpu", "--cpus", "4", "--memory", "8", "--disk", "50"), 2)
	h.ok("kubernetes", "pool", "scale", "production", "workers", "0")
	if got := h.variables("scaleTenantClusterPool"); got != `{"cluster":"production","pool":"workers","replicas":0}` {
		t.Errorf("pool scale: %s", got)
	}
	h.wantCode(h.run("kubernetes", "pool", "scale", "production", "workers", ""), 2)
	h.ok("kubernetes", "pool", "autoscale", "production", "workers", "--min", "0", "--max", "4")
	if got := h.variables("setTenantClusterPoolAutoscaling"); got != `{"autoscaling":{"maxReplicas":4,"minReplicas":0},"cluster":"production","pool":"workers"}` {
		t.Errorf("pool autoscale: %s", got)
	}
	h.ok("kubernetes", "pool", "autoscale", "production", "workers", "--off")
	if got := h.variables("setTenantClusterPoolAutoscaling"); got != `{"autoscaling":null,"cluster":"production","pool":"workers"}` {
		t.Errorf("--off: %s", got)
	}
	h.wantCode(h.run("kubernetes", "pool", "autoscale", "production", "workers"), 2)
	h.wantCode(h.run("kubernetes", "pool", "autoscale", "production", "workers", "--max", "4"), 2)
	h.wantCode(h.run("kubernetes", "pool", "autoscale", "production", "workers", "--off", "--max", "4"), 2)

	h.refused("removeTenantClusterPool", "kubernetes", "pool", "remove", "production", "batch")
	h.ok("kubernetes", "pool", "remove", "production", "batch", "--yes")
	if got := h.variables("removeTenantClusterPool"); got != `{"cluster":"production","pool":"batch"}` {
		t.Errorf("pool remove: %s", got)
	}
	h.refused("deleteTenantCluster", "kubernetes", "delete", "production")
	h.ok("kubernetes", "delete", "production", "--yes")
	if got := h.variables("deleteTenantCluster"); got != `{"name":"production"}` {
		t.Errorf("delete: %s", got)
	}

	h.api.Fixed("tenantClusterOptions", map[string]any{"available": false, "autoscalerAvailable": false})
	h.wantCode(h.run("kubernetes", "options"), 8)
	contains(t, h.ok("kubernetes", "pool", "autoscale", "production", "workers", "--min", "0", "--max", "4").stderr, "no autoscaler")
}
