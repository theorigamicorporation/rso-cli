package cli_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLimitedBucketKeys(t *testing.T) {
	h := signedIn(t)
	h.golden("bucket-key-list", h.ok("bucket", "key", "list").stdout)

	contains(t, h.ok("bucket", "key", "create", "reports", "--bucket", "media", "--bucket", "uploads:write", "--bucket", "logs:read").stdout, "media:read, uploads:write, logs:read")
	if got := h.variables("createObjectStorageKey"); got != `{"buckets":[{"access":"READ","name":"media"},{"access":"WRITE","name":"uploads"},{"access":"READ","name":"logs"}],"name":"reports"}` {
		t.Errorf("createObjectStorageKey: %s", got)
	}

	// An empty variable of a script is a mistake, not a key of every bucket.
	before := h.count("createObjectStorageKey")
	for _, bucket := range []string{"", ":write", "media:admin", "media:"} {
		h.wantCode(h.run("bucket", "key", "create", "reports", "--bucket", bucket), 2)
	}
	h.wantCode(h.run("bucket", "key", "create", "reports", "--bucket", "media", "--bucket", "media:write"), 2)
	if h.count("createObjectStorageKey") != before {
		t.Error("a key was created from a bucket that was refused")
	}

	// A platform that did not limit the key: its secret is not handed out.
	h.api.Fixed("createObjectStorageKey", map[string]any{"name": "reports", "accessKeyId": "AKIAEXAMPLE", "secretAccessKey": "test-secret-access-key", "scope": nil})
	r := h.run("bucket", "key", "create", "reports", "--bucket", "media")
	h.wantCode(r, 1)
	absent(t, r.stdout+r.stderr, "test-secret-access-key")
}

func TestBucketCreate(t *testing.T) {
	h := signedIn(t)
	h.ok("bucket", "create", "media")
	if got := h.variables("createBucket"); got != `{"name":"media"}` {
		t.Errorf("createBucket: %s", got)
	}
	h.ok("bucket", "create", "media", "--object-lock")
	if got := h.variables("createBucket"); got != `{"lock":{},"name":"media"}` {
		t.Errorf("createBucket: %s", got)
	}
	h.ok("bucket", "create", "media", "--object-lock", "--retention-days", "30")
	if got := h.variables("createBucket"); got != `{"lock":{"defaultRetentionDays":30},"name":"media"}` {
		t.Errorf("createBucket: %s", got)
	}
	h.wantCode(h.run("bucket", "create", "media", "--retention-days", "30"), 2)
	h.wantCode(h.run("bucket", "create", "media", "--object-lock", "--retention-days", "0"), 2)
}

