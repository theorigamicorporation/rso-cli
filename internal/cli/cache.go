package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var cacheColumns = []string{"NAME", "STATUS", "VERSION", "MEMORY", "USABLE", "EVICTION", "DATA KEPT", "CREATED"}

func cacheRow(c platform.Cache) []string {
	return []string{c.Name, c.Status, c.Version, strconv.Itoa(c.MemoryMB) + " MB", strconv.Itoa(c.UsableMemoryMB) + " MB", lower(c.EvictionPolicy), yesNo(c.Persistent), when(c.CreatedAt)}
}

func cacheFields(c *platform.Cache) [][2]string {
	kept := "no, a restart empties it"
	if c.Persistent {
		kept = "yes"
		if c.DiskGB != nil {
			kept += ", on a disk of " + strconv.Itoa(*c.DiskGB) + " GB"
		}
	}
	return [][2]string{
		{"Name", c.Name}, {"Status", c.Status}, {"Message", c.StatusMessage}, {"Version", c.Version},
		{"Memory", fmt.Sprintf("%d MB, %d MB usable", c.MemoryMB, c.UsableMemoryMB)}, {"CPU", count(c.VCPU)},
		{"Eviction", lower(c.EvictionPolicy)}, {"Data kept", kept},
		{"Host", c.Host}, {"Port", strconv.Itoa(c.Port)}, {"Username", c.Username},
		{"Secret", fmt.Sprintf("%s (%s: the whole URL, %s: the password)", c.SecretName, c.URLKey, c.PasswordKey)},
		{"Created", when(c.CreatedAt)},
	}
}

// cacheWithMemory is a cache with what it uses now, when that is known.
type cacheWithMemory struct {
	*platform.Cache
	Memory *platform.CacheMemory `json:"memory"`
}

// evictionPolicies are all there are; the platform's options say which are
// offered.
var evictionPolicies = []string{
	platform.EvictAllKeysLRU, platform.EvictAllKeysLFU, platform.EvictAllKeysRandom, platform.EvictVolatileLRU,
	platform.EvictVolatileLFU, platform.EvictVolatileRandom, platform.EvictVolatileTTL, platform.EvictNothing,
}

func (a *app) cacheCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "cache", Aliases: []string{"caches"}, Short: "Manage in-memory caches that speak the Redis protocol",
		Long: `Manage in-memory caches that speak the Redis protocol, for the apps, workers
and scheduled jobs of the tenant.

A cache is one instance without a stand-in and without backups: it cannot be
reached while it restarts, and it is empty afterwards unless it was created
with --keep-data. Its password is in a secret of the tenant; "rso cache get"
names the secret and its keys, never the password:

  rso cache create sessions --memory 256
  rso app deploy web --secret-env REDIS_URL=<secret>:url`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List caches",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			caches, err := client.ListCaches(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(caches))
			for _, c := range caches {
				rows = append(rows, cacheRow(c))
			}
			return a.print(cmd, output.View{Data: caches, Columns: cacheColumns, Rows: rows, Empty: "No caches yet."})
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "get <cache>",
		Short: "Show a cache, how to reach it and the memory it uses",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			c, err := client.GetCache(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			// The cache is worth showing without the measurement.
			memory, err := client.GetCacheMemory(cmd.Context(), args[0])
			if err != nil {
				memory = nil
			}
			used := "unknown"
			if memory != nil && memory.UsedMB != nil {
				used = strconv.FormatFloat(*memory.UsedMB, 'f', 1, 64) + " MB"
			}
			fields := append(cacheFields(c), [2]string{"Memory in use", used})
			return a.print(cmd, output.View{Data: cacheWithMemory{c, memory}, Fields: fields})
		}),
	})

	cmd.AddCommand(a.cacheOptionsCommand(), a.cacheCreateCommand(), a.cacheUpdateCommand())

	var restartYes bool
	restart := &cobra.Command{
		Use:   "restart <cache>",
		Short: "Restart a cache; without its data kept that empties it",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			if err := a.confirmCacheRestart(cmd, client, args[0], restartYes, "Restart cache %s?"); err != nil {
				return err
			}
			c, err := client.RestartCache(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: c, Fields: cacheFields(c)})
		}),
	}
	restart.Flags().BoolVarP(&restartYes, "yes", "y", false, "do not ask for confirmation")
	cmd.AddCommand(restart)

	var rotateYes bool
	rotate := &cobra.Command{
		Use:   "rotate-password <cache>",
		Short: "Give a cache a new password and restart it",
		Long: `Give a cache a new password, write it to the cache's secret and restart the
cache; without its data kept that empties it. The old password stops working.

Workloads read a secret when they start: restart your workers and deploy your
apps again afterwards. The password is not printed.`,
		Args: cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			c, err := client.GetCache(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			question := "Give cache " + args[0] + " a new password? Workloads with the old one lose their connection."
			if !c.Persistent {
				question += " All its data is lost."
			}
			if err := a.confirm(cmd, rotateYes, question); err != nil {
				return err
			}
			if c, err = client.RotateCachePassword(cmd.Context(), args[0]); err != nil {
				return err
			}
			a.note(cmd, "The new password is in secret %s. Restart the workers and deploy the apps that use it.", c.SecretName)
			return a.print(cmd, output.View{Data: c, Fields: cacheFields(c)})
		}),
	}
	rotate.Flags().BoolVarP(&rotateYes, "yes", "y", false, "do not ask for confirmation")
	cmd.AddCommand(rotate)

	cmd.AddCommand(a.deleteCommand("delete <cache>", "Delete a cache, its data and its secret",
		"Delete cache %s, its data and its secret?", "Deleted cache %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			return client.DeleteCache(cmd.Context(), args[0])
		})))
	return cmd
}

