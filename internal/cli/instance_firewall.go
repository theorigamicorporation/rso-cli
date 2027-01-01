package cli

import (
	"context"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var firewallColumns = []string{"POSITION", "DIRECTION", "ACTION", "PROTOCOL", "SOURCE", "SOURCE PORTS", "DESTINATION", "PORTS", "ENABLED", "COMMENT"}

func firewallRow(r platform.HeldFirewallRule) []string {
	comment, blank := deref(r.Comment), "any"
	if !r.Editable {
		// What such a rule leaves out is not known to be "any".
		comment, blank = "fixed: "+first(deref(r.Description), comment), ""
	}
	return []string{strconv.Itoa(r.Position), lower(r.Direction), lower(r.Action), first(lower(deref(r.Protocol)), blank), first(deref(r.Source), blank),
		first(deref(r.SourcePorts), blank), first(deref(r.Dest), blank), first(deref(r.DestPorts), blank), yesNo(r.Enabled), comment}
}

// firewallRuleText tells a rule in a line, to ask about it.
func firewallRuleText(r platform.HeldFirewallRule) string {
	row := firewallRow(r)
	text := row[1] + " " + row[2] + " " + row[3] + " from " + row[4] + " to " + row[6] + " port " + row[7]
	if row[9] != "" {
		text += " (" + row[9] + ")"
	}
	return text
}

// printFirewall prints the rules, and as remarks what they do not say.
func (a *app) printFirewall(cmd *cobra.Command, f *platform.InstanceFirewall) error {
	rows := make([][]string, 0, len(f.Rules))
	for _, r := range f.Rules {
		rows = append(rows, firewallRow(r))
	}
	if f.Enabled {
		a.note(cmd, "The firewall is on. Traffic no rule matches: incoming %s, outgoing %s.", lower(f.PolicyIn), lower(f.PolicyOut))
	} else {
		a.note(cmd, "The firewall is off: no rule applies.")
	}
	if f.SiteFirewallEnabled != nil && !*f.SiteFirewallEnabled {
		a.note(cmd, "The platform does not apply the rules of any instance at the moment. This is nothing you did: contact support.")
	}
	if f.Enabled && f.PolicyIn != platform.FirewallAccept && !letsIn(f) {
		a.note(cmd, `No rule lets incoming traffic in, so nobody can connect, SSH included. Add one with "rso instance firewall rule add".`)
	}
	return a.print(cmd, output.View{Data: f, Columns: firewallColumns, Rows: rows, Empty: "No rules."})
}

func letsIn(f *platform.InstanceFirewall) bool {
	for _, r := range f.Rules {
		// What a fixed rule does is not always known.
		if r.Enabled && (!r.Editable || r.Direction == platform.FirewallIn && r.Action == platform.FirewallAccept) {
			return true
		}
	}
	return false
}

// onInstance runs a command body with the instance that was named.
func (a *app) onInstance(run func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error) func(*cobra.Command, []string) error {
	return a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
		instance, err := findInstance(cmd.Context(), client, args[0])
		if err != nil {
			return err
		}
		return run(cmd, client, instance.ID, args)
	})
}

