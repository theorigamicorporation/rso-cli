package cli

import (
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

func (a *app) kubernetesOptionsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "options",
		Short: "Show the Kubernetes versions on offer",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			o, err := client.GetKubernetesOptions(cmd.Context())
			if err != nil {
				return err
			}
			if !o.Available {
				return unavailable("The platform does not offer Kubernetes clusters in this region")
			}
			return a.print(cmd, output.View{Data: o, Fields: [][2]string{
				{"Versions", strings.Join(o.Versions, ", ")}, {"Default version", deref(o.DefaultVersion)}, {"Autoscaled pools", yesNo(o.AutoscalerAvailable)},
			}})
		}),
	}
}

// poolSpec parses a pool as name=workers,nodes=2,cpus=4,memory=8,disk=50 with
// an optional min and max.
func poolSpec(text string) (platform.NodePool, error) {
	pool := platform.NodePool{}
	bounds := platform.PoolAutoscaling{}
	numbers := map[string]*int{"nodes": &pool.Replicas, "cpus": &pool.VCPU, "memory": &pool.RAMGB, "disk": &pool.DiskGB, "min": &bounds.MinReplicas, "max": &bounds.MaxReplicas}
	given := map[string]bool{}
	for _, part := range strings.Split(text, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		if given[key] {
			return pool, usagef("--pool says %s twice: %q", key, text)
		}
		given[key] = true
		if key == "name" {
			pool.Name = value
			continue
		}
		into, known := numbers[key]
		if !known {
			return pool, usagef("--pool knows name, nodes, cpus, memory, disk, min and max, got %q", part)
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return pool, usagef("--pool takes %s as a number, got %q", key, part)
		}
		*into = n
	}
	if pool.Name == "" {
		return pool, usagef("--pool needs a name: %q", text)
	}
	return finishPool(pool, given["min"] || given["max"], given["nodes"], bounds)
}

// finishPool checks the sizes of a pool and settles how many nodes it starts
// with: what was said, else the lower bound of an autoscaled pool.
func finishPool(pool platform.NodePool, autoscaled, nodes bool, bounds platform.PoolAutoscaling) (platform.NodePool, error) {
	if pool.VCPU == 0 || pool.RAMGB == 0 || pool.DiskGB == 0 {
		return pool, usagef("pool %s needs the size of its nodes: cpus, memory and disk", pool.Name)
	}
	if !autoscaled {
		if !nodes {
			return pool, usagef("pool %s needs the number of its nodes", pool.Name)
		}
		return pool, nil
	}
	if err := checkBounds(bounds); err != nil {
		return pool, err
	}
	if !nodes {
		pool.Replicas = bounds.MinReplicas
	}
	pool.Autoscaling = &bounds
	return pool, nil
}

func checkBounds(bounds platform.PoolAutoscaling) error {
	if bounds.MinReplicas < 0 || bounds.MaxReplicas < 1 || bounds.MinReplicas > bounds.MaxReplicas {
		return usagef("an autoscaled pool needs a smallest (min) and a largest (max) number of nodes")
	}
	return nil
}

func (a *app) kubernetesCreateCommand() *cobra.Command {
	var in platform.KubernetesClusterInput
	var control platform.ControlPlane
	var pools []string
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "create <cluster> --pool name=<pool>,nodes=<n>,cpus=<n>,memory=<GB>,disk=<GB>",
		Short: "Create a Kubernetes cluster",
		Long: `Create a Kubernetes cluster on the tenant's private network. It takes several
minutes; --wait waits for it.

Each --pool is a group of identical worker nodes. With min and max the pool is
sized by its load:

  rso kubernetes create production --control-plane-nodes 3 \
    --pool name=workers,nodes=2,cpus=4,memory=8,disk=50 \
    --pool name=batch,min=0,max=5,cpus=8,memory=16,disk=100

The nodes are instances: they count against the quotas of the tenant and are
metered as long as they exist.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(pools) == 0 {
				return usagef("--pool is required: the worker nodes of the cluster")
			}
			for _, text := range pools {
				pool, err := poolSpec(text)
				if err != nil {
					return err
				}
				in.Pools = append(in.Pools, pool)
			}
			sizes := []string{"control-plane-nodes", "control-plane-cpus", "control-plane-memory", "control-plane-disk"}
			if err := positive(cmd, sizes...); err != nil {
				return err
			}
			if changed(cmd, sizes...) {
				in.ControlPlane = &control
			}
			in.Name = args[0]
			client, err := a.client(false)
			if err != nil {
				return err
			}
			k, err := client.CreateKubernetesCluster(cmd.Context(), in)
			if err != nil {
				return err
			}
			if wait {
				a.note(cmd, "Waiting for cluster %s to be ready...", args[0])
				if k, err = client.WaitKubernetesClusterReady(cmd.Context(), args[0], a.waitOptions(timeout)); err != nil {
					return err
				}
			}
			return a.print(cmd, kubernetesView(k))
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&in.Version, "version", "", `Kubernetes version, see "rso kubernetes options" (default: the platform's)`)
	flags.StringArrayVar(&pools, "pool", nil, "worker nodes, as name=workers,nodes=2,cpus=4,memory=8,disk=50 (repeatable)")
	flags.IntVar(&control.Replicas, "control-plane-nodes", 0, "1, or 3 to keep the API up when a node is lost (default: the platform's)")
	flags.IntVar(&control.VCPU, "control-plane-cpus", 0, "CPUs of each control plane node (default: the platform's)")
	flags.IntVar(&control.RAMGB, "control-plane-memory", 0, "memory of each control plane node in GB (default: the platform's)")
	flags.IntVar(&control.DiskGB, "control-plane-disk", 0, "disk of each control plane node in GB (default: the platform's)")
	waitFlags(cmd, &wait, &timeout, "wait until the cluster is ready", 30*time.Minute)
	return cmd
}

func (a *app) kubernetesUpgradeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "upgrade <cluster> <version>",
		Short: "Move a cluster to a newer Kubernetes version",
		Long: `Move a cluster to a newer Kubernetes version, one minor version at a time. The
control plane goes first, then the pools; the nodes are replaced one at a
time. There is no way back to an older version.`,
		Args: cobra.ExactArgs(2),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			k, err := client.UpgradeKubernetesCluster(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}
			return a.print(cmd, kubernetesView(k))
		}),
	}
}

