package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

// signInAgain is the remark for a tenant the access token in use does not
// list: a token lists the tenants its bearer belonged to when it was issued.
const signInAgain = `The access token in use was issued before you belonged to this tenant and cannot act in it yet: sign in again ("rso login", or a new token in automation).`

func (a *app) tenantCreateCommand() *cobra.Command {
	var region string
	var use, wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a tenant and become its administrator",
		Long: `Create a tenant. You become its administrator. Names are not unique: the id
that is printed is what identifies the tenant.

  rso tenant create acme --region EU_WEST_1 --wait

The tenant is set up in the background and can be used once that is done:
--wait waits for it, "rso tenant status" asks how far it is.

The new tenant becomes the tenant in use when you have chosen none and it is
the only one you belong to, as after "rso login", or when you pass --use.
Otherwise the tenant in use stays what it was.

An access token lists the tenants its bearer belonged to when it was issued.
The saved sign-in is renewed after the tenant is created; a token from
RSO_ACCESS_TOKEN cannot be, and a new one is needed to act in the tenant.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := a.client(true)
			if err != nil {
				return err
			}
			tenant, err := client.CreateTenant(cmd.Context(), args[0], region)
			if err != nil {
				return err
			}
			// The id first: it is the one thing that cannot be found again
			// by asking, whatever happens to the wait.
			if err := a.print(cmd, output.View{Data: tenant, Fields: [][2]string{
				{"ID", tenant.ID}, {"Name", tenant.Name}, {"Region", tenant.Region},
			}}); err != nil {
				return err
			}
			label := tenantLabel(platform.TenantMembership(*tenant))
			if wait {
				a.note(cmd, "Waiting for tenant %s to be set up...", label)
				if _, err := a.waitForTenant(cmd.Context(), client, tenant.ID, timeout); err != nil {
					return err
				}
				a.note(cmd, "Tenant %s is ready.", label)
			}

			me, err := client.Me(cmd.Context())
			if err != nil {
				return err
			}
			listed, others := false, 0
			for _, membership := range me.Tenants {
				if membership.ID == tenant.ID {
					listed = true
				} else {
					others++
				}
			}
			store, err := a.store()
			if err != nil {
				return err
			}
			settings, err := store.Settings()
			if err != nil {
				return err
			}
			// The rule of "rso login": the only tenant there is needs no
			// choosing; a choice made earlier is never replaced unasked.
			if use || (settings.Tenant == "" && others == 0) {
				settings.Tenant, settings.TenantName, settings.Region = tenant.ID, tenant.Name, tenant.Region
				if err := store.SaveSettings(settings); err != nil {
					return err
				}
				a.note(cmd, "Using tenant %s.", label)
			} else {
				a.note(cmd, `The tenant in use did not change: to act in the new one run "rso tenant use %s".`, tenant.ID)
			}
			if !listed {
				a.note(cmd, signInAgain)
			}
			return nil
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&region, "region", "", "region to create the tenant in, for example "+platform.RegionEUWest1+" (default: the platform's)")
	flags.BoolVar(&use, "use", false, "use the new tenant for later commands")
	flags.BoolVar(&wait, "wait", false, "wait until the tenant is set up")
	flags.DurationVar(&timeout, "timeout", 10*time.Minute, "with --wait: how long to wait")
	return cmd
}

// waitForTenant waits until a tenant is set up. The status comes back with
// the error too when there is one to show.
func (a *app) waitForTenant(ctx context.Context, client *platform.Client, id string, timeout time.Duration) (*platform.TenantStatus, error) {
	status, err := client.WaitForTenant(ctx, id, platform.WaitOptions{Interval: a.env.PollInterval, Timeout: timeout})
	var notReady *platform.TenantNotReadyError
	switch {
	case err == nil:
		return status, nil
	case errors.As(err, &notReady):
		if notReady.Status.State == platform.TenantFailed {
			return status, fmt.Errorf("the setup of tenant %s failed: %s", id, first(notReady.Status.Message, "the platform gave no reason"))
		}
		return status, fmt.Errorf("tenant %s is not set up and nothing is setting it up: %s", id, first(notReady.Status.Message, "the platform gave no reason"))
	case status != nil && ctx.Err() == nil && platform.KindOf(err) == platform.KindOther:
		return status, fmt.Errorf(`tenant %s is still being set up after %s: ask again with "rso tenant status %s"`, id, timeout, id)
	}
	return status, err
}

func tenantStatusFields(status *platform.TenantStatus) [][2]string {
	fields := [][2]string{
		{"ID", status.ID}, {"Name", status.Name}, {"Region", status.Region},
		{"State", string(status.State)}, {"Message", status.Message},
		{"Usable with this sign-in", yesNo(status.Selectable)},
	}
	for _, part := range status.Parts {
		value := part.State
		if detail := first(part.Error, part.Detail); detail != "" {
			value += " (" + detail + ")"
		}
		fields = append(fields, [2]string{"Part " + part.Part, value})
	}
	return fields
}

func (a *app) tenantStatusCommand() *cobra.Command {
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "status [<tenant>]",
		Short: "Show whether a tenant is set up and can be used",
		Long: `Show how far the setup of a tenant is: of the one given by id or name, or of
the tenant in use. A tenant is READY, SETTING_UP, FAILED (a part of the setup
failed; the message says which) or NOT_SET_UP.

"Usable with this sign-in" says whether the access token in use lists the
tenant. A token lists the tenants its bearer belonged to when it was issued,
so one from before the tenant was created has to be replaced by signing in
again.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := a.client(true)
			if err != nil {
				return err
			}
			id := client.Tenant()
			if len(args) == 1 {
				tenant, err := a.resolveTenant(cmd.Context(), client, args[0])
				if err != nil {
					return err
				}
				id = tenant.ID
			}
			if id == "" {
				return errNoTenant
			}
			var status *platform.TenantStatus
			var waitErr error
			if wait {
				a.note(cmd, "Waiting for tenant %s to be set up...", id)
				status, waitErr = a.waitForTenant(cmd.Context(), client, id, timeout)
			} else {
				status, err = client.TenantStatus(cmd.Context(), id)
			}
			if err != nil {
				return err
			}
			if status == nil {
				return waitErr
			}
			if err := a.print(cmd, output.View{Data: status, Fields: tenantStatusFields(status)}); err != nil {
				return err
			}
			if !status.Selectable {
				a.note(cmd, signInAgain)
			}
			return waitErr
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the tenant is set up")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Minute, "with --wait: how long to wait")
	return cmd
}

