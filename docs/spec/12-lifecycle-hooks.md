# 12 Lifecycle Hooks（生命周期 Hook）

状态：草案，待方案确认后分阶段实施。

## 目标与实现原则

为 `migrate` 增加统一的迁移生命周期 Hook 能力，同时服务 **Go 库嵌入方** 与 **CLI 用户**，且不限制用户在 Hook 中执行的动作（既支持事务内数据库操作，也支持外部命令、通知、备份与审计）。

实现遵循以下核心原则：

- **统一内核 + 执行器适配器**：`internal/migrate` 维护唯一的一套生命周期状态机、事务/连接模型、错误合并、panic 隔离与 `--dry-run` 计划渲染；CLI 侧的 `sql`、`script`、`command` 均封装为标准 `Hook` 适配器注入 `migrate.Config`。
- **100% 向后兼容**：不改动 `migration_schema` 历史表结构，不改变既有 `V<version>__<desc>.*` 迁移发现与 hash 校验规则，未配置 Hook 时行为与现版完全一致。
- **显式声明，不做隐式扫描**：CLI Hook 仅在配置文件（`migration_config.yml` / `.yaml` / `.json`）中显式声明，不从迁移目录按文件名自动发现，避免顺序不明确或误触发。
- **不扩展编排层状态机**：多库并发模式（`data_sources`）下沿用 [10-multi-database-migrations.md](10-multi-database-migrations.md) 的原则，Hook 在每个数据源的独立 `Service` 生命周期内执行，不引入全局跨库批次级 Hook。

---

## 生命周期阶段与状态机

### 12 个生命周期阶段

覆盖 **Run 级**（整次 `Up` / `Down`）与 **Each / Step 级**（单个迁移版本），共 12 个阶段：

| 方向 | 粒度 | 阶段常量 | 触发时机 |
| --- | --- | --- | --- |
| `up` | Run | `beforeUp` | 静态预检与计划准备完成后、第一个迁移步骤开始前 |
| `up` | Each | `beforeEachUp` | 单个迁移步骤开启事务/连接后、执行迁移本体前 |
| `up` | Each | `afterEachUp` | 单个迁移本体执行成功后、写入历史表及 `Commit` 前 |
| `up` | Each | `afterEachUpError` | 单个迁移本体 / `afterEachUp` / 写历史 / `Commit` 失败或取消，且回滚完成后 |
| `up` | Run | `afterUp` | 全部计划步骤提交成功后（事务外） |
| `up` | Run | `afterUpError` | `beforeUp` 通过后的任一步骤失败或取消（含 `beforeEachUp` 失败） |
| `down` | Run | `beforeDown` | 静态预检与回滚计划准备完成后、第一个回滚步骤开始前 |
| `down` | Each | `beforeEachDown` | 单个回滚步骤开启事务/连接后、执行回滚本体前 |
| `down` | Each | `afterEachDown` | 单个回滚本体执行成功后、删除历史表记录及 `Commit` 前 |
| `down` | Each | `afterEachDownError` | 单个回滚本体 / `afterEachDown` / 删历史 / `Commit` 失败或取消，且回滚完成后 |
| `down` | Run | `afterDown` | 全部回滚步骤提交成功后（事务外） |
| `down` | Run | `afterDownError` | `beforeDown` 通过后的任一步骤失败或取消（含 `beforeEachDown` 失败） |

### 精确执行流程

以 `Up()` 为例（`Down()` 完全对称，历史表操作由插入改为删除）：

