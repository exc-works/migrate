# Configuração

Gere e edite `migration_config.yml` no diretório do projeto:

```sh
migrate new config
```

## Conectar ao banco

PostgreSQL com a conexão na variável `DATABASE_DSN`:

```yaml
# Tipo de banco
dialect: postgres
# Defina DATABASE_DSN antes da execução
data_source_name: "${DATABASE_DSN}"
# Diretório dos arquivos de migração
migration_source: migrations
# Tabela das versões aplicadas
schema_name: migration_schema
```

| Campo | Uso | Padrão |
| --- | --- | --- |
| `dialect` | Tipo de banco | `postgres` |
| `data_source_name` | Conexão única; não combina com `data_sources` | Obrigatório no modo único |
| `data_sources` | Conexões nomeadas | Desativado |
| `migration_source` | Diretório dos arquivos | `migrations` |
| `schema_name` | Tabela do histórico | `migration_schema` |
| `working_directory` | Base para buscar arquivos | Diretório atual |
| `migrate_out_of_order` | Aplicar versões pendentes mais antigas | `false` |
| `logger_level` | `debug`, `info`, `warn`, `error` | `info` |

### Exemplos de conexão

Troque host, porta, banco ou serviço Oracle e defina `DB_USER` e `DB_PASSWORD`. SQLite usa um caminho de arquivo.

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

Em URLs, codifique caracteres especiais do usuário/senha (`@`, `:`, `/`). A expansão de variáveis não faz isso. O formato `user:password@tcp(...)` de MySQL/MariaDB/TiDB não usa codificação URL. Ajuste TLS/SSL conforme o servidor.

### Níveis de log {#logging}

| Valor | Mensagens |
| --- | --- |
| `debug` | Depuração, informação, avisos, erros |
| `info` | Informação, avisos, erros |
| `warn` | Avisos e erros; aceita `warning` |
| `error` | Apenas erros |

```yaml
logger_level: debug # Exibir mensagens de depuração
```

## Variáveis de ambiente {#environment-variables}

`${DATABASE_DSN}` exige uma variável definida; `${DB_NAME:app}` usa `app` se ela faltar. Compartilhe o YAML entre ambientes e forneça credenciais por variáveis ou cofre de segredos. Host e usuário SSH e endereço do proxy também aceitam modelos.

## Ordem de busca {#configuration-file-search-order}

O primeiro arquivo existente no diretório de trabalho é usado:

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

Não há combinação de arquivos. Um arquivo selecionado inválido ou ilegível causa erro. `-c` usa somente o arquivo indicado, mesmo se estiver ausente.

```sh
migrate -c ./configs/dev.yml status
```

## Gerar por cenário

| Cenário | Comando |
| --- | --- |
| Um banco | `migrate new config` |
| Nome personalizado | `migrate new config dev.yml` |
| Vários bancos | `migrate new config --multi` |
| Quatro bancos | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| Chave privada | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| Senha SSH | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

Combine as opções. Para sobrescrever use `--force`; veja todas em `migrate new config --help`.

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## Vários bancos {#multiple-databases}

