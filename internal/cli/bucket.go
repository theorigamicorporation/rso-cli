package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var bucketColumns = []string{"NAME", "S3 BUCKET", "OBJECTS", "SIZE", "CREATED", "KEPT BY"}

func bucketRow(b platform.Bucket) []string {
	objects, size, keeper := "unknown", "unknown", ""
	if b.UsageKnown {
		objects, size = count(b.ObjectCount), bytesize(b.SizeBytes)
	}
	if b.ManagedBy != nil {
		keeper = "platform (" + *b.ManagedBy + ")"
	}
	return []string{b.Name, b.Bucket, objects, size, when(deref(b.CreatedAt)), keeper}
}

// bucketGrants parses buckets given as name, name:read or name:write.
func bucketGrants(what string, texts []string) ([]platform.BucketGrant, error) {
	grants := make([]platform.BucketGrant, 0, len(texts))
	seen := map[string]bool{}
	for _, text := range texts {
		name, access, split := strings.Cut(text, ":")
		grant := platform.BucketGrant{Name: name, Access: platform.BucketRead}
		if split {
			var err error
			if grant.Access, err = oneOf("the access to a bucket", access, platform.BucketRead, platform.BucketWrite); err != nil {
				return nil, err
			}
		}
		if name == "" {
			return nil, usagef("%s takes a bucket as name, name:read or name:write, got %q", what, text)
		}
		if seen[name] {
			return nil, usagef("bucket %s was given twice", name)
		}
		seen[name] = true
		grants = append(grants, grant)
	}
	return grants, nil
}

// bucketScope is how buckets and what may be done with them are shown.
func bucketScope(grants []platform.BucketGrant) string {
	parts := make([]string, 0, len(grants))
	for _, g := range grants {
		parts = append(parts, g.Name+":"+lower(g.Access))
	}
	return strings.Join(parts, ", ")
}

// keyScope tells a key of every bucket (no list) from a limited one whose
// buckets are all gone (an empty list).
func keyScope(k platform.StorageKey) string {
	switch {
	case k.Scope == nil:
		return "every bucket"
	case len(k.Scope) == 0:
		return "none (its buckets were deleted)"
	}
	return bucketScope(k.Scope)
}

var notificationColumns = []string{"ID", "BUCKET", "EVENTS", "KEYS", "TARGET", "DELIVERED", "DROPPED"}

func notificationRow(n platform.BucketNotification) []string {
	keys := n.KeyPrefix + "*" + n.KeySuffix
	target := "queue " + n.Queue
	if n.Topic != "" {
		target = "topic " + n.Topic
		if n.RoutingKey != "" {
			target += " (" + n.RoutingKey + ")"
		}
	}
	return []string{n.ID, n.Bucket, strings.ToLower(strings.Join(n.Events, ",")), keys, target, count(n.Delivered), count(n.Dropped)}
}

