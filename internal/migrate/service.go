package migrate

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/exc-works/migrate/internal/dialect"
	"github.com/exc-works/migrate/internal/logger"
	"github.com/exc-works/migrate/internal/parser"
	"github.com/exc-works/migrate/internal/script"
	"github.com/exc-works/migrate/internal/source"
)

type Config struct {
	Dialect dialect.Dialect
	DB      *sql.DB
	Logger  logger.Logger

	SchemaName        string
	DataSourceName    string
	MigrateOutOfOrder bool
	MigrationSource   source.MigrationSource
	DryRun            bool
	DryRunOutput      io.Writer
	ScriptOptions     script.Options
	Hooks             Hooks
	ErrorHookTimeout  time.Duration
}

type Service struct {
	ctx context.Context
	cfg Config
}

type execContextRunner = DBExecutor

func (s *Service) Config() Config {
	cfg := s.cfg
	cfg.Hooks = cfg.Hooks.clone()
	return cfg
}

// Context includes cancellation supplied by an owned database transport.
func (s *Service) Context() context.Context { return s.ctx }

func NewService(ctx context.Context, cfg Config) (*Service, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.Dialect == nil {
		return nil, errors.New("dialect is required")
	}
	if cfg.DB == nil {
		return nil, errors.New("db is required")
	}
	if cfg.SchemaName == "" {
		cfg.SchemaName = "migration_schema"
	}
	if err := dialect.ValidateIdentifier(cfg.SchemaName); err != nil {
		return nil, err
	}
	if cfg.MigrationSource == nil {
		return nil, errors.New("migration source is required")
	}
	if cfg.Logger == nil {
		cfg.Logger = logger.NoopLogger{}
	}
	if cfg.DryRunOutput == nil {
		cfg.DryRunOutput = io.Discard
	}
	if cfg.ErrorHookTimeout < 0 {
		return nil, errors.New("error hook timeout must not be negative")
	}
	if cfg.ErrorHookTimeout == 0 {
		cfg.ErrorHookTimeout = DefaultErrorHookTimeout
	}
	if err := validateHooks(cfg.Hooks); err != nil {
		return nil, err
	}
	cfg.Hooks = cfg.Hooks.clone()
	options, err := cfg.ScriptOptions.Normalize()
	if err != nil {
		return nil, err
	}
	cfg.ScriptOptions = options
	return &Service{
		ctx: ctx,
		cfg: cfg,
	}, nil
}

func (s *Service) Create() error {
	stmt, err := s.cfg.Dialect.CreateSchemaSQL(s.cfg.SchemaName)
	if err != nil {
		return err
	}
	_, err = s.cfg.DB.ExecContext(s.ctx, stmt)
	return err
}

func (s *Service) Status() ([]MigrationStatus, error) {
	migrations, err := s.loadMigrations(false, false)
	if err != nil {
		return nil, err
	}
	schemas, _, err := s.loadSchemas()
	if err != nil {
		return nil, err
	}
	statuses, _ := buildStatuses(migrations, schemas)
	return statuses, nil
}

func (s *Service) Baseline() error {
	migrations, err := s.loadMigrations(false, false)
	if err != nil {
		return err
	}
	if err := s.checkCapabilities(migrations); err != nil {
		return err
	}

	schemas, maxID, err := s.loadSchemas()
	if err != nil {
		return err
	}
	statuses, _ := buildStatuses(migrations, schemas)
	if len(statuses) == 0 {
		return errors.New("no migration files")
	}
	for _, st := range statuses {
		if st.Status != StatusPending {
			return fmt.Errorf("baseline only supports pending migration files")
		}
	}

	insertSQL, err := s.cfg.Dialect.InsertSchemaSQL(s.cfg.SchemaName)
	if err != nil {
		return err
	}

	nextID := maxID
	err = s.withTx(func(runner execContextRunner) error {
		for _, st := range statuses {
			nextID++
			record := SchemaRecord{
				ID:        nextID,
				Version:   st.Migration.Version,
				Filename:  st.Migration.Filename,
				Hash:      st.Migration.Hash,
				Status:    StatusBaseline,
				CreatedAt: time.Now().UTC(),
			}
			if _, err := runner.ExecContext(s.ctx, insertSQL, record.ID, record.Version, record.Filename, record.Hash, string(record.Status), record.CreatedAt); err != nil {
				return fmt.Errorf("baseline %s: %w", record.Filename, err)
			}
		}
		return nil
	})
	return err
}

