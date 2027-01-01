package cli

import (
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

func lifecycleText(r platform.BucketLifecycleRule) string {
	var parts []string
	for _, part := range []struct {
		what string
		days *int
	}{
		{"delete objects", r.ExpireAfterDays},
		{"delete old versions", r.ExpireOldVersionsAfterDays},
		{"drop unfinished uploads", r.AbortUploadsAfterDays},
	} {
		if part.days != nil {
			parts = append(parts, part.what+" after "+strconv.Itoa(*part.days)+" days")
		}
	}
	return first(r.Prefix, "whole bucket") + ": " + strings.Join(parts, ", ")
}

func bucketSettingsFields(s *platform.BucketSettings) [][2]string {
	lock := "no"
	if s.ObjectLock != nil {
		lock = "yes, new objects are not locked"
		if days := s.ObjectLock.DefaultRetentionDays; days != nil {
			lock = "yes, new objects are locked for " + strconv.Itoa(*days) + " days"
		}
	}
	fields := [][2]string{
		{"Name", s.Name}, {"Versioning", lower(s.Versioning)}, {"Object lock", lock},
		{"Public read", yesNo(s.PublicRead)}, {"Public URL", deref(s.PublicURL)},
	}
	switch {
	case !s.LifecycleAvailable:
		fields = append(fields, [2]string{"Lifecycle", "not offered here"})
	case len(s.LifecycleRules) == 0:
		fields = append(fields, [2]string{"Lifecycle", "no rules"})
	}
	for _, r := range s.LifecycleRules {
		fields = append(fields, [2]string{"Lifecycle", lifecycleText(r)})
	}
	if len(s.CORSRules) == 0 {
		fields = append(fields, [2]string{"CORS", "no rules"})
	}
	for _, r := range s.CORSRules {
		fields = append(fields, [2]string{"CORS", strings.Join(r.AllowedMethods, ",") + " from " + strings.Join(r.AllowedOrigins, ", ")})
	}
	return fields
}

func (a *app) bucketSettingsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "settings <bucket>",
		Short: "Show a bucket's versioning, public access, retention, lifecycle and CORS rules",
		Long: `Show the settings of a bucket: versioning, public access, how long new objects
are locked, and its lifecycle and CORS rules. Change them with "rso bucket
update"; -o yaml prints the rules in the form that command reads.`,
		Args: cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			s, err := client.GetBucketSettings(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: s, Fields: bucketSettingsFields(s)})
		}),
	}
}

// bucketChange is one setting to change; each is a call of its own.
type bucketChange struct {
	flag  string
	apply func(client *platform.Client, cmd *cobra.Command, bucket string) (*platform.BucketSettings, error)
}

// bucketUpdate is what "rso bucket update" was asked to set.
type bucketUpdate struct {
	versioning, publicRead, retention, lifecycle, cors string
	noLifecycle, noCORS, yes                           bool
}

// changes checks everything that was given before the first call is made.
// deletes says that a lifecycle rule will delete objects.
func (u *bucketUpdate) changes(a *app, cmd *cobra.Command) (changes []bucketChange, deletes bool, err error) {
	add := func(flag string, apply func(client *platform.Client, cmd *cobra.Command, bucket string) (*platform.BucketSettings, error)) {
		changes = append(changes, bucketChange{flag, apply})
	}
	onOff := func(flag, value string) (bool, error) {
		word, err := oneOf("--"+flag, value, "ON", "OFF")
		return word == "ON", err
	}
	if u.lifecycle == "-" && u.cors == "-" {
		return nil, false, usagef("only one of --lifecycle and --cors can come from standard input")
	}
	if cmd.Flags().Changed("versioning") {
		on, err := onOff("versioning", u.versioning)
		if err != nil {
			return nil, false, err
		}
		add("versioning", func(client *platform.Client, cmd *cobra.Command, bucket string) (*platform.BucketSettings, error) {
			return client.SetBucketVersioning(cmd.Context(), bucket, on)
		})
	}
	if cmd.Flags().Changed("retention-days") {
		days := 0
		if u.retention != "none" {
			if days, err = strconv.Atoi(u.retention); err != nil || days < 1 || days > 365 {
				return nil, false, usagef("--retention-days is 1 to 365 or none, got %q", u.retention)
			}
		}
		add("retention-days", func(client *platform.Client, cmd *cobra.Command, bucket string) (*platform.BucketSettings, error) {
			return client.SetBucketDefaultRetention(cmd.Context(), bucket, days)
		})
	}
	if u.noLifecycle || cmd.Flags().Changed("lifecycle") {
		var rules []platform.BucketLifecycleRule
		if !u.noLifecycle {
			if err := a.readDocument("lifecycle", u.lifecycle, &rules); err != nil {
				return nil, false, err
			}
			if len(rules) == 0 {
				return nil, false, usagef("--lifecycle holds no rules: --no-lifecycle removes them all")
			}
		}
		for _, r := range rules {
			deletes = deletes || r.ExpireAfterDays != nil || r.ExpireOldVersionsAfterDays != nil
		}
		add("lifecycle", func(client *platform.Client, cmd *cobra.Command, bucket string) (*platform.BucketSettings, error) {
			return client.SetBucketLifecycleRules(cmd.Context(), bucket, rules)
		})
	}
	if u.noCORS || cmd.Flags().Changed("cors") {
		var rules []platform.BucketCORSRule
		if !u.noCORS {
			if err := a.readDocument("cors", u.cors, &rules); err != nil {
				return nil, false, err
			}
			if len(rules) == 0 {
				return nil, false, usagef("--cors holds no rules: --no-cors removes them all")
			}
		}
		add("cors", func(client *platform.Client, cmd *cobra.Command, bucket string) (*platform.BucketSettings, error) {
			return client.SetBucketCORSRules(cmd.Context(), bucket, rules)
		})
	}
	// Opening the bucket comes last: nothing is public before the rest holds.
	if cmd.Flags().Changed("public-read") {
		on, err := onOff("public-read", u.publicRead)
		if err != nil {
			return nil, false, err
		}
		add("public-read", func(client *platform.Client, cmd *cobra.Command, bucket string) (*platform.BucketSettings, error) {
			return client.SetBucketPublicRead(cmd.Context(), bucket, on)
		})
	}
	if len(changes) == 0 {
		return nil, false, usagef("nothing to change: give --versioning, --public-read, --retention-days, --lifecycle or --cors")
	}
	return changes, deletes, nil
}

