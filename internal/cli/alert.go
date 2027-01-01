package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

// alertMetrics are the metrics as the flags name them.
var alertMetrics = []struct{ word, metric string }{
	{"cpu", platform.AlertCPUPercent}, {"memory", platform.AlertMemoryPercent}, {"disk", platform.AlertDiskPercent},
	{"error-rate", platform.AlertErrorRatePercent}, {"latency", platform.AlertLatencyP95Seconds}, {"restarts", platform.AlertRestarts},
}

// alertKinds are the kinds of resources as people call them.
var alertKinds = map[string]string{
	platform.AlertKindApp: "app", platform.AlertKindInstance: "instance", platform.AlertKindPostgres: "postgres", platform.AlertKindVolume: "volume",
}

func alertMetric(word string) (string, error) {
	words := make([]string, 0, len(alertMetrics))
	for _, m := range alertMetrics {
		if strings.EqualFold(word, m.word) || strings.EqualFold(word, m.metric) {
			return m.metric, nil
		}
		words = append(words, m.word)
	}
	return "", usagef("--metric is one of %s, got %q", strings.Join(words, ", "), word)
}

func alertUnit(unit string) string {
	switch unit {
	case "PERCENT":
		return "%"
	case "SECONDS":
		return " s"
	}
	return ""
}

func alertCondition(r platform.MetricAlertRule) string {
	word := r.Metric
	for _, m := range alertMetrics {
		if m.metric == r.Metric {
			word = m.word
		}
	}
	return fmt.Sprintf("%s above %s%s for %d min", word, count(r.Threshold), alertUnit(r.Unit), r.DurationMinutes)
}

func alertValue(r platform.MetricAlertRule) string {
	if r.LastValue == nil {
		return ""
	}
	return strconv.FormatFloat(*r.LastValue, 'f', 2, 64) + alertUnit(r.Unit)
}

var alertColumns = []string{"ID", "NAME", "RESOURCE", "CONDITION", "STATE", "VALUE", "ENABLED"}

func alertRow(r platform.MetricAlertRule) []string {
	return []string{r.ID, r.Name, first(alertKinds[r.Kind], r.Kind) + " " + r.ResourceID, alertCondition(r), r.State, alertValue(r), yesNo(r.Enabled)}
}

func alertView(r *platform.MetricAlertRule) output.View {
	row := alertRow(*r)
	return output.View{Data: r, Fields: [][2]string{
		{"ID", row[0]}, {"Name", row[1]}, {"Resource", row[2]}, {"Fires when", row[3]}, {"Enabled", row[6]},
		{"State", row[4]}, {"Since", when(deref(r.StateSince))}, {"Last value", row[5]}, {"Last checked", when(deref(r.LastEvaluatedAt))},
		{"Last error", deref(r.LastError)}, {"Last fired", when(deref(r.LastFiredAt))}, {"Channels", strings.Join(r.ChannelIDs, ", ")},
	}}
}

// findAlert takes an alert rule by its id or by its name.
func findAlert(ctx context.Context, client *platform.Client, ref string) (*platform.MetricAlertRule, error) {
	rules, err := client.ListMetricAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	return pick(rules, "alert rule", ref, func(r platform.MetricAlertRule) string { return r.ID }, func(r platform.MetricAlertRule) string { return r.Name })
}

// alertFlags are the flags create and update share.
type alertFlags struct {
	app, instance, postgres, volume string
	metric                          string
	above                           float64
	minutes                         int
	channels                        []string
}

func (f *alertFlags) register(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVar(&f.app, "app", "", "watch this app")
	flags.StringVar(&f.instance, "instance", "", "watch this instance, by name or id")
	flags.StringVar(&f.postgres, "postgres", "", "watch this PostgreSQL cluster")
	flags.StringVar(&f.volume, "volume", "", "watch this volume")
	flags.StringVar(&f.metric, "metric", "", "what to watch: cpu, memory, disk, error-rate (all in percent), latency (in seconds) or restarts")
	flags.Float64Var(&f.above, "above", 0, "fire when the metric stays above this")
	flags.IntVar(&f.minutes, "for", 5, "minutes it has to stay above it, 1 to 60")
	flags.StringArrayVar(&f.channels, "channel", nil, "channel to tell, by name or id (repeatable)")
}

