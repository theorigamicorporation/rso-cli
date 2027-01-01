package cli

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var aiKeyColumns = []string{"ID", "NAME", "KEY", "MODELS", "USED THIS MONTH", "MONTHLY LIMIT", "EXPIRES", "LAST USED"}

func aiKeyRow(k platform.AIAPIKey) []string {
	models, used, limit := "every model", "unknown", "none"
	if len(k.Models) > 0 {
		models = strings.Join(k.Models, ",")
	}
	if k.TokensThisMonth != nil {
		used = count(*k.TokensThisMonth)
	}
	if k.MonthlyTokenLimit != nil {
		limit = count(*k.MonthlyTokenLimit)
	}
	return []string{k.ID, k.Name, k.Preview + "...", models, used, limit, first(when(deref(k.ExpiresAt)), "never"), when(deref(k.LastUsedAt))}
}

// findAIKey takes an inference key by its id or by its name.
func findAIKey(ctx context.Context, client *platform.Client, ref string) (*platform.AIAPIKey, error) {
	keys, err := client.ListAIAPIKeys(ctx)
	if err != nil {
		return nil, err
	}
	return pick(keys, "API key", ref, func(k platform.AIAPIKey) string { return k.ID }, func(k platform.AIAPIKey) string { return k.Name })
}

// keyLimit parses the token limit of a key. Zero is refused here: a key
// cannot have it, and it must not turn into "no limit".
func keyLimit(what, text string) (float64, error) {
	limit, err := whole(what, text)
	if err == nil && limit == 0 {
		err = usagef("a key cannot have a limit of 0: revoke the key to stop it")
	}
	return limit, err
}

// expiry parses when something ends: a number of days ("90d"), a date or a
// time.
func expiry(text string) (time.Time, error) {
	var at time.Time
	if days, err := strconv.Atoi(strings.TrimSuffix(text, "d")); err == nil && strings.HasSuffix(text, "d") {
		at = time.Now().AddDate(0, 0, days)
	} else if at, err = time.Parse(time.RFC3339, text); err != nil {
		if at, err = time.Parse(time.DateOnly, text); err != nil {
			return at, usagef("--expires is a number of days (90d), a date (2030-12-31) or an RFC 3339 time, got %q", text)
		}
	}
	if !at.After(time.Now()) {
		return at, usagef("--expires has to be in the future, got %q", text)
	}
	return at, nil
}