func (s *Service) Up() error {
	loaded, err := s.loadMigrationSet(true, false)
	migrations := loaded.migrations
	if err != nil {
		return err
	}
	if err := s.checkCapabilities(migrations); err != nil {
		return err
	}

	schemas, maxID, err := s.loadSchemas()
	if err != nil {
		return err
	}
	statuses, _ := buildStatuses(migrations, schemas)
	if err := validateStatuses(statuses); err != nil {
		return err
	}

	insertSQL, err := s.cfg.Dialect.InsertSchemaSQL(s.cfg.SchemaName)
	if err != nil {
		return err
	}

	var selected []Migration
	for _, st := range statuses {
		if st.Status == StatusApplied || st.Status == StatusBaseline {
			continue
		}
		if st.Status == StatusOutOfOrder && !s.cfg.MigrateOutOfOrder {
			s.cfg.Logger.Warnf("skip out-of-order migration file=%s version=%s", st.Migration.Filename, st.Migration.Version)
			continue
		}
		selected = append(selected, st.Migration)
	}
	plan, err := s.preparePlanWithModules(selected, parser.DirectionUpName, loaded.modules)
	if err != nil {
		return err
	}
	if len(plan) == 0 {
		return nil
	}
	if err := s.prepareHooks(DirectionUp); err != nil {
		return err
	}
	if s.cfg.DryRun {
		return s.writeDryRunPlan(DirectionUp, plan)
	}
	planned := migrationsFromPlan(plan)
	if err := s.runNormalHooks(s.ctx, HookBeforeUp, DirectionUp, nil, planned, nil, nil); err != nil {
		return err
	}
	nextID := maxID
	applied := make([]Migration, 0, len(plan))
	for _, item := range plan {
		if err := s.ctx.Err(); err != nil {
			current := item.migration
			runErr := s.runErrorHooks(HookAfterUpError, DirectionUp, planned, applied, &current, err)
			return errors.Join(err, runErr)
		}
		beforeEachDone, err := s.applyUpStep(item.migration, item.step, insertSQL, &nextID, planned, applied)
		if err != nil {
			current := item.migration
			var eachErr error
			if beforeEachDone {
				eachErr = s.runErrorHooks(HookAfterEachUpError, DirectionUp, planned, applied, &current, err)
			}
			runErr := s.runErrorHooks(HookAfterUpError, DirectionUp, planned, applied, &current, err)
			return errors.Join(err, eachErr, runErr)
		}
		applied = append(applied, item.migration)
	}
	return s.runNormalHooks(s.ctx, HookAfterUp, DirectionUp, nil, planned, applied, nil)
}

