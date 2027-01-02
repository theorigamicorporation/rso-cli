# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[semantic versioning](https://semver.org/).

## Unreleased

## 0.5.0 - 2027-01-02

### Added

- `rso expose <hostname> --app <app>` publishes an app under another name, also
  one of your own domain. `rso exposure get` shows when a host waits for its
  DNS, and why one is not active.

## 0.4.1 - 2027-01-02

### Fixed

- `--wait` on snapshots and images, and `rso instance create`, no longer report
  success when the platform has lost the task: the command fails and says that
  the outcome is not known.
- `rso volume list` no longer shows the disks of instances; `rso instance disk
  list` does.

## 0.4.0 - 2027-01-01

### Added

- Workers, containers that run all the time: `rso worker` (create, update,
  list, get, logs, pause, resume, restart, delete).
- Caches: `rso cache` (create, list, get, update, restart, rotate-password,
  delete, options). What empties a cache asks first.
- API keys for models: `rso ai key` (create, list, limit, revoke), and token
  limits for single models: `rso ai limit` (list, set, remove).
- `rso quota request` asks for another limit and says whether it applied at
  once (`--dry-run` says it without asking); `rso quota requests` and
  `rso quota withdraw`.
- `rso bucket access` (get, enable, set, disable) lets apps, workers and
  scheduled jobs use buckets without an access key.
- `rso bucket settings` and `rso bucket update`: versioning, public read,
  retention, lifecycle and CORS rules; `rso bucket create --object-lock`.
- `rso bucket key create --bucket` issues a key limited to some buckets.
- `rso app deploy` takes `--private`, `--public`, `--command`, `--arg`,
  `--readiness` and `--liveness`; `rso app revisions`, `rollback` and
  `traffic`.
- Instances: `rso instance firewall`, `disk`, `backup-schedule`, `snapshot`
  and `image`, and `rso instance create --image`.
- Alert rules on metrics: `rso alert` (list, get, create, update, enable,
  disable, delete) and `rso alert channel` (list, create, test, delete).
- Kubernetes: `rso kubernetes` create, upgrade, delete, options and `pool`
  (add, scale, autoscale, remove).
- PostgreSQL: `rso postgres versions`, `create --version` and `rso postgres
  pooler` (list, set, remove).
- `rso middleware create` makes IP allow lists, rate limits, headers (with
  CORS and protective headers) and compression.
- `rso dns record create` takes the types SRV and CAA, and `--ttl`.
- Marketplace apps: `rso marketplace` (apps, install, list, get, plan, domain,
  terminate, restore).

### Changed

- Needs SDK 0.9.0 and a platform that offers the above.
- `rso quota` shows how far a limit can be raised at once, and the key to ask
  for it with.
- `rso bucket list` marks buckets the platform keeps, and says "unknown"
  instead of 0 when the size of a bucket cannot be read. `rso bucket key list`
  shows what each key reaches.
- `rso app list` and `get` show whether an app is private and where it answers;
  `rso postgres list` and `get` show the version, and `get` the hosts to
  connect to, the read-only one among them.

### Fixed

- When the platform refuses an input, the message names the fields it refused
  and why.

## 0.3.0 - 2026-12-02

### Added

- `rso tenant create <name>` creates a tenant (`--region`); `--wait` waits
  until it is set up, `--use` makes it the tenant in use. Without `--use` the
  tenant in use changes only when none was chosen and the new tenant is the
  only one, as after `rso login`.
- `rso tenant status [<tenant>]` shows how far a tenant's setup is and
  whether the sign-in in use can act in it; `--wait` waits for the setup.
- `rso tenant delete <tenant> --confirm <name>` deletes a tenant that holds
  nothing any more and lists what is in the way otherwise; `--dry-run` lists
  it without deleting.

### Changed

- Needs SDK 0.5.1 and a platform that offers tenant status and deletion.

### Fixed

- `rso tenant delete` waits for a deletion that takes longer than one
  request instead of reporting a failure.

## 0.2.0 - 2026-12-01

### Added

- `rso registry login <registry>` signs Docker (or Podman, `--tool`) in with
  a short-lived credential handed over on standard input; `--access`,
  `--ttl`, and `--print` for other tools.
- A Docker credential helper: installed as `docker-credential-rso`, `rso`
  issues registry credentials when Docker asks, and keeps them in a private
  cache until shortly before they expire.
- Preview: `rso expose` publishes a hostname to an address in the tenant's
  network; `rso exposure` (list, get, remove).
- `rso expose --insecure-skip-verify` for https targets; `rso exposure get`
  shows whether the target's certificate is checked and whether the DNS
  record is proxied.
- Preview: `rso domain` (add, verify, list, remove) for domains of your own.
- Preview: `rso dns zone` (create, list, get, delete) hosts the DNS of a
  domain of your own. `rso dns zones` shows each zone's kind, status and
  name servers, and `rso dns record create` takes `--type MX`.

## 0.1.0 - 2026-11-23

First release.

### Added

- Sign-in: `rso login` with a browser (device flow) or `--with-token`,
  `rso logout`, `rso whoami`; service accounts and access tokens from the
  environment for automation. The saved sign-in is renewed when it expires.
- Tenants: `rso tenant list`, `use` and `current`; `--tenant` and
  `RSO_TENANT` for one command or a script.
- Queues: `rso queue` (create, list, get, delete, purge, publish, receive,
  info) and AMQP credentials (`rso queue credential`).
- Topics and subscriptions: `rso topic` (create, list, delete, publish,
  subscribe, subscriptions, unsubscribe).
- Webhooks: `rso webhook` (create, list, get, update, enable, disable,
  resume, delete).
- Scheduled messages: `rso schedule` (create, list, get, update, run,
  delete). Platform event types: `rso events types`.
- Scheduled jobs: `rso job` (create, list, get, update, run, runs, logs,
  suspend, resume, delete).
- Object storage: `rso bucket` (create, list, delete), S3 access keys
  (`rso bucket key`) and notifications (`rso bucket notification`).
- Kubernetes: `rso kubernetes` (list, get, kubeconfig) and the `token`
  credential helper that kubeconfigs run, with a private credential cache.
- Apps: `rso app` (deploy, list, get, logs, delete).
- Instances: `rso instance` (create, list, get, start, stop, reboot, delete,
  templates) and SSH keys (`rso ssh-key`).
- PostgreSQL: `rso postgres` (create, list, get, delete), databases
  (`rso postgres database`) and backups (`rso postgres backup`: enable,
  schedule, unschedule, now, restore).
- Container registries (`rso registry`, with short-lived credentials) and
  volumes (`rso volume`).
- Ingress: external services (`rso service`), routes (`rso ingress`) and
  middlewares (`rso middleware`).
- DNS: `rso dns zones` and `rso dns record` (create, list, get, update,
  delete).
- Access: service accounts (`rso service-account`) and who may do what
  (`rso access`: list, get, grant, revoke, scope, roles, resource-types).
- `rso quota`, `rso ai models`, `rso ai chat`, `rso version`, shell
  completion.
- Sign-in settings are read from the configuration document of the API
  endpoint; `RSO_TOKEN_URL`, `RSO_DEVICE_URL` and `RSO_CLIENT_ID` override
  them.
- Release archives for Linux, macOS and Windows on amd64 and arm64, with a
  `SHA256SUMS` file.
- Output as a table, JSON or YAML (`-o`), and exit codes that tell a missing
  object, a refusal, a conflict and a used-up quota apart.