func (a *app) aiKeyCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "key", Aliases: []string{"keys"}, Short: "Manage the API keys applications call models with"}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List API keys, with the tokens used this month",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			keys, err := client.ListAIAPIKeys(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(keys))
			for _, k := range keys {
				rows = append(rows, aiKeyRow(k))
			}
			return a.print(cmd, output.View{Data: keys, Columns: aiKeyColumns, Rows: rows, Empty: "No API keys yet."})
		}),
	})

	var models []string
	var expires, limit string
	create := &cobra.Command{
		Use:   "create <name>",
		Short: "Create an API key; it is shown once",
		Long: `Create an API key for the inference API. It belongs to the tenant and can do
nothing but call models.

The key is printed once and cannot be read again. Of an existing key only the
token limit can be changed ("rso ai key limit").

  rso ai key create shop --model small-model:latest --expires 90d --limit 1000000`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := platform.AIAPIKeyInput{Name: args[0]}
			for _, model := range models {
				if model = strings.TrimSpace(model); model == "" {
					// Left out, it would become a key of every model.
					return usagef("--model needs the name of a model")
				}
				in.Models = append(in.Models, model)
			}
			var err error
			if cmd.Flags().Changed("expires") {
				if in.ExpiresAt, err = expiry(expires); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("limit") {
				if in.MonthlyTokenLimit, err = keyLimit("--limit", limit); err != nil {
					return err
				}
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			created, err := client.CreateAIAPIKey(cmd.Context(), in)
			if err != nil {
				return err
			}
			row := aiKeyRow(created.APIKey)
			return a.print(cmd, output.View{Data: created, Fields: [][2]string{
				{"ID", row[0]}, {"Name", row[1]}, {"API key", created.Secret}, {"Models", row[3]}, {"Monthly limit", row[5]}, {"Expires", row[6]},
			}})
		},
	}
	create.Flags().StringArrayVar(&models, "model", nil, "only this model; without a tag every tag of it (repeatable, default: every model)")
	create.Flags().StringVar(&expires, "expires", "", "when the key stops working: 90d, 2030-12-31 or an RFC 3339 time (default: never)")
	create.Flags().StringVar(&limit, "limit", "", "tokens the key may use in a calendar month (default: no limit of its own)")
	cmd.AddCommand(create)

	var none bool
	setLimit := &cobra.Command{
		Use:   "limit <key> (<tokens> | --none)",
		Short: "Set how many tokens a key may use in a month",
		Long: `Set how many tokens a key, given by name or id, may use in a calendar month
(UTC), prompts and answers together. It applies at once and the key itself
stays the same; --none takes the limit away. The tenant's token quota holds
either way.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if none == (len(args) == 2) {
				return usagef("give either the number of tokens or --none")
			}
			// Zero is how the SDK is told "no limit"; only --none means that.
			tokens := 0.0
			if !none {
				var err error
				if tokens, err = keyLimit("the limit", args[1]); err != nil {
					return err
				}
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			key, err := findAIKey(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			if key, err = client.SetAIAPIKeyTokenLimit(cmd.Context(), key.ID, tokens); err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: key, Columns: aiKeyColumns, Rows: [][]string{aiKeyRow(*key)}})
		},
	}
	setLimit.Flags().BoolVar(&none, "none", false, "take the limit away")
	cmd.AddCommand(setLimit)

	cmd.AddCommand(a.deleteCommand("revoke <key>", "Revoke an API key, by name or id",
		"Revoke API key %s? Applications using it stop working.", "Revoked API key %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			key, err := findAIKey(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			return client.RevokeAIAPIKey(cmd.Context(), key.ID)
		})))
	return cmd
}

func aiLimitView(limits []platform.AIModelTokenLimit) output.View {
	rows := make([][]string, 0, len(limits))
	for _, l := range limits {
		limit, percent := count(l.Limit), ""
		if l.Limit == 0 {
			limit = "0 (switched off)"
		} else {
			percent = strconv.FormatFloat(l.Used/l.Limit*100, 'f', 0, 64) + "%"
		}
		rows = append(rows, []string{l.Model, count(l.Used), limit, percent})
	}
	return output.View{Data: limits, Columns: []string{"MODEL", "USED THIS MONTH", "MONTHLY LIMIT", "USE"}, Rows: rows, Empty: "No model has a limit of its own."}
}

func (a *app) aiLimitCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "limit", Aliases: []string{"limits"}, Short: "Limit the tokens the tenant uses of single models",
		Long: `Limit how many tokens the whole tenant may use of one model in a calendar
month (UTC). A limit holds beneath the tenant's token quota and beside the
limits of single API keys ("rso ai key limit"), and applies at once.`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List the models that have a limit",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			limits, err := client.ListAIModelTokenLimits(cmd.Context())
			if err != nil {
				return err
			}
			return a.print(cmd, aiLimitView(limits))
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "set <model> <tokens>",
		Short: "Limit the tokens used of a model in a month; 0 switches the model off",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			tokens, err := whole("the limit", args[1])
			if err != nil {
				return err
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			limits, err := client.SetAIModelTokenLimit(cmd.Context(), args[0], tokens)
			if err != nil {
				return err
			}
			if tokens == 0 {
				a.note(cmd, `Model %s is switched off for the tenant. "rso ai limit remove %s" takes the limit away.`, args[0], args[0])
			}
			return a.print(cmd, aiLimitView(limits))
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "remove <model>",
		Short: "Take the limit of a model away",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			limits, err := client.RemoveAIModelTokenLimit(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			a.note(cmd, "Model %s has no limit of its own.", args[0])
			return a.print(cmd, aiLimitView(limits))
		}),
	})
	return cmd
}
