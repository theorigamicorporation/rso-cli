package cli

import (
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var revisionColumns = []string{"REVISION", "STATE", "TRAFFIC", "LATEST", "CREATED", "IMAGE", "MESSAGE"}

func missingText(r platform.AppRevision) string {
	names := make([]string, 0, len(r.Missing))
	for _, m := range r.Missing {
		names = append(names, lower(m.Kind)+" "+m.Name)
	}
	if len(names) == 0 {
		return ""
	}
	return "missing: " + strings.Join(names, ", ")
}

func revisionRow(r platform.AppRevision) []string {
	return []string{r.Name, r.State, strconv.Itoa(r.TrafficPercent) + "%", yesNo(r.Latest), when(deref(r.CreatedAt)), strings.Join(r.Images, ","), first(missingText(r), deref(r.Message))}
}

func (a *app) appRevisionsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "revisions <app>",
		Short: "List the revisions of an app that are still there, newest first",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			revisions, err := client.ListAppRevisions(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(revisions))
			for _, r := range revisions {
				rows = append(rows, revisionRow(r))
			}
			return a.print(cmd, output.View{Data: revisions, Columns: revisionColumns, Rows: rows, Empty: "The app has no revisions."})
		}),
	}
}

// previousRevision is the newest revision that can serve and is older than
// all that get requests now.
func previousRevision(revisions []platform.AppRevision) string {
	oldest := -1
	for i, r := range revisions {
		if r.TrafficPercent > 0 {
			oldest = i
		}
	}
	if oldest < 0 {
		return ""
	}
	for _, r := range revisions[oldest+1:] {
		if r.State == platform.AppRevisionReady && len(r.Missing) == 0 {
			return r.Name
		}
	}
	return ""
}

func (a *app) appRollbackCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rollback <app> [<revision>]",
		Short: "Send all requests to an earlier revision of an app",
		Long: `Send all requests of an app to an earlier revision: the one named, or the
newest one before those that get requests now (see "rso app revisions").

Nothing is deployed, and the app then stays on that revision: later deploys
get no requests until "rso app traffic <app> --latest" sends them some.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			revision := ""
			if len(args) == 2 {
				revision = args[1]
			} else {
				revisions, err := client.ListAppRevisions(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				revision = previousRevision(revisions)
			}
			if revision == "" {
				return notFoundf(`App %s has no earlier revision that can serve: see "rso app revisions %s"`, args[0], args[0])
			}
			app, err := client.SetAppTraffic(cmd.Context(), args[0], []platform.AppTraffic{{Revision: revision, Percent: 100}})
			if err != nil {
				return err
			}
			a.note(cmd, `App %[1]s is on revision %[2]s and stays there: later deploys get no requests until "rso app traffic %[1]s --latest".`, args[0], revision)
			return a.print(cmd, output.View{Data: app, Fields: appFields(app)})
		}),
	}
}

// trafficShares parses revision=percent pairs; "latest" stands for the
// newest revision that is ready.
func trafficShares(texts []string) ([]platform.AppTraffic, error) {
	if len(texts) > 2 {
		return nil, usagef("requests can be split between two revisions at most")
	}
	shares, sum := make([]platform.AppTraffic, 0, len(texts)), 0
	for _, text := range texts {
		revision, right, _ := strings.Cut(text, "=")
		percent, err := strconv.Atoi(strings.TrimSuffix(right, "%"))
		if revision == "" || err != nil || percent < 1 || percent > 100 {
			return nil, usagef("a share is <revision>=<percent> or latest=<percent>, got %q", text)
		}
		if revision == "latest" {
			revision = ""
		}
		shares = append(shares, platform.AppTraffic{Revision: revision, Percent: percent})
		sum += percent
	}
	if sum != 100 {
		return nil, usagef("the shares have to make 100, got %d", sum)
	}
	if len(shares) == 2 && shares[0].Revision == shares[1].Revision {
		return nil, usagef("the same revision was given twice")
	}
	return shares, nil
}

func (a *app) appTrafficCommand() *cobra.Command {
	var latest bool
	cmd := &cobra.Command{
		Use:   "traffic <app> (<revision>=<percent>... | --latest)",
		Short: "Split an app's requests between two revisions, or send them to the latest",
		Long: `Say which revisions of an app get its requests: one or two, in shares that
make 100. "latest" is the newest revision that is ready, whichever that is.

  rso app traffic web web-00007=90 latest=10
  rso app traffic web --latest

--latest sends everything to the latest again, which is the usual state. While
no share is for it, later deploys get no requests. Each revision that gets
requests runs instances of its own, and is metered for them.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if latest == (len(args) > 1) {
				return usagef("give the shares as <revision>=<percent>, or --latest")
			}
			shares := []platform.AppTraffic{{Percent: 100}}
			if !latest {
				var err error
				if shares, err = trafficShares(args[1:]); err != nil {
					return err
				}
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			app, err := client.SetAppTraffic(cmd.Context(), args[0], shares)
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: app, Fields: appFields(app)})
		},
	}
	cmd.Flags().BoolVar(&latest, "latest", false, "send all requests to the latest revision")
	return cmd
}
