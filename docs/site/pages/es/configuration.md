# Configuración

Desde el directorio del proyecto, genera y edita `migration_config.yml`:

```sh
migrate new config
```

## Conectar a la base

PostgreSQL con la conexión en `DATABASE_DSN`:

```yaml
# Tipo de base de datos
dialect: postgres
# Define DATABASE_DSN antes de ejecutar
data_source_name: "${DATABASE_DSN}"
# Directorio de los archivos de migración
migration_source: migrations
# Tabla de versiones aplicadas
schema_name: migration_schema
```

| Campo | Uso | Valor predeterminado |
| --- | --- | --- |
| `dialect` | Tipo de base | `postgres` |
| `data_source_name` | Conexión única; incompatible con `data_sources` | Obligatorio en modo único |
| `data_sources` | Conexiones con nombre | Desactivado |
| `migration_source` | Archivos de migración | `migrations` |
| `schema_name` | Tabla del historial | `migration_schema` |
| `working_directory` | Base para buscar archivos | Directorio actual |
| `migrate_out_of_order` | Aplicar versiones pendientes más antiguas | `false` |
| `logger_level` | `debug`, `info`, `warn`, `error` | `info` |

### Ejemplos de conexión

Cambia el host, puerto, base o servicio Oracle y define `DB_USER` y `DB_PASSWORD`. SQLite utiliza una ruta de archivo.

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

En las URL, codifica caracteres especiales del usuario y contraseña (`@`, `:`, `/`); la sustitución de variables no los codifica. El formato `user:password@tcp(...)` de MySQL/MariaDB/TiDB no usa codificación URL. Configura TLS/SSL según tu servidor.

### Niveles de registro {#logging}

| Valor | Mensajes |
| --- | --- |
| `debug` | Depuración, información, advertencias y errores |
| `info` | Información, advertencias y errores |
| `warn` | Advertencias y errores; también acepta `warning` |
| `error` | Solo errores |

```yaml
logger_level: debug # Mostrar mensajes de depuración
```

## Variables de entorno {#environment-variables}

`${DATABASE_DSN}` exige una variable definida; `${DB_NAME:app}` usa `app` si falta. Comparte el YAML entre entornos y proporciona credenciales mediante variables o el almacén de secretos. El host y usuario SSH y la dirección del proxy también admiten plantillas.

## Orden de búsqueda {#configuration-file-search-order}

En el directorio de trabajo se usa el primer archivo existente:

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

No se combinan. Si el seleccionado es inválido o no puede leerse, se devuelve un error. Con `-c` se usa únicamente el archivo indicado, aunque no exista.

```sh
migrate -c ./configs/dev.yml status
```

## Generar según el escenario

| Escenario | Comando |
| --- | --- |
| Una base | `migrate new config` |
| Nombre personalizado | `migrate new config dev.yml` |
| Varias bases | `migrate new config --multi` |
| Cuatro bases | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| Clave privada | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| Contraseña SSH | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

Combina las opciones. Para sobrescribir un archivo usa `--force`. Consulta `migrate new config --help`.

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## Varias bases {#multiple-databases}

