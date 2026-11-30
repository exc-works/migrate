// Package migrate is the public, library-facing API.
//
// It re-exports the subset of types and constructors that external services
// need to embed migration execution into their own processes. The underlying
// implementation lives under internal/ and is not part of the public API.
package migrate

import (
	"context"

	internalmigrate "github.com/exc-works/migrate/internal/migrate"
	"github.com/exc-works/migrate/internal/script"
)

// Service executes migrations and inspects schema history against a database.
type Service = internalmigrate.Service

// ScriptOptions configures script timeout and materialized query limits.
type ScriptOptions = script.Options

// Config holds the inputs required to construct a Service.
type Config = internalmigrate.Config

// Status is the lifecycle state of a single migration file.
type Status = internalmigrate.Status

// Migration contains source metadata and, for SQL migrations, parsed statements.
type Migration = internalmigrate.Migration

// SchemaRecord is a row in the migration history table.
type SchemaRecord = internalmigrate.SchemaRecord

// MigrationStatus pairs a parsed Migration with its recorded SchemaRecord (if any).
type MigrationStatus = internalmigrate.MigrationStatus

// Direction identifies whether migrations are being applied (DirectionUp) or rolled back (DirectionDown).
type Direction = internalmigrate.Direction

// Canonical migration execution directions.
const (
	DirectionUp   = internalmigrate.DirectionUp
	DirectionDown = internalmigrate.DirectionDown
)

// HookPhase identifies a lifecycle hook execution point.
type HookPhase = internalmigrate.HookPhase

// DBExecutor is the database execution interface passed to lifecycle hooks.
// Callers must close rows returned by QueryContext before the hook exits.
type DBExecutor = internalmigrate.DBExecutor

// HookEvent carries lifecycle metadata and execution context for a hook invocation.
type HookEvent = internalmigrate.HookEvent

// HookFunc executes a single lifecycle hook callback.
type HookFunc = internalmigrate.HookFunc

// Hook defines a single lifecycle hook callback with optional metadata and static preparation.
type Hook = internalmigrate.Hook

// Hooks holds ordered lifecycle hooks for all run-level and per-step phases.
type Hooks = internalmigrate.Hooks

// DefaultErrorHookTimeout is the default timeout used when executing error hooks.
const DefaultErrorHookTimeout = internalmigrate.DefaultErrorHookTimeout

// Lifecycle hook phase identifiers.
const (
	HookBeforeUp           = internalmigrate.HookBeforeUp
	HookAfterUp            = internalmigrate.HookAfterUp
	HookAfterUpError       = internalmigrate.HookAfterUpError
	HookBeforeEachUp       = internalmigrate.HookBeforeEachUp
	HookAfterEachUp        = internalmigrate.HookAfterEachUp
	HookAfterEachUpError   = internalmigrate.HookAfterEachUpError
	HookBeforeDown         = internalmigrate.HookBeforeDown
	HookAfterDown          = internalmigrate.HookAfterDown
	HookAfterDownError     = internalmigrate.HookAfterDownError
	HookBeforeEachDown     = internalmigrate.HookBeforeEachDown
	HookAfterEachDown      = internalmigrate.HookAfterEachDown
	HookAfterEachDownError = internalmigrate.HookAfterEachDownError
)

// Status values reported by Service.Status and persisted in the history table.
const (
	StatusApplied          = internalmigrate.StatusApplied
	StatusPending          = internalmigrate.StatusPending
	StatusBaseline         = internalmigrate.StatusBaseline
	StatusOutOfOrder       = internalmigrate.StatusOutOfOrder
	StatusHashMismatch     = internalmigrate.StatusHashMismatch
	StatusFilenameMismatch = internalmigrate.StatusFilenameMismatch
)

// NewService validates the Config and returns a ready-to-use Service.
func NewService(ctx context.Context, cfg Config) (*Service, error) {
	return internalmigrate.NewService(ctx, cfg)
}

// SplitFilename extracts the version portion from a versioned migration filename.
func SplitFilename(filename string) (string, error) {
	return internalmigrate.SplitFilename(filename)
}

// CompareVersion reports whether version vi is ordered before vj (numeric when possible, lexicographic otherwise).
func CompareVersion(vi, vj string) bool {
	return internalmigrate.CompareVersion(vi, vj)
}
