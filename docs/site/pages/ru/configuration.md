# Настройка

Создайте и отредактируйте `migration_config.yml` в каталоге проекта:

```sh
migrate new config
```

## Подключение

PostgreSQL со строкой подключения из `DATABASE_DSN`:

```yaml
# Тип базы данных
dialect: postgres
# Задайте DATABASE_DSN перед запуском
data_source_name: "${DATABASE_DSN}"
# Каталог файлов миграций
migration_source: migrations
# Таблица применённых версий
schema_name: migration_schema
```

| Поле | Назначение | По умолчанию |
| --- | --- | --- |
| `dialect` | Тип базы | `postgres` |
| `data_source_name` | Одна база, несовместимо с `data_sources` | Обязательно для одной базы |
| `data_sources` | Именованные подключения | Выключено |
| `migration_source` | Каталог файлов | `migrations` |
| `schema_name` | Таблица истории | `migration_schema` |
| `working_directory` | Основа поиска файлов | Текущий каталог |
| `migrate_out_of_order` | Выполнять старые ожидающие версии | `false` |
| `logger_level` | `debug`, `info`, `warn`, `error` | `info` |

### Примеры подключений

Замените хост, порт, базу или сервис Oracle и задайте `DB_USER`, `DB_PASSWORD`. SQLite использует путь к файлу.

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

В URL кодируйте специальные символы имени и пароля (`@`, `:`, `/`): подстановка переменных этого не делает. Формат `user:password@tcp(...)` MySQL/MariaDB/TiDB не использует URL-кодирование. TLS/SSL задаётся по требованиям сервера.

### Уровни журнала {#logging}

| Значение | Сообщения |
| --- | --- |
| `debug` | Отладка, информация, предупреждения, ошибки |
| `info` | Информация, предупреждения, ошибки |
| `warn` | Предупреждения и ошибки; также `warning` |
| `error` | Только ошибки |

```yaml
logger_level: debug # Показывать отладочные сообщения
```

## Переменные окружения {#environment-variables}

`${DATABASE_DSN}` требует заданную переменную; `${DB_NAME:app}` использует `app`, если переменной нет. YAML можно разделять между окружениями, передавая секреты через переменные или хранилище секретов. Хост и пользователь SSH, адрес прокси тоже поддерживают шаблоны.

## Порядок поиска {#configuration-file-search-order}

В рабочем каталоге используется первый найденный файл:

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

Файлы не объединяются. Ошибка или недоступность найденного файла останавливает команду. `-c` выбирает только указанный файл, даже если его нет.

```sh
migrate -c ./configs/dev.yml status
```

## Генерация настроек

| Сценарий | Команда |
| --- | --- |
| Одна база | `migrate new config` |
| Другое имя | `migrate new config dev.yml` |
| Несколько баз | `migrate new config --multi` |
| Четыре базы | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| Закрытый ключ | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| Пароль SSH | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

Параметры можно сочетать. Перезапись требует `--force`; все параметры — `migrate new config --help`.

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## Несколько баз {#multiple-databases}

