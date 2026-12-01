# Konfiguration

Erzeugen und bearbeiten Sie `migration_config.yml` im Projektverzeichnis.

```sh
migrate new config
```

## Datenbank verbinden

PostgreSQL mit einer Verbindungszeichenfolge aus `DATABASE_DSN`:

```yaml
# Datenbanktyp
dialect: postgres
# DATABASE_DSN vor der Ausführung setzen
data_source_name: "${DATABASE_DSN}"
# Verzeichnis der Migrationsdateien
migration_source: migrations
# Tabelle der ausgeführten Versionen
schema_name: migration_schema
```

| Feld | Bedeutung | Standard |
| --- | --- | --- |
| `dialect` | Datenbanktyp | `postgres` |
| `data_source_name` | Einzelverbindung, nicht zusammen mit `data_sources` | Im Einzelmodus erforderlich |
| `data_sources` | Benannte Verbindungen | Deaktiviert |
| `migration_source` | Migrationsverzeichnis | `migrations` |
| `schema_name` | Verlaufstabelle | `migration_schema` |
| `working_directory` | Ausgangspunkt der Dateisuche | Aktuelles Verzeichnis |
| `migrate_out_of_order` | Ältere offene Versionen ausführen | `false` |
| `logger_level` | `debug`, `info`, `warn`, `error` | `info` |

### Verbindungsbeispiele

Ersetzen Sie Host, Port, Datenbank beziehungsweise Oracle-Dienst und setzen Sie `DB_USER` und `DB_PASSWORD`. SQLite verwendet einen Dateipfad.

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

Sonderzeichen in Benutzernamen und Passwörtern von URLs (`@`, `:`, `/`) müssen URL-kodiert sein; die Variablenersetzung kodiert nicht automatisch. MySQL/MariaDB/TiDB verwenden mit `user:password@tcp(...)` kein URL-Format. TLS/SSL richten Sie nach den Serveranforderungen ein.

### Protokollstufen {#logging}

| Wert | Ausgaben |
| --- | --- |
| `debug` | Debug, Information, Warnung, Fehler |
| `info` | Information, Warnung, Fehler |
| `warn` | Warnung und Fehler; auch `warning` |
| `error` | Nur Fehler |

```yaml
logger_level: debug # Debug-Meldungen zur Fehlersuche anzeigen
```

## Umgebungsvariablen {#environment-variables}

`${DATABASE_DSN}` erfordert eine gesetzte Variable. `${DB_NAME:app}` verwendet andernfalls `app`. Dieselbe YAML-Datei kann verschiedene Umgebungen bedienen; Zugangsdaten kommen aus Variablen oder der Geheimnisverwaltung. SSH-Host, Benutzer und Proxyadresse unterstützen ebenfalls Vorlagen.

## Suchreihenfolge {#configuration-file-search-order}

Im Arbeitsverzeichnis wird die erste vorhandene Datei verwendet:

1. `migration_config.yml`
2. `migration_config.yaml`
3. `migration_config.json`

Dateien werden nicht kombiniert. Eine ungültige oder unlesbare gefundene Datei führt zum Fehler. Mit `-c` wird ausschließlich die angegebene Datei verwendet.

```sh
migrate -c ./configs/dev.yml status
```

## Konfiguration erzeugen

| Fall | Befehl |
| --- | --- |
| Eine Datenbank | `migrate new config` |
| Eigener Dateiname | `migrate new config dev.yml` |
| Mehrere Datenbanken | `migrate new config --multi` |
| Vier Datenbanken | `migrate new config --multi --shards 4` |
| SSH Agent | `migrate new config --ssh-tunnel` |
| Privater Schlüssel | `migrate new config --ssh-tunnel --ssh-auth private_key` |
| SSH-Passwort | `migrate new config --ssh-tunnel --ssh-auth password` |
| SOCKS5 | `migrate new config --ssh-tunnel --proxy socks5` |
| HTTP CONNECT | `migrate new config --ssh-tunnel --proxy http` |

Optionen sind kombinierbar. Überschreiben erfordert `--force`; alle Optionen stehen unter `migrate new config --help`.

```sh
migrate new config shards.yml --multi --shards 4 --ssh-tunnel --proxy socks5
```

## Mehrere Datenbanken {#multiple-databases}

