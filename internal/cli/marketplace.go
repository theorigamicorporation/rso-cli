package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var marketplaceColumns = []string{"ID", "NAME", "APP", "PLAN", "STATE", "HEALTH", "URL", "CREATED"}

func marketplaceRow(i platform.MarketplaceInstance) []string {
	return []string{i.ID, i.Slug, i.App, i.Plan, i.State, i.Health, i.URL, when(i.CreatedAt)}
}

func marketplaceView(i *platform.MarketplaceInstance) output.View {
	storage, users := "", ""
	if i.StorageUsedBytes != nil {
		storage = bytesize(*i.StorageUsedBytes)
		if i.StorageLimitBytes != nil {
			storage += " of " + bytesize(*i.StorageLimitBytes)
		}
	}
	if i.UserCount != nil {
		users = fmt.Sprint(*i.UserCount)
	}
	fields := [][2]string{
		{"ID", i.ID}, {"Name", i.Slug}, {"App", i.App}, {"Version", i.Version}, {"Plan", i.Plan}, {"State", i.State}, {"Health", i.Health},
		{"Message", deref(i.StatusMessage)}, {"URL", i.URL}, {"Own domains", strings.Join(i.CustomDomains, ", ")},
		{"Administrator", i.AdminEmail}, {"Storage", storage}, {"Users", users}, {"Created", when(i.CreatedAt)},
	}
	if i.TerminatedAt != nil {
		fields = append(fields, [2]string{"Terminated", when(*i.TerminatedAt)}, [2]string{"Deleted with its data", when(deref(i.DeleteAfter))})
	}
	return output.View{Data: i, Fields: fields}
}

// findMarketplaceInstance takes an instance by its id or by its name, the
// first part of its address.
func findMarketplaceInstance(ctx context.Context, client *platform.Client, ref string) (*platform.MarketplaceInstance, error) {
	instances, err := client.ListMarketplaceInstances(ctx)
	if err != nil {
		return nil, err
	}
	return pick(instances, "marketplace instance", ref,
		func(i platform.MarketplaceInstance) string { return i.ID }, func(i platform.MarketplaceInstance) string { return i.Slug })
}

// onMarketplaceInstance is a command body that changes the instance named in
// its first argument and prints it.
func (a *app) onMarketplaceInstance(change func(cmd *cobra.Command, client *platform.Client, id string, args []string) (*platform.MarketplaceInstance, error)) func(*cobra.Command, []string) error {
	return a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
		found, err := findMarketplaceInstance(cmd.Context(), client, args[0])
		if err != nil {
			return err
		}
		instance, err := change(cmd, client, found.ID, args)
		if err != nil {
			return err
		}
		return a.print(cmd, marketplaceView(instance))
	})
}

