# rso

The command line tool for the [RSO cloud](https://console.cloud.rso.dev):
apps, workers, instances, PostgreSQL, caches, object storage, registries,
Kubernetes clusters, queues and topics, scheduled jobs, ingress, DNS,
marketplace apps, alerts and access, from a terminal or a script.

```console
$ rso login
$ rso tenant use acme
$ rso queue create orders
$ rso queue publish orders '{"id": 7}' --json
$ rso queue receive orders
PUBLISHED         TOPIC  ROUTING KEY  BODY
2026-01-02 03:04  -      orders       {"id":7}
```

## Install

Download the archive for your system from the
[releases page](https://github.com/theorigamicorporation/rso-cli/releases),
check it against the `SHA256SUMS` file of the release, and put `rso` on your
`PATH`. Archives exist for Linux, macOS and Windows on amd64 and arm64.

```sh
sha256sum --check --ignore-missing rso_*_SHA256SUMS
tar -xzf rso_*_linux_amd64.tar.gz rso
sudo install rso /usr/local/bin/rso
```

Or build it with Go:

```sh
go install github.com/theorigamicorporation/rso-cli/cmd/rso@latest
```

`rso version` prints what you have.

Shell completion: `rso completion bash|zsh|fish|powershell`.

## Signing in

| Where | How |
|---|---|
| Your own machine | `rso login` prints a link and a code; confirm it in a browser. The sign-in is saved and renewed. |
| No browser | `printf '%s' "$TOKEN" \| rso login --with-token` |
| CI and automation | Set `RSO_SERVICE_ACCOUNT_NAME` and `RSO_SERVICE_ACCOUNT_SECRET`, or `RSO_ACCESS_TOKEN`. Nothing is saved. |

Credentials from the environment win over a saved sign-in. Secrets are never
taken from command line flags, so they do not end up in shell history or in
the process list: they come from the environment or from standard input.

`rso logout` forgets the saved sign-in. `rso whoami` shows who you are.

## Choosing a tenant

Every command acts in one tenant:

```sh
rso tenant list
rso tenant use acme        # by name or id; remembered for later commands
rso queue list --tenant <id>   # for one command
export RSO_TENANT=<id>         # for a script
```

### Creating and deleting tenants

```console
$ rso tenant create initech --region EU_WEST_1 --wait
ID:      00000001-0000-4000-8000-000000000001
Name:    initech
Region:  EU_WEST_1
$ rso tenant status 00000001-0000-4000-8000-000000000001
$ rso tenant delete 00000001-0000-4000-8000-000000000001 --confirm initech
```

- **`create`** makes you the tenant's administrator. An account may have
  created only so many tenants at a time; at the limit the platform refuses
  with a quota error that says the limit and how many you have (exit 7).
  Names are not unique; the id is what identifies a tenant. The tenant is
  set up in the background: `--wait` waits until it can be used
  (`--timeout`, ten minutes by default) and fails with the reason when the
  setup failed.
- **The tenant in use changes only when asked.** The new tenant becomes the
  one in use when you had chosen none and it is the only one you belong to,
  as after `rso login`, or with `--use`. Otherwise the command prints the
  `rso tenant use <id>` to run.
- **A sign-in knows the tenants it was issued for.** An access token lists
  the tenants its bearer belonged to when it was issued. `create` renews a
  saved sign-in or a service account's token, after which `rso tenant list`
  shows the new tenant. A token from `RSO_ACCESS_TOKEN` cannot be renewed:
  get a new one before acting in the tenant.
- **`status [<tenant>]`** shows the state (`READY`, `SETTING_UP`, `FAILED`,
  `NOT_SET_UP`), the parts of the setup and whether the sign-in in use can
  act in the tenant; without an argument, of the tenant in use.
- **`delete <tenant> --confirm <name>`** deletes a tenant that holds nothing
  any more, by id or name; a name shared by several of your tenants is
  refused. It cannot be undone, so the name has to be repeated (on a terminal
  the command asks for it). While the tenant still holds anything that costs
  money or keeps data, nothing is deleted: the command lists what is in the
  way and exits with code 6, and `--dry-run` lists it without trying. A
  platform can have deletion switched off (code 8). A deletion that stopped
  half way is finished by running the command again.

## Commands

| Group | What it does |
|---|---|
| `rso tenant` | `list` the tenants you belong to, `use` one, `create` one, its setup `status`, `delete` |
| `rso queue` | Create, list, delete and purge queues; `publish` and `receive` messages; `info`; AMQP `credential`s |
| `rso topic` | Topics, `publish`, `subscribe` a queue with a routing key filter, `subscriptions`, `unsubscribe` |
| `rso webhook` | Deliver a topic's or a queue's messages to an https URL, at least once; `disable`, `enable`, `resume` |
| `rso schedule` | Publish a fixed message on a cron schedule; `run` it now |
| `rso events types` | The platform events a tenant can subscribe to, and their topic |
| `rso job` | Containers on a cron schedule: `create`, `update`, `run`, `runs`, `logs`, `suspend`, `resume` |
| `rso bucket` | Object storage buckets: `create`, `settings` and `update` (versioning, public read, retention, lifecycle and CORS rules), S3 access `key`s for all or some buckets, `access` without a key for apps, workers and jobs, `notification`s into a queue or topic |
| `rso kubernetes` | Clusters: `create`, `upgrade`, `delete`, `options`, their `pool`s (`add`, `scale`, `autoscale`, `remove`); print a `kubeconfig`, and the `token` helper kubectl runs |
| `rso app` | `deploy` a container image as an app, public or private (create it or roll out a new revision), `list`, `get`, `logs`, `revisions`, `rollback`, `traffic`, `delete` |
| `rso worker` | Containers that run all the time and serve no requests: `create`, `update`, `list`, `get`, `logs`, `pause`, `resume`, `restart`, `delete` |
| `rso instance` | Virtual machines: `create` from a template or an image, `list`, `get`, `start`, `stop`, `reboot`, `delete`; `templates`, `image`s, `disk`s, `snapshot`s, `backup-schedule`s and the `firewall` |
| `rso postgres` | PostgreSQL clusters, the `versions` on offer, their `database`s, connection `pooler`s and `backup`s: `enable`, `schedule`, `now`, `restore` into a new cluster |
| `rso cache` | In-memory caches that speak the Redis protocol: `create`, `list`, `get`, `update`, `restart`, `rotate-password`, `delete`, `options` |
| `rso registry` | Container registries; `login` signs Docker in with a short-lived credential, `credentials` prints one |
| `rso volume` | Volumes apps keep their data on |
| `rso ssh-key` | The SSH public keys put on new instances |
| `rso service` | Name something outside the app platform, such as an instance, so ingress can reach it |
| `rso ingress` | Publish a service under a hostname, with a certificate |
| `rso middleware` | Basic auth, redirects, path prefix stripping, IP allow lists, rate limits, headers (with CORS) and compression for ingress routes |
| `rso dns` | `zones` offered to the tenant and the `record`s in them; `zone` hosts a domain of your own (preview) |
| `rso expose` | Publish a hostname and send its traffic to an address in the tenant's network (preview); `rso exposure` lists, shows and removes them |
| `rso domain` | Prove a domain is yours with a TXT record, to publish hostnames under it (preview) |
| `rso marketplace` | Ready-made `apps`: `install`, `list`, `get`, change the `plan`, attach a `domain`, `terminate`, `restore` |
| `rso alert` | Rules that watch a metric of a resource: `create`, `list`, `get`, `update`, `enable`, `disable`, `delete`; the `channel`s they are announced on |
| `rso service-account` | Accounts for automation: `create`, `rotate`, `enable`, `disable`, `delete` |
| `rso access` | Who may do what: `list`, `get`, `grant`, `revoke`, `scope` to some objects only, `roles` |
| `rso quota` | What the tenant uses against its limits; `request` another limit, `requests`, `withdraw` |
| `rso ai` | List `models` and `chat` with one; API `key`s and token `limit`s per model |

`rso <group> --help` has the details of each.

### Things worth knowing

- **`rso queue receive` removes what it returns.** Messages are acknowledged
  as they are handed out. Where a message must survive a crashed consumer,
  consume over AMQP or deliver with a webhook.
- **Deleting asks first.** On a terminal you are asked; in a script pass
  `--yes`, otherwise the command refuses instead of guessing. Deleting a
  tenant takes its name instead: `--confirm <name>`.
  So does what loses data in another way: returning an instance to a
  snapshot, restarting a cache that does not keep its data, or a lifecycle
  rule that deletes objects.
- **Secrets are shown once.** `queue credential create`,
  `bucket key create`, `ai key create` and `service-account create` print the
  secret when it is made; it cannot be read again. The password of a cache is
  never printed: `rso cache get` names the secret that holds it.
- **An update changes what you name.** `app deploy` and the `update` commands
  keep every setting that is not given. Lists that are replaced as a whole,
  such as `--arg` or the rules of a bucket, say so in their help.
- **Nobody names a cluster.** The platform knows where a tenant's resources
  run; no command takes a cluster of the platform as an argument.

### Limits

`rso quota` shows the tenant's limits. Up to the value under "AT ONCE UP TO"
a higher limit applies at once; anything above waits for approval.

```console
$ rso quota request queues 40 --reason "one queue per shop" --dry-run
Quota:    queues
Limit:    40
Outcome:  applies at once
$ rso quota request queues 40 --reason "one queue per shop"
```

Beneath the quota of AI tokens you set limits yourself: for an API key with
`rso ai key limit <key> <tokens>`, and for a model with
`rso ai limit set <model> <tokens>`. Zero switches a model off; a key cannot
have a limit of zero, `rso ai key revoke` stops it. To have no limit is always
said in words: `rso ai key limit <key> --none`, `rso ai limit remove <model>`.

### Buckets without an access key

An app, a worker or a scheduled job can use buckets without a key to store or
replace. S3 client libraries in the container find short-lived credentials by
themselves:

```sh
rso bucket access enable --app web media uploads:write
rso bucket access set --app web media:write     # replaces the list
```

What runs elsewhere, such as an instance, gets a key limited to the buckets it
needs: `rso bucket key create backup --bucket media --bucket uploads:write`.
Without `--bucket` a key reaches every bucket of the tenant.

### Going back to an earlier revision

```sh
rso app revisions web
rso app rollback web                         # the one before, or name one
rso app traffic web web-00007=90 latest=10   # or split the requests
rso app traffic web --latest                 # back to the usual state
```

After a rollback the app stays on that revision: later deploys get no requests
until the last command.

### Kubernetes sign-in

A kubeconfig from `rso kubernetes kubeconfig <cluster>` (or from the console)
holds no secret. It tells kubectl to run

```sh
rso kubernetes token --cluster=<name> --tenant=<tenant> --api=<url>
```

which signs in with your account or service account and returns a
credential that lasts minutes. `rso` has to be on the `PATH` wherever
kubectl runs. Credentials are kept in a private cache until a minute before
they expire; set `RSO_NO_CACHE` to switch that off.

## Container registries

A registry has no permanent password. Whoever is signed in, a person after
`rso login` or a service account, asks the platform for a credential that
expires on its own. `rso registry list` shows the tenant's registries and the
address of each. There are two ways to use them with Docker.

### Sign in for a while

```console
$ rso registry login images
Login Succeeded
Registry:  images.registry.example.com
Username:  robot-1
Access:    push
Expires:   2026-01-02 04:04
$ docker push images.registry.example.com/web:1.0
```

The password goes to `docker login` on standard input: it is never on a
command line and never printed. The sign-in lasts an hour unless `--ttl` says
otherwise (5m to 12h); when it has expired, run the command again.
`--access pull` asks for a credential that can only download, and
`--tool podman` signs Podman in instead.

For a tool that is neither, `rso registry login images --print -o json`
prints the credential and signs nothing in. That prints a secret: keep it out
of logs.

### Let Docker ask by itself

With the credential helper, Docker runs `rso` whenever it needs to sign in to
one of the tenant's registries, and nobody runs `login` at all. Docker looks
for a program called `docker-credential-rso` on the `PATH`; `rso` is that
program when it is run under that name, so a link is enough:

```sh
ln -s "$(command -v rso)" /usr/local/bin/docker-credential-rso
```

Where links are awkward, a two-line script with that name does the same:

```sh
#!/bin/sh
exec rso docker-credential "$@"
```

Then name the helper for the registry's address in `~/.docker/config.json`:

```json
{
  "credHelpers": {
    "images.registry.example.com": "rso"
  }
}
```

Use `credHelpers` with the addresses of your registries, not `credsStore`:
the helper only knows the registries of the tenant in use and answers "not
found" for anything else.

The helper finds the registry by its address among the tenant's registries
and issues a credential for an hour. It is kept in a private cache (a file
only you can read) until five minutes before it expires, so a build with many
pushes asks the platform once. `docker logout <address>` forgets it;
`RSO_NO_CACHE` switches the cache off. The helper asks for push access; set
`RSO_REGISTRY_ACCESS=pull` where downloading is all that is needed or
allowed.

### In CI

Both ways work with a service account in place of a person. Set the
variables and nothing is saved on the runner:

```sh
export RSO_SERVICE_ACCOUNT_NAME=ci-deployer
export RSO_SERVICE_ACCOUNT_SECRET=...   # from the CI system's secret store
export RSO_TENANT=<id>

rso registry login images --ttl 15m
docker build -t images.registry.example.com/web:1.0 .
docker push images.registry.example.com/web:1.0
```

With the credential helper installed on the runner the `login` line goes
away; the same three variables have to be set wherever `docker` runs. The
service account needs access to the registry (see `rso access --help`).

## Output and exit codes

`-o table` (the default) is for people; `-o json` and `-o yaml` are for
programs and carry every field. Results go to standard output, remarks to
standard error, so a pipe gets only the result.

| Code | Meaning |
|---|---|
| 0 | Done |
| 1 | Something else went wrong |
| 2 | The command line was wrong, or the platform refused the input |
| 3 | Not signed in, or the session expired |
| 4 | The object does not exist |
| 5 | Not allowed |
| 6 | It already exists, or it still holds something |
| 7 | A quota is used up |
| 8 | The feature is not available, or the platform is not ready |

## Configuration

| Variable | Meaning |
|---|---|
| `RSO_TENANT` | Tenant to act in |
| `RSO_REGION` | Region of the tenant (the platform has a default) |
| `RSO_ACCESS_TOKEN` | A ready access token |
| `RSO_SERVICE_ACCOUNT_NAME`, `RSO_SERVICE_ACCOUNT_SECRET` | A service account to sign in as |
| `RSO_API_URL` | API endpoint (default `https://gateway.cloud.rso.dev/graphql`) |
| `RSO_TOKEN_URL`, `RSO_DEVICE_URL`, `RSO_CLIENT_ID` | Where and as which client to sign in. Unset, they are read from the configuration document the API endpoint publishes, then from built-in defaults |
| `RSO_ALERT_CHANNEL_SECRET`, `RSO_ALERT_CHANNEL_URL` | For `rso alert channel create`: the signing secret of a webhook, and its address when that is a secret too |
| `RSO_CONFIG_DIR` | Where the sign-in and the chosen tenant are kept (default: `rso` under your configuration directory) |
| `RSO_CACHE_DIR`, `RSO_NO_CACHE` | The cache of Kubernetes and registry credentials |
| `RSO_REGISTRY_ACCESS` | What the Docker credential helper asks for: `push` (the default) or `pull` |

The saved sign-in is in `credentials.json` in the configuration directory,
readable by you only.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). In short: `just test`, `just lint`.
The tests run against an in-memory fake of the platform and never touch a
real tenant.

## License

Apache License 2.0. See [LICENSE](LICENSE).