func (a *app) bucketUpdateCommand() *cobra.Command {
	var u bucketUpdate
	cmd := &cobra.Command{
		Use:   "update <bucket>",
		Short: "Change the settings of a bucket; what is not given stays as it is",
		Long: `Change the settings of a bucket; what is not given stays as it is.

  rso bucket update media --versioning on --public-read off
  rso bucket update media --lifecycle rules.yaml
  rso bucket settings media -o yaml

--public-read on lets anyone on the internet download an object whose name
they know, without a key. --retention-days needs a bucket created with
--object-lock; objects locked already stay locked.

--lifecycle and --cors read a list of rules, as JSON or YAML, from a file or
from standard input (-). The list replaces all the rules there are.

Lifecycle rules, each with one or more numbers of days (1 to 3650); a rule
without a prefix is for the whole bucket:

  - prefix: logs/
    expireAfterDays: 30
  - expireOldVersionsAfterDays: 90
    abortUploadsAfterDays: 7

Rules that delete objects or old versions ask first.

CORS rules let pages of other sites use the bucket from a browser. Without any
rule, pages of every site may:

  - allowedOrigins: [https://app.example.com]
    allowedMethods: [GET, PUT]
    allowedHeaders: [content-type]
    maxAgeSeconds: 3600`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			changes, deletes, err := u.changes(a, cmd)
			if err != nil {
				return err
			}
			if deletes {
				if err := a.confirm(cmd, u.yes, "Let the platform delete objects of bucket "+args[0]+" by these lifecycle rules?"); err != nil {
					return err
				}
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			var settings *platform.BucketSettings
			for i, change := range changes {
				if settings, err = change.apply(client, cmd, args[0]); err != nil {
					for _, done := range changes[:i] {
						a.note(cmd, "--%s was applied.", done.flag)
					}
					a.note(cmd, "--%s was not applied, nor anything after it.", change.flag)
					return err
				}
			}
			if cmd.Flags().Changed("public-read") && settings.PublicRead {
				a.note(cmd, "Anyone on the internet can now download the objects of bucket %s.", args[0])
			}
			return a.print(cmd, output.View{Data: settings, Fields: bucketSettingsFields(settings)})
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&u.versioning, "versioning", "", "keep old versions of objects: on or off")
	flags.StringVar(&u.publicRead, "public-read", "", "let anyone download objects without a key: on or off")
	flags.StringVar(&u.retention, "retention-days", "", "days each new object is locked against deletion, 1 to 365, or none")
	flags.StringVar(&u.lifecycle, "lifecycle", "", "file with the lifecycle rules, or - for standard input")
	flags.BoolVar(&u.noLifecycle, "no-lifecycle", false, "remove all lifecycle rules")
	flags.StringVar(&u.cors, "cors", "", "file with the CORS rules, or - for standard input")
	flags.BoolVar(&u.noCORS, "no-cors", false, "remove all CORS rules")
	flags.BoolVarP(&u.yes, "yes", "y", false, "do not ask for confirmation")
	cmd.MarkFlagsMutuallyExclusive("lifecycle", "no-lifecycle")
	cmd.MarkFlagsMutuallyExclusive("cors", "no-cors")
	return cmd
}