func (a *app) instanceFirewallCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "firewall", Short: "Filter the traffic of an instance",
		Long: `Filter the incoming and outgoing traffic of an instance. Its firewall is off
until it is turned on. Rules are matched from position 0 down and the first
that matches decides; traffic no rule matches gets the policy of its direction.

Add a rule for SSH before you block incoming traffic, or nobody can connect:

  rso instance firewall rule add build-1 --protocol tcp --port 22 --source 198.51.100.0/24
  rso instance firewall enable build-1 --incoming drop`}

	cmd.AddCommand(&cobra.Command{
		Use:   "show <instance>",
		Short: "Show the rules of an instance's firewall",
		Args:  cobra.ExactArgs(1),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, _ []string) error {
			f, err := client.GetInstanceFirewall(cmd.Context(), instance)
			if err != nil {
				return err
			}
			return a.printFirewall(cmd, f)
		}),
	})

	var incoming, outgoing string
	enable := &cobra.Command{
		Use:   "enable <instance>",
		Short: "Turn the firewall on, and choose what happens to traffic no rule matches",
		Long: `Turn the firewall of an instance on. --incoming and --outgoing say what happens
to traffic no rule matches: accept, drop (say nothing) or reject (answer the
sender). Without them the policies stay as they are, also when the firewall is
on already.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			on := true
			in := platform.FirewallOptions{Enabled: &on}
			for _, policy := range []struct {
				flag, value string
				into        **string
			}{{"incoming", incoming, &in.PolicyIn}, {"outgoing", outgoing, &in.PolicyOut}} {
				if cmd.Flags().Changed(policy.flag) {
					action, err := firewallAction("--"+policy.flag, policy.value)
					if err != nil {
						return err
					}
					*policy.into = &action
				}
			}
			return a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, _ []string) error {
				f, err := client.SetInstanceFirewallOptions(cmd.Context(), instance, in)
				if err != nil {
					return err
				}
				return a.printFirewall(cmd, f)
			})(cmd, args)
		},
	}
	enable.Flags().StringVar(&incoming, "incoming", "", "incoming traffic no rule matches: accept, drop or reject (default: unchanged)")
	enable.Flags().StringVar(&outgoing, "outgoing", "", "outgoing traffic no rule matches: accept, drop or reject (default: unchanged)")
	cmd.AddCommand(enable)

	cmd.AddCommand(&cobra.Command{
		Use:   "disable <instance>",
		Short: "Turn the firewall off; its rules are kept",
		Args:  cobra.ExactArgs(1),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, _ []string) error {
			off := false
			f, err := client.SetInstanceFirewallOptions(cmd.Context(), instance, platform.FirewallOptions{Enabled: &off})
			if err != nil {
				return err
			}
			return a.printFirewall(cmd, f)
		}),
	})

	cmd.AddCommand(a.firewallRuleCommand())
	return cmd
}

func firewallAction(what, value string) (string, error) {
	return oneOf(what, value, platform.FirewallAccept, platform.FirewallDrop, platform.FirewallReject)
}

// heldRule reads the rules and returns the one at a position, with the
// version of the list it was read from: a change is made to that version, so
// it cannot hit another rule.
func heldRule(ctx context.Context, client *platform.Client, instance int, text string) (*platform.HeldFirewallRule, string, error) {
	position, err := strconv.Atoi(text)
	if err != nil {
		return nil, "", usagef("a position is a number, got %q", text)
	}
	f, err := client.GetInstanceFirewall(ctx, instance)
	if err != nil {
		return nil, "", err
	}
	for i := range f.Rules {
		if f.Rules[i].Position != position {
			continue
		}
		if !f.Rules[i].Editable {
			return nil, "", usagef("the rule at position %d was set by an administrator and cannot be changed here", position)
		}
		return &f.Rules[i], deref(f.RulesDigest), nil
	}
	return nil, "", notFoundf("There is no rule at position %d", position)
}

func (a *app) firewallRuleCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "rule", Aliases: []string{"rules"}, Short: "Add, move and remove the rules of an instance's firewall"}

	var direction, action, protocol, source, dest, ports, sourcePorts, comment string
	var disabled bool
	var at int
	add := &cobra.Command{
		Use:   "add <instance>",
		Short: "Add a rule, at the top unless --at says otherwise",
		Long: `Add a rule to an instance's firewall. What is left out matches anything.
Addresses and ports are lists with commas, of IPv4 or IPv6 but not both; a
range of ports is from:to, and ports need --protocol tcp or udp.

  rso instance firewall rule add build-1 --protocol tcp --port 80,443
  rso instance firewall rule add build-1 --action drop --source 203.0.113.0/24 --at 2`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rule := platform.FirewallRule{Enabled: !disabled}
			var err error
			if rule.Direction, err = oneOf("--direction", direction, platform.FirewallIn, platform.FirewallOut); err != nil {
				return err
			}
			if rule.Action, err = firewallAction("--action", action); err != nil {
				return err
			}
			if cmd.Flags().Changed("protocol") {
				word, err := oneOf("--protocol", protocol, platform.FirewallTCP, platform.FirewallUDP, platform.FirewallICMP, platform.FirewallICMPv6)
				if err != nil {
					return err
				}
				rule.Protocol = &word
			}
			for _, field := range []struct {
				flag  string
				value *string
				into  **string
			}{{"source", &source, &rule.Source}, {"dest", &dest, &rule.Dest}, {"port", &ports, &rule.DestPorts}, {"source-port", &sourcePorts, &rule.SourcePorts}, {"comment", &comment, &rule.Comment}} {
				if !cmd.Flags().Changed(field.flag) {
					continue
				}
				if strings.TrimSpace(*field.value) == "" {
					// Left out it would match anything, which is not what an
					// empty variable of a script means.
					return usagef("--%s is empty", field.flag)
				}
				*field.into = field.value
			}
			if changed(cmd, "port", "source-port") && (rule.Protocol == nil || *rule.Protocol != platform.FirewallTCP && *rule.Protocol != platform.FirewallUDP) {
				return usagef("ports need --protocol tcp or udp")
			}
			if at < 0 {
				return usagef("--at is a position, from 0 at the top")
			}
			return a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, _ []string) error {
				if at > 0 {
					current, err := client.GetInstanceFirewall(cmd.Context(), instance)
					if err != nil {
						return err
					}
					if at > len(current.Rules) {
						return usagef("--at is at most %d: the instance has that many rules", len(current.Rules))
					}
				}
				f, err := client.AddFirewallRule(cmd.Context(), instance, rule)
				if err != nil {
					return err
				}
				if at > 0 {
					moved, err := client.MoveFirewallRule(cmd.Context(), instance, 0, at, deref(f.RulesDigest))
					if err != nil {
						a.note(cmd, `The rule was added at the top and could not be moved: see "rso instance firewall show %s".`, args[0])
						return err
					}
					f = moved
				}
				return a.printFirewall(cmd, f)
			})(cmd, args)
		},
	}
	flags := add.Flags()
	flags.StringVar(&direction, "direction", "in", "traffic the rule is for: in or out")
	flags.StringVar(&action, "action", "accept", "what to do with it: accept, drop or reject")
	flags.StringVar(&protocol, "protocol", "", "tcp, udp, icmp or icmpv6 (default: any)")
	flags.StringVar(&source, "source", "", "addresses or networks it comes from (default: any)")
	flags.StringVar(&dest, "dest", "", "addresses or networks it goes to (default: any)")
	flags.StringVar(&ports, "port", "", "ports it goes to, for example 80,443 or 8000:8100 (default: any)")
	flags.StringVar(&sourcePorts, "source-port", "", "ports it comes from (default: any)")
	flags.StringVar(&comment, "comment", "", "what the rule is for")
	flags.BoolVar(&disabled, "disabled", false, "add the rule switched off")
	flags.IntVar(&at, "at", 0, "position the rule ends up at, from 0 at the top")
	cmd.AddCommand(add)

	cmd.AddCommand(&cobra.Command{
		Use:   "move <instance> <position> <new-position>",
		Short: "Move a rule to another position",
		Args:  cobra.ExactArgs(3),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			to, err := strconv.Atoi(args[2])
			if err != nil || to < 0 {
				return usagef("a position is a number from 0 at the top, got %q", args[2])
			}
			rule, digest, err := heldRule(cmd.Context(), client, instance, args[1])
			if err != nil {
				return err
			}
			f, err := client.MoveFirewallRule(cmd.Context(), instance, rule.Position, to, digest)
			if err != nil {
				return err
			}
			return a.printFirewall(cmd, f)
		}),
	})

	var yes bool
	remove := &cobra.Command{
		Use:   "remove <instance> <position>",
		Short: "Remove a rule",
		Args:  cobra.ExactArgs(2),
		RunE: a.onInstance(func(cmd *cobra.Command, client *platform.Client, instance int, args []string) error {
			rule, digest, err := heldRule(cmd.Context(), client, instance, args[1])
			if err != nil {
				return err
			}
			if err := a.confirm(cmd, yes, "Remove this rule of instance "+args[0]+": "+firewallRuleText(*rule)+"?"); err != nil {
				return err
			}
			f, err := client.DeleteFirewallRule(cmd.Context(), instance, rule.Position, digest)
			if err != nil {
				return err
			}
			return a.printFirewall(cmd, f)
		}),
	}
	remove.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	cmd.AddCommand(remove)
	return cmd
}
