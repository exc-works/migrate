# 配置

在项目目录中生成配置文件：

```sh
migrate new config
```

打开生成的 `migration_config.yml`，填写数据库类型和连接信息，再执行迁移命令。

## 连接数据库

下面的配置连接 PostgreSQL，并从环境变量 `DATABASE_DSN` 获取连接字符串：

```yaml
# 数据库类型
dialect: postgres
# 执行命令前，在 shell 或部署环境中设置 DATABASE_DSN
data_source_name: "${DATABASE_DSN}"
# 迁移文件目录
migration_source: migrations
# 用于记录已执行版本的历史表
schema_name: migration_schema
```

| 字段 | 用途 | 省略时的默认值 |
| --- | --- | --- |
| `dialect` | 数据库类型，见[支持的名称](./databases#aliases) | `postgres` |
| `data_source_name` | 数据库连接字符串；与 `data_sources` 选择其一 | 单库时必填 |
| `data_sources` | 多个数据库的名称和连接设置，见[多数据库配置](#multiple-databases) | 不启用 |
| `migration_source` | 本地迁移目录、GitHub 目录或 S3 前缀 | `migrations` |
| `schema_name` | 迁移历史表名称 | `migration_schema` |
| `working_directory` | 查找迁移文件的起始目录 | 当前目录 |
| `migrate_out_of_order` | 是否执行低于已应用版本的待执行版本 | `false` |
| `logger_level` | 日志级别：`debug`、`info`、`warn`、`error`，见[日志级别](#logging) | `info` |

### 各数据库的连接示例

选择对应数据库，将下面的 `dialect` 和 `data_source_name` 填入配置。
把示例中的主机、端口、数据库名或 Oracle 服务名替换为实际值，
并在运行命令前设置 `DB_USER` 和 `DB_PASSWORD` 环境变量。SQLite 直接填写数据库文件路径。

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

URL 形式的连接字符串中，用户名或密码包含 `@`、`:`、`/` 等特殊字符时，需要先做 URL 编码；
环境变量替换不会自动编码。MySQL、MariaDB 和 TiDB 使用的 `user:password@tcp(...)` 格式不按 URL 编码。
TLS/SSL 参数请按数据库服务的连接要求设置。

### 日志级别 {#logging}

`logger_level` 控制显示哪些级别的日志，默认为 `info`：

| 值 | 显示内容 |
| --- | --- |
| `debug` | 调试信息、普通信息、警告和错误 |
| `info` | 普通信息、警告和错误 |
| `warn` | 警告和错误，也可写为 `warning` |
| `error` | 仅错误 |

```yaml
logger_level: debug # 排查问题时显示调试信息
```

## 使用环境变量 {#environment-variables}

连接字符串支持 `${KEY}` 和 `${KEY:default}`：

- `${DATABASE_DSN}`：读取 `DATABASE_DSN`；未设置时命令会报错。
- `${DB_NAME:app}`：读取 `DB_NAME`；未设置时使用 `app`。

同一份配置可以用于开发、测试和生产环境，只需在运行命令的环境中提供不同的变量值。
数据库凭据通过环境变量或部署平台的密钥管理功能提供。
SSH 地址、用户名和代理地址也支持这些写法，详见 [SSH 隧道与代理](./ssh-tunnels)。

## 配置文件的查找顺序

未使用 `-c` 指定文件时，migrate 在当前工作目录按以下顺序查找，使用找到的第一份配置：

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

多份配置不会合并。找到的文件若有错误或无法读取，命令会报错，需要修正该文件后再运行。

使用 `-c` 可以直接选择配置文件；指定文件不存在时会报错，不再查找其他文件：

```sh
migrate -c ./configs/dev.yml status
```

## 为不同场景生成配置

根据项目需要选择一条命令，生成后填写其中的连接信息：

| 场景 | 命令 |
| --- | --- |
| 单个数据库 | `migrate new config` |
| 使用自定义文件名 | `migrate new config dev.yml` |
| 多个数据库 | `migrate new config --multi` |
| 四个数据库 | `migrate new config --multi --shards 4` |
| 通过 SSH 连接，使用 SSH Agent | `migrate new config --ssh-tunnel` |
| 通过 SSH 连接，使用私钥 | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| 通过 SSH 连接，使用密码 | `migrate new config --ssh-tunnel --ssh-auth password` |
| 经 SOCKS5 代理连接 SSH 堡垒机 | `migrate new config --ssh-tunnel --proxy socks5` |
| 经 HTTP CONNECT 代理连接 SSH 堡垒机 | `migrate new config --ssh-tunnel --proxy http` |

这些选项可以组合使用，例如为四个数据库生成共享 SSH 与代理设置：

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

已有文件不会被覆盖；需要重新生成时加上 `--force`。
使用 `migrate new config --help` 查看全部选项。

## 将同一套迁移应用到多个数据库 {#multiple-databases}

分库或多个租户数据库需要相同变更时，使用 `data_sources` 列出各个数据库，
替代顶层的 `data_source_name`。所有数据库使用相同的数据库类型、迁移目录和历史表名称。

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # 第一个数据库的连接字符串
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # 第二个数据库的连接字符串
```

运行前设置 `SHARD_0_DSN` 和 `SHARD_1_DSN`。如果通过 `--multi --shards N`
生成配置，数据库从 `shard_0` 开始编号，分别引用 `SHARD_0_DSN`、`SHARD_1_DSN` 等变量。

![同一目录中的迁移分别应用到 shard_0 和 shard_1，各库独立记录历史，最后汇总结果。](../assets/diagrams/multiple-databases-zh.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

这些命令会自动处理全部配置的数据库。每个数据库根据自己的历史选择待执行版本，
并按版本顺序执行；已经成功的版本不会重复执行。`new version` 只需运行一次，
生成的文件供所有数据库共用。

默认最多同时处理 8 个数据库。使用 `--parallel` 调整数量，设为 1 时逐库执行：

```sh
migrate up --parallel 4
migrate status --output json
```

某个数据库失败时，其他数据库会继续执行；结束后按数据库汇总结果，任一失败则命令返回非零退出码。
这不是跨库事务，某个数据库失败不会撤销其他数据库已经完成的变更。
按 Ctrl+C 会停止后续数据库的执行，并取消正在运行的操作。

如果多个数据库经过同一台堡垒机，可以在顶层配置 `ssh_tunnel`。
某个数据库需要不同的 SSH 设置时，在该项下填写完整的 `ssh_tunnel`，它会替换顶层设置。
不填写或设为 `null` 时使用顶层设置。具体字段见 [SSH 隧道与代理](./ssh-tunnels)。

每个实际数据库只配置一次；不要同时启动多个命令修改同一个数据库。
执行期间保持迁移文件与脚本依赖不变。失败后先检查该库的数据和历史，再决定是否重试。

## 配置生命周期 Hooks {#lifecycle-hooks}

生命周期 Hook 是在 `migrate up` 或 `migrate down` 的指定时机执行的任务。可以用它在迁移前备份、在提交前校验数据，或在运行结束后报告结果。

`migrate new config` 默认生成包含全部 12 个阶段注释示例的 YAML。运行 `migrate new config --format json --hook-examples` 可生成可编辑的 JSON 示例。保留需要的阶段，准备好对应文件后再运行迁移。

### 每个 Hook 的触发时机

| 配置键 | 触发时机 |
| --- | --- |
| `before_up` | 应用计划准备好后、第一条迁移开始前。适合备份或做整次运行的检查。 |
| `before_each_up` | 每条迁移的事务或连接准备好后、执行迁移内容之前。 |
| `after_each_up` | 迁移内容执行成功后、写入历史记录和提交当前步骤之前。 |
| `after_each_up_error` | 迁移内容、`after_each_up`、写历史或提交失败或被取消时，在清理完成后触发。 |
| `after_up` | 本次计划中的所有迁移均已提交后。适合记录审计或发送成功通知。 |
| `after_up_error` | `before_up` 成功后，任一迁移步骤失败或被取消时触发，包括 `before_each_up` 失败。 |
| `before_down` | 回滚计划准备好后、第一条回滚开始前。适合备份或做整次运行的检查。 |
| `before_each_down` | 每条回滚的事务或连接准备好后、执行回滚内容之前。 |
| `after_each_down` | 回滚内容执行成功后、删除历史记录和提交当前步骤之前。 |
| `after_each_down_error` | 回滚内容、`after_each_down`、删除历史或提交失败或被取消时，在清理完成后触发。 |
| `after_down` | 本次计划中的所有回滚均已提交后。适合记录审计或发送成功通知。 |
| `after_down_error` | `before_down` 成功后，任一回滚步骤失败或被取消时触发，包括 `before_each_down` 失败。 |

同一阶段的 Hook 按配置顺序执行。

计划为空时不执行 Hook。`before_up` 或 `before_down` 失败会在第一步开始前中止本次运行。

以下每个示例都使用一个 SQLite 项目，且 `migrations/` 中有待执行的迁移。可以单独使用一份配置。要组合示例，把各阶段放入同一个顶层 `hooks`。

### 用 SQL 记录一次成功的迁移

用 `after_up` 在整次 `up` 成功后写入审计记录。把下方 SQL 保存为相对于配置文件的 `hooks/audit-up.sql`。该文件作为独立 SQL 执行，每条语句以分号结尾。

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

### 用脚本校验数据回填

假设 `V2__backfill_email.sql` 应为所有用户补齐 `users.email`。将脚本保存为 `hooks/verify-email-backfill.js`。脚本导出同步函数 `run(db, event)`，根据 `event` 中的版本执行校验。仍有用户缺少邮箱时抛出错误。如果该迁移步骤使用事务，当前步骤会回滚。 `script` 支持 JS、TS 和 MJS，传入的 `event` 为只读对象。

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

### 用命令报告迁移失败

将下方 Shell 脚本保存为 `hooks/notify.sh`。`command` 数组显式启动 `sh`，并在 `hooks` 目录下执行。子进程继承调用方环境，还能读取 `MIGRATE_VERSION` 和脱敏后的 `MIGRATE_ERROR`。把 `printf` 换成团队使用的通知命令即可发送告警。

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

### 预览并运行示例

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` 会列出正常执行路径上的 Hook，预览期间不会运行它们。使用 `data_sources` 时，每个数据库独立执行同一组 Hook。

SQL 和脚本的相对路径，以及命令的 `working_dir`，都以配置文件所在目录为基准。每条 Hook 选择一种执行方式。`timeout` 可设置单条 Hook 的时限，例如 `5s`。`error_hook_timeout` 限制每个错误阶段的总时长，默认 `30s`。

事务内迁移步骤前后的 SQL 和脚本 Hook 与该步骤共用事务。错误 Hook 在清理完成后运行。外部命令自行连接数据库时使用独立会话。整次运行的 `after_up` 或 `after_down` 失败时，迁移步骤已经提交。

Go 调用方可以通过 `migrate.Config.Hooks` 注册回调，并通过 `migrate.HookEvent.DB` 操作数据库。

## 工作目录与相对路径

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` 指定工作目录。配置文件从该目录查找，配置中的 `working_directory` 也会被该选项覆盖。
相对的 `migration_source` 从工作目录查找；只传入 `-c` 不会把工作目录改成配置文件所在目录。

例如在项目根目录运行 `migrate -c configs/dev.yml up`，配置中写了
`migration_source: migrations`，使用的就是项目根目录下的 `migrations`。
SSH 私钥等文件的相对路径则从配置文件所在目录查找。

配置完成后，可以[编写第一条 SQL 迁移](./sql-migrations)，或设置[脚本执行限制](./script-transactions)。

<a id="remote-migration-directories"></a>

## 远程迁移目录

`migration_source` 支持 `github://acme/payments/db/migrations#v1.8.0` 和 `s3://acme-releases/payments/v1.8.0/migrations/`。GitHub 支持分支、tag 和 commit SHA，固定 SHA 可以复现一次发布。S3 发布时，先上传完整目录，再切换配置，已发布的前缀应保持只读。

私有 GitHub 仓库通过环境变量 `GITHUB_TOKEN` 授权。同仓库 Actions 使用 `contents: read` 并向迁移步骤传入 `github.token`；跨私有仓库使用具备目标仓库读取权限的 GitHub App 安装令牌或细粒度 PAT。S3 通过 AWS SDK 的默认凭据链读取工作负载角色或本地 profile，并需要配置 region。角色需要限定前缀的 `s3:ListBucket` 和对象的 `s3:GetObject`，使用客户管理的 KMS 密钥时还需解密权限。

每次命令在连接数据库前准备一份文件，供全部目标库共享。相对 import 可使用目录内的辅助模块，CLI 所需 npm 依赖可在发布前打包。请在本地工作副本中生成新迁移。读取时限为 5 分钟，默认最多 10,000 个条目，单文件上限 16 MiB，文件内容总计默认上限为 64 MiB。

GitHub 与 S3 共用总量配置。将 YAML 或 JSON 中的 `migration_source_max_total_bytes` 设为 `134217728` 即可允许 128 MiB。也可以在部署时覆盖配置文件：

```sh
MIGRATE_SOURCE_MAX_TOTAL_BYTES=134217728 migrate up
```

取值为非负整数字节数。设置为 0 会选用默认的 64 MiB，包括通过环境变量覆盖时。

迁移历史较长时，可在 YAML 或 JSON 中设置 `migration_source_max_entries`，或在部署时执行 `MIGRATE_SOURCE_MAX_ENTRIES=50000 migrate up`。条目包括所选目录下的文件和子目录，辅助脚本也计入。调高此值也允许大型 S3 列表继续翻页。环境变量优先，零值选用默认上限。

GitHub 来源默认使用 ZIP。可在项目级 `github` 节点设置归档大小上限，以下示例允许下载 512 MiB。JSON 使用相同的嵌套结构。

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
github:
  max_archive_bytes: 536870912
```

仓库很大而迁移目录较小时，可将 `github.mode` 设为 `tree` 以逐个读取所选文件。单次部署可运行 `MIGRATE_GITHUB_SOURCE_MODE=tree migrate up`。

ZIP 模式一次下载固定提交的整个仓库，只读取归档里的指定目录，在执行迁移前删除临时归档。归档下载上限默认 256 MiB，可通过 `github.max_archive_bytes` 或优先的环境变量 `MIGRATE_GITHUB_SOURCE_MAX_ARCHIVE_BYTES` 按字节调整，零值采用默认值。所选目录仍有独立的条目数和解压后内容总量上限。ZIP 以归档内实际存在的文件及其内容为准，包括 Git 归档属性产生的省略或替换。需要提交中的原始文件时，显式使用 `tree`。

### 通过 SSH 读取 GitHub 仓库

部署账号已经可以通过 SSH 读取仓库时，可直接复用它的 OpenSSH 配置：

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
github:
  transport: ssh
```

运行环境需要在 PATH 上提供 Git 和 OpenSSH。请提前为运行账号配置主机信任，并确保它能访问所用的密钥或 agent。如果平时使用 `git@github-work:acme/payments.git`，在 `github` 下增加 `ssh: {host: github-work}`。别名应解析为 `github.com` 或 `ssh.github.com`。SSH 传输无需 GitHub API token。

单次部署可以用 `MIGRATE_GITHUB_TRANSPORT=ssh` 覆盖配置。默认传输为 `api`，ZIP/tree 模式与归档大小设置只作用于 API 下载。SSH 将选定版本浅拉取到临时裸仓库，读取所选目录的原始 Git 文件，包括 ZIP 导出时省略的文件。临时磁盘应能容纳本次拉取的提交，其中可能包含迁移目录以外的文件。

## 从 GitHub 执行迁移并记录结果 {#source-and-hook-example}

在空目录中保存以下 `migration_config.yml`。示例从公开仓库的 `v1.9.0` 标签读取三份 SQLite 迁移，使用默认的 ZIP 下载方式。运行本例的 CLI 需要支持远程来源（v1.10.0 起）。

```yaml
dialect: sqlite
data_source_name: ./demo.sqlite
migration_source: "github://exc-works/migrate/integrationtest/testdata_sqlite#v1.9.0"
hooks:
  after_up:
    - name: audit account count
      sql: hooks/audit.sql
```

在配置文件旁创建 `hooks` 目录，将以下内容保存为 `hooks/audit.sql`。迁移文件随仓库版本交付，审计 SQL 随部署配置交付。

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

预演会列出三份迁移和审计 hook。执行后，`status` 显示三个版本均已应用；在 `demo.sqlite` 执行 `SELECT account_count FROM deployment_audit;` 应得到一行，值为 `2`。再次运行 `up` 时计划为空，审计表仍只有一行。使用 `data_sources` 部署多库时，各库共享下载结果，各自按迁移历史执行并触发 hook。