Use `data_sources` no lugar de `data_source_name`. Tipo, diretório e nome da tabela de histórico são comuns. Os nomes gerados começam em `shard_0`, com `SHARD_0_DSN` etc.

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # Conexão do primeiro banco
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # Conexão do segundo banco
```

![Arquivos → shard_0 / shard_1 → Resultados](../assets/diagrams/multiple-databases-pt-BR.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

Cada banco seleciona as versões pendentes pelo próprio histórico e as aplica em ordem. Sucessos anteriores não se repetem. `new version` cria um único arquivo compartilhado. O limite simultâneo padrão é 8; `--parallel 1` executa em sequência.

```sh
migrate up --parallel 4
migrate status --output json
```

Falhas não interrompem outros bancos. O resultado é resumido por conexão e qualquer falha gera saída não zero. Não é uma transação entre bancos: sucessos de outros bancos não são desfeitos. Ctrl+C impede novos trabalhos e cancela os ativos.

`ssh_tunnel` global é compartilhado; um objeto local o substitui inteiro, enquanto ausência ou `null` herda o global. Consulte [SSH](./ssh-tunnels). Cadastre cada banco real uma única vez, serialize comandos sobre ele e não altere arquivos ou dependências durante a execução. Inspecione dados e histórico antes de repetir após uma falha.

## Configurar hooks do ciclo de vida {#lifecycle-hooks}

Um hook do ciclo de vida executa uma tarefa num ponto de `migrate up` ou `migrate down`. Use-o para preparar a execução, validar dados antes da confirmação ou informar o resultado.

`migrate new config` gera YAML com exemplos comentados para as 12 fases. Para gerar um exemplo JSON editável, use `migrate new config --format json --hook-examples`. Mantenha as fases desejadas e prepare seus arquivos antes de migrar.

### Quando cada hook é executado

| Chave de configuração | Momento da execução |
| --- | --- |
| `before_up` | Depois do planejamento e antes da primeira migração, por exemplo para backup. |
| `before_each_up` | Antes de aplicar cada migração, com a transação ou conexão pronta. |
| `after_each_up` | Após aplicar o conteúdo e antes de gravar o histórico e confirmar a etapa. |
| `after_each_up_error` | Após a limpeza se a migração, `after_each_up`, a gravação do histórico ou a confirmação falhar ou for cancelada. |
| `after_up` | Quando todas as migrações foram confirmadas, por exemplo para auditar o resultado. |
| `after_up_error` | Quando uma etapa falha ou é cancelada após `before_up` ter sucesso, incluindo falhas em `before_each_up`. |
| `before_down` | Depois do planejamento e antes da primeira reversão, por exemplo para backup. |
| `before_each_down` | Antes de reverter cada migração, com a transação ou conexão pronta. |
| `after_each_down` | Após executar a reversão e antes de remover o histórico e confirmar a etapa. |
| `after_each_down_error` | Após a limpeza se a reversão, `after_each_down`, a remoção do histórico ou a confirmação falhar ou for cancelada. |
| `after_down` | Quando todas as reversões foram confirmadas, por exemplo para auditar o resultado. |
| `after_down_error` | Quando uma etapa de reversão falha ou é cancelada após `before_down` ter sucesso, incluindo falhas em `before_each_down`. |

Os hooks da mesma fase são executados na ordem da configuração.

Um plano vazio não executa hooks. Uma falha em `before_up` ou `before_down` interrompe a execução antes da primeira etapa.

Cada exemplo usa um projeto SQLite com migrações pendentes em `migrations/`. Use uma configuração por vez. Para combinar os exemplos, reúna as fases em uma única seção `hooks`.

### Registrar uma execução bem-sucedida com SQL

Salve o SQL em `hooks/audit-up.sql`, em relação ao arquivo de configuração. `after_up` grava o registro de auditoria ao fim de um `up` bem-sucedido. Termine cada instrução SQL com ponto e vírgula.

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

### Validar o preenchimento de dados com um script

`V2__backfill_email.sql` deve preencher `users.email` de todos os usuários. Salve o script em `hooks/verify-email-backfill.js`. A função síncrona exportada `run(db, event)` lê a versão e lança um erro se faltarem endereços. Se a etapa usa uma transação, ela é revertida. `script` aceita JS, TS e MJS. `event` é somente leitura.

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

### Informar uma falha com um comando

Salve o script em `hooks/notify.sh`. A lista `command` inicia `sh` no diretório `hooks`. O processo herda o ambiente e recebe `MIGRATE_VERSION` e `MIGRATE_ERROR`. Para enviar um alerta, substitua `printf` pelo comando de notificação da equipe.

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

### Visualizar e executar os exemplos

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` mostra os hooks previstos para uma execução bem-sucedida sem executá-los. Com `data_sources`, cada banco executa seus hooks de modo independente.

Caminhos relativos de SQL, scripts e `working_dir` partem do diretório do arquivo de configuração. Selecione um executor por hook. Use `timeout`, como `5s`, para limitar um hook. `error_hook_timeout` limita cada fase de erro e seu valor padrão é `30s`.

Hooks SQL e de script antes ou depois de uma etapa transacional compartilham a transação da etapa. Hooks de erro rodam após a limpeza. Um comando externo que se conecta ao banco abre uma sessão independente. Se `after_up` ou `after_down` falhar ao fim da execução, as etapas já foram confirmadas.

Em Go, registre callbacks em `migrate.Config.Hooks` e acesse o banco com `migrate.HookEvent.DB`.

## Diretório de trabalho

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` determina a busca e substitui `working_directory`. `migration_source` relativo parte dele; apenas `-c` não muda essa base. Caminhos SSH relativos partem do diretório do arquivo de configuração.

## Origens remotas de migrações {#remote-migration-directories}

Use `migration_source` para selecionar um diretório do GitHub em um commit específico ou um prefixo do S3 dedicado a uma versão. Por padrão, a CLI baixa um ZIP pela API do GitHub. Use `github.transport: ssh` para aproveitar a configuração do OpenSSH da conta que executa a CLI. O S3 usa a cadeia de credenciais do AWS SDK. Os bancos compartilham o download e cada um executa seu próprio plano e seus hooks.

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