func (a *app) kubernetesPoolCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "pool", Aliases: []string{"pools"}, Short: "Add, size and remove the pools of worker nodes of a cluster"}

	var pool platform.NodePool
	var bounds platform.PoolAutoscaling
	add := &cobra.Command{
		Use:   "add <cluster> <pool> (--nodes <n> | --min <n> --max <n>) --cpus <n> --memory <GB> --disk <GB>",
		Short: "Add a pool of worker nodes",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			pool.Name = args[1]
			finished, err := finishPool(pool, changed(cmd, "min", "max"), cmd.Flags().Changed("nodes"), bounds)
			if err != nil {
				return err
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			k, err := client.AddNodePool(cmd.Context(), args[0], finished)
			if err != nil {
				return err
			}
			return a.print(cmd, kubernetesView(k))
		},
	}
	add.Flags().IntVar(&pool.Replicas, "nodes", 0, "number of nodes; of an autoscaled pool, how many it starts with (default: --min)")
	add.Flags().IntVar(&pool.VCPU, "cpus", 0, "CPUs of each node")
	add.Flags().IntVar(&pool.RAMGB, "memory", 0, "memory of each node in GB")
	add.Flags().IntVar(&pool.DiskGB, "disk", 0, "disk of each node in GB")
	add.Flags().IntVar(&bounds.MinReplicas, "min", 0, "smallest number of nodes of an autoscaled pool")
	add.Flags().IntVar(&bounds.MaxReplicas, "max", 0, "largest number of nodes of an autoscaled pool")
	cmd.AddCommand(add)

	cmd.AddCommand(&cobra.Command{
		Use:   "scale <cluster> <pool> <nodes>",
		Short: "Set the number of nodes of a pool",
		Long: `Set the number of nodes of a pool. Workloads of nodes that go move to those that
stay, where there is room. A pool that is autoscaled sizes itself: see "rso
kubernetes pool autoscale".`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			nodes, err := strconv.Atoi(args[2])
			if err != nil || nodes < 0 {
				return usagef("the number of nodes is a whole number, got %q", args[2])
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			k, err := client.ScaleNodePool(cmd.Context(), args[0], args[1], nodes)
			if err != nil {
				return err
			}
			return a.print(cmd, kubernetesView(k))
		},
	}, a.poolAutoscaleCommand())

	cmd.AddCommand(a.deleteCommand("remove <cluster> <pool>", "Remove a pool and its nodes",
		"Remove pool %[2]s of cluster %[1]s and its nodes? Its workloads move where there is room, and what is on the nodes' disks is lost.", "Removing pool %[2]s of cluster %[1]s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			_, err := client.RemoveNodePool(cmd.Context(), args[0], args[1])
			return err
		})))
	return cmd
}

func (a *app) poolAutoscaleCommand() *cobra.Command {
	var bounds platform.PoolAutoscaling
	var off bool
	cmd := &cobra.Command{
		Use:   "autoscale <cluster> <pool> (--min <n> --max <n> | --off)",
		Short: "Let a pool follow its load between two numbers of nodes",
		Long: `Let a pool follow its load between two numbers of nodes, or change them. The
quota is checked for the largest number. --off keeps the nodes the pool has
then.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			wanted := &bounds
			switch {
			case off && changed(cmd, "min", "max"):
				return usagef("give either --min and --max or --off")
			case off:
				wanted = nil
			case !cmd.Flags().Changed("min") || !cmd.Flags().Changed("max"):
				return usagef("--min and --max are required, or --off")
			default:
				if err := checkBounds(bounds); err != nil {
					return err
				}
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			k, err := client.SetNodePoolAutoscaling(cmd.Context(), args[0], args[1], wanted)
			if err != nil {
				return err
			}
			if wanted != nil {
				// The bounds are stored either way; say so where nothing acts on them.
				if o, err := client.GetKubernetesOptions(cmd.Context()); err == nil && !o.AutoscalerAvailable {
					a.note(cmd, "Nothing changes the number of nodes here yet: this region has no autoscaler. The bounds are stored, and the quota is held for %d nodes.", bounds.MaxReplicas)
				}
			}
			return a.print(cmd, kubernetesView(k))
		},
	}
	cmd.Flags().IntVar(&bounds.MinReplicas, "min", 0, "smallest number of nodes")
	cmd.Flags().IntVar(&bounds.MaxReplicas, "max", 0, "largest number of nodes")
	cmd.Flags().BoolVar(&off, "off", false, "keep the number of nodes fixed again")
	return cmd
}
