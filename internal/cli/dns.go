package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var dnsZoneColumns = []string{"ZONE", "KIND", "STATUS", "NAME SERVERS"}

func dnsZoneKind(z platform.DNSZone) string {
	if z.Delegated {
		return "own"
	}
	return "platform"
}

func dnsZoneRow(z platform.DNSZone) []string {
	return []string{z.Name, dnsZoneKind(z), z.Status, strings.Join(z.Nameservers, ", ")}
}

func (a *app) printDNSZone(cmd *cobra.Command, z *platform.DNSZone) error {
	return a.print(cmd, output.View{Data: z, Fields: [][2]string{
		{"Zone", z.Name}, {"Kind", dnsZoneKind(*z)}, {"Status", z.Status}, {"Name servers", strings.Join(z.Nameservers, ", ")}, {"Created", when(deref(z.CreatedAt))},
	}})
}

// dnsZoneCommand manages zones of the tenant's own. list is shared with
// "rso dns zones".
func (a *app) dnsZoneCommand(list func(*cobra.Command, []string) error) *cobra.Command {
	zone := &cobra.Command{Use: "zone", Short: "Bring domains of your own to the platform's DNS (preview)",
		Long: `Host the DNS of a domain of your own on the platform:

  rso dns zone create example.com   names the name servers to set
  rso dns zone get example.com      PENDING until the delegation is seen

Set the name servers for the domain at its registrar. Once the zone is
ACTIVE, manage its records with "rso dns record".` + previewNote}

	zone.AddCommand(&cobra.Command{Use: "list", Short: "List the zones the tenant can put records in", Args: cobra.NoArgs, RunE: list})

	zone.AddCommand(&cobra.Command{
		Use:   "get <domain>",
		Short: "Show a zone and its name servers",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			z, err := client.GetDNSZone(cmd.Context(), strings.ToLower(args[0]))
			if err != nil {
				return err
			}
			return a.printDNSZone(cmd, z)
		}),
	})

	zone.AddCommand(&cobra.Command{
		Use:   "create <domain>",
		Short: "Host the DNS of a domain of your own",
		Long:  "Host the DNS of a domain of your own. The answer names the name servers to\nset for the domain at its registrar; nothing in the zone answers before that.\nRunning it again for a zone you have shows the zone.",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			z, err := client.CreateDNSZone(cmd.Context(), strings.ToLower(args[0]))
			if err != nil {
				return err
			}
			if z.Status == platform.DNSZonePending && len(z.Nameservers) > 0 {
				a.note(cmd, "Set these name servers for %s at its registrar: %s", z.Name, strings.Join(z.Nameservers, ", "))
			}
			return a.printDNSZone(cmd, z)
		}),
	})

	remove := a.deleteCommand("delete <domain>", "Stop hosting a zone of your own",
		"Stop hosting the zone %s? The domain no longer resolves through the platform.", "Deleted the zone %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			return client.DeleteDNSZone(cmd.Context(), strings.ToLower(args[0]))
		}))
	remove.Long = "Stop hosting a zone of your own. Refused while the zone has records or\npublished hostnames."
	zone.AddCommand(remove)
	return zone
}

var dnsRecordColumns = []string{"ID", "NAME", "TYPE", "CONTENT", "UPDATED"}

func dnsRecordRow(r platform.DNSRecord) []string {
	return []string{r.ID, r.Name, r.Type, r.Content, when(r.UpdatedAt)}
}

