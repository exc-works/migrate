# 設定

プロジェクトのディレクトリで設定ファイルを生成し、`migration_config.yml` を編集します。

```sh
migrate new config
```

## データベース接続

接続文字列を環境変数で渡す PostgreSQL の設定例です。

```yaml
# データベースの種類
dialect: postgres
# 実行前に DATABASE_DSN を設定
data_source_name: "${DATABASE_DSN}"
# マイグレーションの保存先
migration_source: migrations
# 適用済みバージョンの履歴テーブル
schema_name: migration_schema
```

| 項目 | 用途 | 省略時 |
| --- | --- | --- |
| `dialect` | データベースの種類 | `postgres` |
| `data_source_name` | 単一データベースの接続文字列 | 単一接続では必須 |
| `data_sources` | 名前付き接続。上の項目とは併用不可 | 無効 |
| `migration_source` | ファイルの保存先 | `migrations` |
| `schema_name` | 履歴テーブル名 | `migration_schema` |
| `working_directory` | ファイル検索の基準 | 現在のディレクトリ |
| `migrate_out_of_order` | 適用済みより古い未適用バージョンも実行 | `false` |
| `logger_level` | `debug`、`info`、`warn`、`error` | `info` |

### 接続文字列の例

ホスト、ポート、データベース名、Oracle サービス名を置き換え、`DB_USER` と `DB_PASSWORD` を設定します。SQLite はファイルパスを指定します。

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

URL 形式ではユーザー名やパスワードの `@`、`:`、`/` などを URL エンコードしてください。環境変数の展開ではエンコードされません。MySQL、MariaDB、TiDB の `user:password@tcp(...)` は URL 形式ではありません。TLS/SSL は接続先の要件に合わせます。

### ログレベル {#logging}

| 値 | 表示内容 |
| --- | --- |
| `debug` | デバッグ、情報、警告、エラー |
| `info` | 情報、警告、エラー |
| `warn` | 警告、エラー。`warning` も使用可能 |
| `error` | エラーのみ |

```yaml
logger_level: debug # 調査時にデバッグ情報を表示
```

## 環境変数 {#environment-variables}

`${DATABASE_DSN}` は必須変数を読み込み、未設定ならエラーになります。`${DB_NAME:app}` は未設定時に `app` を使用します。同じ YAML を各環境で共有し、認証情報は環境変数やデプロイ基盤のシークレット管理で渡してください。SSH のホスト、ユーザー名、プロキシアドレスも環境変数を使用できます。

## 設定ファイルの検索順序 {#configuration-file-search-order}

作業ディレクトリから次の順で探し、最初に見つかったファイルを使います。

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

設定は結合しません。見つかったファイルが無効、または読み取り不可ならエラーになります。`-c` を指定すると、そのファイルだけを使用します。

```sh
migrate -c ./configs/dev.yml status
```

## 用途別に設定を生成

| 用途 | コマンド |
| --- | --- |
| 単一接続 | `migrate new config` |
| 別のファイル名 | `migrate new config dev.yml` |
| 複数の接続 | `migrate new config --multi` |
| 4 接続 | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| SSH 秘密鍵 | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| SSH パスワード | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

オプションは組み合わせられます。既存のファイルを上書きするには `--force` が必要です。全項目は `migrate new config --help` で確認できます。

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## 複数のデータベース {#multiple-databases}

