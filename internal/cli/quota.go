package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

// quotaLabels names the resources the way people call them.
var quotaLabels = map[string]string{ //nolint:gosec // resource names, not credentials
	"vcpu": "vCPU", "ramGb": "Memory (GB)", "diskGb": "Disk (GB)", "vms": "Instances", "apps": "Apps",
	"pgClusters": "PostgreSQL clusters", "buckets": "Buckets", "k8sClusters": "Kubernetes clusters",
	"aiTokens": "AI tokens this month", "scheduledJobs": "Scheduled jobs", "queues": "Queues", "topics": "Topics",
	"webhooks": "Webhooks", "scheduledMessages": "Scheduled messages", "workers": "Workers", "caches": "Caches",
	"exposures": "Public hostnames", "domains": "Domains", "dnsZones": "DNS zones", "dnsRecords": "DNS records",
	"marketplaceInstances": "Marketplace apps",
}

// quotaKey takes a quota by its key, in any case, or by its label.
func quotaKey(ref string) string {
	for key, label := range quotaLabels {
		if strings.EqualFold(ref, key) || strings.EqualFold(ref, label) {
			return key
		}
	}
	return ref
}

var quotaChangeColumns = []string{"ID", "QUOTA", "FROM", "ASKED", "GRANTED", "STATUS", "REQUESTED", "REASON", "NOTE"}

func quotaChangeRow(c platform.QuotaChange) []string {
	granted := ""
	if c.GrantedLimit != nil {
		granted = count(*c.GrantedLimit)
	}
	return []string{c.ID, c.Name, count(c.LimitBefore), count(c.RequestedLimit), granted, c.Status, when(c.CreatedAt), c.Reason, deref(c.DecisionNote)}
}

func (a *app) quotaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quota",
		Short: "Show what the tenant uses against its limits, and ask for other limits",
		Long: `Show what the tenant uses against its limits. "AT ONCE UP TO" is the highest
limit "rso quota request" sets without approval; KEY is what to call the
quota there.`,
		Args: cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			quota, err := client.Quota(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(quota))
			for _, q := range quota {
				percent, atOnce := "", "needs approval"
				if q.Limit > 0 {
					percent = fmt.Sprintf("%.0f%%", q.Used/q.Limit*100)
				}
				if q.AutomaticUpTo != nil && *q.AutomaticUpTo > q.Limit {
					atOnce = count(*q.AutomaticUpTo)
				}
				rows = append(rows, []string{first(quotaLabels[q.Name], q.Name), count(q.Used), count(q.Limit), percent, atOnce, q.Name})
			}
			return a.print(cmd, output.View{Data: quota, Columns: []string{"RESOURCE", "USED", "LIMIT", "USE", "AT ONCE UP TO", "KEY"}, Rows: rows})
		}),
	}

	cmd.AddCommand(a.quotaRequestCommand())

	cmd.AddCommand(&cobra.Command{
		Use:   "requests",
		Short: "List the limits that were asked for, newest first",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			changes, err := client.ListQuotaChanges(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(changes))
			for _, c := range changes {
				rows = append(rows, quotaChangeRow(c))
			}
			return a.print(cmd, output.View{Data: changes, Columns: quotaChangeColumns, Rows: rows, Empty: "No other limit was asked for yet."})
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "withdraw <request-id>",
		Short: "Take a request back that still waits for approval",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			change, err := client.WithdrawQuotaChange(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: change, Columns: quotaChangeColumns, Rows: [][]string{quotaChangeRow(*change)}})
		}),
	})
	return cmd
}

func (a *app) quotaRequestCommand() *cobra.Command {
	var reason string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "request <quota> <limit> --reason <reason>",
		Short: "Ask for another limit of a quota",
		Long: `Ask for another limit of a quota, named by its KEY in "rso quota".

  rso quota request queues 40 --reason "one queue per shop"

Up to the limit shown there, and for lowering a limit to no less than is in
use, it applies at once. Anything else waits for approval, and the limit stays
as it is until then. One request per quota waits at a time.

--dry-run says which it would be and asks for nothing. When the request would
be refused it gives the reason and exits with code 2.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := quotaKey(args[0])
			limit, err := whole("the limit", args[1])
			if err != nil {
				return err
			}
			if strings.TrimSpace(reason) == "" && !dryRun {
				return usagef("--reason is required: what the limit is for")
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			if dryRun {
				preview, err := client.PreviewQuotaChange(cmd.Context(), name, limit)
				if err != nil {
					return err
				}
				outcome := "refused"
				switch deref(preview.Outcome) {
				case platform.QuotaOutcomeAutomatic:
					outcome = "applies at once"
				case platform.QuotaOutcomeNeedsApproval:
					outcome = "waits for approval"
				}
				if err := a.print(cmd, output.View{Data: preview, Fields: [][2]string{{"Quota", name}, {"Limit", count(limit)}, {"Outcome", outcome}}}); err != nil {
					return err
				}
				if preview.Outcome == nil {
					return usageError{errors.New(first(deref(preview.Problem), "the platform would refuse this limit"))}
				}
				return nil
			}
			change, err := client.RequestQuotaChange(cmd.Context(), name, limit, reason)
			if err != nil {
				return err
			}
			if err := a.print(cmd, output.View{Data: change, Columns: quotaChangeColumns, Rows: [][]string{quotaChangeRow(*change)}}); err != nil {
				return err
			}
			switch {
			case change.Status == platform.QuotaChangePending:
				a.note(cmd, `The request waits for approval; the limit is still %s. "rso quota requests" shows the decision, "rso quota withdraw %s" takes it back.`, count(change.LimitBefore), change.ID)
			case change.GrantedLimit != nil:
				a.note(cmd, "Applied at once: the limit of %s is now %s.", change.Name, count(*change.GrantedLimit))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "what the limit is for")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "say what would happen and ask for nothing")
	return cmd
}
