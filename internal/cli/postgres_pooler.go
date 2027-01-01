package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

func (a *app) postgresVersionsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "versions",
		Short: "List the versions of PostgreSQL a new cluster can run",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			versions, err := client.ListPostgresVersions(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(versions))
			for _, v := range versions {
				rows = append(rows, []string{strconv.Itoa(v.Major), v.Version, yesNo(v.Default)})
			}
			return a.print(cmd, output.View{Data: versions, Columns: []string{"VERSION", "RELEASE", "DEFAULT"}, Rows: rows, Empty: "The platform offers no choice of versions."})
		}),
	}
}

var poolerColumns = []string{"FOR", "STATUS", "HOST", "PORT", "MODE", "POOL SIZE", "CLIENTS EACH", "INSTANCES"}

func poolerRow(p platform.PostgresPooler) []string {
	purpose := "read and write"
	if p.Type == platform.PoolerReadOnly {
		purpose = "read only"
	}
	ready := "?"
	if p.ReadyInstances != nil {
		ready = strconv.Itoa(*p.ReadyInstances)
	}
	return []string{purpose, p.Status, p.Host, strconv.Itoa(p.Port), lower(p.PoolMode), strconv.Itoa(p.PoolSize), strconv.Itoa(p.MaxClientConnections), fmt.Sprintf("%s/%d", ready, p.Instances)}
}

// poolerType is the pooler a command is about.
func poolerType(readOnly bool) string {
	if readOnly {
		return platform.PoolerReadOnly
	}
	return platform.PoolerReadWrite
}

func (a *app) postgresPoolerCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "pooler", Aliases: []string{"poolers"}, Short: "Put a connection pooler in front of a PostgreSQL cluster",
		Long: `Put a connection pooler in front of a PostgreSQL cluster, for applications that
open many connections. They connect to the pooler's host in place of the
cluster's, with the same database, user and password.

A cluster can have one pooler to read and write, which goes to the primary,
and one to read only, which goes to the other members.`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list <cluster>",
		Short: "List the connection poolers of a cluster",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			p, err := client.GetPostgresPooling(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if !p.Available && len(p.Poolers) == 0 {
				return unavailable("The platform does not offer connection poolers")
			}
			rows := make([][]string, 0, len(p.Poolers))
			for _, pooler := range p.Poolers {
				rows = append(rows, poolerRow(pooler))
			}
			if err := a.print(cmd, output.View{Data: p, Columns: poolerColumns, Rows: rows, Empty: "No connection poolers yet."}); err != nil {
				return err
			}
			a.note(cmd, "Each instance of a pooler counts as %s vCPU and %s GB of memory.", count(p.InstanceVCPU), count(p.InstanceRAMGB))
			return nil
		}),
	})

	var readOnly bool
	var mode string
	in := platform.PostgresPoolerInput{}
	set := &cobra.Command{
		Use:   "set <cluster>",
		Short: "Switch a connection pooler on, or change it; what is not given stays as it is",
		Long: `Switch a connection pooler on for a cluster, or change the one there is. What is
not given stays as it is, or for a new pooler takes the platform's default. The
database itself is not touched.

--mode session keeps a database connection for a client until it disconnects.
--mode transaction keeps it during a transaction only: it serves many more
clients, but what belongs to a session, such as SET or LISTEN, does not work.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := positive(cmd, "pool-size", "instances"); err != nil {
				return err
			}
			if cmd.Flags().Changed("mode") {
				var err error
				if in.PoolMode, err = oneOf("--mode", mode, platform.PoolSession, platform.PoolTransaction); err != nil {
					return err
				}
			}
			in.Cluster, in.Type = args[0], poolerType(readOnly)
			client, err := a.client(false)
			if err != nil {
				return err
			}
			p, err := client.SetPostgresPooler(cmd.Context(), in)
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: p, Columns: poolerColumns, Rows: [][]string{poolerRow(*p)}})
		},
	}
	set.Flags().BoolVar(&readOnly, "read-only", false, "the pooler to read only; the cluster needs two members")
	set.Flags().StringVar(&mode, "mode", "", "how long a client keeps a database connection: session or transaction")
	set.Flags().IntVar(&in.PoolSize, "pool-size", 0, "database connections each instance keeps for a user and a database")
	set.Flags().IntVar(&in.Instances, "instances", 0, "instances of the pooler, 1 to 5")
	cmd.AddCommand(set)

	var removeReadOnly, yes bool
	remove := &cobra.Command{
		Use:   "remove <cluster>",
		Short: "Switch a connection pooler off",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			which := poolerRow(platform.PostgresPooler{Type: poolerType(removeReadOnly)})[0]
			if err := a.confirm(cmd, yes, fmt.Sprintf("Switch off the %s pooler of cluster %s? Connections through it end and its host goes away.", which, args[0])); err != nil {
				return err
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			if err := client.RemovePostgresPooler(cmd.Context(), args[0], poolerType(removeReadOnly)); err != nil {
				return err
			}
			a.note(cmd, "Switched off the %s pooler of cluster %s.", which, args[0])
			return nil
		},
	}
	remove.Flags().BoolVar(&removeReadOnly, "read-only", false, "the pooler to read only")
	remove.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	cmd.AddCommand(remove)
	return cmd
}
