# 通过 SSH 读取 GitHub 迁移仓库

状态：设计提案，依赖 [GitHub 与 S3 迁移来源](./13-remote-migration-sources.md)。目标是让能通过 OpenSSH 读取 GitHub 仓库的运行账号直接复用现有身份、主机信任和网络配置。一次运行解析一个 commit，所有目标数据库共用该提交的同一份快照。

## 项目配置

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
github:
  transport: ssh
```

`migration_source` 继续描述 owner、仓库、目录和 ref。YAML 和 JSON 采用相同层级。数据库连接的 `ssh_tunnel` 可以同时使用，两者各自配置身份和主机信任。

默认传输为 `api`，沿用 #66 的 ZIP 和 tree 模式。选择 `ssh` 后，Git 用与 `git ls-remote git@github.com:acme/payments.git` 相同的登录用户和主机进行远端读取。设置 `MIGRATE_GITHUB_TRANSPORT=ssh` 可在单次部署启用。OpenSSH 自行读取运行账号的 `~/.ssh/config` 和系统配置，按匹配的 `Host` 应用 `IdentityFile`、`IdentityAgent`、`IdentitiesOnly`、`Port`、`ProxyJump` 和 `UserKnownHostsFile` 等设置。[OpenSSH 配置与优先级](https://man.openbsd.org/ssh_config)

如果日常 Git 命令使用 `git@github-work:acme/payments.git`，在上述 `github` 节点加一行 `ssh: {host: github-work}` 即可。`github.ssh.host` 默认值为 `github.com`。两次远端操作（查询 ref 和 fetch）都向 SSH 原样传入该别名，让对应的 `Host github-work` 段生效。身份文件、代理和已知主机文件各自在 OpenSSH 配置中维护。CI 或容器需要为**实际运行 migrate 的账号**提供这份配置及其引用的文件，使用 agent 时还要让账号能访问 agent socket。

CLI 先选择传输，再应用该传输的选项。`github.mode`、`github.max_archive_bytes` 及其环境变量仅在 API 模式生效；部署可以只覆盖 transport 切换到 SSH。SSH 模式不读取 `GITHUB_TOKEN`，认证失败也不回退到 API。私钥正文和口令不进入项目配置；有口令的密钥可在部署前加载到 agent。单仓库自动部署优先使用绑定到目标仓库、仅有读取权限的 deploy key。[GitHub deploy keys](https://docs.github.com/en/authentication/connecting-to-github-with-ssh/managing-deploy-keys)

## 获取固定提交

选择运行环境中的 Git 和 OpenSSH 客户端，以保留 agent 和挂载密钥的部署方式。仅选择 SSH 来源时检查两个可执行程序；缺少依赖时在连接数据库前报告。以固定 GitHub 登录用户 `git`、已校验的主机别名与 owner/repo 构造远端地址。别名只接受以字母或数字开头、仅含 ASCII 字母、数字、点、下划线及连字符的单个名字。通过相同运行环境和参数下的 `ssh -G` 检查有效 `HostName` 属于 GitHub.com（`github.com` 或 `ssh.github.com`），实际连接仍使用原别名。仓库配置仅能选择别名，不能提供 SSH 命令、配置文件或任意 remote URL。

1. 在私有临时目录初始化空的 bare repository。通过 SSH 执行一次深度为 1 的定向 fetch，获取指定版本的提交和文件对象。整个过程不创建工作副本。分支和 tag 通过精确的远端 ref 匹配，支持带斜杠的名字和 annotated tag；短名同时匹配分支与 tag 时提示使用完整 ref。完整提交 SHA 按对象 ID 请求，服务器拒绝获取时报告 ref 不可用。校验 ref 后构造 Git 参数，拒绝选项、refspec 和 revision 表达式。[Git fetch](https://git-scm.com/docs/git-fetch)
2. 对于符号 ref，先以 SSH 查询其指向，记录期望对象 ID，再 fetch 同一完整 ref 并核对返回的对象 ID；若两次请求间 ref 移动，整次准备失败。tag 在本地剥离到 commit，拒绝指向 tree 或 blob 的 tag。此后只按本地 commit、tree 和 blob ID 读取。
3. 从 commit 根树逐段定位所选目录，用 NUL 分隔的 Git tree 记录和批量 blob 读取构造现有 `snapshot.Builder`。只接受目录、普通文件和可执行普通文件；保持辅助脚本的相对路径，拒绝所选路径上的符号链接、子模块和文件冲突。直接读取 Git 对象，避免 checkout 过滤器、换行转换、LFS 下载和钩子改变迁移内容。
4. snapshot 读取成功后移除临时对象库，再将 `migrate.FSSource` 交给现有执行流程。沿用所选目录的条目数、单文件大小、总字节数和来源准备超时。浅克隆限制历史深度，但仍可能下载仓库其他目录的 blob；所选目录的上限不能作为临时磁盘的容量保证。大型仓库可选已有的 API tree 模式或为临时目录配置部署侧配额。

## 身份隔离与错误处理

Git 与 OpenSSH 使用独立的配置来源。Git 子进程在私有临时目录运行，隔离系统和用户 Git 配置中的 URL 改写、外部 helper、模板 hooks、SSH 命令覆盖和协议回退，只允许 SSH 远端协议。OpenSSH 使用默认配置搜索路径，不传 `-F`、不替换用户主目录，也不自行解析或复制 SSH 配置。由运行账号维护的 `Include`、跳板设置等是受信任的部署输入。仅固定 GitHub 的登录用户及自动化所需参数：`BatchMode=yes`、`StrictHostKeyChecking=yes`、`ForwardAgent=no`。因此运行前应已信任目标主机；需要口令的密钥应预先解锁。即使禁用向远端转发 agent，客户端仍可使用本机 agent 签名。[OpenSSH 客户端配置](https://man.openbsd.org/ssh_config)

子进程保留定位账号配置及运行 OpenSSH 所需的环境，包括平台执行路径和本机 agent socket；不向其传递数据库凭据或 GitHub API token。调用方取消、CLI 超时、认证失败或读取超限时，终止 Git 及其 SSH 子进程，等待退出并清理临时目录。错误区分缺少依赖、主机密钥校验、仓库读取权限、ref、目录和快照超限；对于服务端无法区分的私有仓库不存在或无权访问，合并为同一诊断。日志可记录解析后的 commit SHA，避免记录子进程原始 stderr、凭据和本地密钥路径。

## Go 接口与交付验收

建议在 `source/github` 增加 `OpenSSH(ctx, loc, opts) (migrate.FSSource, error)`，使用现有 `Location` 中的仓库、目录、ref 和快照上限，`SSHOptions.Host` 可指定 OpenSSH 别名，其零值选用 `github.com`。现有 `Open(ctx, httpClient, loc)` 继续服务 API。CLI 在 `prepareSource` 中按 transport 分派；调用方可以在一次多库运行中共用返回值。

后续实现 PR 应使用临时 bare 仓库、仅限测试的本地 SSH 服务和运行时生成的密钥完成以下验收。测试无需真实 GitHub 凭据。

- 验证默认 API ZIP、显式 API tree、配置选择 SSH 和环境变量切换 SSH。在 SSH 用例中禁止 HTTP 请求；使用隔离的测试账号配置验证仅设置 transport 即可工作，再覆盖主机别名。分别通过 OpenSSH 配置选择含空格路径的密钥、agent、自定义端口和已知主机文件，验证查询 ref 和 fetch 使用同一配置。
- 验证分支、轻量 tag、annotated tag、完整 SHA、ref 歧义及移动。对同一提交，SSH 与 API 的 tree 模式返回相同的迁移文件名、内容和历史 hash，包含相对导入的辅助文件。对声明导出忽略或替换的仓库，分别验证 ZIP 返回归档实际导出的文件，SSH 返回提交中的原始文件。
- 对未知或变更的主机密钥、未授权凭据、缺少二进制、非法 ref、目录中的链接、超限和取消验证脱敏错误与临时目录清理。验证非法别名和解析到非 GitHub 目标的别名被拒绝，仓库配置和 Git 环境覆盖无法注入命令或切换协议。
- CLI 以两个 SQLite 目标验证只获取一次、各库分别计算待执行版本；来源准备失败时两个库都不执行迁移。实现合并前运行仓库的五项 Go 门禁。