// resolveTenant finds a tenant by id or name among those the access token
// lists. One the token does not list yet, created a moment ago, is found by
// its id only.
func (a *app) resolveTenant(ctx context.Context, client *platform.Client, want string) (*platform.Tenant, error) {
	me, err := client.Me(ctx)
	if err != nil {
		return nil, err
	}
	found, notListed := findTenant(me.Tenants, want)
	if notListed == nil {
		tenant := platform.Tenant(*found)
		return &tenant, nil
	}
	for _, membership := range me.Tenants {
		if strings.EqualFold(membership.Name, want) {
			// A name shared by several tenants: never guess.
			return nil, notListed
		}
	}
	if tenant, err := client.GetTenant(ctx, want); err == nil {
		return tenant, nil
	}
	return nil, notListed
}

func blockerCount(blocker platform.TenantBlocker) string {
	if blocker.Count == nil {
		return ""
	}
	return strconv.Itoa(*blocker.Count)
}

func (a *app) tenantDeleteCommand() *cobra.Command {
	var confirm string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "delete <tenant> --confirm <name>",
		Short: "Delete a tenant that holds nothing any more",
		Long: `Delete a tenant, given by id or name. A name that several of your tenants
share is refused: use the id. This cannot be undone, so the tenant's name has
to be repeated with --confirm; on a terminal the command asks for it instead.

  rso tenant delete 11111111-1111-4111-8111-111111111111 --confirm acme

The platform refuses while the tenant still holds anything that costs money
or keeps data, and deletes none of it: the command lists what is in the way
and exits with code 6. Delete those things first. --dry-run lists them
without deleting anything.

A platform can have the deletion of tenants switched off (exit code 8). A
deletion that stopped half way is finished by running the command again.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := a.client(true)
			if err != nil {
				return err
			}
			tenant, err := a.resolveTenant(cmd.Context(), client, args[0])
			if err != nil {
				return err
			}
			label := tenantLabel(platform.TenantMembership(*tenant))

			if dryRun {
				blockers, err := client.TenantDeletionBlockers(cmd.Context(), tenant.ID)
				if err != nil {
					return err
				}
				if blockers == nil {
					blockers = []platform.TenantBlocker{}
				}
				rows := make([][]string, 0, len(blockers))
				for _, blocker := range blockers {
					rows = append(rows, []string{blocker.Kind, blockerCount(blocker), strings.Join(blocker.Names, ", "), blocker.Message})
				}
				return a.print(cmd, output.View{Data: blockers, Columns: []string{"KIND", "COUNT", "NAMES", "MESSAGE"}, Rows: rows,
					Empty: "Nothing is in the way of deleting tenant " + label + "."})
			}

			if confirm == "" {
				if !isTerminal(a.env.In) {
					return usagef("deleting tenant %s cannot be undone. Pass --confirm with the tenant's name to go ahead", label)
				}
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Deleting tenant %s cannot be undone. Type the tenant's name to go ahead: ", label)
				answer, _ := bufio.NewReader(a.env.In).ReadString('\n')
				if confirm = strings.TrimSpace(answer); confirm == "" {
					return usagef("cancelled")
				}
			}
			if confirm != tenant.Name {
				return usagef("%q is not the name of tenant %s: nothing was deleted", confirm, label)
			}

			if err := client.DeleteTenant(cmd.Context(), tenant.ID, confirm); err != nil {
				a.explainRefusedDelete(cmd, label, err)
				return err
			}
			a.note(cmd, "Deleted tenant %s.", label)

			store, err := a.store()
			if err != nil {
				return err
			}
			settings, err := store.Settings()
			if err != nil {
				return err
			}
			if settings.Tenant == tenant.ID {
				settings.Tenant, settings.TenantName, settings.Region = "", "", ""
				if err := store.SaveSettings(settings); err != nil {
					return err
				}
				a.note(cmd, `It was the tenant in use: choose another with "rso tenant use <tenant>".`)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&confirm, "confirm", "", "the tenant's name, to confirm the deletion")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what is in the way of the deletion and delete nothing")
	return cmd
}

// explainRefusedDelete adds, on standard error, what a person needs to know
// about a deletion the platform did not carry out; the platform's own
// message and the exit code follow from the error itself.
func (a *app) explainRefusedDelete(cmd *cobra.Command, label string, err error) {
	switch {
	case platform.HasCode(err, platform.CodeNotConfigured):
		a.note(cmd, "Deleting tenants is switched off on this platform.")
	case platform.HasCode(err, "TENANT_DELETE_INCOMPLETE"):
		a.note(cmd, "The deletion of tenant %s stopped half way: run the command again to finish it.", label)
	case platform.IsConflict(err):
		blockers := platform.TenantBlockers(err)
		if len(blockers) == 0 {
			return
		}
		a.note(cmd, "Tenant %s was not deleted. It still holds:", label)
		tw := tabwriter.NewWriter(cmd.ErrOrStderr(), 0, 4, 2, ' ', 0)
		for _, blocker := range blockers {
			_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\n", blocker.Kind, first(blockerCount(blocker), "?"), first(strings.Join(blocker.Names, ", "), blocker.Message))
		}
		_ = tw.Flush()
		a.note(cmd, "Delete these first, then run the command again.")
	case platform.IsForbidden(err):
		a.note(cmd, "Deleting a tenant takes its administrator, and an access token that lists the tenant: if you created it a moment ago, sign in again.")
	}
}
