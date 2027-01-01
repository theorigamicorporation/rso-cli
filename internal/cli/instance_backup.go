package cli

import (
	"context"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var backupScheduleColumns = []string{"ID", "NAME", "SCHEDULE", "KEEPS", "ENABLED", "NEXT BACKUP", "LAST BACKUP", "RESULT"}

func backupScheduleRow(s platform.InstanceBackupSchedule) []string {
	result := deref(s.LastStatus)
	if reason := deref(s.LastError); reason != "" {
		result += ": " + reason
	}
	return []string{s.ID, s.Name, s.Schedule, strconv.Itoa(s.KeepLast), yesNo(s.Enabled), when(deref(s.NextRunAt)), when(deref(s.LastRunAt)), result}
}

// instanceSchedules lists the backup schedules of an instance; a platform
// without them is an error, not an empty list.
func instanceSchedules(ctx context.Context, client *platform.Client, instance int) ([]platform.InstanceBackupSchedule, error) {
	schedules, err := client.ListInstanceBackupSchedules(ctx, instance)
	if err != nil {
		return nil, err
	}
	if schedules.Limit == 0 {
		return nil, unavailable("The platform does not offer backup schedules for instances")
	}
	return schedules.Items, nil
}

func findSchedule(ctx context.Context, client *platform.Client, instance int, ref string) (*platform.InstanceBackupSchedule, error) {
	items, err := instanceSchedules(ctx, client, instance)
	if err != nil {
		return nil, err
	}
	return pick(items, "backup schedule", ref,
		func(s platform.InstanceBackupSchedule) string { return s.ID }, func(s platform.InstanceBackupSchedule) string { return s.Name })
}

func (a *app) printBackupSchedule(cmd *cobra.Command, s *platform.InstanceBackupSchedule) error {
	return a.print(cmd, output.View{Data: s, Columns: backupScheduleColumns, Rows: [][]string{backupScheduleRow(*s)}})
}

func (a *app) instanceBackupScheduleCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "backup-schedule", Aliases: []string{"backup-schedules"}, Short: "Back an instance up again and again",
		Long: `Back an instance up on a schedule. Each schedule keeps a number of its own
backups and deletes the oldest beyond it. Each backup is a full copy.`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list <instance>",
		Short: "List the backup schedules of an instance",
		Args:  cobra.ExactArgs(1),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, _ []string) error {
			items, err := instanceSchedules(cmd.Context(), client, instance)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(items))
			for _, s := range items {
				rows = append(rows, backupScheduleRow(s))
			}
			return a.print(cmd, output.View{Data: items, Columns: backupScheduleColumns, Rows: rows, Empty: "No backup schedules yet."})
		}),
	})

	var cron string
	var keep int
	var disabled bool
	create := &cobra.Command{
		Use:   `create <instance> <schedule> --cron "<expression>"`,
		Short: "Add a backup schedule to an instance",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cron == "" {
				return usagef("--cron is required, for example --cron '30 2 * * *'")
			}
			if keep < 1 || keep > 30 {
				return usagef("--keep is 1 to 30")
			}
			return a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
				s, err := client.CreateInstanceBackupSchedule(cmd.Context(), platform.InstanceBackupScheduleInput{
					InstanceID: instance, Name: args[1], Schedule: cron, KeepLast: keep, Enabled: !disabled})
				if err != nil {
					return err
				}
				return a.printBackupSchedule(cmd, s)
			})(cmd, args)
		},
	}
	create.Flags().StringVar(&cron, "cron", "", "when to back up, a five-field cron expression in UTC, at most once an hour")
	create.Flags().IntVar(&keep, "keep", 7, "how many of its backups the schedule keeps, 1 to 30")
	create.Flags().BoolVar(&disabled, "disabled", false, "add the schedule switched off")
	cmd.AddCommand(create)

	var newName, newCron string
	var newKeep int
	var enabled bool
	update := &cobra.Command{
		Use:   "update <instance> <schedule>",
		Short: "Change a backup schedule, by name or id; what is not given stays as it is",
		Long: `Change a backup schedule, given by name or id; what is not given stays as it
is. With a lower --keep the oldest backups beyond it are deleted when the next
one is made.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if changesNothing(cmd) {
				return usagef("nothing to change: give --name, --cron, --keep or --enabled")
			}
			if cmd.Flags().Changed("keep") && (newKeep < 1 || newKeep > 30) {
				return usagef("--keep is 1 to 30")
			}
			return a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
				current, err := findSchedule(cmd.Context(), client, instance, args[1])
				if err != nil {
					return err
				}
				in := platform.InstanceBackupScheduleInput{InstanceID: instance, Name: current.Name, Schedule: current.Schedule, KeepLast: current.KeepLast, Enabled: current.Enabled}
				if cmd.Flags().Changed("name") {
					in.Name = newName
				}
				if cmd.Flags().Changed("cron") {
					in.Schedule = newCron
				}
				if cmd.Flags().Changed("keep") {
					in.KeepLast = newKeep
				}
				if cmd.Flags().Changed("enabled") {
					in.Enabled = enabled
				}
				s, err := client.UpdateInstanceBackupSchedule(cmd.Context(), current.ID, in)
				if err != nil {
					return err
				}
				return a.printBackupSchedule(cmd, s)
			})(cmd, args)
		},
	}
	update.Flags().StringVar(&newName, "name", "", "another name")
	update.Flags().StringVar(&newCron, "cron", "", "when to back up, a five-field cron expression in UTC, at most once an hour")
	update.Flags().IntVar(&newKeep, "keep", 0, "how many of its backups the schedule keeps, 1 to 30")
	update.Flags().BoolVar(&enabled, "enabled", true, "--enabled switches the schedule on, --enabled=false off")
	cmd.AddCommand(update)

	cmd.AddCommand(a.deleteCommand("delete <instance> <schedule>", "Delete a backup schedule, by name or id; its backups are kept",
		"Delete backup schedule %[2]s of instance %[1]s? Its backups are kept, and nothing deletes them by itself any more.", "Deleted backup schedule %[2]s of instance %[1]s.",
		a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			s, err := findSchedule(cmd.Context(), client, instance, args[1])
			if err != nil {
				return err
			}
			return client.DeleteInstanceBackupSchedule(cmd.Context(), instance, s.ID)
		})))
	return cmd
}
