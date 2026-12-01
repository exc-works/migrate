# 在 Go 中使用 migrate

导入根包即可在测试、应用启动或管理操作中执行迁移。
公开 API 遵循 SemVer；`internal/*` 不属于公开 API。

## 安装并注册驱动

```sh
go get github.com/exc-works/migrate
```

调用方自行创建 `*sql.DB` 时，需要注册对应驱动。下面的完整示例使用 SQLite，
从 `./migrations` 读取 SQL 文件：

```go
package main

import (
    "context"
    "database/sql"
    "log"

    "github.com/exc-works/migrate"
    _ "modernc.org/sqlite"
)

func main() {
    if err := run(context.Background()); err != nil {
        log.Fatal(err)
    }
}

func run(ctx context.Context) error {
    db, err := sql.Open("sqlite", "./app.sqlite")
    if err != nil {
        return err
    }
    defer db.Close()

    service, err := migrate.NewService(ctx, migrate.Config{
        Dialect: migrate.NewSQLiteDialect(),
        DB:      db,
        MigrationSource: migrate.DirectorySource{
            Directory: "./migrations",
        },
    })
    if err != nil {
        return err
    }
    if err := service.Create(); err != nil {
        return err
    }
    return service.Up()
}
```

数据库连接池及生命周期由调用方管理。Context 应采用符合部署流程的超时，
同一数据库上的迁移应串行执行。

## 选择来源与方言

| 来源 | 用途 |
| --- | --- |
| `DirectorySource` | 磁盘版本文件 |
| `StringSource` | 内存中的迁移文本，尤其适合测试 |
| `FSSource` | 任意 `fs.FS`，包括 `embed.FS` 与测试文件系统 |
| `CombinedSource` | 合并多个来源 |

使用 `NewPostgresDialect()`、`NewSQLiteDialect()` 等构造函数，
也可用 `DialectFromName("postgres")` 按名称查找。

通过 `//go:embed migrations/*.sql` 嵌入 SQL，再将
`migrate.FSSource{FS: files, Root: "migrations"}` 传给来源字段。
脚本 helper 与 npm 包的接入见[共享模块](./modules)。

## 服务方法

| 方法 | 行为 |
| --- | --- |
| `Create()` | 幂等创建历史表 |
| `Up()` | 执行待应用版本 |
| `Down(toVersion, all)` | 回退高于目标的版本，或回退全部 |
| `Status()` | 返回 `[]migrate.MigrationStatus` |
| `Baseline()` | 登记待执行版本，不执行内容 |

设置 `Config.DryRun` 和 `Config.DryRunOutput` 可预览用户迁移。
`Create()` 不受 dry-run 影响，仍会创建历史表。默认日志器为 `NoopLogger`，
需要时使用 `NewStdLogger("info", os.Stdout)` 或自行实现 `Logger`。

## 脚本与工具管理的连接

通过 `Config.ScriptOptions` 设置脚本限制。
[嵌入示例](./examples)演示将脚本与 helper 一起编入 Go 二进制。

需要 migrate 管理连接（包括可选 SSH 隧道）时，使用 `OpenConnection`。
先通过 `Connection.Context()` 对 `Connection.DB` 执行 Ping，再把 DB 和 context
传给 `NewService`，最后关闭 connection。该 helper 注册网络驱动，SQLite 仍需调用方注册。
库凭据输入通过 `ConnectionOptions.Prompt` 显式启用，主机密钥批准使用独立的 `HostKeyPrompt`。
空回调不提示、不信任未知密钥，两者都必须响应取消。参见 [SSH 隧道](./ssh-tunnels)。

更多可运行 API 示例见
[example_test.go](https://github.com/exc-works/migrate/blob/main/example_test.go)。

## 远程迁移目录

Go 调用方可导入 `github.com/exc-works/migrate/source/github` 或 `github.com/exc-works/migrate/source/s3`，调用 `Open(ctx, client, location)`，将返回的 `FSSource` 赋给 `migrate.Config.MigrationSource`。GitHub 使用带认证传输的 HTTP client，S3 使用 AWS SDK for Go v2 的 S3 client。用 context 控制下载时限，多个数据库可复用同一个结果。[调用示例](../go-library#load-a-remote-migration-directory)

在 `github.Location` 或 `s3.Location` 中设置 `MaxTotalBytes: 128 << 20` 可将目录的总量上限设为 128 MiB。零值采用 64 MiB。直接调用 Go 库时上限由调用方传入。

GitHub 和 S3 的 `Location.MaxEntries` 均可调整条目数上限，例如 `MaxEntries: 50000`，零值采用默认的 10000。

`github.Open` 默认一次下载固定提交的仓库归档。在 `github.Location` 中设置 `Mode: github.ModeTree` 可逐个获取所选文件。通过 `MaxArchiveBytes` 可调整默认 256 MiB 的下载上限。GitHub API 使用调用方的认证 client，向 `codeload.github.com` 下载归档时使用默认 HTTP transport 发起独立的 HTTPS 请求。快照使用归档中实际导出的目录内容。

调用 `github.OpenSSH(ctx, loc, github.SSHOptions{})` 可复用运行账号的 OpenSSH 配置。需要指定 Host 别名时传入 `github.SSHOptions{Host: "github-work"}`。返回的快照沿用目录条目数和内容总量上限，可供多个数据库服务共用。