func (s *Service) Down(toVersion string, all bool) error {
	if !all && strings.TrimSpace(toVersion) == "" {
		return errors.New("to-version must be set when --all is false")
	}
	loaded, err := s.loadMigrationSet(false, true)
	migrations := loaded.migrations
	if err != nil {
		return err
	}
	if err := s.checkCapabilities(migrations); err != nil {
		return err
	}

	schemas, _, err := s.loadSchemas()
	if err != nil {
		return err
	}
	statuses, migrationByVersion := buildStatuses(migrations, schemas)
	if err := validateStatuses(statuses); err != nil {
		return err
	}
	if !all {
		if _, ok := migrationByVersion[toVersion]; !ok {
			return fmt.Errorf("no migration file with version %s found", toVersion)
		}
	}

	deleteSQL, err := s.cfg.Dialect.DeleteSchemaSQL(s.cfg.SchemaName)
	if err != nil {
		return err
	}
	var selected []Migration
	for i := len(statuses) - 1; i >= 0; i-- {
		st := statuses[i]
		if st.Status != StatusApplied {
			continue
		}
		if !all && !CompareVersion(toVersion, st.Migration.Version) {
			continue
		}
		selected = append(selected, st.Migration)
	}
	plan, err := s.preparePlanWithModules(selected, parser.DirectionDownName, loaded.modules)
	if err != nil {
		return err
	}
	if len(plan) == 0 {
		return nil
	}
	if err := s.prepareHooks(DirectionDown); err != nil {
		return err
	}
	if s.cfg.DryRun {
		return s.writeDryRunPlan(DirectionDown, plan)
	}
	planned := migrationsFromPlan(plan)
	if err := s.runNormalHooks(s.ctx, HookBeforeDown, DirectionDown, nil, planned, nil, nil); err != nil {
		return err
	}
	applied := make([]Migration, 0, len(plan))
	for _, item := range plan {
		if err := s.ctx.Err(); err != nil {
			current := item.migration
			runErr := s.runErrorHooks(HookAfterDownError, DirectionDown, planned, applied, &current, err)
			return errors.Join(err, runErr)
		}
		beforeEachDone, err := s.applyDownStep(item.migration, item.step, deleteSQL, planned, applied)
		if err != nil {
			current := item.migration
			var eachErr error
			if beforeEachDone {
				eachErr = s.runErrorHooks(HookAfterEachDownError, DirectionDown, planned, applied, &current, err)
			}
			runErr := s.runErrorHooks(HookAfterDownError, DirectionDown, planned, applied, &current, err)
			return errors.Join(err, eachErr, runErr)
		}
		applied = append(applied, item.migration)
	}
	return s.runNormalHooks(s.ctx, HookAfterDown, DirectionDown, nil, planned, applied, nil)
}

func (s *Service) applyUp(m Migration, step migrationStep, insertSQL string, nextID *uint64) error {
	_, err := s.applyUpStep(m, step, insertSQL, nextID, nil, nil)
	return err
}

func (s *Service) applyUpStep(
	m Migration,
	step migrationStep,
	insertSQL string,
	nextID *uint64,
	planned []Migration,
	applied []Migration,
) (bool, error) {
	beforeEachDone := false
	err := s.withStepTransaction(step, func(runner execContextRunner) error {
		current := m
		if err := s.runNormalHooks(s.ctx, HookBeforeEachUp, DirectionUp, runner, planned, applied, &current); err != nil {
			return err
		}
		if err := s.ctx.Err(); err != nil {
			return err
		}
		beforeEachDone = true
		if err := s.executeStep(runner, step); err != nil {
			return err
		}
		if err := s.runNormalHooks(s.ctx, HookAfterEachUp, DirectionUp, runner, planned, applied, &current); err != nil {
			return err
		}
		*nextID = *nextID + 1
		record := SchemaRecord{
			ID:        *nextID,
			Version:   m.Version,
			Filename:  m.Filename,
			Hash:      m.Hash,
			Status:    StatusApplied,
			CreatedAt: time.Now().UTC(),
		}
		if _, err := runner.ExecContext(s.ctx, insertSQL, record.ID, record.Version, record.Filename, record.Hash, string(record.Status), record.CreatedAt); err != nil {
			return fmt.Errorf("insert migration history %s: %w", m.Filename, err)
		}
		return nil
	})
	return beforeEachDone, err
}

func (s *Service) applyDown(m Migration, step migrationStep, deleteSQL string) error {
	_, err := s.applyDownStep(m, step, deleteSQL, nil, nil)
	return err
}