```text
Up()
 ├─ 1. 静态预检与计划准备（不触发任何 Hook）
 │     loadMigrationSet -> checkCapabilities -> loadSchemas -> validateStatuses
 │     -> preparePlanWithModules（含 Hook 预校验/预编译）
 │     若 len(plan) == 0 -> 直接返回 nil，不触发任何 Hook
 │
 ├─ 2. Dry-Run 分支（--dry-run）
 │     按顺序向 DryRunOutput 写入 Hook 与迁移计划摘要，不执行任何 Hook 或 DB 变更，返回 nil
 │
 ├─ 3. beforeUp（事务外，按需延迟新连接）
 │     若失败或 s.ctx 取消 -> 立即中止 Up()，直接返回错误，不触发 afterUpError
 │
 ├─ 4. 遍历 plan 中的每个迁移步骤：
 │     └─ withStepTransaction(step):
 │          ├─ 4a. beforeEachUp（共享本步 runner/tx）
 │          │      若失败或 s.ctx 取消 -> 回滚本步事务/丢弃脏连接
 │          │      -> 不触发 afterEachUpError -> 跳出循环并触发 afterUpError
 │          ├─ 4b. executeStep（执行迁移 SQL / Script）
 │          ├─ 4c. afterEachUp（共享本步 runner/tx）
 │          ├─ 4d. 修改 migration_schema 历史记录（Up 插入 / Down 删除）
 │          └─ 4e. tx.Commit()
 │          若 4b / 4c / 4d / 4e 任一失败或 s.ctx 取消：
 │            1) 先完成事务 Rollback（非事务脏连接先 discard）
 │            2) 按需延迟新连接 + 脱离取消的限时上下文 -> 触发 afterEachUpError
 │            3) 按需延迟新连接 + 脱离取消的限时上下文 -> 触发 afterUpError
 │            4) 返回 errors.Join(stepErr, eachErrHookErr, runErrHookErr)
 │
 └─ 5. afterUp（事务外，按需延迟新连接）
       若失败或 s.ctx 取消 -> Up() 返回该错误（已提交迁移不回滚，不触发 afterUpError）
```

### 历史表变更位于 `afterEach*` 之后的设计依据

历史表写入（`Up`）与删除（`Down`）放在 `afterEach*` 成功之后、`tx.Commit()` 之前：

- **非事务场景防脏历史**：ClickHouse（无事务）、JS/TS 非事务脚本（`config.transaction = false`）及 MySQL/MariaDB/TiDB/Oracle 的隐式提交 DDL 均无法自动回滚；若 `afterEach*` 失败，尚未修改 `migration_schema`，可避免将失败迁移误记为 `applied` 或在回滚失败时提前删除历史记录。
- **事务场景原子性不变**：PostgreSQL/SQLite/MSSQL 等支持事务 DDL 的数据库上，`afterEach*` 与历史表变更仍在同一 `*sql.Tx` 内，任一失败均原子回滚。
- **可见性约定**：`afterEachUp` 执行期间查询 `migration_schema` 尚不可见当前版本的新增记录，`afterEachDown` 仍可见当前版本的原记录；当前版本元信息应通过 `HookEvent.Migration`（或脚本 `event` / 环境变量）获取。

### 边界与失败语义矩阵

| 场景 | 是否触发 `afterEach*Error` | 是否触发 `after*Error` | 最终返回 |
| --- | --- | --- | --- |
| 静态预检 / 计划准备 / Hook 预校验失败 | 否 | 否 | 预检错误 |
| 空计划（`len(plan) == 0`） | 否 | 否 | `nil` |
| `beforeUp` / `beforeDown` 失败或取消 | 否 | 否 | `before*` 错误 |
| `beforeEachUp` / `beforeEachDown` 失败或取消 | 否 | **是** | `errors.Join(beforeEachErr, runErrHookErr)` |
| 迁移本体 / `afterEach*` / 历史表 / `Commit` 失败或取消 | **是** | **是** | `errors.Join(stepErr, eachErrHookErr, runErrHookErr)` |
| `afterUp` / `afterDown` 失败或取消 | 否 | 否 | `after*` 错误 |

- **同阶段多个 Hook**：按声明顺序依次执行。
  - 正常阶段（`before*`、`after*`）：遇到第一个错误即短路返回，不再执行该阶段剩余 Hook。
  - 错误阶段（`after*Error`）：默认**继续执行该阶段所有剩余 Hook**，并用 `errors.Join` 合并所有错误，避免前一个 DB 清理失败阻断后续的本地告警/上报 Hook；绝不覆盖原始迁移错误。
- **Panic 保护**：所有 Hook 调用均包裹 `recover()`，转为脱敏错误（不暴露 panic payload，与现有 `withTx` 保持一致）。

---