func TestBucketSettings(t *testing.T) {
	h := signedIn(t)
	h.golden("bucket-settings", h.ok("bucket", "settings", "media").stdout)

	r := h.ok("bucket", "update", "media", "--public-read", "on", "--versioning", "off", "--retention-days", "none")
	contains(t, r.stderr, "Anyone on the internet")
	for field, want := range map[string]string{
		"setBucketVersioning": `{"enabled":false,"name":"media"}`, "setBucketPublicRead": `{"name":"media","public":true}`, "setBucketDefaultRetention": `{"days":null,"name":"media"}`,
	} {
		if got := h.variables(field); got != want {
			t.Errorf("%s: %s", field, got)
		}
	}
	if h.count("setBucketLifecycleRules")+h.count("setBucketCorsRules") != 0 {
		t.Error("rules that were not given were changed")
	}

	rules := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(rules, []byte("- prefix: logs/\n  expireAfterDays: 30\n- abortUploadsAfterDays: 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.refused("setBucketLifecycleRules", "bucket", "update", "media", "--lifecycle", rules)
	h.ok("bucket", "update", "media", "--lifecycle", rules, "--yes")
	if got := h.variables("setBucketLifecycleRules"); got != `{"name":"media","rules":[{"expireAfterDays":30,"prefix":"logs/"},{"abortUploadsAfterDays":7,"prefix":""}]}` {
		t.Errorf("setBucketLifecycleRules: %s", got)
	}
	// Dropping unfinished uploads deletes no object, so nothing is asked.
	r = h.runIn(`[{"abortUploadsAfterDays": 7}]`, "bucket", "update", "media", "--lifecycle", "-")
	h.wantCode(r, 0)
	r = h.runIn(`[{"allowedOrigins": ["*"], "allowedMethods": ["GET"], "maxAgeSeconds": 0}]`, "bucket", "update", "media", "--cors", "-")
	h.wantCode(r, 0)
	if got := h.variables("setBucketCorsRules"); got != `{"name":"media","rules":[{"allowedMethods":["GET"],"allowedOrigins":["*"],"maxAgeSeconds":0}]}` {
		t.Errorf("setBucketCorsRules: %s", got)
	}
	h.ok("bucket", "update", "media", "--no-lifecycle", "--no-cors")
	if got := h.variables("setBucketLifecycleRules") + h.variables("setBucketCorsRules"); got != `{"name":"media","rules":[]}{"name":"media","rules":[]}` {
		t.Errorf("no rules: %s", got)
	}

	// Everything is checked before the first change.
	before := h.count("setBucketVersioning") + h.count("setBucketLifecycleRules")
	for _, document := range []string{"", "[]", "nonsense", `[{"expireDays": 3}]`} {
		h.wantCode(h.runIn(document, "bucket", "update", "media", "--versioning", "on", "--yes", "--lifecycle", "-"), 2)
	}
	h.wantCode(h.run("bucket", "update", "media"), 2)
	h.wantCode(h.run("bucket", "update", "media", "--versioning", "on", "--public-read", "maybe"), 2)
	h.wantCode(h.run("bucket", "update", "media", "--retention-days", "0"), 2)
	h.wantCode(h.run("bucket", "update", "media", "--lifecycle", rules, "--no-lifecycle", "--yes"), 2)
	h.wantCode(h.run("bucket", "update", "media", "--lifecycle", "missing.yaml", "--yes"), 2)
	if h.count("setBucketVersioning")+h.count("setBucketLifecycleRules") != before {
		t.Error("something was changed by a command that was refused")
	}

	// When one change fails, the remarks say what was done.
	h.api.Fail("setBucketDefaultRetention", "CONFLICT", "The bucket has no object lock")
	r = h.run("bucket", "update", "media", "--versioning", "on", "--retention-days", "3", "--public-read", "off")
	h.wantCode(r, 6)
	contains(t, r.stderr, "--versioning was applied.")
	contains(t, r.stderr, "--retention-days was not applied")
}

func TestBucketAccess(t *testing.T) {
	h := signedIn(t)
	h.golden("bucket-access-app", h.ok("bucket", "access", "get", "--app", "web").stdout)
	h.golden("bucket-access-worker", h.ok("bucket", "access", "get", "--worker", "mails").stdout)

	h.ok("bucket", "access", "enable", "--job", "nightly")
	if h.count("enableScheduledJobIdentity") != 1 || h.count("setScheduledJobIdentityBuckets") != 0 {
		t.Error("enable without buckets sets none")
	}
	h.ok("bucket", "access", "enable", "--app", "web", "media", "uploads:write")
	if got := h.variables("setAppIdentityBuckets"); h.count("enableAppIdentity") != 1 || got != `{"buckets":[{"access":"READ","name":"media"},{"access":"WRITE","name":"uploads"}],"name":"web"}` {
		t.Errorf("setAppIdentityBuckets: %s", got)
	}
	h.ok("bucket", "access", "set", "--worker", "mails", "media:read")
	if got := h.variables("setWorkerIdentityBuckets"); got != `{"buckets":[{"access":"READ","name":"media"}],"name":"mails"}` {
		t.Errorf("setWorkerIdentityBuckets: %s", got)
	}
	// Taking everything away has to be said.
	h.wantCode(h.run("bucket", "access", "set", "--worker", "mails"), 2)
	h.wantCode(h.run("bucket", "access", "set", "--worker", "mails", ""), 2)
	h.ok("bucket", "access", "set", "--worker", "mails", "--none")
	if got := h.variables("setWorkerIdentityBuckets"); got != `{"buckets":[],"name":"mails"}` {
		t.Errorf("--none: %s", got)
	}

	h.refused("disableAppIdentity", "bucket", "access", "disable", "--app", "web")
	h.ok("bucket", "access", "disable", "--app", "web", "--yes")
	h.wantCode(h.run("bucket", "access", "get"), 2)
	h.wantCode(h.run("bucket", "access", "get", "--app", "web", "--job", "nightly"), 2)
}
