/** Editor declarations only. The CLI provides the implementation. */
type MigrationSQLParameter =
  | string
  | number
  | boolean
  | null
  | readonly number[]
  | Uint8Array;

type MigrationSQLValue = string | number | boolean | null | number[];

/** Driver errors are sanitized exceptions that scripts may catch and handle.
 * Actual execution cancellation, overall timeout, parameter/result validation and
 * resource limits remain fatal. Commit/history failures still fail the migration.
 */
interface MigrationDB {
  readonly dialect: "postgres" | "mysql" | "mariadb" | "sqlite" | "tidb" | "redshift" | "oracle" | "clickhouse" | "mssql";

  /** Integer/decimal results are strings. Results are materialized and bounded. */
  query(
    sql: string,
    params?: readonly MigrationSQLParameter[],
  ): Record<string, MigrationSQLValue>[];

  /** Use native placeholders. Counts are driver-reported decimal strings. Native SQL is forwarded unchanged; use config.transaction=false for manual transactions. */
  exec(
    sql: string,
    params?: readonly MigrationSQLParameter[],
  ): { rowsAffected: string };
}

/** Optional module export: export const config: MigrationConfig = { transaction: false }.
 * Applies to up/down. Defaults to true; false has no automatic rollback or data/history atomicity.
 */
interface MigrationConfig {
  readonly transaction?: boolean;
}

/** Synchronous return values are ignored. Promise results are unsupported. */
type MigrationEntrypoint = (db: MigrationDB) => unknown;

/** Read-only sanitized lifecycle metadata passed to hook scripts: export function run(db, event). */
interface MigrationHookEvent {
  readonly phase:
    | "beforeUp"
    | "beforeEachUp"
    | "afterEachUp"
    | "afterEachUpError"
    | "afterUp"
    | "afterUpError"
    | "beforeDown"
    | "beforeEachDown"
    | "afterEachDown"
    | "afterEachDownError"
    | "afterDown"
    | "afterDownError";
  readonly direction: "up" | "down";
  readonly dialect: MigrationDB["dialect"];
  readonly schemaName: string;
  readonly dataSource: string;
  readonly version: string;
  readonly filename: string;
  readonly canceled: boolean;
  readonly error: string;
}

/** Synchronous hook entrypoint: export function run(db, event). */
type MigrationHookEntrypoint = (db: MigrationDB, event: MigrationHookEvent) => unknown;
