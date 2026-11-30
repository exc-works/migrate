package migrate_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/exc-works/migrate"
)

func TestPublicHooksFacade(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "facade.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	src := migrate.StringSource{Migrations: []migrate.SourceFile{{
		Filename: "V1__users.sql",
		Source: "-- +migrate Up\n" +
			"CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT);\n" +
			"-- +migrate Down\n" +
			"DROP TABLE users;\n",
	}}}

	var phases []string
	svc, err := migrate.NewService(ctx, migrate.Config{
		Dialect:         migrate.NewSQLiteDialect(),
		DB:              db,
		MigrationSource: src,
		Hooks: migrate.Hooks{
			BeforeUp: []migrate.Hook{{
				Name: "before-up",
				Run: func(ctx context.Context, ev migrate.HookEvent) error {
					phases = append(phases, string(ev.Phase))
					return nil
				},
			}},
			AfterEachUp: []migrate.Hook{{
				Name: "seed-in-tx",
				Run: func(ctx context.Context, ev migrate.HookEvent) error {
					phases = append(phases, string(ev.Phase))
					_, err := ev.DB.ExecContext(ctx, "INSERT INTO users (id, name) VALUES (1, 'alice')")
					return err
				},
			}},
			AfterUp: []migrate.Hook{{
				Name: "after-up",
				Run: func(ctx context.Context, ev migrate.HookEvent) error {
					phases = append(phases, string(ev.Phase))
					rows, err := ev.DB.QueryContext(ctx, "SELECT count(*) FROM users")
					if err != nil {
						return err
					}
					defer rows.Close()
					var count int
					if rows.Next() {
						if err := rows.Scan(&count); err != nil {
							return err
						}
					}
					if count != 1 {
						return errors.New("expected 1 seeded user")
					}
					return nil
				},
			}},
		},
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := svc.Up(); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := strings.Join(phases, ","); got != "beforeUp,afterEachUp,afterUp" {
		t.Fatalf("unexpected phases: %s", got)
	}
}