## 事务、连接与取消上下文模型

1. **Run 级正常 Hook（`beforeUp` / `afterUp` / `beforeDown` / `afterDown`）**
   - 必须运行在迁移事务之外。
   - 每个 Hook 接收一个**按需延迟获取（lazy）的独立连接 `DBExecutor`**：仅当该 Hook 实际调用 `ExecContext` / `QueryContext` 时，才从 `s.cfg.DB.Conn(ctx)` 获取一条独立连接并在该 Hook 期间复用；Hook 返回后立即归还连接池，若执行失败或 panic 则标记 `driver.ErrBadConn` 丢弃。未访问数据库的 Hook（例如本地通知或 `command`）不额外占用数据库连接。
   - 不保证与后续迁移步骤共用同一个数据库会话，用户不应在 `beforeUp` 中设置跨步骤依赖的会话级状态。
2. **Each 级正常 Hook（`beforeEach*` / `afterEach*`）**
   - **进程内 Hook**（Go 回调、`sql`、`script`）：直接接收当前步骤的 `execContextRunner`（事务迁移为 `*sql.Tx`，非事务脚本为独占 `*sql.Conn`，ClickHouse 为 `s.cfg.DB`），与迁移本体真正共享事务或会话。
   - **进程外 Hook**（CLI `command`）：在步骤 `Commit()` 之前的窗口内同步运行，退出码非 0 会触发步骤事务回滚；但由于操作系统与数据库协议限制，子进程**无法共享 Go 进程内的 `*sql.Tx`**。若子进程自行连接数据库，属于独立会话，无法看到本步未提交变更，修改同表可能引发锁等待或死锁，文档须明确提示。
3. **Error Hook（`afterEach*Error` / `after*Error`）**
   - 永远在原失败事务完成 `Rollback()`（或非事务脏连接完成 discard）之后运行。
   - **数据库无关 Hook 与连接获取解耦**：严禁在进入 Error Hook 阶段前预先强制调用 `s.cfg.DB.Conn(hookCtx)` 并将建连成功作为整个阶段的前置条件。每条 Error Hook 均接收独立的**延迟新连接 `DBExecutor`**（`event.DB` 永不为 `nil`）：
     - 未访问数据库的 Error Hook（如 Go 外部告警回调、CLI `command` 告警脚本）完全不触发 `s.cfg.DB.Conn(hookCtx)`，即使数据库不可达或 SSH 隧道已断开也能正常执行。
     - 实际调用 `event.DB.ExecContext` / `QueryContext` 的 Error Hook（如 `sql`、`script` 或访问 DB 的 Go 回调）会在首次 DB 调用时按需向 `s.cfg.DB.Conn(hookCtx)` 获取一条**新连接**（成功归还，失败/panic 丢弃）；若建连失败（例如 SSH 隧道已断开导致 `relayDialer` 拒绝建连），则仅该条 Hook 返回建连错误并通过 `errors.Join` 聚合，不阻断同阶段剩余 Error Hook 的执行。
   - 必须使用脱离父取消的限时上下文：
     ```go
     hookCtx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), errorHookTimeout)
     defer cancel()
     ```
     默认 `errorHookTimeout = 30s`，可通过配置覆盖且必须为正数。当 `s.ctx` 被取消（例如收到 `SIGINT` / `SIGTERM` 或调用方主动取消）时，Error Hook 依然会被触发，且事件中 `Canceled` 标记为 `true`。

---

## Go Library 公共 API 设计

在 `internal/migrate` 实现并通过公开包 [migrate.go](../../migrate.go) 导出以下类型与常量：