func (a *app) dnsCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "dns", Short: "Manage DNS records in the zones of the tenant"}

	listZones := a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
		zones, err := client.ListDNSZones(cmd.Context())
		if err != nil {
			return err
		}
		rows := make([][]string, 0, len(zones))
		for _, z := range zones {
			rows = append(rows, dnsZoneRow(z))
		}
		return a.print(cmd, output.View{Data: zones, Columns: dnsZoneColumns, Rows: rows, Empty: "This tenant has no zones."})
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "zones",
		Short: "List the zones the tenant can put records in",
		Args:  cobra.NoArgs,
		RunE:  listZones,
	})
	cmd.AddCommand(a.dnsZoneCommand(listZones))

	record := &cobra.Command{Use: "record", Aliases: []string{"records"}, Short: "Manage DNS records"}
	cmd.AddCommand(record)

	var zone string
	list := &cobra.Command{
		Use:   "list",
		Short: "List DNS records",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			records, err := client.ListDNSRecords(cmd.Context(), zone)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(records))
			for _, r := range records {
				rows = append(rows, dnsRecordRow(r))
			}
			return a.print(cmd, output.View{Data: records, Columns: dnsRecordColumns, Rows: rows, Empty: "No DNS records yet."})
		}),
	}
	list.Flags().StringVar(&zone, "zone", "", "only records of this zone")
	record.AddCommand(list)

	record.AddCommand(&cobra.Command{
		Use:   "get <record-id>",
		Short: "Show a DNS record",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			r, err := client.GetDNSRecord(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: r, Fields: [][2]string{
				{"ID", r.ID}, {"Zone", r.Zone}, {"Name", r.Name}, {"Type", r.Type}, {"Content", r.Content},
				{"Created", when(r.CreatedAt)}, {"Created by", deref(r.CreatedBy)}, {"Updated", when(r.UpdatedAt)},
			}})
		}),
	})

	var recordType string
	var ttl int
	create := &cobra.Command{
		Use:   "create <zone> <name> <content>",
		Short: "Create a DNS record",
		Long: `Create a record in a zone. The name is the full name, inside the zone:

  rso dns record create example.com shop.example.com 203.0.113.10
  rso dns record create example.com www.example.com shop.example.com --type CNAME

In a zone of your own there are MX, SRV and CAA records too, and --ttl:

  rso dns record create example.com example.com "10 mail.example.com" --type MX
  rso dns record create example.com _sip._tcp.example.com "10 5 5060 sip.example.com" --type SRV
  rso dns record create example.com example.com '0 issue "ca.example.net"' --type CAA

The content of an SRV record is a priority, a weight, a port and a target. A
CAA record names who may issue certificates for the name; it can stop the
platform from getting one.

A name belongs to the tenant that created its first record until the last
record there is deleted.`,
		Args: cobra.ExactArgs(3),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			kind := strings.ToUpper(recordType)
			switch kind {
			case platform.DNSRecordA, platform.DNSRecordAAAA, platform.DNSRecordCNAME, platform.DNSRecordTXT, platform.DNSRecordMX, platform.DNSRecordSRV, platform.DNSRecordCAA:
			default:
				return usagef("--type is A, AAAA, CNAME, TXT, MX, SRV or CAA, got %q", recordType)
			}
			if err := positive(cmd, "ttl"); err != nil {
				return err
			}
			r, err := client.CreateDNSRecordWith(cmd.Context(), platform.CreateDNSRecordInput{Zone: args[0], Name: args[1], Type: kind, Content: args[2], TTL: ttl})
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: r, Columns: dnsRecordColumns, Rows: [][]string{dnsRecordRow(*r)}})
		}),
	}
	create.Flags().StringVar(&recordType, "type", "A", "record type: A, AAAA, CNAME, TXT or, in a zone of your own, MX, SRV or CAA")
	create.Flags().IntVar(&ttl, "ttl", 0, "in a zone of your own: seconds a resolver may keep the answer, 60 to 86400 (default: the platform's)")
	record.AddCommand(create)

	record.AddCommand(&cobra.Command{
		Use:   "update <record-id> <content>",
		Short: "Change what a DNS record answers",
		Args:  cobra.ExactArgs(2),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			r, err := client.UpdateDNSRecord(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: r, Columns: dnsRecordColumns, Rows: [][]string{dnsRecordRow(*r)}})
		}),
	})

	record.AddCommand(a.deleteCommand("delete <record-id>", "Delete a DNS record",
		"Delete DNS record %s?", "Deleted DNS record %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			return client.DeleteDNSRecord(cmd.Context(), args[0])
		})))
	return cmd
}