`data_source_name` の代わりに `data_sources` を設定します。データベースの種類、ファイル、履歴テーブル名は共通です。生成時の接続名は `shard_0` から始まり、`SHARD_0_DSN` などを参照します。

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # 最初のデータベースの接続文字列
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # 次のデータベースの接続文字列
```

![移行ファイル → shard_0 / shard_1 → 結果を集約](../assets/diagrams/multiple-databases-ja.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

各データベースは独自の履歴に基づき、未適用のバージョンを順番に実行します。`new version` は一度だけ実行し、ファイルを共有します。既定の同時実行数は 8 です。`--parallel 1` は直列実行になります。

```sh
migrate up --parallel 4
migrate status --output json
```

ひとつが失敗しても他は続行し、最後に接続ごとの結果を表示します。失敗があれば終了コードは非ゼロです。データベース間のトランザクションではないため、他のデータベースの変更は取り消されません。Ctrl+C は新しい処理を止め、実行中の操作もキャンセルします。

共通の `ssh_tunnel` を最上位に設定できます。接続ごとに指定した SSH オブジェクトは共通設定全体を置き換えます。未指定や `null` は共通設定を継承します。[SSH](./ssh-tunnels)も参照してください。同じ実データベースを重複登録せず、同時に別の移行コマンドを実行しないでください。実行中はファイルと依存パッケージを変更せず、失敗時はデータと履歴を確認してから再試行します。

## ライフサイクルフックを設定する {#lifecycle-hooks}

ライフサイクルフックは `migrate up` や `migrate down` の指定した時点で処理を実行します。事前準備、コミット前のデータ検査、結果の通知に使えます。

`migrate new config` で生成する YAML には全 12 フェーズのコメント例が含まれます。編集用の JSON 例は `migrate new config --format json --hook-examples` で生成できます。使うフェーズだけを残し、実行前に対応するファイルを用意します。

### 各フックの実行タイミング

| 設定キー | 実行タイミング |
| --- | --- |
| `before_up` | 計画の準備後、最初の移行前。バックアップなどに使えます。 |
| `before_each_up` | トランザクションや接続の準備後、各移行の適用前。 |
| `after_each_up` | 移行本体の成功後、履歴の記録とコミット前。 |
| `after_each_up_error` | 移行本体、`after_each_up`、履歴の記録、コミットの失敗やキャンセル後、後処理が完了した時点。 |
| `after_up` | すべての移行のコミット後。監査や成功通知に使えます。 |
| `after_up_error` | `before_up` の成功後にステップが失敗またはキャンセルされたとき。`before_each_up` の失敗も含みます。 |
| `before_down` | ロールバック計画の準備後、最初のロールバック前。バックアップなどに使えます。 |
| `before_each_down` | トランザクションや接続の準備後、各ロールバックの実行前。 |
| `after_each_down` | ロールバック本体の成功後、履歴の削除とコミット前。 |
| `after_each_down_error` | ロールバック本体、`after_each_down`、履歴の削除、コミットの失敗やキャンセル後、後処理が完了した時点。 |
| `after_down` | すべてのロールバックのコミット後。監査や成功通知に使えます。 |
| `after_down_error` | `before_down` の成功後にステップが失敗またはキャンセルされたとき。`before_each_down` の失敗も含みます。 |

同じフェーズのフックは設定に記載した順序で実行されます。

計画が空の場合はフックを実行しません。`before_up` または `before_down` が失敗すると最初のステップの前に停止します。

各例は `migrations/` に保留中の移行がある SQLite プロジェクトを使います。設定は一つずつ使います。例を組み合わせる場合、フェーズを一つの `hooks` にまとめます。

### SQL で成功した実行を記録する

設定ファイルを基準に SQL を `hooks/audit-up.sql` として保存します。`after_up` は `up` の成功後に監査記録を書き込みます。SQL 文はセミコロンで終えます。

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

### スクリプトで既存データの補完を検査する

`V2__backfill_email.sql` で全ユーザーの `users.email` を補完する例です。スクリプトを `hooks/verify-email-backfill.js` として保存します。同期関数 `run(db, event)` でバージョンを識別し、メールアドレスが未入力の行があれば例外を投げます。トランザクション内のステップはロールバックされます。 `script` は JS、TS、MJS に対応します。`event` は読み取り専用です。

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

### コマンドで移行の失敗を報告する

シェルスクリプトを `hooks/notify.sh` として保存します。`command` の配列で `hooks` ディレクトリから `sh` を起動します。プロセスは親の環境を継承し、`MIGRATE_VERSION` と `MIGRATE_ERROR` を受け取ります。通知を送る場合は `printf` をチームの通知コマンドに置き換えます。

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

### 例をプレビューして実行する

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` は正常に進んだ場合のフックを表示します。フックは実行しません。`data_sources` を使う場合、各データベースが個別にフックを実行します。

SQL とスクリプトの相対パス、およびコマンドの `working_dir` は設定ファイルのディレクトリが基準です。フックごとに実行方法を一つ選びます。`timeout`（例 `5s`）で個別の時間を制限できます。各エラーフェーズ全体は `error_hook_timeout` で制限され、既定値は `30s` です。

トランザクション内で実行されるステップの前後に置く SQL とスクリプトのフックは、そのトランザクションを共有します。エラーフックはクリーンアップ後に実行されます。外部コマンドが DB に接続する場合は別のセッションを使います。実行全体の `after_up` や `after_down` が失敗した時点では、ステップはコミット済みです。

Go からは `migrate.Config.Hooks` にコールバックを登録し、`migrate.HookEvent.DB` でデータベースを操作できます。

## 作業ディレクトリ

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` から設定ファイルを検索し、設定内の `working_directory` も上書きします。相対的な `migration_source` は作業ディレクトリ基準です。`-c configs/dev.yml` だけでは基準は変わりません。SSH ファイルの相対パスは設定ファイルのディレクトリ基準です。

## リモートのマイグレーション取得元 {#remote-migration-directories}

`migration_source` には、特定のコミットの GitHub ディレクトリ、またはリリースごとの S3 プレフィックスを指定できます。GitHub では既定で API 経由の ZIP を使用します。`github.transport: ssh` を選ぶと実行ユーザーの OpenSSH 設定を利用します。S3 では AWS SDK の認証情報チェーンを使用します。複数のデータベースはダウンロード結果を共有し、それぞれの適用履歴に従ってマイグレーションとフックを実行します。

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