Sustituye `data_source_name` por `data_sources`. Comparten tipo, directorio y nombre de tabla del historial. Los nombres generados empiezan en `shard_0`, con variables `SHARD_0_DSN`, etc.

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # Conexión de la primera base
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # Conexión de la segunda base
```

![Archivos → shard_0 / shard_1 → Resultados](../assets/diagrams/multiple-databases-es.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

Cada base selecciona sus versiones pendientes según su propio historial y las ejecuta en orden. No repite las aplicadas. `new version` crea un solo archivo compartido. El máximo simultáneo predeterminado es 8; `--parallel 1` ejecuta secuencialmente.

```sh
migrate up --parallel 4
migrate status --output json
```

Un fallo no detiene otras bases. Se resumen los resultados por nombre; cualquier fallo devuelve un código no nulo. No hay transacción entre bases ni se revierten cambios ajenos al fallo. Ctrl+C deja de iniciar bases y cancela operaciones activas.

El `ssh_tunnel` global se comparte. Un objeto local lo sustituye completamente; ausente o `null`, lo hereda. Consulta [SSH](./ssh-tunnels). Configura cada base real una sola vez y serializa las ejecuciones que la afectan. No cambies archivos ni dependencias durante la ejecución; inspecciona datos e historial antes de reintentar.

## Configurar hooks del ciclo de vida {#lifecycle-hooks}

Un hook del ciclo de vida ejecuta una tarea en un punto de `migrate up` o `migrate down`. Sirve para preparar la ejecución, validar los datos antes de confirmar o comunicar el resultado.

`migrate new config` incluye ejemplos YAML comentados para las 12 fases. Genera un ejemplo JSON editable con `migrate new config --format json --hook-examples`. Conserva las fases que necesites y prepara sus archivos antes de migrar.

### Cuándo se ejecuta cada hook

| Clave | Momento de ejecución |
| --- | --- |
| `before_up` | Cuando el plan está listo y antes de la primera migración. Úsalo para una copia de seguridad. |
| `before_each_up` | Antes de aplicar cada migración, con su transacción o conexión ya preparada. |
| `after_each_up` | Después de aplicar el contenido y antes de escribir el historial y confirmar el paso. |
| `after_each_up_error` | Tras la limpieza si el contenido, `after_each_up`, la escritura del historial o la confirmación fallan o se cancelan. |
| `after_up` | Cuando todas las migraciones están confirmadas. Sirve para auditar o avisar del éxito. |
| `after_up_error` | Si un paso falla o se cancela tras un `before_up` exitoso, incluso si falla `before_each_up`. |
| `before_down` | Cuando el plan está listo y antes de la primera reversión. Úsalo para una copia de seguridad. |
| `before_each_down` | Antes de revertir cada migración, con su transacción o conexión ya preparada. |
| `after_each_down` | Después de ejecutar la reversión y antes de borrar el registro histórico y confirmar el paso. |
| `after_each_down_error` | Tras la limpieza si la reversión, `after_each_down`, el borrado del historial o la confirmación fallan o se cancelan. |
| `after_down` | Cuando todas las reversiones están confirmadas. Sirve para auditar o avisar del éxito. |
| `after_down_error` | Si un paso de reversión falla o se cancela tras un `before_down` exitoso, incluso si falla `before_each_down`. |

Los hooks de una fase se ejecutan en el orden de la configuración.

Un plan vacío no ejecuta hooks. Un fallo en `before_up` o `before_down` detiene la ejecución antes del primer paso.

Cada ejemplo usa un proyecto SQLite con migraciones pendientes en `migrations/`. Utiliza una configuración a la vez. Para combinar ejemplos, reúne las fases en una sola sección `hooks`.

### Registrar una ejecución exitosa con SQL

Guarda el SQL en `hooks/audit-up.sql`, relativo al archivo de configuración. `after_up` escribe el registro de auditoría cuando termina `up`. Termina cada sentencia SQL con punto y coma.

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

### Comprobar el relleno de datos con un script

Supón que `V2__backfill_email.sql` debe rellenar `users.email` para todos los usuarios. Guarda el script en `hooks/verify-email-backfill.js`. La función síncrona exportada `run(db, event)` consulta la versión y genera un error si aún faltan direcciones. Si el paso es transaccional, se revierte. `script` admite JS, TS y MJS. `event` es de solo lectura.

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

### Informar de un fallo con un comando

Guarda el script en `hooks/notify.sh`. La lista `command` inicia `sh` en el directorio `hooks`. El proceso hereda el entorno y recibe `MIGRATE_VERSION` y `MIGRATE_ERROR`. Sustituye `printf` por el comando de alertas de tu equipo.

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

### Previsualizar y ejecutar los ejemplos

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` muestra los hooks previstos para una ejecución exitosa sin ejecutarlos. Con `data_sources`, cada base de datos ejecuta sus hooks de forma independiente.

Las rutas relativas de SQL, scripts y `working_dir` se resuelven desde el directorio del archivo de configuración. Cada hook admite un solo ejecutor. Usa `timeout`, por ejemplo `5s`, para limitar un hook. `error_hook_timeout` limita cada fase de error y su valor predeterminado es `30s`.

Los hooks SQL y de script antes o después de un paso transaccional comparten su transacción. Los hooks de error se ejecutan tras la limpieza. Un comando externo que conecta con la base de datos abre otra sesión. Si `after_up` o `after_down` falla al final de la ejecución, los pasos ya se han confirmado.

En Go puedes registrar funciones con `migrate.Config.Hooks` y acceder a la base de datos mediante `migrate.HookEvent.DB`.

## Directorio de trabajo

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` determina la búsqueda de configuración y reemplaza `working_directory`. `migration_source` relativo parte de ese directorio; usar solo `-c` no lo cambia. Las rutas SSH relativas parten del directorio del archivo de configuración.

## Orígenes remotos de migraciones {#remote-migration-directories}

Con `migration_source` puedes seleccionar una carpeta de GitHub en un commit concreto o un prefijo de S3 dedicado a una versión. GitHub descarga un ZIP mediante la API por defecto. Usa `github.transport: ssh` para aprovechar la configuración de OpenSSH de la cuenta que ejecuta la CLI. S3 utiliza la cadena de credenciales del SDK de AWS. Las bases de datos comparten la descarga y ejecutan sus propios planes y hooks.

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