Verwenden Sie `data_sources` anstelle von `data_source_name`. Typ, Dateien und Name der Verlaufstabelle sind gemeinsam. Erzeugte Namen beginnen mit `shard_0` und verwenden `SHARD_0_DSN` usw.

```yaml
dialect: postgres
migration_source: migrations
schema_name: migration_schema
data_sources:
  shard_0:
    data_source_name: "${SHARD_0_DSN}" # Verbindung der ersten Datenbank
  shard_1:
    data_source_name: "${SHARD_1_DSN}" # Verbindung der zweiten Datenbank
```

![Migrationsdateien → shard_0 / shard_1 → Ergebnisse](../assets/diagrams/multiple-databases-de.svg)

```sh
migrate create
migrate up --dry-run
migrate up
migrate status
```

Jede Datenbank ermittelt offene Versionen anhand ihres eigenen Verlaufs und führt sie geordnet aus. Bereits erfolgreiche Versionen werden übersprungen. `new version` erzeugt eine gemeinsame Datei. Standardmäßig laufen höchstens 8 Datenbanken gleichzeitig; `--parallel 1` arbeitet nacheinander.

```sh
migrate up --parallel 4
migrate status --output json
```

Fehler stoppen andere Datenbanken nicht. Die Ergebnisse werden je Verbindung zusammengefasst; ein Fehler ergibt einen Exitcode ungleich null. Es gibt keine datenbankübergreifende Transaktion oder Rücknahme anderer Erfolge. Ctrl+C stoppt neue Aufträge und bricht aktive Operationen ab.

Ein globales `ssh_tunnel` dient allen Verbindungen. Ein lokales Objekt ersetzt es vollständig; fehlt es oder ist es `null`, wird das globale geerbt. Siehe [SSH](./ssh-tunnels). Jede tatsächliche Datenbank nur einmal eintragen und überlappende Aufrufe serialisieren. Dateien und Abhängigkeiten während des Laufs unverändert lassen; vor Wiederholungen Daten und Verlauf prüfen.

## Lebenszyklus-Hooks konfigurieren {#lifecycle-hooks}

Ein Lebenszyklus-Hook führt bei `migrate up` oder `migrate down` eine Aufgabe zum gewählten Zeitpunkt aus. So kannst du vorab sichern, Daten vor der Übernahme prüfen oder das Ergebnis melden.

`migrate new config` erstellt YAML mit auskommentierten Beispielen für alle 12 Phasen. `migrate new config --format json --hook-examples` erstellt ein bearbeitbares JSON-Beispiel. Behalte die benötigten Phasen und lege ihre Dateien vor dem Lauf an.

### Wann die Hooks laufen

| Konfigurationsschlüssel | Zeitpunkt |
| --- | --- |
| `before_up` | Nach der Planung und vor der ersten Migration, etwa für ein Backup. |
| `before_each_up` | Vor jeder Migration, sobald Transaktion oder Verbindung bereitsteht. |
| `after_each_up` | Nach erfolgreicher Migration und vor dem Eintrag in die Historie und dem Commit. |
| `after_each_up_error` | Nach dem Aufräumen bei Fehler oder Abbruch der Migration, ihres Hooks `after_each_up`, des Historieneintrags oder des Commits. |
| `after_up` | Nachdem alle Migrationen festgeschrieben sind, etwa für ein Audit oder eine Erfolgsmeldung. |
| `after_up_error` | Bei Fehler oder Abbruch eines Schritts nach erfolgreichem `before_up`, einschließlich Fehlern in `before_each_up`. |
| `before_down` | Nach der Rücksetzplanung und vor dem ersten Rücksetzschritt, etwa für ein Backup. |
| `before_each_down` | Vor dem Rücksetzen jeder Migration, sobald Transaktion oder Verbindung bereitsteht. |
| `after_each_down` | Nach erfolgreichem Rücksetzen und vor dem Entfernen des Historieneintrags und dem Commit. |
| `after_each_down_error` | Nach dem Aufräumen bei Fehler oder Abbruch des Rücksetzens, seines Hooks `after_each_down`, der Historienlöschung oder des Commits. |
| `after_down` | Nachdem alle Rücksetzschritte festgeschrieben sind, etwa für ein Audit oder eine Erfolgsmeldung. |
| `after_down_error` | Bei Fehler oder Abbruch eines Rücksetzschritts nach erfolgreichem `before_down`, einschließlich Fehlern in `before_each_down`. |

