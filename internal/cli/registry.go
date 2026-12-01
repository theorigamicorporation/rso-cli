package cli

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
)

// The lifetimes the platform issues a registry sign-in for.
const (
	registryMinTTL     = 5 * time.Minute
	registryMaxTTL     = 12 * time.Hour
	registryDefaultTTL = time.Hour
	// A cached sign-in is used until this long before it expires, so that a
	// push that starts with it also finishes with it.
	registryCacheMargin = 5 * time.Minute
)

// credentialHelperName is the program name Docker runs for the helper "rso".
const credentialHelperName = "docker-credential-rso" //nolint:gosec // a program name, not a credential

// HelperArgs lets the binary be installed under the name Docker looks for:
// run as docker-credential-rso, the arguments are those of
// "rso docker-credential".
func HelperArgs(program string, args []string) []string {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(program)), ".exe")
	if name == credentialHelperName {
		return append([]string{"docker-credential"}, args...)
	}
	return args
}

// execute runs another program, for real unless the environment replaces it.
func (a *app) execute(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
	if a.env.Exec != nil {
		return a.env.Exec(ctx, stdin, stdout, stderr, name, args...)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return fmt.Errorf("%s was not found on the PATH", name)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

// registryAccess reads "push" or "pull".
func registryAccess(value string) (push bool, err error) {
	switch strings.ToLower(value) {
	case "push":
		return true, nil
	case "pull":
		return false, nil
	}
	return false, usagef("access is push or pull, got %q", value)
}

func registryTTL(ttl time.Duration) error {
	if ttl < registryMinTTL || ttl > registryMaxTTL {
		return usagef("--ttl is between %s and %s, got %s", registryMinTTL, registryMaxTTL, ttl)
	}
	if ttl%time.Second != 0 {
		return usagef("--ttl is in whole seconds, got %s", ttl)
	}
	return nil
}

func (a *app) registryLoginCommand() *cobra.Command {
	var access, tool string
	var ttl time.Duration
	var printOnly bool
	cmd := &cobra.Command{
		Use:   "login <registry>",
		Short: "Sign Docker in to a registry with a short-lived credential",
		Long: `Sign Docker in to a registry. Registries have no permanent passwords: this
asks the platform for a credential that expires on its own and hands it to
"docker login" on standard input, so it is never on a command line and never
printed.

  rso registry login images
  rso registry login images --access pull --ttl 8h
  rso registry login images --tool podman

When the credential expires, run the command again. To have Docker ask for a
fresh one by itself, set up the credential helper instead (see the README,
"Container registries").

--print signs nothing in. It prints the credential for another tool to use,
in the format chosen with --output. THIS PRINTS A SECRET: do not use it where
output is logged, and prefer the default wherever Docker or Podman is at hand.

  rso registry login images --print -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// The command line is checked before anything is asked of the API.
			push, err := registryAccess(access)
			if err != nil {
				return err
			}
			if err := registryTTL(ttl); err != nil {
				return err
			}
			if tool != "docker" && tool != "podman" {
				return usagef("--tool is docker or podman, got %q", tool)
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			c, err := client.IssueRegistryCredentials(cmd.Context(), args[0], push, ttl)
			if err != nil {
				return err
			}
			if c.Registry == "" || c.Username == "" || c.Password == "" {
				return errors.New("the platform returned no credential")
			}
			if printOnly {
				return a.print(cmd, output.View{Data: c, Fields: [][2]string{
					{"Registry", c.Registry}, {"Username", c.Username}, {"Password", c.Password}, {"Expires", when(c.ExpiresAt)},
				}})
			}
			// What the tool says goes to standard error: the result of this
			// command is the registry and the expiry.
			remarks := cmd.ErrOrStderr()
			err = a.execute(cmd.Context(), strings.NewReader(c.Password), remarks, remarks,
				tool, "login", c.Registry, "--username", c.Username, "--password-stdin")
			if err != nil {
				return fmt.Errorf("%s login to %s failed: %w", tool, c.Registry, err)
			}
			signedIn := struct {
				Registry  string `json:"registry"`
				Username  string `json:"username"`
				Access    string `json:"access"`
				ExpiresAt string `json:"expiresAt"`
			}{c.Registry, c.Username, strings.ToLower(access), c.ExpiresAt}
			return a.print(cmd, output.View{Data: signedIn, Fields: [][2]string{
				{"Registry", c.Registry}, {"Username", c.Username}, {"Access", signedIn.Access}, {"Expires", when(c.ExpiresAt)},
			}})
		},
	}
	cmd.Flags().StringVar(&access, "access", "push", "what the credential allows: push (upload and download) or pull (download only)")
	cmd.Flags().DurationVar(&ttl, "ttl", registryDefaultTTL, "how long the credential lasts, 5m to 12h")
	cmd.Flags().StringVar(&tool, "tool", "docker", "program to sign in: docker or podman")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print the credential, password included, instead of signing a tool in")
	return cmd
}

// helperCredential is what a Docker credential helper answers "get" with.
type helperCredential struct {
	ServerURL string `json:"ServerURL"`
	Username  string `json:"Username"`
	Secret    string `json:"Secret"`
}

// cachedRegistryCredential is a sign-in kept between Docker commands.
type cachedRegistryCredential struct {
	Username  string    `json:"username"`
	Password  string    `json:"password"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// The words Docker recognises as "this helper has nothing for that server";
// it then goes on without a credential instead of failing.
const helperNotFound = "credentials not found in native keychain"

// serverHost takes the host out of what Docker names a registry by: a bare
// host, a host with a port, or a URL.
func serverHost(server string) string {
	server = strings.TrimSpace(server)
	if strings.Contains(server, "://") {
		if parsed, err := url.Parse(server); err == nil {
			return strings.ToLower(parsed.Host)
		}
	}
	host, _, _ := strings.Cut(server, "/")
	return strings.ToLower(host)
}

// readServer reads the registry Docker asks about from standard input.
func (a *app) readServer() (server, host string, err error) {
	if a.env.In != nil {
		line, readErr := bufio.NewReader(io.LimitReader(a.env.In, 64<<10)).ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return "", "", readErr
		}
		server = strings.TrimSpace(line)
	}
	if host = serverHost(server); host == "" {
		return "", "", usagef("no registry address on standard input")
	}
	return server, host, nil
}

// registryCache is the file a registry's sign-in is kept in between Docker
// commands; empty means no cache.
func (a *app) registryCache(tenant, host string, push bool) string {
	if a.env.Getenv("RSO_NO_CACHE") != "" {
		return ""
	}
	dir := a.env.Getenv("RSO_CACHE_DIR")
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(base, "rso")
	}
	api := first(a.apiURL, a.env.Getenv("RSO_API_URL"))
	account := a.env.Getenv("RSO_SERVICE_ACCOUNT_NAME")
	sum := sha256.Sum256([]byte(strings.Join([]string{api, account, tenant, host, yesNo(push)}, "\x00")))
	return filepath.Join(dir, "registry", hex.EncodeToString(sum[:8])+".json")
}

func readRegistryCache(path string) (*cachedRegistryCredential, bool) {
	if path == "" {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var cached cachedRegistryCredential
	if json.Unmarshal(raw, &cached) != nil || cached.Username == "" || cached.Password == "" ||
		time.Until(cached.ExpiresAt) <= registryCacheMargin {
		return nil, false
	}
	return &cached, true
}

// writeRegistryCache keeps a sign-in for the next Docker command. Best
// effort: a helper that cannot write its cache still signs in.
func writeRegistryCache(path string, credential cachedRegistryCredential) {
	if path == "" {
		return
	}
	raw, err := json.Marshal(credential) //nolint:gosec // keeping the sign-in is the point; the file is private to its owner
	if err != nil {
		return
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	// Written under another name first, so a Docker command running at the
	// same time never reads half a file. CreateTemp makes it private (0600).
	file, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	_, err = file.Write(raw)
	if closeErr := file.Close(); err != nil || closeErr != nil || os.Rename(file.Name(), path) != nil {
		_ = os.Remove(file.Name())
	}
}

// helperAccess is what the helper asks for: Docker does not say whether it
// is about to push or to pull.
func (a *app) helperAccess() (bool, error) {
	value := a.env.Getenv("RSO_REGISTRY_ACCESS")
	if value == "" {
		return true, nil
	}
	push, err := registryAccess(value)
	if err != nil {
		return false, usagef("RSO_REGISTRY_ACCESS is push or pull, got %q", value)
	}
	return push, nil
}

func (a *app) dockerCredentialCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "docker-credential",
		Hidden: true,
		Short:  "The credential helper Docker runs for the tenant's registries",
		Long: `The Docker credential helper protocol, for the tenant's registries. Docker
runs it as "docker-credential-rso"; see the README, "Container registries",
for how to set it up.

"get" reads a registry address from standard input and prints a short-lived
credential for it. "store" and "list" do nothing: there is nothing to keep.
"erase" forgets the cached credential.`,
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "get",
		Short: "Print a credential for the registry named on standard input",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			server, host, err := a.readServer()
			if err != nil {
				return err
			}
			push, err := a.helperAccess()
			if err != nil {
				return err
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			cache := a.registryCache(client.Tenant(), host, push)
			credential, cached := readRegistryCache(cache)
			if !cached {
				registries, err := client.ListRegistries(cmd.Context())
				if err != nil {
					return err
				}
				name := ""
				for _, r := range registries {
					if strings.EqualFold(r.Domain, host) {
						name = r.Name
						break
					}
				}
				if name == "" {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), helperNotFound)
					return notFoundf("%s is not a registry of this tenant", host)
				}
				issued, err := client.IssueRegistryCredentials(cmd.Context(), name, push, registryDefaultTTL)
				if err != nil {
					return err
				}
				if issued.Username == "" || issued.Password == "" {
					return errors.New("the platform returned no credential")
				}
				credential = &cachedRegistryCredential{Username: issued.Username, Password: issued.Password}
				// A credential whose expiry cannot be read is used once and
				// not kept.
				if expires, err := time.Parse(time.RFC3339, issued.ExpiresAt); err == nil {
					credential.ExpiresAt = expires
					writeRegistryCache(cache, *credential)
				}
			}
			answer := helperCredential{ServerURL: server, Username: credential.Username, Secret: credential.Password}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(answer) //nolint:gosec // the credential is what Docker asked for
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "store",
		Short: "Do nothing: credentials are issued, not stored",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			// Docker sends a credential after "docker login"; it is read and
			// dropped.
			if a.env.In != nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(a.env.In, 1<<20))
			}
			return nil
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "erase",
		Short: "Forget the cached credential of the registry named on standard input",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			// Docker runs this on "docker logout". Nothing here may fail it.
			_, host, err := a.readServer()
			if err != nil {
				return nil //nolint:nilerr // nothing named, nothing to forget
			}
			client, err := a.client(false)
			if err != nil {
				return nil //nolint:nilerr // signed out: there is no cache to pick
			}
			for _, push := range []bool{true, false} {
				if cache := a.registryCache(client.Tenant(), host, push); cache != "" {
					_ = os.Remove(cache)
				}
			}
			return nil
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "Print an empty list: nothing is stored",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "{}")
			return err
		},
	})
	return cmd
}
