package cli_test

import (
	"testing"
)

func TestAlerts(t *testing.T) {
	h := signedIn(t)
	h.golden("alert-list", h.ok("alert", "list").stdout)
	h.golden("alert-get", h.ok("alert", "get", "web-slow").stdout)

	h.ok("alert", "create", "cpu", "--instance", "build-1", "--metric", "cpu", "--above", "80", "--channel", "team")
	if got := wire(t, h.input("createMetricAlertRule")); got != `{"channelIds":["ch-2"],"durationMinutes":5,"enabled":true,"kind":"VM","metric":"CPU_PERCENT","name":"cpu","resourceId":"4101","threshold":80}` {
		t.Errorf("create: %s", got)
	}
	// An update sends the whole rule; leaving the channels out keeps them.
	h.ok("alert", "update", "web-slow", "--above", "0")
	if got := wire(t, h.input("updateMetricAlertRule")); got != `{"durationMinutes":10,"enabled":true,"kind":"APP","metric":"LATENCY_P95_SECONDS","name":"web-slow","resourceId":"web","threshold":0}` {
		t.Errorf("update: %s", got)
	}
	h.ok("alert", "update", "ar-1", "--no-channels", "--for", "3", "--postgres", "orders", "--metric", "disk")
	if got := wire(t, h.input("updateMetricAlertRule")); got != `{"channelIds":[],"durationMinutes":3,"enabled":true,"kind":"POSTGRES","metric":"DISK_PERCENT","name":"web-slow","resourceId":"orders","threshold":1.5}` {
		t.Errorf("update: %s", got)
	}
	h.ok("alert", "disable", "web-slow")
	if got := wire(t, h.input("updateMetricAlertRule")); got != `{"durationMinutes":10,"enabled":false,"kind":"APP","metric":"LATENCY_P95_SECONDS","name":"web-slow","resourceId":"web","threshold":1.5}` {
		t.Errorf("disable: %s", got)
	}
	h.ok("alert", "enable", "disk-full")
	if in := h.input("updateMetricAlertRule"); in["enabled"] != true || in["resourceId"] != "uploads" {
		t.Errorf("enable: %v", in)
	}

	h.wantCode(h.run("alert", "update", "web-slow"), 2)
	h.wantCode(h.run("alert", "update", "web-slow", "--channel", "missing"), 4)
	h.wantCode(h.run("alert", "update", "web-slow", "--channel", "ops", "--no-channels"), 2)
	h.wantCode(h.run("alert", "create", "x", "--metric", "cpu", "--above", "80"), 2)
	h.wantCode(h.run("alert", "create", "x", "--app", "web", "--metric", "cpu"), 2)
	h.wantCode(h.run("alert", "create", "x", "--app", "web", "--volume", "data", "--metric", "cpu", "--above", "1"), 2)
	h.wantCode(h.run("alert", "create", "x", "--app", "web", "--metric", "speed", "--above", "1"), 2)
	h.refused("deleteMetricAlertRule", "alert", "delete", "web-slow")
	h.ok("alert", "delete", "web-slow", "--yes")
	if got := h.variables("deleteMetricAlertRule"); got != `{"id":"ar-1"}` {
		t.Errorf("delete: %s", got)
	}
}

func TestAlertChannels(t *testing.T) {
	h := signedIn(t)
	h.golden("alert-channels", h.ok("alert", "channel", "list").stdout)

	h.ok("alert", "channel", "create", "team", "--email", "ada@example.com,grace@example.com")
	if got := wire(t, h.input("createMetricAlertChannel")); got != `{"enabled":true,"name":"team","recipients":["ada@example.com","grace@example.com"],"type":"EMAIL"}` {
		t.Errorf("email: %s", got)
	}
	h.ok("alert", "channel", "create", "ops", "--url", "https://hooks.example.com/alerts")
	if got := wire(t, h.input("createMetricAlertChannel")); got != `{"enabled":true,"name":"ops","type":"WEBHOOK","url":"https://hooks.example.com/alerts"}` {
		t.Errorf("webhook: %s", got)
	}
	// The secret comes from standard input or the environment, and is not
	// printed.
	r := h.runIn("a-secret-of-16-characters\n", "alert", "channel", "create", "ops", "--url", "https://hooks.example.com/alerts", "--secret-stdin")
	h.wantCode(r, 0)
	absent(t, r.stdout+r.stderr, "a-secret-of")
	if in := h.input("createMetricAlertChannel"); in["secret"] != "a-secret-of-16-characters" {
		t.Errorf("secret from standard input: %v", in)
	}
	h.env["RSO_ALERT_CHANNEL_SECRET"], h.env["RSO_ALERT_CHANNEL_URL"] = "another-secret-of-the-environment", "https://hooks.example.com/t0ken"
	r = h.ok("alert", "channel", "create", "ops", "-o", "json")
	absent(t, r.stdout+r.stderr, "another-secret")
	if in := h.input("createMetricAlertChannel"); in["secret"] != "another-secret-of-the-environment" || in["url"] != "https://hooks.example.com/t0ken" {
		t.Errorf("secret from the environment: %v", in)
	}
	delete(h.env, "RSO_ALERT_CHANNEL_SECRET")
	delete(h.env, "RSO_ALERT_CHANNEL_URL")
	h.wantCode(h.run("alert", "channel", "create", "ops"), 2)
	h.wantCode(h.run("alert", "channel", "create", "ops", "--url", "https://hooks.example.com", "--secret-stdin"), 2)
	h.wantCode(h.run("alert", "channel", "create", "ops", "--url", "https://hooks.example.com", "--email", "ada@example.com"), 2)

	h.ok("alert", "channel", "test", "ops")
	if got := h.variables("testMetricAlertChannel"); got != `{"id":"ch-1"}` {
		t.Errorf("test: %s", got)
	}
	h.refused("deleteMetricAlertChannel", "alert", "channel", "delete", "team")
	h.ok("alert", "channel", "delete", "team", "--yes")
	if got := h.variables("deleteMetricAlertChannel"); got != `{"id":"ch-2"}` {
		t.Errorf("delete: %s", got)
	}
}

// A name two objects share is never guessed.
func TestSharedNamesAreRefused(t *testing.T) {
	h := signedIn(t)
	h.api.Fixed("metricAlertRules", []map[string]any{{"id": "ar-1", "name": "cpu"}, {"id": "ar-2", "name": "cpu"}})
	r := h.run("alert", "delete", "cpu", "--yes")
	h.wantCode(r, 2)
	contains(t, r.stderr, "give the id")
	if h.count("deleteMetricAlertRule") != 0 {
		t.Error("one of two was deleted")
	}
	h.ok("alert", "delete", "ar-2", "--yes")
}
