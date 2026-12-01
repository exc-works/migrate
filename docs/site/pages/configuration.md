# Configuration

Generate a configuration file in your project directory:

```sh
migrate new config
```

Open `migration_config.yml`, fill in your database type and connection details, then run migration commands.

## Connect to a database

This configuration connects to PostgreSQL using the `DATABASE_DSN` environment variable:

```yaml
# Database type
dialect: postgres
# Set DATABASE_DSN in your shell or deployment environment before running commands
data_source_name: "${DATABASE_DSN}"
# Directory containing migration files
migration_source: migrations
# Table that records applied versions
schema_name: migration_schema
```

| Field | Purpose | Default when omitted |
| --- | --- | --- |
| `dialect` | Database type; see [supported names](./databases#aliases) | `postgres` |
| `data_source_name` | Database connection string; choose this or `data_sources` | Required for one database |
| `data_sources` | Named databases and their connection settings; see [multiple databases](#multiple-databases) | Disabled |
| `migration_source` | Local migration directory, GitHub directory or S3 prefix | `migrations` |
| `schema_name` | Migration history table name | `migration_schema` |
| `working_directory` | Starting directory for finding migration files | Current directory |
| `migrate_out_of_order` | Apply pending versions below the applied version | `false` |
| `logger_level` | `debug`, `info`, `warn` or `error`; see [logging levels](#logging) | `info` |

### Connection examples for each database

Choose your database and copy its `dialect` and `data_source_name` into your configuration.
Replace the host, port, database name or Oracle service name with your own values,
and set `DB_USER` and `DB_PASSWORD` before running commands. For SQLite, use the database file path directly.

::: code-group

```yaml [PostgreSQL]
dialect: postgres
data_source_name: "postgres://${DB_USER}:${DB_PASSWORD}@db.example:5432/app?sslmode=require"
```

```yaml [MySQL]
dialect: mysql
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:3306)/app?parseTime=true"
```

```yaml [MariaDB]
dialect: mariadb
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:3306)/app?parseTime=true"
```

```yaml [SQLite]
dialect: sqlite
data_source_name: "./demo.sqlite"
```

```yaml [Oracle]
dialect: oracle
data_source_name: "oracle://${DB_USER}:${DB_PASSWORD}@db.example:1521/FREEPDB1"
```

```yaml [SQL Server]
dialect: mssql
data_source_name: "sqlserver://${DB_USER}:${DB_PASSWORD}@db.example:1433?database=app"
```

```yaml [ClickHouse]
dialect: clickhouse
data_source_name: "clickhouse://${DB_USER}:${DB_PASSWORD}@db.example:9000/app"
```

```yaml [TiDB]
dialect: tidb
data_source_name: "${DB_USER}:${DB_PASSWORD}@tcp(db.example:4000)/app?parseTime=true"
```

```yaml [Redshift]
dialect: redshift
data_source_name: "postgres://${DB_USER}:${DB_PASSWORD}@cluster.example:5439/app?sslmode=require"
```

:::

For URL connection strings, URL-encode special characters such as `@`, `:` and `/` in usernames
or passwords first; environment substitution does not encode them. The `user:password@tcp(...)`
format used by MySQL, MariaDB and TiDB does not use URL encoding.
Set TLS/SSL options according to your database service's connection requirements.

### Logging levels {#logging}

`logger_level` controls which messages are shown and defaults to `info`:

| Value | Messages shown |
| --- | --- |
| `debug` | Debug, information, warnings and errors |
| `info` | Information, warnings and errors |
| `warn` | Warnings and errors; `warning` is also accepted |
| `error` | Errors only |

```yaml
logger_level: debug # Show debug messages when troubleshooting
```

## Use environment variables {#environment-variables}

Connection strings accept `${KEY}` and `${KEY:default}`:

- `${DATABASE_DSN}` reads `DATABASE_DSN`; the command fails if it is unset.
- `${DB_NAME:app}` reads `DB_NAME`, using `app` if it is unset.

Use the same configuration in development, testing and production by supplying different
variable values in each environment. Provide database credentials through environment variables
or your deployment platform's secret store.
SSH hosts, usernames and proxy addresses also accept these templates; see [SSH tunnels and proxies](./ssh-tunnels).

## Configuration file search order

Without `-c`, migrate searches the current working directory in this order and uses the first file it finds:

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

Files are not merged. If the selected file contains an error or cannot be read, fix that file before running again.

Use `-c` to select a file directly. If that file is missing, the command fails without searching for another one:

```sh
migrate -c ./configs/dev.yml status
```

## Generate configuration for your setup

Choose a command for your setup, then fill in the generated connection settings:

| Setup | Command |
| --- | --- |
| One database | `migrate new config` |
| Custom filename | `migrate new config dev.yml` |
| Multiple databases | `migrate new config --multi` |
| Four databases | `migrate new config --multi --shards 4` |
| SSH with SSH Agent | `migrate new config --ssh-tunnel` |
| SSH with a private key | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| SSH with a password | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 proxy to an SSH bastion | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT proxy to an SSH bastion | `migrate new config --ssh-tunnel --proxy http` |

Combine options as needed. For example, generate shared SSH and proxy settings for four databases:

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

Existing files are preserved unless you pass `--force`.
Run `migrate new config --help` for all options.

## Apply one set of migrations to multiple databases {#multiple-databases}

For shards or tenant databases that need the same changes, list each database under
`data_sources` instead of using the top-level `data_source_name`. All databases share the
database type, migration directory and history table name.

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # Connection string for the first database
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # Connection string for the second database
```

Set `SHARD_0_DSN` and `SHARD_1_DSN` before running commands. Configurations generated with
`--multi --shards N` start at `shard_0` and reference `SHARD_0_DSN`, `SHARD_1_DSN`, and so on.

![Migrations from one directory are applied to shard_0 and shard_1, each with its own history, then results are collected.](./assets/diagrams/multiple-databases-en.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

These commands automatically process every configured database. Each database selects pending
versions from its own history and applies them in version order. Successful recorded versions
are skipped on later runs. Run `new version` once to create a file shared by all databases.

By default, up to 8 databases are processed at once. Adjust `--parallel` as needed;
use 1 to process databases one at a time:

```sh
migrate up --parallel 4
migrate status --output json
```

If one database fails, the others continue. Results are reported per database, and the command
exits nonzero if any database fails. This is not a transaction across databases: a failure does
not undo changes already completed elsewhere. Pressing Ctrl+C stops new databases from starting
and cancels running operations.

For databases behind the same bastion, add `ssh_tunnel` at the top level. To use different SSH
settings for one database, provide a complete `ssh_tunnel` in that database's entry; it replaces
the shared settings. Omitting it or setting it to `null` uses the shared settings.
See [SSH tunnels and proxies](./ssh-tunnels) for fields.

Configure each physical database once and run only one migration command against it at a time.
Keep migration files and script dependencies unchanged during execution.
After a failure, inspect that database's data and history before retrying.

## Run lifecycle hooks {#lifecycle-hooks}

A lifecycle hook runs a task at a specific point in `migrate up` or `migrate down`. Use hooks to prepare a run, check a migration before it commits, or report the outcome.

`migrate new config` includes commented examples for all 12 phases in YAML. To generate an editable JSON example, run `migrate new config --format json --hook-examples`. Keep the phases you need and supply the referenced files before running migrations.

### When each hook runs

| Configuration key | When it runs |
| --- | --- |
| `before_up` | After the plan is ready and before the first migration. Use it for a backup or a run-wide check. |
| `before_each_up` | Before applying each migration, after its transaction or connection is ready. |
| `after_each_up` | After the migration body succeeds and before the history record is written and the step commits. |
| `after_each_up_error` | After cleanup if the migration body, its `after_each_up` hook, the history write, or commit fails or is canceled. |
| `after_up` | After all migrations in the run commit. Use it to audit or announce success. |
| `after_up_error` | After an apply step fails or is canceled once `before_up` succeeds. This includes failure in `before_each_up`. |
| `before_down` | After the rollback plan is ready and before the first rollback. Use it for a backup or a run-wide check. |
| `before_each_down` | Before rolling back each migration, after its transaction or connection is ready. |
| `after_each_down` | After the rollback body succeeds and before its history record is removed and the step commits. |
| `after_each_down_error` | After cleanup if the rollback body, its `after_each_down` hook, the history removal, or commit fails or is canceled. |
| `after_down` | After all rollbacks in the run commit. Use it to audit or announce success. |
| `after_down_error` | After a rollback step fails or is canceled once `before_down` succeeds. This includes failure in `before_each_down`. |

Hooks in the same phase run in configuration order.

An empty plan runs no hooks. A failure in `before_up` or `before_down` stops the run before the first step.

Each example uses a SQLite project with pending migrations in `migrations/`. Use one configuration at a time. To combine examples, put their phase keys inside a single `hooks` section.

### SQL example for recording a successful run

To record a successful `up`, configure `after_up` and save the SQL below as `hooks/audit-up.sql` next to the configuration. The hook file runs as standalone SQL with semicolon-terminated statements.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
hooks:
  after_up:
    - name: record apply audit
      sql: hooks/audit-up.sql
      timeout: 5s
```

```sql
CREATE TABLE IF NOT EXISTS migration_audit (
  run_kind TEXT NOT NULL,
  recorded_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO migration_audit (run_kind) VALUES ('up');
```

### Script example for checking a data backfill

Suppose `V2__backfill_email.sql` should fill `users.email` for every user. Save the script as `hooks/verify-email-backfill.js`. A hook script exports a synchronous `run(db, event)` function. It reads the version from `event` and throws if rows are still missing email. In a transactional step the check rolls back that step. The `script` field accepts JS, TS, and MJS. The hook event is read-only.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
hooks:
  after_each_up:
    - name: verify email backfill
      script: hooks/verify-email-backfill.js
      timeout: 5s
```

```js
export function run(db, event) {
  if (event.version !== "2") return;

  const missing = db.query("SELECT id FROM users WHERE email IS NULL LIMIT 1");
  if (missing.length > 0) {
    throw new Error("email backfill left NULL values");
  }
}
```

### Command example for reporting a failure

To report a failed migration, save the shell script below as `hooks/notify.sh`. The `command` array starts `sh` explicitly, with `hooks` as its working directory. The child process inherits its environment and receives `MIGRATE_VERSION` and the sanitized `MIGRATE_ERROR`. Replace `printf` with your team's notification command to send an alert.

```yaml
dialect: sqlite
data_source_name: ./app.sqlite
migration_source: migrations
error_hook_timeout: 30s
hooks:
  after_up_error:
    - name: report failure
      command: ["sh", "notify.sh"]
      working_dir: hooks
      timeout: 10s
```

```sh
#!/bin/sh
printf 'Migration %s failed: %s\n' "${MIGRATE_VERSION:-unknown}" "$MIGRATE_ERROR" >&2
```

### Preview and run the examples

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` lists hooks on the success path without running them. With `data_sources`, each database runs the configured hooks independently.

Resolve relative SQL and script paths and `command`'s `working_dir` from the configuration file's directory. Each hook takes one executor. Set `timeout`, such as `5s`, to limit a hook. `error_hook_timeout` limits each error phase and defaults to `30s`.

SQL and script hooks before or after a transactional step share its transaction. Error hooks run after cleanup. A command that connects to the database opens a separate session. A run-level `after_up` or `after_down` failure is reported after the migration steps have committed.

Go callers can register callbacks through `migrate.Config.Hooks` and use `migrate.HookEvent.DB` for database operations.

## Working directory and relative paths

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` selects the working directory. Configuration files are located from there, and the option
overrides `working_directory` in the file. A relative `migration_source` is resolved from the
working directory. Passing only `-c` does not change it to the configuration file's directory.

For example, running `migrate -c configs/dev.yml up` from the project root with
`migration_source: migrations` uses the project's root-level `migrations` directory.
Relative SSH key paths are resolved from the configuration file's directory instead.

Once configured, [write your first SQL migration](./sql-migrations) or set [script execution limits](./script-transactions).

## Remote migration directories {#remote-migration-directories}

Set `migration_source` to a GitHub directory such as `github://acme/payments/db/migrations#v1.8.0`, or to an S3 prefix such as `s3://acme-releases/payments/v1.8.0/migrations/`. GitHub accepts a branch, tag or commit SHA. Pin a commit for reproducible deployments. Upload the complete S3 directory before pointing deployments to it, then keep that release prefix immutable.

For a private GitHub repository, provide `GITHUB_TOKEN` in the process environment. A GitHub Actions step can expose the `github.token` context as the step environment variable `GITHUB_TOKEN` with workflow permission `contents: read`. For a different private repository, inject an installation token or fine-grained token authorized for that repository. Public repositories can be read anonymously.

For S3, configure an AWS region and supply an IAM workload role or local AWS profile through the SDK default credential chain. Grant `s3:ListBucket` scoped by the release prefix and `s3:GetObject` on its objects. Customer-managed KMS keys also require decrypt permission.

The CLI reads the whole directory before opening target databases, once per invocation. Relative JS/TS imports can use files under that directory. Prebundle npm dependencies for CLI deployments. Create new migration files in a local working copy. Source preparation allows five minutes, a default of 10,000 entries, 16 MiB per file and a default of 64 MiB of total file contents.

For GitHub and S3, set `migration_source_max_total_bytes: 134217728` in YAML or the equivalent integer field in JSON to allow **128 MiB** across all files. A deployment can override the file setting for one command:

```sh
MIGRATE_SOURCE_MAX_TOTAL_BYTES=134217728 migrate up
```

Use a non-negative integer in bytes. Zero selects the 64 MiB default, including when supplied as an environment override.

For longer migration histories, set `migration_source_max_entries: 50000` in YAML (or the equivalent JSON field), or run `MIGRATE_SOURCE_MAX_ENTRIES=50000 migrate up`. Files and directories under the selected root count towards this limit, including script helpers. Raising the limit also permits more S3 continuation requests for large paginated listings. Zero selects the default.

GitHub sources use ZIP by default. Set an optional archive size limit in the project-level `github` object. This example allows 512 MiB. JSON uses the same nested fields.

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
github:
  max_archive_bytes: 536870912
```

When migrations occupy a small part of a large repository, set `github.mode` to `tree` to fetch those files individually, or run `MIGRATE_GITHUB_SOURCE_MODE=tree migrate up` for one deployment.

ZIP mode downloads the whole repository at the resolved commit once, reads only the selected directory from the archive, and removes the temporary archive before migration. The archive download limit defaults to 256 MiB. Set `github.max_archive_bytes` or override it with `MIGRATE_GITHUB_SOURCE_MAX_ARCHIVE_BYTES` (bytes, zero selects the default). The selected directory still has its own entry and uncompressed size limits. ZIP uses the files and bytes present in the archive, including any omissions or substitutions from Git archive attributes. Choose `tree` when you need the original Git blobs.

### GitHub over SSH

Select SSH when the deployment account already has read access through OpenSSH:

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
github:
  transport: ssh
```

The CLI runs Git and OpenSSH from PATH and reads the account's SSH configuration, agent and known hosts. Preconfigure trust for the GitHub host so verification can run non-interactively. If you normally use `git@github-work:acme/payments.git`, add `ssh: {host: github-work}` under `github`. The alias must resolve to `github.com` or `ssh.github.com`. No GitHub API token is needed.

`MIGRATE_GITHUB_TRANSPORT=ssh` overrides the file setting for one deployment. The default transport is `api`. ZIP/tree mode and archive limits apply to API downloads. SSH shallow-fetches the requested ref into a temporary bare repository and reads the selected directory's original blobs, including files omitted from ZIP exports. Size the temporary disk for the fetched commit, which can include files outside the selected directory.

## Apply a GitHub release and audit the result {#source-and-hook-example}

In an empty directory, save the following as `migration_config.yml`. The public repository’s `v1.9.0` tag contains three SQLite migrations. Use a CLI with remote source support (v1.10.0 or later). The default ZIP transport can read this public source anonymously.

```yaml
dialect: sqlite
data_source_name: ./demo.sqlite
migration_source: "github://exc-works/migrate/integrationtest/testdata_sqlite#v1.9.0"
hooks:
  after_up:
    - name: audit account count
      sql: hooks/audit.sql
```

Next to the configuration file, create a `hooks` directory and save the following as `hooks/audit.sql`. The migrations come from the selected release. The audit SQL ships with the deployment configuration.

```sql
CREATE TABLE IF NOT EXISTS deployment_audit (account_count INTEGER NOT NULL);
INSERT INTO deployment_audit (account_count) SELECT COUNT(*) FROM accounts;
```

```sh
migrate create
migrate up --dry-run
migrate up
migrate status --output json
```

The dry run lists three migrations and the audit hook. After `up`, the status output shows all three versions applied. In `demo.sqlite`, `SELECT account_count FROM deployment_audit;` returns one row with the value `2`. Running `up` again leaves that row count unchanged because an empty plan runs no hooks. With `data_sources`, the targets share the download and each runs its own plan and hooks.
