package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/theorigamicorporation/rso-cli/internal/cli"
)

const (
	registryHost     = "images.registry.example.com"
	registryPassword = "test-registry-password"
)

// ran is one program the CLI started in place of Docker.
type ran struct {
	name  string
	args  []string
	stdin string
}

// recordExec makes the harness record the programs the CLI runs instead of
// running them; fail, when set, is what they end with.
func recordExec(h *harness, fail error) *[]ran {
	var runs []ran
	h.exec = func(_ context.Context, stdin io.Reader, stdout, _ io.Writer, name string, args ...string) error {
		input, _ := io.ReadAll(stdin)
		runs = append(runs, ran{name: name, args: args, stdin: string(input)})
		_, _ = io.WriteString(stdout, "Login Succeeded\n")
		return fail
	}
	return &runs
}

func issueCalls(h *harness) int {
	count := 0
	for _, call := range h.api.Calls() {
		if call.Field == "issueDockerRegistryCredentials" {
			count++
		}
	}
	return count
}

// issueExpiring makes the fake issue a credential that expires after d.
func issueExpiring(h *harness, d time.Duration) {
	h.api.Fixed("issueDockerRegistryCredentials", map[string]any{
		"registry": registryHost, "username": "robot-1", "password": registryPassword,
		"expiresAt": time.Now().Add(d).UTC().Format(time.RFC3339), "pullSecretName": nil,
	})
}

func TestRegistryLoginChecksTheCommandLine(t *testing.T) {
	h := signedIn(t)
	recordExec(h, nil)
	for _, args := range [][]string{
		{"registry", "login"},
		{"registry", "login", "images", "extra"},
		{"registry", "login", "images", "--access", "admin"},
		{"registry", "login", "images", "--ttl", "4m59s"},
		{"registry", "login", "images", "--ttl", "12h1m"},
		{"registry", "login", "images", "--ttl", "5m0.5s"},
		{"registry", "login", "images", "--ttl", "soon"},
		{"registry", "login", "images", "--tool", "sh"},
	} {
		h.wantCode(h.run(args...), 2)
	}
	if issueCalls(h) != 0 {
		t.Errorf("a credential was issued for a command line that was refused")
	}
}

func TestRegistryLoginHandsThePasswordToDockerOnStdin(t *testing.T) {
	h := signedIn(t)
	runs := recordExec(h, nil)
	r := h.ok("registry", "login", "images")
	h.golden("registry-login", r.stdout)

	if len(*runs) != 1 {
		t.Fatalf("programs run: %v", *runs)
	}
	run := (*runs)[0]
	want := []string{"login", registryHost, "--username", "robot-1", "--password-stdin"}
	if run.name != "docker" || strings.Join(run.args, " ") != strings.Join(want, " ") {
		t.Errorf("ran %s %v, want docker %v", run.name, run.args, want)
	}
	if run.stdin != registryPassword {
		t.Errorf("docker's standard input was %q", run.stdin)
	}
	// The password is nowhere else: not in the arguments, not in the output.
	absent(t, strings.Join(run.args, " ")+r.stdout+r.stderr, registryPassword)
	// What Docker says is a remark, not the result.
	contains(t, r.stderr, "Login Succeeded")

	call, _ := h.api.LastCall("issueDockerRegistryCredentials")
	in := call.Variables["input"].(map[string]any)
	if in["name"] != "images" || in["access"] != "PUSH" || in["ttlSeconds"] != float64(3600) {
		t.Errorf("issueDockerRegistryCredentials input: %v", in)
	}

	// JSON output carries the registry and the expiry, never the password.
	r = h.ok("registry", "login", "images", "-o", "json")
	contains(t, r.stdout, `"expiresAt": "2026-01-02T04:04:05Z"`)
	absent(t, r.stdout+r.stderr, registryPassword)
}

func TestRegistryLoginFlags(t *testing.T) {
	h := signedIn(t)
	runs := recordExec(h, nil)
	h.ok("registry", "login", "images", "--access", "pull", "--ttl", "8h", "--tool", "podman")
	if (*runs)[0].name != "podman" {
		t.Errorf("ran %s, want podman", (*runs)[0].name)
	}
	call, _ := h.api.LastCall("issueDockerRegistryCredentials")
	in := call.Variables["input"].(map[string]any)
	if in["access"] != "PULL" || in["ttlSeconds"] != float64(28800) {
		t.Errorf("issueDockerRegistryCredentials input: %v", in)
	}
	// The limits themselves are allowed.
	h.ok("registry", "login", "images", "--ttl", "5m")
	h.ok("registry", "login", "images", "--ttl", "12h")
}

