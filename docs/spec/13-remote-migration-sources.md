# GitHub 与 S3 迁移来源

状态为技术提案。目标是让 CLI 和 Go 调用方读取私有 GitHub 仓库或 S3 上的迁移目录，一次运行中的所有目标数据库使用同一份文件内容。

## 配置与交付

沿用项目级字符串 `migration_source`。下表每行都是一个独立的配置值。

| 示例值 | 行为 |
| --- | --- |
| `migrations` | 使用现有本地目录解析规则，也是默认值。 |
| `github://acme/payments/db/migrations#v1.8.0` | 读取 GitHub.com 仓库中该 ref 对应的目录。ref 接受分支、tag 或 commit SHA。显式要求 ref，生产配置宜填写发布 commit SHA。 |
| `s3://acme-releases/payments/v1.8.0/migrations/` | 读取通用 S3 bucket 下指定前缀中的文件。每次发布使用独立前缀，包含该版本所需的完整迁移历史和辅助模块。 |

GitHub 专属选项位于项目级 `github` 节点，YAML 与 JSON 使用相同的层级。例如：

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
github:
  max_archive_bytes: 536870912
```

每次调用 `up`，引擎将获得的迁移文件与各库已有记录对比，按现有顺序和 out-of-order 策略执行待运行的迁移。发布标识用于选择文件集合。回滚时应选择包含待撤销迁移及其 Down 实现的集合。

第一版选择 S3 前缀，使已有 SQL/脚本目录可以直接上传。S3 中的 ZIP 对象适合已有归档发布流程的团队，可在后续作为单独输入格式设计。

## 身份与权限

| 来源 | CLI 如何取得身份 | 部署方负责的授权 |
| --- | --- | --- |
| GitHub | 从进程环境读取 `GITHUB_TOKEN`，随请求发给 GitHub API。缺省时匿名读取公开仓库。 | 私有仓库使用具有目标仓库 `Contents: read` 权限的细粒度 PAT 或 GitHub App installation token。Actions 同仓库可设置 `permissions.contents: read`，并将 `github.token` 显式传给 CLI 的环境变量。跨私有仓库需签发目标仓库可用的 token。 |
| S3 | 由 AWS SDK for Go v2 的 `config.LoadDefaultConfig(ctx)` 加载 region 和凭据。本地可选择 `AWS_PROFILE`，部署环境可使用工作负载 IAM 角色。 | 为 bucket 授予 `s3:ListBucket` 并用 `s3:prefix` 限制列举范围。为该前缀下的对象授予 `s3:GetObject`。使用客户管理的 KMS 密钥时还需相应的解密授权。 |

URL 解析阶段拒绝内嵌账号、token 和未支持的查询参数。GitHub 凭据限定官方 API 主机，禁止向其他重定向主机转发。错误只输出操作、来源类型和安全的定位信息，例如“无法读取指定仓库或 ref，请检查仓库路径与读取权限”。私有仓库的 404 也可能表示权限不足。数据库 DSN 和 SSH 配置继续按目标库独立提供。

参考 [GitHub 读取权限](https://docs.github.com/en/rest/git/trees#get-a-tree)、[Actions 仓库令牌范围](https://docs.github.com/en/actions/concepts/security/github_token)、[AWS SDK 凭据链](https://docs.aws.amazon.com/sdk-for-go/v2/developer-guide/configure-gosdk.html)、[S3 列举](https://docs.aws.amazon.com/AmazonS3/latest/API/API_ListObjectsV2.html) 和 [S3 读取](https://docs.aws.amazon.com/AmazonS3/latest/API/API_GetObject.html)。

## Go 库接口与文件加载

建议新增可选子包 `source/github` 与 `source/s3`。两个包分别提供 `Open(ctx, client, location) (migrate.FSSource, error)`，location 为各包的结构化参数。GitHub 接受已配置认证的 HTTP client 和仓库、目录、ref；S3 接受具备 ListObjectsV2/GetObject 能力的 client 和 bucket、prefix。调用方可复用已有身份、超时、传输配置，CLI 负责从 URL 和运行环境构造参数。仅使用本地迁移的 Go 调用方可以继续只导入根包。

网络访问在显式的 `Open` 中完成。返回值可直接赋给已有的 `migrate.Config.MigrationSource`。现有 `MigrationSource.LoadMigrations()` 接口没有 context，让网络访问留在准备阶段即可支持取消，同时保留已有调用方实现。共用的内部逻辑只负责校验相对路径、限制读取规模和构造私有的只读文件树。

1. **GitHub** 每次运行先将 ref 解析为 commit SHA，默认按 commit SHA 一次下载整个仓库的 ZIP，然后在归档中定位所选目录。若需逐个获取指定子树中的文件，可将 `github.mode` 设为 `tree`，设置环境变量 `MIGRATE_GITHUB_SOURCE_MODE=tree`，或在 Go 中指定 `Location.Mode = github.ModeTree`。API 可以使用凭据，归档重定向仅接受 GitHub 的 HTTPS codeload 主机，使用独立请求。ZIP 模式以归档条目及其内容为准，只调用 commit 和 zipball 接口。归档属性可能省略文件或替换内容；需要原始 Git 文件时显式选择 `tree`。所选目录存在但为空时返回空快照，归档中找不到所选目录时报错。临时归档默认上限 256 MiB，由 `github.max_archive_bytes`、环境变量 `MIGRATE_GITHUB_SOURCE_MAX_ARCHIVE_BYTES` 或 Go 的 `Location.MaxArchiveBytes` 调整，环境变量优先于 CLI 配置，零值采用默认值。临时归档在准备完成或失败时清理。拒绝选定目录中的符号链接及特殊文件。tree 模式识别并拒绝 Git 子模块；ZIP 模式按归档实际提供的目录和文件处理。诊断信息可记录解析后的 commit SHA，方便复现。
2. **S3** 将前缀规范为以 `/` 结尾，分页调用 ListObjectsV2，并以列举到的 ETag 作为 GetObject 的 `If-Match` 条件。配置必须指定前缀。成功列举后，如果没有匹配对象或只有目录标记，则返回空迁移目录。忽略目录标记，保留文件相对路径。对象消失或条件读取失败时丢弃本次结果。S3 多对象列举与读取没有目录级事务，发布方应完整上传后再切换发布配置，并将已发布前缀保持只读。ETag 用作单个对象的条件标识。
3. **文件边界** 以选定目录为虚拟根，保留辅助文件和子目录，只有根下匹配项目命名规则的文件成为迁移入口。拒绝绝对路径、反斜线、点段、重复路径和文件/目录冲突。下载受 context、文件数、单文件大小和总字节数上限约束，按实际读取量执行限制。条目上限用于约束文件及目录元数据，默认 10000，可通过项目字段 `migration_source_max_entries`、优先的环境变量 `MIGRATE_SOURCE_MAX_ENTRIES` 或 Go 的 `Location.MaxEntries` 调整。零值采用默认值。S3 的后续分页请求上限取默认条目上限与有效条目上限的较大值。总量按字节配置。CLI 优先使用环境变量 `MIGRATE_SOURCE_MAX_TOTAL_BYTES`，其次使用项目字段 `migration_source_max_total_bytes`。Go 调用方使用各来源的 `Location.MaxTotalBytes`。省略或零值选用 64 MiB，负值报错。所有读取成功后才对外返回文件树。
4. **脚本** SQL、JS、TS、MJS 沿用现有解析器。相对 import 在该文件树内解析。CLI 发布流程可预打包 npm 依赖；Go 调用方也可通过已有 `WithModules.DependencyDir` 显式指定已安装的依赖目录。历史 hash 继续以入口文件为依据，辅助文件变更遵守[现有脚本规范](./07-script-migrations.md)。配置中声明的生命周期 hooks 仍由部署方按[原有规则](./12-lifecycle-hooks.md)提供。

## CLI 接入与失败行为

| 命令 | 来源准备时机 |
| --- | --- |
| `status`、`baseline`、`up`、`down` 及已有 dry-run 选项 | 配置和命令参数校验后，打开数据库或 SSH 隧道前准备远程来源。多库路径在进入 `batch.Run` 前准备一次，将同一个只读 `FSSource` 注入各目标的 service。 |
| `create`、`version`、`capabilities`、`new config` | 这些操作无需读取迁移文件，跳过远程来源准备。 |
| `new version` | 写入本地来源；遇到远程 URL，在创建任何文件前提示在本地工作副本生成、评审并发布。 |

在 `cmd/migrate` 集中解析来源，替换 service 构造中固定使用 `DirectorySource` 的位置。普通路径和 Windows 盘符沿用本地逻辑，未知的 `scheme://` 报配置错误。来源准备失败属于整次命令的错误，在 stderr 返回脱敏原因和非零退出码。成功准备后，执行失败继续按现有单库或多库规则报告。数据库历史表只记录原有逻辑文件名、版本和 hash，因此将内容相同的目录切换到远程后可以承接已有历史。

## 实施与验收

1. 接入来源选择与命令级准备，再交付 GitHub 读取。使用模拟 HTTP 服务验证匿名、私有认证、ref 变化、目录截断、缺失文件、取消和脱敏。验证未知协议与本地路径的兼容性。
2. 接入 AWS SDK 和 S3 前缀读取。通过可替换的 S3 client 验证分页、相似前缀隔离、条件读取失败、权限不足、超限和中途取消。SDK 请求级测试验证令牌或签名确实随正确的请求发送。
3. 通过实际 CLI 和临时 SQLite 库验证：本地执行 V1 后切换远程，V1 跳过、V2 执行；篡改历史入口时沿用 hash 校验；包含相对 import 的脚本可执行和回滚；连续运行 `up` 幂等。用已有历史不同的两个库验证只准备一次、各库分别计算待执行版本。模拟下载中断，断言两个库均未启动迁移。测试不依赖真实 GitHub 或 AWS 凭据。
4. 更新 CLI 与 Go 集成文档，分别展示同仓库 Actions、私有跨仓库和 S3 工作负载角色的配置。实现合并前运行仓库规定的五项 Go 门禁。