```go
type HookPhase string

const (
	HookBeforeUp           HookPhase = "beforeUp"
	HookAfterUp            HookPhase = "afterUp"
	HookAfterUpError       HookPhase = "afterUpError"
	HookBeforeEachUp       HookPhase = "beforeEachUp"
	HookAfterEachUp        HookPhase = "afterEachUp"
	HookAfterEachUpError   HookPhase = "afterEachUpError"
	HookBeforeDown         HookPhase = "beforeDown"
	HookAfterDown          HookPhase = "afterDown"
	HookAfterDownError     HookPhase = "afterDownError"
	HookBeforeEachDown     HookPhase = "beforeEachDown"
	HookAfterEachDown      HookPhase = "afterEachDown"
	HookAfterEachDownError HookPhase = "afterEachDownError"
)

// DBExecutor 统一抽象 *sql.Tx、*sql.Conn、*sql.DB 与按需延迟建连包装器。
// 仅暴露返回 error 的方法（与内部 execContextRunner / script.Database 一致），
// 以便延迟建连包装器在建连失败时直接返回明确错误。
type DBExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type HookEvent struct {
	Phase      HookPhase
	Direction  string      // "up" | "down"
	Dialect    string
	SchemaName string
	DataSource string      // 多库模式下为目标名，单库为空
	DB         DBExecutor  // Each 级共享 step tx/conn；Run 级与 Error 级为延迟新连接包装器（永不为 nil）
	Planned    []Migration // 本次计划快照（拷贝，避免篡改）
	Applied    []Migration // 截至当前已成功提交的迁移快照（拷贝）
	Migration  *Migration  // Each 级为当前迁移；Run 级 Error 为触发失败的迁移（若有）
	Err        error       // 仅 Error 阶段非空
	Canceled   bool        // 是否由 ctx 取消触发
}

type HookFunc func(ctx context.Context, event HookEvent) error

type Hook struct {
	Name        string                             // 可选，用于日志与 --dry-run 摘要
	Description string                             // 可选，补充 --dry-run 计划展示信息
	Prepare     func(ctx context.Context, dryRun bool) error // 可选，在静态计划阶段预校验/预编译；dryRun=true 时不得求值脚本或产生副作用
	Run         HookFunc                           // 必填
}

type Hooks struct {
	BeforeUp           []Hook
	AfterUp            []Hook
	AfterUpError       []Hook
	BeforeEachUp       []Hook
	AfterEachUp        []Hook
	AfterEachUpError   []Hook
	BeforeDown         []Hook
	AfterDown          []Hook
	AfterDownError     []Hook
	BeforeEachDown     []Hook
	AfterEachDown      []Hook
	AfterEachDownError []Hook
}
```

`migrate.Config` 新增可选字段：

- `Hooks Hooks`
- `ErrorHookTimeout time.Duration`（零值默认 `30 * time.Second`，负值在 `NewService` 校验报错）
- `DataSourceName string`（可选逻辑数据源名称，单库为空，多库编排透传给 `HookEvent.DataSource`）

校验与并发约束：

- `NewService` 校验所有已注册 `Hook` 的 `Run != nil`，以及 `ErrorHookTimeout >= 0`。
- 当在多库并发场景复用同一组 Go 回调时，调用方须保证 `Hook.Run` 并发安全。

---

## CLI 配置与执行器契约

### 配置文件格式（YAML & JSON）

在 `FileConfig` 中新增可选的 `error_hook_timeout` 与 `hooks`，YAML 与 JSON 使用一致的字段名，沿用现有严格解码（拒绝重复 key、多文档、未知语法）与 `${ENV:default}` 环境变量展开规则：

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_source_name: "${DB_DSN}"

error_hook_timeout: 30s

hooks:
  before_up:
    - name: notify-start
      command: ["./scripts/notify.sh", "start"]
      timeout: 10s
  before_each_up:
    - name: audit-begin
      sql: "hooks/audit_begin.sql"
  after_each_up:
    - name: verify-step
      script: "hooks/verify_step.ts"
  after_each_up_error:
    - name: record-step-error
      sql: "hooks/record_step_error.sql"
  after_up:
    - name: refresh-views
      sql: "hooks/refresh_views.sql"
  after_up_error:
    - name: alert-failure
      command: ["./scripts/alert.sh"]
      pass_env: ["ALERT_WEBHOOK_URL"]
      timeout: 15s
