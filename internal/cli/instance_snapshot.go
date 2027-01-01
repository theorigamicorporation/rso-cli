package cli

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

// finishTask ends a command that started a background task: it waits for the
// task and says so, or prints the task's id.
func (a *app) finishTask(cmd *cobra.Command, client *platform.Client, task string, wait bool, timeout time.Duration, doing, done string) error {
	if !wait {
		a.note(cmd, "%s in the background; --wait waits for it.", doing)
		return a.printTask(cmd, task)
	}
	a.note(cmd, "%s...", doing)
	if err := a.waitForTask(cmd.Context(), client, task, timeout); err != nil {
		return err
	}
	a.note(cmd, "%s", done)
	return nil
}

func (a *app) instanceSnapshotCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "snapshot", Aliases: []string{"snapshots"}, Short: "Keep earlier states of an instance and return to them",
		Long: `Keep earlier states of an instance's disks and return to them, for example
before an upgrade. A snapshot is not a backup: it is lost with the instance.`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list <instance>",
		Short: "List the snapshots of an instance, newest first",
		Args:  cobra.ExactArgs(1),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, _ []string) error {
			s, err := client.ListInstanceSnapshots(cmd.Context(), instance)
			if err != nil {
				return err
			}
			if s.Limit == 0 && len(s.Items) == 0 {
				return unavailable("The platform does not offer snapshots of instances")
			}
			if s.Supported != nil && !*s.Supported {
				a.note(cmd, "The disks of this instance cannot have snapshots.")
			}
			rows := make([][]string, 0, len(s.Items))
			for _, item := range s.Items {
				rows = append(rows, []string{item.Name, first(when(deref(item.CreatedAt)), "being taken"), yesNo(item.IncludesRAM), yesNo(item.Name == deref(s.Current)), deref(item.Description)})
			}
			return a.print(cmd, output.View{Data: s, Columns: []string{"NAME", "CREATED", "WITH MEMORY", "CURRENT", "DESCRIPTION"}, Rows: rows, Empty: "No snapshots yet."})
		}),
	})

	var description string
	var memory, createWait bool
	var createTimeout time.Duration
	create := &cobra.Command{
		Use:   "create <instance> <snapshot>",
		Short: "Take a snapshot of an instance",
		Args:  cobra.ExactArgs(2),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			task, err := client.CreateInstanceSnapshot(cmd.Context(), instance, args[1], description, memory)
			if err != nil {
				return err
			}
			return a.finishTask(cmd, client, task, createWait, createTimeout, "Taking snapshot "+args[1]+" of instance "+args[0], "Took snapshot "+args[1]+".")
		}),
	}
	create.Flags().StringVar(&description, "description", "", "what the snapshot is for")
	create.Flags().BoolVar(&memory, "with-memory", false, "save the memory of the running instance too; it then resumes where it was")
	waitFlags(create, &createWait, &createTimeout, "wait until the snapshot is taken", 15*time.Minute)
	cmd.AddCommand(create)

	var start, yes, rollbackWait bool
	var rollbackTimeout time.Duration
	rollback := &cobra.Command{
		Use:   "rollback <instance> <snapshot>",
		Short: "Return an instance to a snapshot; everything written since is lost",
		Long: `Return the disks of an instance to a snapshot. Everything written since then is
lost. A running instance is stopped first, and stays stopped unless --start is
given or the snapshot was taken with the memory.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.confirm(cmd, yes, fmt.Sprintf("Return instance %s to snapshot %s? Everything written to its disks since then is lost.", args[0], args[1])); err != nil {
				return err
			}
			return a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
				task, err := client.RollbackInstanceSnapshot(cmd.Context(), instance, args[1], start)
				if err != nil {
					return err
				}
				return a.finishTask(cmd, client, task, rollbackWait, rollbackTimeout, "Returning instance "+args[0]+" to snapshot "+args[1], "Instance "+args[0]+" is back at snapshot "+args[1]+".")
			})(cmd, args)
		},
	}
	rollback.Flags().BoolVar(&start, "start", false, "start the instance afterwards")
	rollback.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	waitFlags(rollback, &rollbackWait, &rollbackTimeout, "wait until the instance is back", 15*time.Minute)
	cmd.AddCommand(rollback)

	var deleteYes, deleteWait bool
	var deleteTimeout time.Duration
	remove := &cobra.Command{
		Use:   "delete <instance> <snapshot>",
		Short: "Delete a snapshot; the instance stays as it is",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.confirm(cmd, deleteYes, fmt.Sprintf("Delete snapshot %s of instance %s?", args[1], args[0])); err != nil {
				return err
			}
			return a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
				task, err := client.DeleteInstanceSnapshot(cmd.Context(), instance, args[1])
				if err != nil {
					return err
				}
				return a.finishTask(cmd, client, task, deleteWait, deleteTimeout, "Deleting snapshot "+args[1]+" of instance "+args[0], "Deleted snapshot "+args[1]+".")
			})(cmd, args)
		},
	}
	remove.Flags().BoolVarP(&deleteYes, "yes", "y", false, "do not ask for confirmation")
	waitFlags(remove, &deleteWait, &deleteTimeout, "wait until the snapshot is gone", 15*time.Minute)
	cmd.AddCommand(remove)
	return cmd
}

// findImage takes an instance image by its id or by its name.
func findImage(ctx context.Context, client *platform.Client, ref string) (*platform.InstanceImage, error) {
	images, err := client.ListInstanceImages(ctx)
	if err != nil {
		return nil, err
	}
	return pick(images, "image", ref, func(i platform.InstanceImage) string { return strconv.Itoa(i.ID) }, func(i platform.InstanceImage) string { return i.Name })
}

func (a *app) instanceImageCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "image", Aliases: []string{"images"}, Short: "Make images of instances, to create more like them"}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the images of the tenant, newest first",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			images, err := client.ListInstanceImages(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(images))
			for _, i := range images {
				size, status := "unknown", i.Status
				if i.SizeGB != nil {
					size = count(*i.SizeGB) + " GiB"
				}
				if i.Deleting {
					status = "DELETING"
				}
				rows = append(rows, []string{strconv.Itoa(i.ID), i.Name, status, size, when(deref(i.CreatedAt)), deref(i.Description)})
			}
			return a.print(cmd, output.View{Data: images, Columns: []string{"ID", "NAME", "STATUS", "SIZE", "CREATED", "DESCRIPTION"}, Rows: rows, Empty: "No images yet."})
		}),
	})

	var description string
	var wait bool
	var timeout time.Duration
	create := &cobra.Command{
		Use:   "create <instance> <image>",
		Short: "Make an image of a stopped instance",
		Long: `Copy the disks of a stopped instance to an image, from which "rso instance
create --image" makes new instances. Only the tenant sees it.

The disks are copied as they are. Remove what the copies must not share first,
such as host keys and anything private: inside the instance, for example with
"cloud-init clean". The image counts against the disk quota and is metered
until it is deleted.`,
		Args: cobra.ExactArgs(2),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			task, err := client.CreateInstanceImage(cmd.Context(), instance, args[1], description)
			if err != nil {
				return err
			}
			return a.finishTask(cmd, client, task, wait, timeout, "Making image "+args[1]+" of instance "+args[0], "Made image "+args[1]+".")
		}),
	}
	create.Flags().StringVar(&description, "description", "", "what the image is for")
	waitFlags(create, &wait, &timeout, "wait until the image is made", 30*time.Minute)
	cmd.AddCommand(create)

	cmd.AddCommand(a.deleteCommand("delete <image>", "Delete an image, by name or id",
		"Delete image %s? Instances made from it stay as they are.", "Deleted image %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			image, err := findImage(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			return client.DeleteInstanceImage(cmd.Context(), image.ID)
		})))
	return cmd
}