func (a *app) marketplaceCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "marketplace", Short: "Run ready-made apps the platform installs and keeps up to date",
		Long: `Run ready-made apps as instances of your own. The platform installs them and
keeps them up to date. It does not back them up: keep a copy of anything you
cannot afford to lose.`}

	cmd.AddCommand(&cobra.Command{
		Use:   "apps",
		Short: "List the apps on offer and their plans",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			apps, err := client.ListMarketplaceApps(cmd.Context())
			if err != nil {
				return err
			}
			var rows [][]string
			for _, app := range apps {
				for _, plan := range app.Plans {
					storage, users := "", "unlimited"
					if plan.StorageBytes != nil {
						storage = bytesize(*plan.StorageBytes)
					}
					if plan.UserLimit != nil {
						users = fmt.Sprintf("up to %d", *plan.UserLimit)
					}
					rows = append(rows, []string{app.ID, plan.ID, storage, users, app.DefaultVersion, yesNo(app.SelfServiceInstall), app.Description})
				}
			}
			return a.print(cmd, output.View{Data: apps, Columns: []string{"APP", "PLAN", "STORAGE", "USERS", "VERSION", "INSTALL YOURSELF", "DESCRIPTION"}, Rows: rows, Empty: "No marketplace apps are offered here."})
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the tenant's instances",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			instances, err := client.ListMarketplaceInstances(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(instances))
			for _, i := range instances {
				rows = append(rows, marketplaceRow(i))
			}
			return a.print(cmd, output.View{Data: instances, Columns: marketplaceColumns, Rows: rows, Empty: "No marketplace instances yet."})
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "get <instance>",
		Short: "Show an instance, by id or name",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			i, err := findMarketplaceInstance(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, marketplaceView(i))
		}),
	})

	var in platform.MarketplaceInstallInput
	var wait bool
	var timeout time.Duration
	install := &cobra.Command{
		Use:   "install <app> --plan <plan> --admin-email <address>",
		Short: "Install an app",
		Long: `Install an app of "rso marketplace apps". It is ready in about ten minutes;
--wait waits for it. The administrator gets an email with a link to set the
password: none is shown here.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if in.Plan == "" || in.AdminEmail == "" {
				return usagef(`--plan (see "rso marketplace apps") and --admin-email are required`)
			}
			in.App = args[0]
			client, err := a.client(false)
			if err != nil {
				return err
			}
			i, err := client.InstallMarketplaceApp(cmd.Context(), in)
			if err != nil {
				return err
			}
			if wait {
				a.note(cmd, "Waiting for instance %s to be ready...", i.ID)
				if i, err = client.WaitMarketplaceInstanceReady(cmd.Context(), i.ID, a.waitOptions(timeout)); err != nil {
					return err
				}
			}
			return a.print(cmd, marketplaceView(i))
		},
	}
	install.Flags().StringVar(&in.Plan, "plan", "", "plan of the app, its size")
	install.Flags().StringVar(&in.AdminEmail, "admin-email", "", "address of the instance's administrator")
	install.Flags().StringVar(&in.Slug, "name", "", "first part of the instance's address (default: its id)")
	waitFlags(install, &wait, &timeout, "wait until the instance is ready", 30*time.Minute)
	cmd.AddCommand(install)

	cmd.AddCommand(&cobra.Command{
		Use:   "plan <instance> <plan>",
		Short: "Move an instance to another plan",
		Long:  "Move an instance to another plan. A plan with less storage than the instance\nuses is refused.",
		Args:  cobra.ExactArgs(2),
		RunE: a.onMarketplaceInstance(func(cmd *cobra.Command, client *platform.Client, id string, args []string) (*platform.MarketplaceInstance, error) {
			return client.ChangeMarketplacePlan(cmd.Context(), id, args[1])
		}),
	})

	domain := &cobra.Command{Use: "domain", Aliases: []string{"domains"}, Short: "Let an instance answer at hosts of your own"}
	domain.AddCommand(&cobra.Command{
		Use:   "attach <instance> <host>",
		Short: "Let an instance answer at a host under a domain you verified",
		Long:  "Let an instance answer at a host at or below a domain of the tenant that is\nverified (see \"rso domain\").",
		Args:  cobra.ExactArgs(2),
		RunE: a.onMarketplaceInstance(func(cmd *cobra.Command, client *platform.Client, id string, args []string) (*platform.MarketplaceInstance, error) {
			return client.AttachMarketplaceDomain(cmd.Context(), id, strings.ToLower(args[1]))
		}),
	}, a.deleteCommand("detach <instance> <host>", "Stop an instance from answering at a host",
		"Detach %[2]s from instance %[1]s? It no longer answers there.", "Detached %[2]s from instance %[1]s.",
		a.onMarketplaceInstance(func(cmd *cobra.Command, client *platform.Client, id string, args []string) (*platform.MarketplaceInstance, error) {
			return client.DetachMarketplaceDomain(cmd.Context(), id, strings.ToLower(args[1]))
		})))
	cmd.AddCommand(domain, a.marketplaceTerminateCommand())

	cmd.AddCommand(&cobra.Command{
		Use:   "restore <instance>",
		Short: "Bring a terminated instance back with its data",
		Args:  cobra.ExactArgs(1),
		RunE: a.onMarketplaceInstance(func(cmd *cobra.Command, client *platform.Client, id string, _ []string) (*platform.MarketplaceInstance, error) {
			return client.RestoreMarketplaceInstance(cmd.Context(), id)
		}),
	})
	return cmd
}

func (a *app) marketplaceTerminateCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "terminate <instance>",
		Short: "Stop an instance for good; its data is deleted some time later",
		Long: `Stop an instance for good. It stops at once. No backup is taken: its data is
kept as it is until the date the command prints, usually 30 days later, and
"rso marketplace restore" brings the instance back until then. After that it is
deleted and nothing can.`,
		Args: cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			found, err := findMarketplaceInstance(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf("Terminate the %s instance %s (%s)? It stops at once and no backup is taken. It can be restored for a limited time, usually 30 days; then its data is deleted.", found.App, found.Slug, found.URL)
			if err := a.confirm(cmd, yes, question); err != nil {
				return err
			}
			i, err := client.TerminateMarketplaceInstance(cmd.Context(), found.ID)
			if err != nil {
				return err
			}
			until := ""
			if i.DeleteAfter != nil {
				until = " until " + when(*i.DeleteAfter) + " UTC"
			}
			a.note(cmd, `Terminated instance %s. "rso marketplace restore %s" brings it back%s; after that its data is deleted. There is no backup.`, i.Slug, i.ID, until)
			return a.print(cmd, marketplaceView(i))
		}),
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}
