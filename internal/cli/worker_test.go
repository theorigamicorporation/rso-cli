package cli_test

import (
	"testing"

	"github.com/theorigamicorporation/rso-cli/internal/fakerso"
)

func TestWorkers(t *testing.T) {
	h := signedIn(t)
	h.golden("worker-list", h.ok("worker", "list").stdout)
	h.golden("worker-get", h.ok("worker", "get", "mails").stdout)
	if out := h.ok("worker", "logs", "mails").stdout; out != "waiting for messages\n" {
		t.Errorf("logs: %q", out)
	}

	h.ok("worker", "create", "feed", "--image", "x", "--env", "A=", "--secret-env", "B=queue/uri", "--paused", "--health-command", "/ok", "--health-start-delay", "0")
	if got := wire(t, h.input("createWorker")); got != `{"cpu":0.25,"env":[{"name":"A","value":""},{"name":"B","secretKey":"uri","secretName":"queue"}],"healthCheck":{"command":["/ok"],"startDelaySeconds":0},"image":"x","memoryMb":256,"name":"feed","paused":true,"replicas":1}` {
		t.Errorf("createWorker: %s", got)
	}

	h.ok("worker", "pause", "mails")
	if got := h.variables("setWorkerPaused"); got != `{"name":"mails","paused":true}` {
		t.Errorf("pause: %s", got)
	}
	h.ok("worker", "resume", "mails")
	if got := h.variables("setWorkerPaused"); got != `{"name":"mails","paused":false}` {
		t.Errorf("resume: %s", got)
	}
	h.ok("worker", "restart", "mails")

	h.wantCode(h.run("worker", "create", "feed"), 2)
	h.wantCode(h.run("worker", "create", "feed", "--image", "x", "--replicas", "0"), 2)
	h.wantCode(h.run("worker", "create", "feed", "--image", "x", "--health-interval", "5"), 2)
	h.wantCode(h.run("worker", "create", "feed", "--image", "x", "--secret-env", "B=queue"), 2)
	h.refused("deleteWorker", "worker", "delete", "mails")
	h.ok("worker", "delete", "mails", "--yes")
	h.wantCode(h.run("worker", "get", "mails"), 4)
}

// The platform replaces the whole definition, so an update has to send all
// of it with the one change.
func TestWorkerUpdateKeepsWhatItDoesNotName(t *testing.T) {
	const (
		env    = `{"name":"MODE","value":"fast"},{"name":"EMPTY","value":""},{"name":"AMQP_URL","secretKey":"uri","secretName":"queue"}`
		health = `"healthCheck":{"command":["/mails","--check"],"failureThreshold":3,"intervalSeconds":60,"startDelaySeconds":0,"timeoutSeconds":5},`
	)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--image", "registry.example.com/acme/mails:1.5"},
			`{"args":["--consume"],"command":["/mails"],"cpu":0.5,"env":[` + env + `],` + health + `"image":"registry.example.com/acme/mails:1.5","imagePullSecrets":["images"],"memoryMb":512,"name":"mails","replicas":2}`},
		{[]string{"--env", "MODE=slow", "--unset-env", "EMPTY", "--health-interval", "90", "--arg", "", "--pull-secret", ""},
			`{"command":["/mails"],"cpu":0.5,"env":[{"name":"MODE","value":"slow"},{"name":"AMQP_URL","secretKey":"uri","secretName":"queue"}],"healthCheck":{"command":["/mails","--check"],"failureThreshold":3,"intervalSeconds":90,"startDelaySeconds":0,"timeoutSeconds":5},"image":"registry.example.com/acme/mails:1.4","memoryMb":512,"name":"mails","replicas":2}`},
		{[]string{"--replicas", "1", "--no-health-check"},
			`{"args":["--consume"],"command":["/mails"],"cpu":0.5,"env":[` + env + `],"image":"registry.example.com/acme/mails:1.4","imagePullSecrets":["images"],"memoryMb":512,"name":"mails","replicas":1}`},
	} {
		h := signedIn(t)
		h.ok(append([]string{"worker", "update", "mails"}, c.args...)...)
		if got := wire(t, h.input("updateWorker")); got != c.want {
			t.Errorf("%v\nsent %s\nwant %s", c.args, got, c.want)
		}
	}
	h := signedIn(t)
	h.ok("worker", "pause", "mails")
	contains(t, h.ok("worker", "update", "mails", "--cpu", "1").stdout, "PAUSED")
	h.wantCode(h.run("worker", "update", "mails", "--unset-env", "NOPE"), 2)
	h.wantCode(h.run("worker", "update", "mails", "--tenant", fakerso.TenantA), 2)
	h.wantCode(h.run("worker", "update", "mails", "--image", ""), 2)
	h.wantCode(h.run("worker", "update", "missing", "--cpu", "1"), 4)
}