var alertResourceFlags = []string{"app", "instance", "postgres", "volume"}

// apply puts the flags that were given on top of a rule. It looks instances
// and channels up, so it needs the client.
func (f *alertFlags) apply(cmd *cobra.Command, client *platform.Client, in *platform.MetricAlertRuleInput) error {
	flags := cmd.Flags()
	switch {
	case flags.Changed("app"):
		in.Kind, in.ResourceID = platform.AlertKindApp, f.app
	case flags.Changed("instance"):
		instance, err := findInstance(cmd.Context(), client, f.instance)
		if err != nil {
			return err
		}
		in.Kind, in.ResourceID = platform.AlertKindInstance, strconv.Itoa(instance.ID)
	case flags.Changed("postgres"):
		in.Kind, in.ResourceID = platform.AlertKindPostgres, f.postgres
	case flags.Changed("volume"):
		in.Kind, in.ResourceID = platform.AlertKindVolume, f.volume
	}
	if flags.Changed("metric") {
		metric, err := alertMetric(f.metric)
		if err != nil {
			return err
		}
		in.Metric = metric
	}
	if flags.Changed("above") {
		in.Threshold = f.above
	}
	if flags.Changed("for") || in.DurationMinutes == 0 {
		in.DurationMinutes = f.minutes
	}
	if flags.Changed("channel") {
		channels, err := client.ListMetricAlertChannels(cmd.Context())
		if err != nil {
			return err
		}
		in.ChannelIDs = []string{}
		for _, ref := range f.channels {
			channel, err := pickChannel(channels, ref)
			if err != nil {
				return err
			}
			in.ChannelIDs = append(in.ChannelIDs, channel.ID)
		}
	}
	return nil
}