func TestRegistryLoginPrint(t *testing.T) {
	h := signedIn(t)
	runs := recordExec(h, nil)
	r := h.ok("registry", "login", "images", "--print", "-o", "json")
	var printed struct{ Registry, Username, Password, ExpiresAt string }
	if err := json.Unmarshal([]byte(r.stdout), &printed); err != nil {
		t.Fatalf("%v in %q", err, r.stdout)
	}
	if printed.Registry != registryHost || printed.Username != "robot-1" || printed.Password != registryPassword || printed.ExpiresAt == "" {
		t.Errorf("printed %+v", printed)
	}
	if len(*runs) != 0 {
		t.Errorf("--print ran %v", *runs)
	}
	// The help says what --print does to a secret.
	contains(t, h.ok("registry", "login", "--help").stdout, "THIS PRINTS A SECRET")
}

func TestRegistryLoginFailures(t *testing.T) {
	h := signedIn(t)
	recordExec(h, errors.New("exit status 1"))
	r := h.run("registry", "login", "images")
	h.wantCode(r, 1)
	contains(t, r.stderr, "docker login to "+registryHost+" failed")
	absent(t, r.stdout+r.stderr, registryPassword)
	if r.stdout != "" {
		t.Errorf("a failed sign-in printed a result: %q", r.stdout)
	}

	h.api.Fail("issueDockerRegistryCredentials", "NOT_FOUND", "no such registry")
	h.wantCode(h.run("registry", "login", "nowhere"), 4)

	h = newHarness(t)
	h.wantCode(h.run("registry", "login", "images"), 3)
}

func TestHelperArgs(t *testing.T) {
	for program, want := range map[string]string{
		"rso":                                  "get",
		"/usr/local/bin/rso":                   "get",
		"docker-credential-rso":                "docker-credential get",
		"/usr/local/bin/docker-credential-rso": "docker-credential get",
		"Docker-Credential-RSO.exe":            "docker-credential get",
	} {
		if got := strings.Join(cli.HelperArgs(program, []string{"get"}), " "); got != want {
			t.Errorf("%s: %q, want %q", program, got, want)
		}
	}
}

// Docker runs exactly "docker-credential-rso get" with the registry on
// standard input, and reads nothing but the credential from standard output.
func TestDockerCredentialGet(t *testing.T) {
	for _, server := range []string{registryHost, "https://" + registryHost, "https://" + registryHost + "/v2/", "Images.Registry.Example.com"} {
		h := signedIn(t)
		r := h.runIn(server+"\n", cli.HelperArgs("docker-credential-rso", []string{"get"})...)
		h.wantCode(r, 0)
		var got map[string]string
		if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
			t.Fatalf("%v in %q", err, r.stdout)
		}
		if len(got) != 3 || got["ServerURL"] != server || got["Username"] != "robot-1" || got["Secret"] != registryPassword {
			t.Errorf("%s: answered %v", server, got)
		}
		if r.stderr != "" {
			t.Errorf("%s: stderr %q", server, r.stderr)
		}
		// The registry is found by its address among the tenant's own.
		if _, listed := h.api.LastCall("dockerRegistries"); !listed {
			t.Errorf("%s: the registries were not listed", server)
		}
		call, _ := h.api.LastCall("issueDockerRegistryCredentials")
		in := call.Variables["input"].(map[string]any)
		if in["name"] != "images" || in["access"] != "PUSH" || in["ttlSeconds"] != float64(3600) {
			t.Errorf("%s: issueDockerRegistryCredentials input: %v", server, in)
		}
	}
}

func TestDockerCredentialGetUnknownHost(t *testing.T) {
	h := signedIn(t)
	for _, server := range []string{"registry.example.org", "https://index.example.net/v1/", "images.registry.example.com.example.org", "registry.example.com"} {
		r := h.runIn(server+"\n", "docker-credential", "get")
		h.wantCode(r, 4)
		// The words Docker takes for "nothing for this server".
		if r.stdout != "credentials not found in native keychain\n" {
			t.Errorf("%s: stdout %q", server, r.stdout)
		}
		contains(t, r.stderr, "is not a registry of this tenant")
	}
	if issueCalls(h) != 0 {
		t.Errorf("a credential was issued for a host that is no registry of the tenant")
	}
	h.wantCode(h.runIn("", "docker-credential", "get"), 2)
	h.wantCode(h.runIn("\n", "docker-credential", "get"), 2)

	h = newHarness(t)
	r := h.runIn(registryHost+"\n", "docker-credential", "get")
	h.wantCode(r, 3)
	if r.stdout != "" {
		t.Errorf("stdout without a sign-in: %q", r.stdout)
	}
}