func (s *Service) applyDownStep(
	m Migration,
	step migrationStep,
	deleteSQL string,
	planned []Migration,
	applied []Migration,
) (bool, error) {
	beforeEachDone := false
	err := s.withStepTransaction(step, func(runner execContextRunner) error {
		current := m
		if err := s.runNormalHooks(s.ctx, HookBeforeEachDown, DirectionDown, runner, planned, applied, &current); err != nil {
			return err
		}
		if err := s.ctx.Err(); err != nil {
			return err
		}
		beforeEachDone = true
		if err := s.executeStep(runner, step); err != nil {
			return err
		}
		if err := s.runNormalHooks(s.ctx, HookAfterEachDown, DirectionDown, runner, planned, applied, &current); err != nil {
			return err
		}
		if _, err := runner.ExecContext(s.ctx, deleteSQL, m.Filename); err != nil {
			return fmt.Errorf("delete migration history %s: %w", m.Filename, err)
		}
		return nil
	})
	return beforeEachDone, err
}

func (s *Service) withTx(fn func(runner execContextRunner) error) (err error) {
	// Never expose panic payloads: callbacks can contain customer data.
	defer func() {
		if recover() != nil {
			err = errors.Join(errors.New("migration execution panicked"), err)
		}
	}()
	if s.cfg.Dialect != nil && s.cfg.Dialect.Name() == dialect.NameClickHouse {
		return fn(s.cfg.DB)
	}
	conn, tx, err := s.beginTx()
	if err != nil {
		return err
	}
	// Closing the dedicated connection waits for the driver operation if
	// database/sql started rolling back the transaction on cancellation.
	defer conn.Close()
	committed := false
	defer func() {
		if committed {
			return
		}
		rbErr := tx.Rollback()
		if errors.Is(rbErr, sql.ErrTxDone) {
			if s.ctx.Err() != nil {
				// Match database/sql's reuse rule for background rollback.
				// Close waits for rollback and validates the connection on return.
				_ = conn.Raw(func(raw any) error {
					_, canReset := raw.(driver.SessionResetter)
					_, canValidate := raw.(driver.Validator)
					if !canReset || !canValidate {
						return driver.ErrBadConn
					}
					return nil
				})
			}
		} else if rbErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback failed: %w", rbErr))
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit failed: %w", err)
	}
	committed = true
	return nil
}

func (s *Service) beginTx() (*sql.Conn, *sql.Tx, error) {
	// Preserve DB.BeginTx's retries for bad connections during BEGIN.
	var beginErr error
	for range 3 {
		conn, err := s.cfg.DB.Conn(s.ctx)
		if err != nil {
			return nil, nil, err
		}
		tx, err := conn.BeginTx(s.ctx, nil)
		if err == nil {
			return conn, tx, nil
		}
		_ = conn.Close()
		if !errors.Is(err, driver.ErrBadConn) {
			return nil, nil, err
		}
		beginErr = err
	}
	return nil, nil, beginErr
}

func (s *Service) loadMigrations(parseUp, parseDown bool) ([]Migration, error) {
	loaded, err := s.loadMigrationSet(parseUp, parseDown)
	return loaded.migrations, err
}

type migrationSet struct {
	migrations []Migration
	modules    map[string]*source.ModuleContext
}

func (s *Service) loadMigrationSet(parseUp, parseDown bool) (migrationSet, error) {
	items, err := source.LoadEntries(s.cfg.MigrationSource)
	if err != nil {
		return migrationSet{}, err
	}
	migrations := make([]Migration, 0, len(items))
	modules := make(map[string]*source.ModuleContext)
	for _, entry := range items {
		item := entry.Migration
		version, err := SplitFilename(item.Filename)
		if err != nil {
			return migrationSet{}, err
		}
		m := Migration{
			Filename: item.Filename,
			Source:   item.Source,
			Version:  version,
			Hash:     fmt.Sprintf("%x", md5.Sum([]byte(item.Source))),
		}
		if filepath.Ext(item.Filename) != source.ExtensionSQL {
			m.Hash = fmt.Sprintf("%x", sha256.Sum256([]byte(item.Source)))
		}
		if parseUp && filepath.Ext(item.Filename) == source.ExtensionSQL {
			stmts, err := parser.SplitSQLStatements(strings.NewReader(item.Source), parser.DirectionUp)
			if err != nil {
				return migrationSet{}, fmt.Errorf("parse up migration %s: %w", item.Filename, err)
			}
			m.UpStatements = stmts
		}
		if parseDown && filepath.Ext(item.Filename) == source.ExtensionSQL {
			stmts, err := parser.SplitSQLStatements(strings.NewReader(item.Source), parser.DirectionDown)
			if err != nil {
				return migrationSet{}, fmt.Errorf("parse down migration %s: %w", item.Filename, err)
			}
			m.DownStatements = stmts
		}
		migrations = append(migrations, m)
		modules[version] = entry.Modules
	}
	sort.Slice(migrations, func(i, j int) bool {
		return CompareVersion(migrations[i].Version, migrations[j].Version)
	})

	for i := 1; i < len(migrations); i++ {
		if migrations[i-1].Version == migrations[i].Version {
			return migrationSet{}, fmt.Errorf("duplicate version: %s", migrations[i].Version)
		}
	}
	return migrationSet{
		migrations: migrations,
		modules:    modules,
	}, nil
}