func (a *app) alertCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "alert", Aliases: []string{"alerts"}, Short: "Watch a metric of a resource and be told when it is too high",
		Long: `Watch a metric of an app, an instance, a PostgreSQL cluster or a volume. A rule
fires when the metric stays above a value for some minutes, and tells its
channels when it starts and stops firing.

  rso alert channel create team --email ada@example.com
  rso alert create web-slow --app web --metric latency --above 1.5 --for 10 --channel team

Which metrics there are differs: apps have cpu, memory, error-rate, latency
and restarts, instances cpu and memory, PostgreSQL clusters cpu, memory, disk
and restarts, and volumes disk.`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List alert rules and their state",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			rules, err := client.ListMetricAlertRules(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(rules))
			for _, r := range rules {
				rows = append(rows, alertRow(r))
			}
			return a.print(cmd, output.View{Data: rules, Columns: alertColumns, Rows: rows, Empty: "No alert rules yet."})
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "get <rule>",
		Short: "Show an alert rule, by name or id",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			r, err := findAlert(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, alertView(r))
		}),
	})

	var createFlags alertFlags
	var disabled bool
	create := &cobra.Command{
		Use:   "create <rule> (--app <app> | --instance <instance> | --postgres <cluster> | --volume <volume>) --metric <metric> --above <value>",
		Short: "Create an alert rule",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !changed(cmd, alertResourceFlags...) {
				return usagef("say what to watch: --app, --instance, --postgres or --volume")
			}
			if !cmd.Flags().Changed("metric") || !cmd.Flags().Changed("above") {
				return usagef("--metric and --above are required")
			}
			return a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
				in := platform.MetricAlertRuleInput{Name: args[0], Enabled: !disabled}
				if err := createFlags.apply(cmd, client, &in); err != nil {
					return err
				}
				r, err := client.CreateMetricAlertRule(cmd.Context(), in)
				if err != nil {
					return err
				}
				return a.print(cmd, alertView(r))
			})(cmd, args)
		},
	}
	createFlags.register(create)
	create.Flags().BoolVar(&disabled, "disabled", false, "create the rule switched off")
	create.MarkFlagsMutuallyExclusive(alertResourceFlags...)
	cmd.AddCommand(create)

	// change updates a rule that was read first: an update replaces the whole
	// of it. The channels are left out, which keeps them.
	change := func(cmd *cobra.Command, client *platform.Client, ref string, edit func(in *platform.MetricAlertRuleInput) error) error {
		current, err := findAlert(cmd.Context(), client, ref)
		if err != nil {
			return err
		}
		in := current.MetricAlertRuleInput
		in.ChannelIDs = nil
		if err := edit(&in); err != nil {
			return err
		}
		r, err := client.UpdateMetricAlertRule(cmd.Context(), current.ID, in)
		if err != nil {
			return err
		}
		return a.print(cmd, alertView(r))
	}

	var updateFlags alertFlags
	var name string
	var noChannels bool
	update := &cobra.Command{
		Use:   "update <rule>",
		Short: "Change an alert rule, by name or id; what is not given stays as it is",
		Long: `Change an alert rule, given by name or id; what is not given stays as it is.
--channel replaces the channels of the rule, --no-channels removes them.`,
		Args: cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			if changesNothing(cmd) {
				return usagef(`nothing to change: see "rso alert update --help"`)
			}
			return change(cmd, client, args[0], func(in *platform.MetricAlertRuleInput) error {
				if cmd.Flags().Changed("name") {
					in.Name = name
				}
				if noChannels {
					in.ChannelIDs = []string{}
				}
				return updateFlags.apply(cmd, client, in)
			})
		}),
	}
	updateFlags.register(update)
	update.Flags().Lookup("for").DefValue = "0" // not a default here: it stays as it is
	update.Flags().StringVar(&name, "name", "", "another name")
	update.Flags().BoolVar(&noChannels, "no-channels", false, "tell no channel any more")
	update.MarkFlagsMutuallyExclusive(alertResourceFlags...)
	update.MarkFlagsMutuallyExclusive("channel", "no-channels")
	cmd.AddCommand(update)

	setEnabled := func(use, short string, enabled bool) *cobra.Command {
		return &cobra.Command{
			Use:   use,
			Short: short,
			Args:  cobra.ExactArgs(1),
			RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
				return change(cmd, client, args[0], func(in *platform.MetricAlertRuleInput) error {
					in.Enabled = enabled
					return nil
				})
			}),
		}
	}
	cmd.AddCommand(setEnabled("enable <rule>", "Check an alert rule again after a disable", true))
	cmd.AddCommand(setEnabled("disable <rule>", "Stop checking an alert rule and keep it", false))

	cmd.AddCommand(a.deleteCommand("delete <rule>", "Delete an alert rule, by name or id",
		"Delete alert rule %s?", "Deleted alert rule %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			r, err := findAlert(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			return client.DeleteMetricAlertRule(cmd.Context(), r.ID)
		})))
	cmd.AddCommand(a.alertChannelCommand())
	return cmd
}

var channelColumns = []string{"ID", "NAME", "TYPE", "TO", "SIGNED", "ENABLED", "LAST DELIVERY"}

func channelRow(c platform.MetricAlertChannel) []string {
	to, signed := strings.Join(c.Recipients, ","), ""
	if c.Type == platform.AlertChannelWebhook {
		to, signed = deref(c.Destination), yesNo(c.HasSecret)
	}
	last := deref(c.LastStatus)
	if reason := deref(c.LastError); reason != "" && last == "FAILED" {
		last += ": " + reason
	}
	return []string{c.ID, c.Name, lower(c.Type), to, signed, yesNo(c.Enabled), last}
}