func TestDockerCredentialAccess(t *testing.T) {
	h := signedIn(t)
	h.env["RSO_REGISTRY_ACCESS"] = "pull"
	h.wantCode(h.runIn(registryHost, "docker-credential", "get"), 0)
	call, _ := h.api.LastCall("issueDockerRegistryCredentials")
	if in := call.Variables["input"].(map[string]any); in["access"] != "PULL" {
		t.Errorf("issueDockerRegistryCredentials input: %v", in)
	}
	h.env["RSO_REGISTRY_ACCESS"] = "everything"
	h.wantCode(h.runIn(registryHost, "docker-credential", "get"), 2)
}

func TestDockerCredentialCache(t *testing.T) {
	h := signedIn(t)
	get := func() result {
		t.Helper()
		r := h.runIn(registryHost+"\n", "docker-credential", "get")
		h.wantCode(r, 0)
		return r
	}
	cacheFiles := func() []string {
		files, _ := filepath.Glob(filepath.Join(h.env["RSO_CACHE_DIR"], "registry", "*"))
		return files
	}

	// A credential good for an hour is issued once and then reused, without
	// asking the platform anything.
	issueExpiring(h, time.Hour)
	first := get()
	before := len(h.api.Calls())
	if again := get(); again.stdout != first.stdout {
		t.Errorf("the cached credential differs")
	}
	if len(h.api.Calls()) != before {
		t.Errorf("the platform was asked again despite a good cached credential")
	}
	files := cacheFiles()
	if len(files) != 1 {
		t.Fatalf("cache files: %v", files)
	}
	if info, _ := os.Stat(files[0]); info.Mode().Perm() != 0o600 {
		t.Errorf("the cached credential has mode %o, want 600", info.Mode().Perm())
	}
	if info, _ := os.Stat(filepath.Dir(files[0])); info.Mode().Perm() != 0o700 {
		t.Errorf("the cache directory has mode %o, want 700", info.Mode().Perm())
	}
	// It is written nowhere else.
	_ = filepath.WalkDir(h.dir, func(path string, entry os.DirEntry, _ error) error {
		if entry == nil || entry.IsDir() || path == files[0] {
			return nil
		}
		if raw, _ := os.ReadFile(path); strings.Contains(string(raw), registryPassword) {
			t.Errorf("the password is also in %s", path)
		}
		return nil
	})

	// Pull and push credentials are kept apart.
	h.env["RSO_REGISTRY_ACCESS"] = "pull"
	get()
	if issueCalls(h) != 2 || len(cacheFiles()) != 2 {
		t.Errorf("a push credential answered for pull: %d issued, files %v", issueCalls(h), cacheFiles())
	}
	delete(h.env, "RSO_REGISTRY_ACCESS")

	// "docker logout" forgets them.
	h.wantCode(h.runIn(registryHost+"\n", "docker-credential", "erase"), 0)
	if files := cacheFiles(); len(files) != 0 {
		t.Errorf("after erase: %v", files)
	}

	// A credential about to expire is not reused: a fresh one is issued.
	issueExpiring(h, 2*time.Minute)
	issued := issueCalls(h)
	get()
	get()
	if issueCalls(h) != issued+2 {
		t.Errorf("a credential about to expire was reused")
	}
	// One that already expired is not kept in the first place.
	issueExpiring(h, -time.Hour)
	get()
	get()
	if issueCalls(h) != issued+4 {
		t.Errorf("an expired credential was reused")
	}

	// Without the cache nothing is written.
	h.wantCode(h.runIn(registryHost+"\n", "docker-credential", "erase"), 0)
	h.env["RSO_NO_CACHE"] = "1"
	issueExpiring(h, time.Hour)
	get()
	get()
	if issueCalls(h) != issued+6 || len(cacheFiles()) != 0 {
		t.Errorf("RSO_NO_CACHE: %d issued, files %v", issueCalls(h)-issued, cacheFiles())
	}
}

func TestDockerCredentialStoreEraseList(t *testing.T) {
	h := newHarness(t)
	// None of these needs a sign-in, and none may fail a Docker command.
	r := h.runIn(`{"ServerURL":"`+registryHost+`","Username":"someone","Secret":"something"}`, "docker-credential", "store")
	h.wantCode(r, 0)
	if r.stdout != "" || r.stderr != "" {
		t.Errorf("store printed %q %q", r.stdout, r.stderr)
	}
	h.wantCode(h.runIn(registryHost+"\n", "docker-credential", "erase"), 0)
	h.wantCode(h.runIn("", "docker-credential", "erase"), 0)
	if out := h.ok("docker-credential", "list").stdout; out != "{}\n" {
		t.Errorf("list: %q", out)
	}
	if len(h.api.Calls()) != 0 {
		t.Errorf("the platform was asked: %v", h.api.Calls())
	}
	// The helper is not advertised among the commands people type.
	absent(t, h.ok("--help").stdout, "docker-credential")
	h.wantCode(h.run("docker-credential", "nonsense"), 2)
}