// confirmCacheRestart asks before a restart that loses data. One that keeps
// its data restarts without a question.
func (a *app) confirmCacheRestart(cmd *cobra.Command, client *platform.Client, name string, yes bool, question string) error {
	if yes {
		return nil
	}
	c, err := client.GetCache(cmd.Context(), name)
	if err != nil || c.Persistent {
		return err
	}
	return a.confirm(cmd, yes, fmt.Sprintf(question, name)+" It restarts and all its data is lost.")
}

func (a *app) cacheOptionsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "options",
		Short: "Show the memory sizes, versions and eviction policies on offer",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			o, err := client.GetCacheOptions(cmd.Context())
			if err != nil {
				return err
			}
			if !o.Available {
				return unavailable("The platform does not offer caches in this region")
			}
			rows := make([][]string, 0, len(o.Sizes))
			for _, s := range o.Sizes {
				rows = append(rows, []string{strconv.Itoa(s.MemoryMB) + " MB", count(s.VCPU), strconv.Itoa(s.UsableMemoryMB) + " MB",
					strconv.Itoa(s.UsableMemoryMBPersistent) + " MB", strconv.Itoa(s.MinDiskGB) + " GB"})
			}
			versions := make([]string, 0, len(o.Versions))
			for _, v := range o.Versions {
				text := strconv.Itoa(v.MajorVersion) + " (" + v.Version + ")"
				if v.IsDefault {
					text += " by default"
				}
				versions = append(versions, text)
			}
			policies := make([]string, 0, len(o.EvictionPolicies))
			for _, policy := range o.EvictionPolicies {
				policies = append(policies, lower(policy))
			}
			if err := a.print(cmd, output.View{Data: o, Columns: []string{"MEMORY", "CPU", "USABLE", "USABLE WITH DATA KEPT", "SMALLEST DISK"}, Rows: rows}); err != nil {
				return err
			}
			a.note(cmd, "Versions: %s.", strings.Join(versions, ", "))
			a.note(cmd, "Eviction policies: %s (%s by default).", strings.Join(policies, ", "), lower(o.DefaultEvictionPolicy))
			return nil
		}),
	}
}

func (a *app) cacheCreateCommand() *cobra.Command {
	in := platform.CacheInput{}
	var eviction string
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "create <cache> --memory <MB>",
		Short: "Create a cache",
		Long: `Create a cache of one of the memory sizes of "rso cache options". Only the
memory and the eviction policy can be changed later.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if in.MemoryMB <= 0 {
				return usagef(`--memory is required: see "rso cache options"`)
			}
			if err := positive(cmd, "version", "disk"); err != nil {
				return err
			}
			if in.DiskGB != 0 && !in.Persistent {
				return usagef("--disk only applies with --keep-data")
			}
			var err error
			if cmd.Flags().Changed("eviction") {
				if in.EvictionPolicy, err = oneOf("--eviction", eviction, evictionPolicies...); err != nil {
					return err
				}
			}
			in.Name = args[0]
			client, err := a.client(false)
			if err != nil {
				return err
			}
			c, err := client.CreateCache(cmd.Context(), in)
			if err != nil {
				if platform.IsRetryable(err) {
					a.note(cmd, "This passes by itself: run the command again in a minute.")
				}
				return err
			}
			if wait {
				a.note(cmd, "Waiting for cache %s to be ready...", args[0])
				if c, err = client.WaitCacheReady(cmd.Context(), args[0], a.waitOptions(timeout)); err != nil {
					return err
				}
			}
			return a.print(cmd, output.View{Data: c, Fields: cacheFields(c)})
		},
	}
	flags := cmd.Flags()
	flags.IntVar(&in.MemoryMB, "memory", 0, "memory in MB, one of the sizes on offer")
	flags.IntVar(&in.MajorVersion, "version", 0, "major version (default: the platform's)")
	flags.StringVar(&eviction, "eviction", "", "what is dropped when the cache is full, for example allkeys-lru or noeviction (default: the platform's)")
	flags.BoolVar(&in.Persistent, "keep-data", false, "keep the data on a disk, so that a restart does not empty the cache")
	flags.IntVar(&in.DiskGB, "disk", 0, "with --keep-data: size of the disk in GB (default: the smallest for the memory)")
	waitFlags(cmd, &wait, &timeout, "wait until the cache is ready", 5*time.Minute)
	return cmd
}

func (a *app) cacheUpdateCommand() *cobra.Command {
	in := platform.CacheUpdate{}
	var eviction string
	var yes bool
	cmd := &cobra.Command{
		Use:   "update <cache>",
		Short: "Change the memory or the eviction policy of a cache and restart it",
		Long: `Change the memory or the eviction policy of a cache; what is not given stays
as it is. The cache restarts: without its data kept that empties it, and the
command asks first.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !changed(cmd, "memory", "eviction") {
				return usagef("nothing to change: give --memory or --eviction")
			}
			err := positive(cmd, "memory")
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("eviction") {
				if in.EvictionPolicy, err = oneOf("--eviction", eviction, evictionPolicies...); err != nil {
					return err
				}
			}
			in.Name = args[0]
			client, err := a.client(false)
			if err != nil {
				return err
			}
			if err := a.confirmCacheRestart(cmd, client, args[0], yes, "Change cache %s?"); err != nil {
				return err
			}
			c, err := client.UpdateCache(cmd.Context(), in)
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: c, Fields: cacheFields(c)})
		},
	}
	cmd.Flags().IntVar(&in.MemoryMB, "memory", 0, "memory in MB, one of the sizes on offer")
	cmd.Flags().StringVar(&eviction, "eviction", "", "what is dropped when the cache is full, for example allkeys-lru or noeviction")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}