func pickChannel(channels []platform.MetricAlertChannel, ref string) (*platform.MetricAlertChannel, error) {
	return pick(channels, "channel", ref, func(c platform.MetricAlertChannel) string { return c.ID }, func(c platform.MetricAlertChannel) string { return c.Name })
}

func findChannel(ctx context.Context, client *platform.Client, ref string) (*platform.MetricAlertChannel, error) {
	channels, err := client.ListMetricAlertChannels(ctx)
	if err != nil {
		return nil, err
	}
	return pickChannel(channels, ref)
}

func (a *app) alertChannelCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "channel", Aliases: []string{"channels"}, Short: "Manage where alert rules are announced"}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List channels, and how their last delivery went",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			channels, err := client.ListMetricAlertChannels(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(channels))
			for _, c := range channels {
				rows = append(rows, channelRow(c))
			}
			return a.print(cmd, output.View{Data: channels, Columns: channelColumns, Rows: rows, Empty: "No channels yet."})
		}),
	})

	var url string
	var emails []string
	var secretStdin bool
	create := &cobra.Command{
		Use:   "create <channel> (--url <https url> | --email <address>...)",
		Short: "Create a channel: a webhook, or email to members of the tenant",
		Long: `Create a channel. --url posts to an https address on a public host, --email
writes to members of the tenant.

A webhook is signed when it has a secret of 16 to 256 characters, so that the
receiver can check where it came from. The secret is read from standard input
with --secret-stdin, or from RSO_ALERT_CHANNEL_SECRET. An address that lets its
holder in by itself can come from RSO_ALERT_CHANNEL_URL instead of --url.

  printf '%s' "$SECRET" | rso alert channel create ops --url https://hooks.example.com/alerts --secret-stdin`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := platform.MetricAlertChannelInput{Name: args[0], Enabled: true}
			if len(emails) > 0 {
				if url != "" || secretStdin {
					return usagef("--email goes with neither --url nor --secret-stdin")
				}
				in.Type, in.Recipients = platform.AlertChannelEmail, emails
			} else {
				in.Type, in.URL, in.Secret = platform.AlertChannelWebhook, first(url, a.env.Getenv("RSO_ALERT_CHANNEL_URL")), a.env.Getenv("RSO_ALERT_CHANNEL_SECRET")
				if in.URL == "" {
					return usagef("give --url or --email")
				}
				if secretStdin {
					raw, err := a.readAll()
					if err != nil {
						return err
					}
					if in.Secret = strings.TrimSpace(raw); in.Secret == "" {
						return usagef("no secret on standard input")
					}
				}
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			c, err := client.CreateMetricAlertChannel(cmd.Context(), in)
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: c, Columns: channelColumns, Rows: [][]string{channelRow(*c)}})
		},
	}
	create.Flags().StringVar(&url, "url", "", "https address to post to")
	create.Flags().StringSliceVar(&emails, "email", nil, "address of a member of the tenant (repeatable or comma-separated)")
	create.Flags().BoolVar(&secretStdin, "secret-stdin", false, "read the signing secret from standard input")
	cmd.AddCommand(create)

	cmd.AddCommand(&cobra.Command{
		Use:   "test <channel>",
		Short: "Send a test notification to a channel, by name or id",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			c, err := findChannel(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			if err := client.TestMetricAlertChannel(cmd.Context(), c.ID); err != nil {
				return err
			}
			a.note(cmd, `A test notification is on its way to channel %s: "rso alert channel list" shows how it went.`, c.Name)
			return nil
		}),
	})

	cmd.AddCommand(a.deleteCommand("delete <channel>", "Delete a channel, by name or id",
		"Delete channel %s? Alert rules that use it stay and no longer tell it.", "Deleted channel %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			c, err := findChannel(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			return client.DeleteMetricAlertChannel(cmd.Context(), c.ID)
		})))
	return cmd
}