```

12 个配置键名（均为可选数组）：

- `before_up`、`before_each_up`、`after_each_up`、`after_each_up_error`、`after_up`、`after_up_error`
- `before_down`、`before_each_down`、`after_each_down`、`after_each_down_error`、`after_down`、`after_down_error`

单条 `HookConfig` 校验规则（在配置读取阶段即完成，联网前报错）：

- `sql`、`script`、`command` 三者严格互斥，且必须恰好指定其中一个。
- `timeout` 若提供，必须为合法正数 duration（如 `"10s"`、`"1m"`）。
- `working_dir` 与 `pass_env` 仅允许用于 `command` 类型。
- `pass_env` 每项必须为非空合法环境变量名；拒绝 `MIGRATE_*` 保留前缀，且拒绝配置文件中已用于 `data_source_name` / `data_sources.*.data_source_name` 模板展开或 `ssh_tunnel` 凭据字段（`password_env`、`passphrase_env`、`proxy.password_env` 等）的变量名，防止数据库或 SSH 凭据透传进子进程。
- `sql` / `script` 文件路径与 `command.working_dir` 若为相对路径，统一以**最终选中的配置文件所在目录**为基准解析（与 `ssh_tunnel` 相对路径规则一致）；配置展开与校验报错不得泄露本地绝对路径。

### 三种执行器实现契约

#### 1. `sql` 执行器

- 读取配置的 `.sql` 文件，支持现有 `-- +migrate StatementBegin` / `-- +migrate StatementEnd` 块语法，但**不要求**文件包含 `-- +migrate Up` / `-- +migrate Down` 指令（整个文件语句即该 Hook 的执行体）。
- 静态预检阶段读取并解析语句，文件不存在、无有效语句或解析失败时在首笔数据库写入前报错。
- 运行时按序通过 `event.DB.ExecContext(ctx, stmt)` 执行；若配置了单条 `timeout`，在传入的 `ctx` 上叠加子超时。

#### 2. `script` 执行器（JS / TS / MJS）

- 复用 `internal/script` 的 esbuild 打包与 Goja 同步沙箱，受相同的 `ScriptOptions`（`script_timeout`、`script_max_rows`、`script_max_bytes`）约束，支持静态本地模块与已安装 npm 包导入，继续要求方言支持脚本能力。
- 入口契约：导出同步函数 `export function run(db, event)`（不要求也不读取 `up`/`down` 或 `config.transaction`，事务策略完全由所属 Hook 阶段决定）。
- 关键实现约束：**静态阶段编译一次 `*script.Program`（非 dry-run 时同时做无 DB 实例化校验导出；dry-run 仅编译不求值），每次实际触发（尤其是 Each 级可能触发多次）都使用全新隔离的 Goja VM 实例执行**，严禁跨步骤复用 VM 状态。
- 传给脚本的 `event` 为只读纯数据对象，仅包含脱敏后的标量与结构字段：`{ phase, direction, dialect, schemaName, dataSource, version, filename, canceled, error }`，其中 `error` 仅为安全摘要文本，绝不向 Goja 暴露原始 Go `error` 对象或底层驱动敏感信息。

#### 3. `command` 执行器（外部命令）

- `command` 为非空字符串切片 `[]string`，直接通过 `exec.CommandContext(ctx, argv[0], argv[1:]...)` 启动进程，不经过隐式 `sh -c`，避免命令拼接注入（如需 shell 特性，用户自行显式声明 `["sh", "-c", "..."]`）。
- 若未指定 `working_dir`，默认工作目录为配置文件所在目录（与 `--working-dir` 规则一致）。
- **超时、子进程树终止与输出管道有界回收**：
  - 单条 `timeout` 优先；未配置时正常 Hook 继承 `ctx`，Error Hook 继承 `error_hook_timeout`。
  - **禁止依赖默认零值 `cmd.WaitDelay`**（否则被拉起的孙进程继续持有 `stdout`/`stderr` 管道会导致 `cmd.Wait()` 无限阻塞，突破 `timeout` / `error_hook_timeout` 并拖住事务或批次回收）。必须显式设置正的有界 `cmd.WaitDelay`（例如默认 `2s`，且不突破整体取消回收预期），确保管道排空与进程回收严格有界。
  - **后代进程终止语义**：
    - Unix 平台（Linux / macOS 等）：使用独立进程组启动子进程（`SysProcAttr{Setpgid: true}`），并通过 `cmd.Cancel` 向整个进程组（`-pgid`）发送终止信号（配合有界 `WaitDelay` 强制收尾），避免 shell 或包装脚本派生的后台子进程残留并占住管道。
    - Windows 平台：通过进程树终止机制（如 Job Object `KILL_ON_JOB_CLOSE` 或等价进程树清理）并结合有界 `cmd.WaitDelay` 关闭残留输出管道。
- **环境白名单与凭据隔离（禁止全量继承 `os.Environ()`）**：
  - **默认不继承完整父进程环境**（避免父进程中的 `${DB_DSN}`、`SSH_PASSWORD`、`SSH_PASSPHRASE`、`SSH_PROXY_PASSWORD` 等凭据环境变量自动泄露给子进程）。
  - 子进程环境按以下三层顺序构建：
    1. **最小系统白名单**：仅透传运行外部程序必需的基础系统变量（Unix：`PATH`、`HOME`、`USER`、`LOGNAME`、`TMPDIR`、`TZ`、`LANG`、`LC_*`；Windows 额外保留 `SYSTEMROOT`、`COMSPEC`、`TEMP`、`TMP`、`PATHEXT`、`USERPROFILE`），同时仍过滤任何被配置引用的 DSN/SSH 凭据变量名。
    2. **显式按需透传（`pass_env`）**：若用户需要向告警/通知等外部命令传入非数据库凭据变量（如 `ALERT_WEBHOOK_URL`），须在对应 `HookConfig.pass_env` 中显式列出变量名（已排除保留前缀及 DSN/SSH 凭据变量）。
    3. **脱敏元信息注入（最高优先级，不可被覆盖）**：
       - `MIGRATE_HOOK`（阶段名，如 `afterUpError`）
       - `MIGRATE_DIRECTION`（`up` / `down`）
       - `MIGRATE_DIALECT`
       - `MIGRATE_SCHEMA`
       - `MIGRATE_DATA_SOURCE`（多库模式为目标名，单库为空）
       - `MIGRATE_VERSION`（Each 级或失败步骤的版本号，无则为空）
       - `MIGRATE_FILENAME`（Each 级或失败步骤的文件名，无则为空）
       - `MIGRATE_PLANNED_COUNT`、`MIGRATE_APPLIED_COUNT`
       - `MIGRATE_CANCELED`（`"true"` / `"false"`）
       - `MIGRATE_ERROR`（仅 Error Hook 非空，脱敏摘要）
- 输出处理：子进程的 `stdout` 与 `stderr` 统一采集并写入 `Service` 绑定的 logger（CLI 下走 stderr，多库模式自动带 `[data_source=...]` 标签），严禁直接输出到 CLI 的 `stdout`，避免破坏 `--dry-run` 或结构化输出。

---

## Dry-Run 契约

在 `--dry-run` 模式下：

- **零执行保证**：不执行任何 Go Hook 回调、不执行 SQL Hook、不实例化/运行 Script Hook（仅做静态编译校验）、不启动任何外部 `command` 子进程。
- **计划输出格式**：按真实执行顺序输出正常路径上的 Hook 摘要与迁移计划，例如：
  ```text
  -- hook beforeUp: notify-start (command) (not executed)
  -- hook beforeEachUp: audit-begin (sql: hooks/audit_begin.sql) (not executed)
  CREATE TABLE users (...);
  -- hook afterEachUp: verify-step (script: hooks/verify_step.ts) (not executed)
  -- hook afterUp: refresh-views (sql: hooks/refresh_views.sql) (not executed)
  ```
- Error Hook（`after*Error`）属于异常分支，不混入正常成功路径的 `--dry-run` 执行流中。
- 空计划（`len(plan) == 0`）下同样不输出任何 Hook 摘要。

---

## 多库并发交互

- 多源配置（`data_sources`）下，顶层 `hooks` 与 `error_hook_timeout` 展开复制到每个目标配置中，随各目标的独立 `Service` 并发执行（per-data-source）。
- `HookEvent.DataSource` 与 `MIGRATE_DATA_SOURCE` 自动携带当前目标名。
- 一个数据源的 Hook 失败仅导致该数据源标记为 `failed`，不中断其他数据源，保持与 [10-multi-database-migrations.md](10-multi-database-migrations.md) 一致的批量遍历语义。
- 若父 `ctx` 取消，活跃目标的当前步骤中断后，会按本规范的 Error Hook 机制使用 `WithoutCancel` + `error_hook_timeout` 触发已进入阶段的 Error Hook（尚未开始或未通过 `before*` 的目标不触发）。

---

## 安全与脱敏规则

严格遵守 [06-reviewer-security-rules.md](06-reviewer-security-rules.md)：

- 所有 Hook（Go / SQL / Script / Command）的报错与日志必须脱敏，不得泄露 DSN、明文密码、Token、私钥、业务行数据或本地绝对路径。
- Hook 触发 panic 时捕获并转为安全错误，不输出 panic payload。
- 示例配置与测试样例仅使用占位符（如 `${DB_DSN}`）与临时目录，不提交真实凭据或绝对路径。

---

## 分层实施计划与验收清单

### 分层 PR 拆分建议

1. **PR0（规范收敛）**：本文件 `docs/spec/12-lifecycle-hooks.md` 及 `docs/migrate-harness-spec.md` 索引更新。
2. **PR1（核心引擎 + Go Library API）**：`internal/migrate` 与根目录 `migrate.go` 实现 `HookPhase`、`DBExecutor`、`HookEvent`、`Hook`、`Hooks`、12 阶段状态机、历史表后置、延迟新连接与 `WithoutCancel` 机制、`--dry-run` 摘要及完整单测。
3. **PR2（CLI 配置模型与校验）**：`internal/config` 补充 `hooks`（含 `pass_env` / 凭据变量校验）与 `error_hook_timeout` 的 YAML/JSON 解码、环境变量展开、路径基准解析、互斥/超时校验与多源展开单测。
4. **PR3（CLI 执行器适配器与集成验证）**：实现 `sql` / `script` / `command` 适配器（含环境白名单、进程组终止与有界 `WaitDelay` 管道回收）并接入 `cmd/migrate` 单库与多库编排，补齐单测、SQLite/多库/testcontainers 集成测试与文档更新。

### 验收清单

- [ ] 12 个阶段在 `Up` 与 `Down` 均按既定顺序触发；空计划时不触发任何 Hook。
- [ ] `beforeUp` / `beforeDown` 失败或取消时中止执行且不触发 `after*Error`。
- [ ] `beforeEachUp` / `beforeEachDown` 失败或取消时回滚本步，不触发 `afterEach*Error`，但触发 `after*Error`。
- [ ] `afterEach*` 共享本步事务；修改历史表在 `afterEach*` 成功之后执行，`afterEach*` 失败时事务型库原子回滚，非事务脚本与 ClickHouse 不误写/误删历史记录。
- [ ] `afterUp` / `afterDown` 失败时命令返回错误，不回滚已提交版本，不触发 `after*Error`。
- [ ] 步骤失败或 `s.ctx` 取消时，Error Hook 在原事务回滚后使用延迟新连接和 `WithoutCancel` 超时上下文执行；SSH 隧道断开或 DB 不可达时，不访问 DB 的本地/Go Error Hook 仍能正常执行，访问 DB 的 Error Hook 建连失败被 `errors.Join` 聚合并继续执行后续 Error Hook。
- [ ] `--dry-run` 不执行任何 Hook，仅按序输出计划摘要。
- [ ] CLI `sql` / `script`（dry-run 仅编译、多步骤独立 VM）/ `command`（最小环境白名单 + `pass_env` + DSN/SSH 凭据隔离、无隐式 shell、输出不污染 stdout、进程组终止 + 有界 `WaitDelay` 回收）全部有完整覆盖，含**子进程派生滞留后代进程持有 stdout/stderr 管道时的超时/取消回归测试**。
- [ ] 多库并发路径通过 `go test -race`，全部改动通过五项 Merge Gates（`go test ./...`、`go test -tags=integration ./...`、`go vet ./...`、`go build ./...`、`go build ./cmd/migrate`）。