Hooks derselben Phase laufen in der Reihenfolge der Konfiguration.

Bei einem leeren Plan laufen keine Hooks. Ein Fehler in `before_up` oder `before_down` beendet den Lauf vor dem ersten Schritt.

Jedes Beispiel verwendet ein SQLite-Projekt mit ausstehenden Migrationen in `migrations/`. Verwende jeweils eine Konfiguration. Zum Kombinieren kommen die Phasen in einen gemeinsamen Abschnitt `hooks`.

### Einen erfolgreichen Lauf mit SQL protokollieren

Speichere das SQL als `hooks/audit-up.sql` relativ zur Konfigurationsdatei. `after_up` schreibt den Audit-Eintrag nach erfolgreichem `up`. Beende jede eigenständige SQL-Anweisung mit einem Semikolon.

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

### Nachgetragene Daten mit einem Skript prüfen

`V2__backfill_email.sql` soll `users.email` für alle Nutzer füllen. Speichere das Skript als `hooks/verify-email-backfill.js`. Die synchrone exportierte Funktion `run(db, event)` prüft die Version und meldet fehlende Adressen als Fehler. Ein transaktionaler Schritt wird dann zurückgesetzt. `script` unterstützt JS, TS und MJS. `event` ist schreibgeschützt.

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

### Einen Fehler mit einem Befehl melden

Speichere das Shell-Skript als `hooks/notify.sh`. Die Liste `command` startet `sh` im Verzeichnis `hooks`. Der Prozess erbt die Umgebung und erhält `MIGRATE_VERSION` und `MIGRATE_ERROR`. Ersetze `printf` zum Versenden durch den Benachrichtigungsbefehl deines Teams.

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

### Beispiele als Vorschau anzeigen und ausführen

```sh
migrate create
migrate up --dry-run
migrate up
```

`--dry-run` zeigt die Hooks für den Erfolgsfall an, ohne sie auszuführen. Mit `data_sources` führt jede Datenbank ihre Hooks unabhängig aus.

Relative SQL- und Skriptpfade sowie `working_dir` beziehen sich auf das Verzeichnis der Konfigurationsdatei. Jeder Hook hat genau eine Ausführungsart. `timeout`, beispielsweise `5s`, begrenzt einen Hook. `error_hook_timeout` begrenzt die gesamte Fehlerphase und beträgt standardmäßig `30s`.

SQL- und Skript-Hooks vor oder nach einem transaktionalen Schritt teilen dessen Transaktion. Fehler-Hooks laufen nach dem Aufräumen. Verbindet sich ein externer Befehl mit der Datenbank, öffnet er eine eigene Sitzung. Schlägt `after_up` oder `after_down` am Ende des Laufs fehl, sind die Migrationsschritte bereits festgeschrieben.

Go-Anwendungen registrieren Callbacks über `migrate.Config.Hooks` und greifen mit `migrate.HookEvent.DB` auf die Datenbank zu.

## Arbeitsverzeichnis

```sh
migrate -w ./deploy up
migrate -w ./deploy -c configs/dev.yml status
```

`-w` bestimmt die Konfigurationssuche und überschreibt `working_directory`. Ein relatives `migration_source` bezieht sich darauf; `-c` allein ändert diesen Bezug nicht. Relative SSH-Dateipfade beziehen sich auf das Verzeichnis der Konfigurationsdatei.

## Remote-Quellen für Migrationen {#remote-migration-directories}

Mit `migration_source` wählen Sie ein GitHub-Verzeichnis an einem bestimmten Commit oder ein versionsgebundenes S3-Präfix. GitHub lädt standardmäßig ein ZIP über die API. Mit `github.transport: ssh` verwendet die CLI die OpenSSH-Konfiguration des ausführenden Kontos. S3 nutzt die Anmeldeinformationen des AWS SDK. Mehrere Zieldatenbanken teilen sich den Download und führen ihre Migrationen und Hooks jeweils separat aus.

```yaml
migration_source: "github://acme/payments/db/migrations#v1.8.0"
# migration_source: "s3://acme-releases/payments/v1.8.0/migrations/"
```