func (s *Service) loadSchemas() ([]SchemaRecord, uint64, error) {
	selectSQL, err := s.cfg.Dialect.SelectSchemaSQL(s.cfg.SchemaName)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.cfg.DB.QueryContext(s.ctx, selectSQL)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	records := make([]SchemaRecord, 0)
	var maxID uint64
	for rows.Next() {
		var rec SchemaRecord
		if err := rows.Scan(&rec.ID, &rec.Version, &rec.Filename, &rec.Hash, &rec.Status, &rec.CreatedAt); err != nil {
			return nil, 0, err
		}
		records = append(records, rec)
		if rec.ID > maxID {
			maxID = rec.ID
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return records, maxID, nil
}

func buildStatuses(migrations []Migration, schemas []SchemaRecord) ([]MigrationStatus, map[string]Migration) {
	versionToSchema := make(map[string]SchemaRecord, len(schemas))
	for _, s := range schemas {
		versionToSchema[s.Version] = s
	}
	latestSchemaVersion := ""
	if len(schemas) > 0 {
		sortedSchemas := append([]SchemaRecord(nil), schemas...)
		sort.Slice(sortedSchemas, func(i, j int) bool {
			return CompareVersion(sortedSchemas[i].Version, sortedSchemas[j].Version)
		})
		latestSchemaVersion = sortedSchemas[len(sortedSchemas)-1].Version
	}

	statuses := make([]MigrationStatus, 0, len(migrations))
	migrationByVersion := make(map[string]Migration, len(migrations))
	for _, migration := range migrations {
		migrationByVersion[migration.Version] = migration
		schema, ok := versionToSchema[migration.Version]
		if !ok {
			st := StatusPending
			if latestSchemaVersion != "" && CompareVersion(migration.Version, latestSchemaVersion) {
				st = StatusOutOfOrder
			}
			statuses = append(statuses, MigrationStatus{
				Migration: migration,
				Status:    st,
			})
			continue
		}
		if schema.Filename != migration.Filename {
			sc := schema
			statuses = append(statuses, MigrationStatus{
				Migration: migration,
				Schema:    &sc,
				Status:    StatusFilenameMismatch,
			})
			continue
		}
		if schema.Hash != migration.Hash {
			sc := schema
			statuses = append(statuses, MigrationStatus{
				Migration: migration,
				Schema:    &sc,
				Status:    StatusHashMismatch,
			})
			continue
		}
		sc := schema
		statuses = append(statuses, MigrationStatus{
			Migration: migration,
			Schema:    &sc,
			Status:    schema.Status,
		})
	}

	return statuses, migrationByVersion
}

func validateStatuses(statuses []MigrationStatus) error {
	for _, st := range statuses {
		switch st.Status {
		case StatusHashMismatch:
			return fmt.Errorf("filename: %s, version: %s, hash mismatch", st.Migration.Filename, st.Migration.Version)
		case StatusFilenameMismatch:
			return fmt.Errorf("filename: %s, version: %s, filename mismatch", st.Migration.Filename, st.Migration.Version)
		}
	}
	return nil
}
