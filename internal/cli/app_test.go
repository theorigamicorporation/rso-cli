package cli_test

import (
	"testing"
)

// deployed is the container of the last app that was sent.
func deployed(h *harness, field string) map[string]any {
	spec := h.input(field)["template"].(map[string]any)["spec"].(map[string]any)
	return spec["containers"].([]any)[0].(map[string]any)
}

// A deploy that says nothing of a setting must not send it: that keeps it.
func TestAppDeployKeepsWhatItDoesNotName(t *testing.T) {
	h := signedIn(t)
	out := h.ok("app", "deploy", "web", "--image", "registry.example.com/acme/web:1.1").stdout
	container := deployed(h, "updateApp")
	for _, key := range []string{"command", "args", "readinessProbe", "livenessProbe"} {
		if value, sent := container[key]; sent {
			t.Errorf("%s was sent without being asked for: %v", key, value)
		}
	}
	if visibility, sent := h.input("updateApp")["visibility"]; sent {
		t.Errorf("the visibility was sent without being asked for: %v", visibility)
	}
	for _, kept := range []string{"private", "/web", "--serve", "http /healthz, port 8081, period 10"} {
		contains(t, out, kept)
	}

	h.ok("app", "deploy", "web", "--public", "--command", "/web", "--command", "run", "--arg", "", "--readiness", "http:/ready,port=9000,period=5,timeout=2,failures=3,successes=1,delay=0", "--liveness", "none")
	container = deployed(h, "updateApp")
	if got := wire(t, map[string]any{"c": container["command"], "a": container["args"], "r": container["readinessProbe"], "l": container["livenessProbe"], "v": h.input("updateApp")["visibility"]}); got !=
		`{"a":[],"c":["/web","run"],"l":{"type":"NONE"},"r":{"failureThreshold":3,"initialDelaySeconds":0,"path":"/ready","periodSeconds":5,"port":9000,"successThreshold":1,"timeoutSeconds":2,"type":"HTTP"},"v":"PUBLIC"}` {
		t.Errorf("sent %s", got)
	}
	h.ok("app", "deploy", "api", "--image", "x", "--private", "--liveness", "tcp")
	if got := wire(t, deployed(h, "createApp")["livenessProbe"]); got != `{"type":"TCP"}` || h.input("createApp")["visibility"] != "PRIVATE" {
		t.Errorf("createApp: %s, %v", got, h.input("createApp"))
	}

	h.wantCode(h.run("app", "deploy", "web", "--public", "--private"), 2)
	for _, check := range []string{"", "http:healthz", "https:/x", "tcp:80", "none,port=1", "http:/x,port", "http:/x,retries=3", "http:/x,period=5s"} {
		h.wantCode(h.run("app", "deploy", "web", "--readiness", check), 2)
	}
}

func TestAppRevisions(t *testing.T) {
	h := signedIn(t)
	h.golden("app-revisions", h.ok("app", "revisions", "web").stdout)

	// The newest earlier one that can start again; 00006 misses a secret.
	r := h.ok("app", "rollback", "web")
	contains(t, r.stderr, "web-00005")
	contains(t, r.stderr, "later deploys get no requests")
	if got := h.variables("setAppTraffic"); got != `{"name":"web","traffic":[{"percent":100,"revisionName":"web-00005"}]}` {
		t.Errorf("rollback: %s", got)
	}
	// While it is pinned, a deploy says that nobody sees it.
	contains(t, h.ok("app", "deploy", "web", "--image", "x").stderr, `rso app traffic web --latest`)

	h.ok("app", "traffic", "web", "web-00007=90", "latest=10")
	if got := h.variables("setAppTraffic"); got != `{"name":"web","traffic":[{"percent":90,"revisionName":"web-00007"},{"percent":10,"revisionName":null}]}` {
		t.Errorf("traffic: %s", got)
	}
	h.ok("app", "traffic", "web", "--latest")
	if got := h.variables("setAppTraffic"); got != `{"name":"web","traffic":[{"percent":100,"revisionName":null}]}` {
		t.Errorf("--latest: %s", got)
	}
	absent(t, h.ok("app", "deploy", "web", "--image", "x").stderr, "no requests")

	for _, args := range [][]string{{}, {"web-00007"}, {"web-00007=50"}, {"a=50", "a=50"}, {"a=0", "b=100"}, {"a=30", "b=30", "c=40"}, {"a=100", "--latest"}} {
		h.wantCode(h.run(append([]string{"app", "traffic", "web"}, args...)...), 2)
	}
	h.api.Fixed("appRevisions", map[string]any{"items": []map[string]any{{"name": "web-00001", "state": "READY", "trafficPercent": 100}}})
	h.wantCode(h.run("app", "rollback", "web"), 4)
	h.ok("app", "rollback", "web", "web-00002")
}