func (a *app) bucketCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "bucket", Aliases: []string{"buckets"}, Short: "Manage object storage buckets, their settings, access and notifications"}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List buckets",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			buckets, err := client.ListBuckets(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(buckets))
			for _, b := range buckets {
				rows = append(rows, bucketRow(b))
			}
			return a.print(cmd, output.View{Data: buckets, Columns: bucketColumns, Rows: rows, Empty: "No buckets yet."})
		}),
	})

	var lock bool
	var retention int
	create := &cobra.Command{
		Use:   "create <bucket>",
		Short: "Create a bucket",
		Long: `Create a bucket. S3 clients use the name shown as "S3 bucket", not the one
given here.

With --object-lock versions of its objects can be locked against deletion.
That is decided now, for good: versioning then stays on, and the lock cannot
be added or removed later. --retention-days locks each new object for that
many days; until then neither it nor the bucket can be deleted, by anyone.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			days := cmd.Flags().Changed("retention-days")
			if days && !lock {
				return usagef("--retention-days only applies with --object-lock")
			}
			if days && (retention < 1 || retention > 365) {
				return usagef("--retention-days is 1 to 365")
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			var b *platform.Bucket
			if lock {
				var settings platform.BucketObjectLock
				if days {
					settings.DefaultRetentionDays = &retention
				}
				b, err = client.CreateBucketWithObjectLock(cmd.Context(), args[0], settings)
			} else {
				b, err = client.CreateBucket(cmd.Context(), args[0])
			}
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: b, Fields: [][2]string{
				{"Name", b.Name}, {"S3 bucket", b.Bucket}, {"Endpoint", b.Endpoint}, {"Region", b.Region},
			}})
		},
	}
	create.Flags().BoolVar(&lock, "object-lock", false, "let versions be locked against deletion; cannot be changed later")
	create.Flags().IntVar(&retention, "retention-days", 0, "with --object-lock: days each new object is locked, 1 to 365 (default: not locked)")
	cmd.AddCommand(create)

	cmd.AddCommand(a.deleteCommand("delete <bucket>", "Delete a bucket",
		"Delete bucket %s?", "Deleted bucket %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			return client.DeleteBucket(cmd.Context(), args[0])
		})))

	cmd.AddCommand(a.bucketSettingsCommand(), a.bucketUpdateCommand(), a.bucketAccessCommand(), a.bucketKeyCommand(), a.bucketNotificationCommand())
	return cmd
}

func (a *app) bucketKeyCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "key", Aliases: []string{"keys"}, Short: "Manage S3 access keys"}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List S3 access keys",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			keys, err := client.ListStorageKeys(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(keys))
			for _, k := range keys {
				rows = append(rows, []string{k.Name, k.AccessKeyID, keyScope(k), when(deref(k.CreatedAt))})
			}
			return a.print(cmd, output.View{Data: keys, Columns: []string{"NAME", "ACCESS KEY ID", "BUCKETS", "CREATED"}, Rows: rows, Empty: "No access keys yet."})
		}),
	})

	var buckets []string
	create := &cobra.Command{
		Use:   "create <name>",
		Short: "Issue an S3 access key; its secret is shown once",
		Long: `Issue an S3 access key for the tenant's buckets.

The secret access key is printed once and cannot be read again. A key
reaches every bucket of the tenant, also those created later. --bucket limits
it to the buckets named, each to read (the default) or to write:

  rso bucket key create backup --bucket media --bucket uploads:write

Apps, workers and scheduled jobs on the platform need no key at all: see
"rso bucket access".`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			limited := cmd.Flags().Changed("bucket")
			grants, err := bucketGrants("--bucket", buckets)
			if err != nil {
				return err
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			var k *platform.StorageKey
			if limited {
				k, err = client.CreateScopedStorageKey(cmd.Context(), args[0], grants)
			} else {
				k, err = client.CreateStorageKey(cmd.Context(), args[0])
			}
			if err != nil {
				return err
			}
			if limited && k.Scope == nil {
				// Never hand out a key that reaches more than was asked for.
				return fmt.Errorf(`the platform did not limit access key %[1]s, so its secret is not shown: remove it with "rso bucket key delete %[1]s"`, k.Name)
			}
			return a.print(cmd, output.View{Data: k, Fields: [][2]string{
				{"Name", k.Name}, {"Access key id", k.AccessKeyID}, {"Secret access key", k.SecretAccessKey}, {"Buckets", keyScope(*k)},
			}})
		},
	}
	create.Flags().StringArrayVar(&buckets, "bucket", nil, "limit the key to this bucket, as name, name:read or name:write (repeatable)")
	cmd.AddCommand(create)

	cmd.AddCommand(a.deleteCommand("delete <name>", "Revoke an S3 access key",
		"Revoke access key %s? Clients using it stop working.", "Revoked access key %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			return client.DeleteStorageKey(cmd.Context(), args[0])
		})))
	return cmd
}

func (a *app) bucketNotificationCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "notification", Aliases: []string{"notifications"}, Short: "Send a message when objects in a bucket are created or removed"}

	var ofBucket string
	list := &cobra.Command{
		Use:   "list",
		Short: "List bucket notifications",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, api *platform.Client, _ []string) error {
			items, err := api.ListBucketNotifications(cmd.Context(), ofBucket)
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(items))
			for _, n := range items {
				rows = append(rows, notificationRow(n))
			}
			return a.print(cmd, output.View{Data: items, Columns: notificationColumns, Rows: rows, Empty: "No notifications yet."})
		}),
	}
	list.Flags().StringVar(&ofBucket, "bucket", "", "only notifications of this bucket")
	cmd.AddCommand(list)

	var events []string
	var prefix, suffix, queue, topic, routingKey string
	create := &cobra.Command{
		Use:   "create <bucket> (--queue <queue> | --topic <topic>)",
		Short: "Add a notification to a bucket",
		Long: `Send a message to a queue or a topic when objects in a bucket are created
or removed. The message has the shape of an S3 event notification.

Delivery is at least once: a message can arrive twice with the same message
id, and messages about different keys can arrive out of order. Objects that
already exist are not announced.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := exactlyOne("queue", queue, "topic", topic); err != nil {
				return err
			}
			if routingKey != "" && topic == "" {
				return usagef("--routing-key only applies with --topic")
			}
			kinds := make([]string, 0, len(events))
			for _, event := range events {
				kind := strings.ToUpper(strings.TrimSpace(event))
				if kind != "CREATED" && kind != "REMOVED" {
					return usagef("--event is created or removed, got %q", event)
				}
				kinds = append(kinds, kind)
			}
			api, err := a.client(false)
			if err != nil {
				return err
			}
			n, err := api.CreateBucketNotification(cmd.Context(), platform.BucketNotificationInput{
				Bucket: args[0], Events: kinds, KeyPrefix: prefix, KeySuffix: suffix, Queue: queue, Topic: topic, RoutingKey: routingKey,
			})
			if err != nil {
				return err
			}
			return a.print(cmd, output.View{Data: n, Columns: notificationColumns, Rows: [][]string{notificationRow(*n)}})
		},
	}
	create.Flags().StringSliceVar(&events, "event", []string{"created"}, "what to announce: created, removed (repeatable or comma-separated)")
	create.Flags().StringVar(&prefix, "prefix", "", "only keys that start with this")
	create.Flags().StringVar(&suffix, "suffix", "", "only keys that end with this")
	create.Flags().StringVar(&queue, "queue", "", "send the messages into this queue")
	create.Flags().StringVar(&topic, "topic", "", "publish the messages to this topic")
	create.Flags().StringVar(&routingKey, "routing-key", "", "with --topic: routing key of the messages")
	cmd.AddCommand(create)

	cmd.AddCommand(a.deleteCommand("delete <bucket> <notification-id>", "Remove a notification from a bucket",
		"Remove notification %[2]s from bucket %[1]s?", "Removed notification %[2]s from bucket %[1]s.",
		a.sdk(func(cmd *cobra.Command, api *platform.Client, args []string) error {
			return api.DeleteBucketNotification(cmd.Context(), args[0], args[1])
		})))
	return cmd
}
