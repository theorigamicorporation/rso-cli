package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

// workloadFlags say whose access to buckets a command is about.
type workloadFlags struct{ app, worker, job string }

func (f *workloadFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.app, "app", "", "the app")
	cmd.Flags().StringVar(&f.worker, "worker", "", "the worker")
	cmd.Flags().StringVar(&f.job, "job", "", "the scheduled job")
}

func (f *workloadFlags) pick() (platform.Workload, string, error) {
	var kind platform.Workload
	name, given := "", 0
	for _, choice := range []struct {
		kind platform.Workload
		name string
	}{{platform.WorkloadApp, f.app}, {platform.WorkloadWorker, f.worker}, {platform.WorkloadScheduledJob, f.job}} {
		if choice.name != "" {
			kind, name = choice.kind, choice.name
			given++
		}
	}
	if given != 1 {
		return "", "", usagef("give exactly one of --app, --worker and --job")
	}
	return kind, name, nil
}

func (a *app) printBucketAccess(cmd *cobra.Command, kind platform.Workload, name string, access *platform.BucketAccess) error {
	fields := [][2]string{{"Workload", string(kind) + " " + name}, {"Enabled", yesNo(access.Enabled)}}
	if access.Enabled {
		fields = append(fields, [2]string{"Buckets", first(bucketScope(access.Buckets), "none yet")}, [2]string{"Last used", first(when(deref(access.LastUsedAt)), "never")})
	}
	if access.Image != nil {
		fields = append(fields, [2]string{"Image", *access.Image})
	}
	if len(access.SharesVolumesWith) > 0 {
		fields = append(fields, [2]string{"Shares volumes with", strings.Join(access.SharesVolumesWith, ", ")})
	}
	return a.print(cmd, output.View{Data: access, Fields: fields})
}

const bucketAccessWhose = "(--app <app> | --worker <worker> | --job <job>)"

func (a *app) bucketAccessCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "access", Short: "Let apps, workers and scheduled jobs use buckets without an access key",
		Long: `Let an app, a worker or a scheduled job use buckets without an access key.
While it is on, S3 client libraries in the container get short-lived
credentials by themselves, for the buckets named here and no others.

  rso bucket access enable --app web media uploads:write
  rso bucket access set --app web media:write

A bucket is given as name or name:read to read and list its objects, or as
name:write to write and delete them too. Ten buckets at most.`}

	get := func() *cobra.Command {
		var whose workloadFlags
		cmd := &cobra.Command{
			Use:   "get " + bucketAccessWhose,
			Short: "Show which buckets a workload can use without a key",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				kind, name, err := whose.pick()
				if err != nil {
					return err
				}
				client, err := a.client(false)
				if err != nil {
					return err
				}
				access, err := client.GetBucketAccess(cmd.Context(), kind, name)
				if err != nil {
					return err
				}
				return a.printBucketAccess(cmd, kind, name, access)
			},
		}
		whose.register(cmd)
		return cmd
	}

	enable := func() *cobra.Command {
		var whose workloadFlags
		cmd := &cobra.Command{
			Use:   "enable " + bucketAccessWhose + " [<bucket>[:read|:write]...]",
			Short: "Turn access without a key on, and name the buckets",
			Long: `Turn access without a key on for a workload, and give it the buckets named.
Without any it can use none until "rso bucket access set" names some.

An app is deployed again and a worker's replicas are replaced; a scheduled job
has the access from its next run. It is refused while the workload sets an
access key of its own in its environment. A worker or a job needs an image
from a registry of the tenant, or one named with its digest.`,
			RunE: func(cmd *cobra.Command, args []string) error {
				kind, name, err := whose.pick()
				if err != nil {
					return err
				}
				grants, err := bucketGrants("the command", args)
				if err != nil {
					return err
				}
				client, err := a.client(false)
				if err != nil {
					return err
				}
				access, err := client.EnableBucketAccess(cmd.Context(), kind, name)
				if err != nil {
					return err
				}
				if len(grants) > 0 {
					if access, err = client.SetBucketAccess(cmd.Context(), kind, name, grants); err != nil {
						a.note(cmd, `Access is on, but the buckets were not set: try again with "rso bucket access set".`)
						return err
					}
				}
				return a.printBucketAccess(cmd, kind, name, access)
			},
		}
		whose.register(cmd)
		return cmd
	}

	set := func() *cobra.Command {
		var whose workloadFlags
		var none bool
		cmd := &cobra.Command{
			Use:   "set " + bucketAccessWhose + " (<bucket>[:read|:write]... | --none)",
			Short: "Replace the buckets a workload can use",
			Long: `Replace the buckets a workload can use: those not named are taken away. --none
takes all away and leaves the access on.

Nothing is deployed again. A running workload can use a bucket that was added
within 30 minutes, or at once when it restarts; one that was taken away keeps
working for up to 30 minutes.`,
			RunE: func(cmd *cobra.Command, args []string) error {
				kind, name, err := whose.pick()
				if err != nil {
					return err
				}
				if none == (len(args) > 0) {
					return usagef("give the buckets, or --none to take all away")
				}
				grants, err := bucketGrants("the command", args)
				if err != nil {
					return err
				}
				client, err := a.client(false)
				if err != nil {
					return err
				}
				access, err := client.SetBucketAccess(cmd.Context(), kind, name, grants)
				if err != nil {
					return err
				}
				return a.printBucketAccess(cmd, kind, name, access)
			},
		}
		whose.register(cmd)
		cmd.Flags().BoolVar(&none, "none", false, "take all buckets away")
		return cmd
	}

	disable := func() *cobra.Command {
		var whose workloadFlags
		var yes bool
		cmd := &cobra.Command{
			Use:   "disable " + bucketAccessWhose,
			Short: "Turn access without a key off",
			Long: `Turn access without a key off. An app is deployed again and a worker's replicas
are replaced without it. Credentials the workload holds keep working for up to
30 minutes. Older revisions of an app that ran with the access can no longer
start, so it cannot be rolled back to them.`,
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				kind, name, err := whose.pick()
				if err != nil {
					return err
				}
				question := "Take the access to buckets from " + string(kind) + " " + name + "?"
				if kind == platform.WorkloadApp {
					question += " Older revisions that ran with it can no longer start."
				}
				if err := a.confirm(cmd, yes, question); err != nil {
					return err
				}
				client, err := a.client(false)
				if err != nil {
					return err
				}
				access, err := client.DisableBucketAccess(cmd.Context(), kind, name)
				if err != nil {
					return err
				}
				return a.printBucketAccess(cmd, kind, name, access)
			},
		}
		whose.register(cmd)
		cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
		return cmd
	}

	cmd.AddCommand(get(), enable(), set(), disable())
	return cmd
}