Вместо `data_source_name` задайте `data_sources`. Тип, файлы и имя таблицы истории общие. Создаваемые имена начинаются с `shard_0`, переменные — с `SHARD_0_DSN`.

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # Подключение первой базы
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # Подключение второй базы
```

![Файлы миграций → shard_0 / shard_1 → Результаты](../assets/diagrams/multiple-databases-ru.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

Каждая база по своей истории выбирает ожидающие версии и выполняет их по порядку. Успешные не повторяются. `new version` создаёт один общий файл. Одновременно обрабатывается до 8 баз; `--parallel 1` выполняет последовательно.

```sh
migrate up --parallel 4
migrate status --output json
```

Ошибка не останавливает остальные базы. Результаты группируются по имени; любая ошибка даёт ненулевой код завершения. Общей транзакции нет: изменения других баз не откатываются. Ctrl+C прекращает запуск новых баз и отменяет активные операции.

Общий `ssh_tunnel` задаётся сверху. Локальный объект заменяет его целиком; отсутствие или `null` наследует общий. См. [SSH](./ssh-tunnels). Указывайте каждую реальную базу один раз, не запускайте перекрывающиеся команды и не меняйте файлы и зависимости при работе. Перед повтором после ошибки проверяйте данные и историю.

## Настроить хуки жизненного цикла {#lifecycle-hooks}

Хук жизненного цикла выполняет задачу в определённый момент `migrate up` или `migrate down`. Он позволяет подготовить запуск, проверить данные перед фиксацией или сообщить результат.

`migrate new config` создаёт YAML с закомментированными примерами для всех 12 фаз. Для редактируемого JSON выполните `migrate new config --format json --hook-examples`. Оставьте нужные фазы и подготовьте их файлы перед запуском миграций.

### Когда выполняется каждый хук

| Ключ конфигурации | Момент выполнения |
| --- | --- |
| `before_up` | После подготовки плана и до первой миграции, например для резервного копирования. |
| `before_each_up` | Перед каждой миграцией, когда готовы её транзакция или соединение. |
| `after_each_up` | После выполнения миграции, перед записью в историю и фиксацией шага. |
| `after_each_up_error` | После очистки при сбое или отмене миграции, `after_each_up`, записи истории или фиксации. |
| `after_up` | После фиксации всех миграций, например для аудита или уведомления. |
| `after_up_error` | При сбое или отмене шага после успешного `before_up`, включая сбой `before_each_up`. |
| `before_down` | После подготовки плана отката и до его первого шага, например для резервного копирования. |
| `before_each_down` | Перед каждым откатом, когда готовы его транзакция или соединение. |
| `after_each_down` | После выполнения отката, перед удалением записи истории и фиксацией шага. |
| `after_each_down_error` | После очистки при сбое или отмене отката, `after_each_down`, удаления истории или фиксации. |
| `after_down` | После фиксации всех шагов отката, например для аудита или уведомления. |
| `after_down_error` | При сбое или отмене шага отката после успешного `before_down`, включая сбой `before_each_down`. |

Хуки одной фазы выполняются в порядке, заданном в конфигурации.

При пустом плане хуки не выполняются. Сбой `before_up` или `before_down` останавливает запуск до первого шага.

В каждом примере используется проект SQLite с ожидающими миграциями в `migrations/`. Используйте одну конфигурацию за раз. Для сочетания примеров объедините фазы в одном разделе `hooks`.

### Записать успешный запуск с помощью SQL

Сохраните SQL в `hooks/audit-up.sql` относительно файла конфигурации. `after_up` записывает событие аудита после успешного `up`. Завершайте каждый оператор точкой с запятой.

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

### Проверить заполнение данных скриптом

`V2__backfill_email.sql` должен заполнить `users.email` для всех пользователей. Сохраните скрипт в `hooks/verify-email-backfill.js`. Экспортируемая синхронная функция `run(db, event)` читает версию и сообщает об ошибке, если адреса пропущены. Транзакционный шаг откатывается. `script` поддерживает JS, TS и MJS. Объект `event` доступен только для чтения.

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

### Сообщить о сбое с помощью команды

Сохраните скрипт в `hooks/notify.sh`. Массив `command` запускает `sh` в каталоге `hooks`. Процесс наследует окружение и получает `MIGRATE_VERSION` и `MIGRATE_ERROR`. Для отправки предупреждения замените `printf` командой уведомления команды.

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

### Просмотреть план и запустить примеры

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` показывает хуки успешного сценария без их запуска. При использовании `data_sources` каждая база выполняет свои хуки независимо.

Относительные пути к SQL и скриптам, а также `working_dir`, отсчитываются от каталога файла конфигурации. Для каждого хука выберите один способ выполнения. `timeout`, например `5s`, ограничивает время отдельного хука. `error_hook_timeout` ограничивает каждую фазу обработки ошибок, по умолчанию `30s`.

SQL и скрипты до или после транзакционного шага используют его транзакцию. Хуки ошибок выполняются после очистки. Подключаясь к базе, внешняя команда открывает отдельный сеанс. Если `after_up` или `after_down` завершится ошибкой в конце запуска, шаги миграции уже зафиксированы.

В Go зарегистрируйте функции обратного вызова в `migrate.Config.Hooks` и обращайтесь к базе через `migrate.HookEvent.DB`.

## Рабочий каталог

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` определяет поиск настроек и заменяет `working_directory`. Относительный `migration_source` считается от него; один `-c` не меняет основу. Относительные SSH-пути считаются от файла настроек.

## Удалённые источники миграций {#remote-migration-directories}

В `migration_source` можно указать каталог GitHub на заданном коммите или отдельный префикс S3 для релиза. По умолчанию CLI загружает ZIP через API GitHub. Чтобы использовать настройки OpenSSH учётной записи, укажите `github.transport: ssh`. Для S3 используется цепочка поставщиков учётных данных AWS SDK. Файлы загружаются один раз, а каждая база выполняет свой план миграций и хуки.

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
