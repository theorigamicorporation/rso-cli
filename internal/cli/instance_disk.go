package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var diskColumns = []string{"INSTANCE", "DEVICE", "SIZE", "STATE", "NAME"}

func diskSize(d platform.InstanceDisk) string {
	if !d.SizeKnown {
		return "unknown"
	}
	return strconv.Itoa(d.SizeGiB()) + " GiB"
}

func diskRow(d platform.InstanceDisk) []string {
	state := "detached"
	switch {
	case d.Root:
		state = "boot disk"
	case d.Attached:
		state = "attached"
	}
	return []string{strconv.Itoa(d.InstanceID), d.Device, diskSize(d), state, d.Name}
}

// diskQueued says what happens to a change of a disk: the platform answers
// before it is made.
func (a *app) diskQueued(cmd *cobra.Command, format string, args ...any) {
	a.note(cmd, format+` This is done in the background: "rso instance disk list" shows the result.`, args...)
}

func (a *app) instanceDiskCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "disk", Aliases: []string{"disks"}, Short: "Manage the disks of instances",
		Long: `Manage the disks of instances. A disk is named by its instance and its device,
as "rso instance disk list" shows them. A detached disk keeps its data, and is
metered until it is deleted.`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list [<instance>]",
		Short: "List the disks of one instance, or of all",
		Args:  cobra.MaximumNArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			disks, err := client.ListInstanceDisks(cmd.Context())
			if err != nil {
				return err
			}
			if len(args) == 1 {
				instance, err := findInstance(cmd.Context(), client, args[0])
				if err != nil {
					return err
				}
				own := []platform.InstanceDisk{}
				for _, d := range disks {
					if d.InstanceID == instance.ID {
						own = append(own, d)
					}
				}
				disks = own
			}
			rows := make([][]string, 0, len(disks))
			for _, d := range disks {
				rows = append(rows, diskRow(d))
			}
			return a.print(cmd, output.View{Data: disks, Columns: diskColumns, Rows: rows, Empty: "No disks yet."})
		}),
	})

	var size int
	attach := &cobra.Command{
		Use:   "attach <instance> --size <GiB>",
		Short: "Add a new, empty disk to an instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if size < 1 || size > 2048 {
				return usagef("--size is required: 1 to 2048 GiB")
			}
			return a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
				if err := client.AttachInstanceVolume(cmd.Context(), instance, size); err != nil {
					return err
				}
				a.diskQueued(cmd, "Adding a disk of %d GiB to instance %s.", size, args[0])
				return nil
			})(cmd, args)
		},
	}
	attach.Flags().IntVar(&size, "size", 0, "size in GiB, 1 to 2048")
	cmd.AddCommand(attach)

	cmd.AddCommand(&cobra.Command{
		Use:   "detach <instance> <device>",
		Short: "Detach a disk from its instance; it keeps its data",
		Long: `Detach a disk from its instance. Unmount it in the instance first. The disk
keeps its data and is still metered: attach it again with "rso instance disk
move", or delete it.`,
		Args: cobra.ExactArgs(2),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			if err := client.DetachInstanceVolume(cmd.Context(), instance, args[1]); err != nil {
				return err
			}
			a.diskQueued(cmd, "Detaching disk %s from instance %s.", args[1], args[0])
			return nil
		}),
	})

	var to string
	move := &cobra.Command{
		Use:   "move <instance> <device>",
		Short: "Attach a detached disk again, to its own instance or another",
		Long: `Attach a detached disk again: to the instance it is listed under, or with --to
to another of the tenant's instances on the same host.`,
		Args: cobra.ExactArgs(2),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			target := instance
			if cmd.Flags().Changed("to") {
				found, err := findInstance(cmd.Context(), client, to)
				if err != nil {
					return err
				}
				target = found.ID
			}
			if err := client.MoveInstanceVolume(cmd.Context(), instance, args[1], target); err != nil {
				return err
			}
			a.diskQueued(cmd, "Attaching disk %s to instance %s.", args[1], first(to, args[0]))
			return nil
		}),
	}
	move.Flags().StringVar(&to, "to", "", "instance to attach the disk to (default: its own)")
	cmd.AddCommand(move)

	var yes bool
	remove := &cobra.Command{
		Use:   "delete <instance> <device>",
		Short: "Delete a detached disk and its data",
		Args:  cobra.ExactArgs(2),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			// The device of a detached disk says little, so the question
			// tells which one it is.
			disks, err := client.ListInstanceDisks(cmd.Context())
			if err != nil {
				return err
			}
			var disk *platform.InstanceDisk
			for i := range disks {
				if disks[i].InstanceID == instance && disks[i].Device == args[1] {
					disk = &disks[i]
				}
			}
			switch {
			case disk == nil:
				return notFoundf("Instance %s has no disk %s", args[0], args[1])
			case disk.Attached:
				return usagef(`disk %s is attached: detach it first with "rso instance disk detach"`, args[1])
			}
			if err := a.confirm(cmd, yes, fmt.Sprintf("Delete disk %s of instance %s (%s, %s) and its data?", args[1], args[0], disk.Name, diskSize(*disk))); err != nil {
				return err
			}
			if err := client.DeleteInstanceVolume(cmd.Context(), instance, args[1]); err != nil {
				return err
			}
			a.diskQueued(cmd, "Deleting disk %s of instance %s.", args[1], args[0])
			return nil
		}),
	}
	remove.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	cmd.AddCommand(remove)
	return cmd
}
