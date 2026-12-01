package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	_ "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/exc-works/migrate/internal/config"
	"github.com/exc-works/migrate/internal/migrate"
	"github.com/exc-works/migrate/internal/parser"
	"github.com/exc-works/migrate/internal/source"
	"github.com/exc-works/migrate/internal/tunnel"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/microsoft/go-mssqldb"
	_ "github.com/sijms/go-ora/v3"
	"github.com/spf13/cobra"
	_ "modernc.org/sqlite"
)

const (
	commandCreate   = "create"
	commandBaseline = "baseline"
	commandStatus   = "status"
)

var (
	buildVersion = "dev"
	openDB       = sql.Open
	pingDB       = func(ctx context.Context, db *sql.DB) error {
		return db.PingContext(ctx)
	}
	newMigrateService  = migrate.NewService
	pingTimeout        = 5 * time.Second
	safeDescPattern    = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
	safeVersionPattern = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := newRootCommand(os.Stdout, os.Stderr)
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(root.ErrOrStderr(), err.Error())
		os.Exit(1)
	}
}

func newRootCommand(stdout, stderr io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "migrate",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	cfgPath := root.PersistentFlags().StringP("config", "c", "", "config file (default search: migration_config.yml, migration_config.yaml, migration_config.json)")
	workingDir := root.PersistentFlags().StringP("working-dir", "w", "", "working directory")
	noninteractive := root.PersistentFlags().Bool("non-interactive", false, "fail instead of requesting terminal secrets")

	var svc *migrate.Service
	var cleanup func() error
	var multiConfig *config.FileConfig
	var prepared source.MigrationSource
	preRun := func(cmd *cobra.Command, args []string) error {
		multiConfig = nil
		parallel, err := cmd.Flags().GetInt("parallel")
		if err != nil || parallel <= 0 {
			return errors.New("parallel must be a positive integer")
		}
		c, err := config.Read(*cfgPath, *workingDir)
		if err != nil {
			return err
		}
		prepared = source.StringSource{}
		if cmd.Name() != commandCreate {
			prepared, err = prepareSource(cmd.Context(), c)
			if err != nil {
				return err
			}
		}
		if c.DataSources != nil {
			multiConfig = c
			return nil
		}
		var prompt tunnel.Prompt
		var hostKeyPrompt tunnel.HostKeyPrompt
		if !*noninteractive {
			prompt = func(ctx context.Context, label string) ([]byte, error) {
				return terminalSecret(ctx, cmd.ErrOrStderr(), label)
			}
			hostKeyPrompt = func(ctx context.Context, info tunnel.HostKeyInfo) (bool, error) {
				return terminalHostKey(ctx, cmd.ErrOrStderr(), info)
			}
		}
		s, closeService, err := newTargetCommandService(cmd.Context(), c, "", prepared, prompt, hostKeyPrompt, cmd.ErrOrStderr(), cmd.OutOrStdout())
		cleanup = closeService
		if err != nil {
			return err
		}
		svc = s
		cmd.SetContext(s.Context())
		return nil
	}

	root.AddCommand(newCapabilitiesCommand())
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print CLI version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), effectiveBuildVersion())
			return err
		},
	})

	root.AddCommand(&cobra.Command{
		Use:     commandCreate,
		Short:   "Create migration schema table",
		PreRunE: preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			return svc.Create()
		},
	})

	root.AddCommand(&cobra.Command{
		Use:     commandBaseline,
		Short:   "Mark all pending migration files as baseline",
		PreRunE: preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			return svc.Baseline()
		},
	})

	statusCmd := &cobra.Command{
		Use:     commandStatus,
		Short:   "Show migration status",
		Example: "  migrate status\n  migrate status --output json",
		PreRunE: preRun,
		RunE: func(cmd *cobra.Command, args []string) error {
			statuses, err := svc.Status()
			if err != nil {
				return err
			}
			output, err := cmd.Flags().GetString("output")
			if err != nil {
				return err
			}
			return printStatus(cmd.OutOrStdout(), statuses, output)
		},
	}
	statusCmd.Flags().StringP("output", "o", "table", "output format: table|json")
	root.AddCommand(statusCmd)

	upCmd := &cobra.Command{
		Use:     parser.DirectionUpName,
		Short:   "Apply migrations to latest",
		Example: "  migrate up\n  migrate up --dry-run",
		PreRunE: preRun,
	}
	upDryRun := upCmd.Flags().Bool("dry-run", false, "print SQL or script plans without executing")
	upCmd.RunE = func(cmd *cobra.Command, args []string) error {
		if *upDryRun {
			svcDry, err := withDryRun(svc, cmd.Context(), cmd.OutOrStdout())
			if err != nil {
				return err
			}
			return svcDry.Up()
		}
		return svc.Up()
	}
	root.AddCommand(upCmd)

	downCmd := &cobra.Command{
		Use:     parser.DirectionDownName + " [to-version]",
		Short:   "Rollback migrations",
		Example: "  migrate down 202604140001\n  migrate down --all\n  migrate down --all --dry-run",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.MaximumNArgs(1)(cmd, args); err != nil {
				return err
			}
			rollbackAll, err := cmd.Flags().GetBool("all")
			if err != nil {
				return err
			}
			if rollbackAll && len(args) > 0 {
				return errors.New("to-version and --all are mutually exclusive")
			}
			if !rollbackAll && len(args) == 0 {
				return errors.New("to-version must be set, or use --all")
			}
			return nil
		},
		PreRunE: preRun,
	}
	downDryRun := downCmd.Flags().Bool("dry-run", false, "print SQL or script plans without executing")
	downAll := downCmd.Flags().Bool("all", false, "rollback all applied versions")
	downCmd.RunE = func(cmd *cobra.Command, args []string) error {
		var toVersion string
		if len(args) > 0 {
			toVersion = args[0]
		}
		targetSvc := svc
		if *downDryRun {
			drySvc, err := withDryRun(svc, cmd.Context(), cmd.OutOrStdout())
			if err != nil {
				return err
			}
			targetSvc = drySvc
		}
		return targetSvc.Down(toVersion, *downAll)
	}
	root.AddCommand(downCmd)

	newCmd := &cobra.Command{
		Use:   "new",
		Short: "Generate migration file or config file",
	}
	root.AddCommand(newCmd)

	var newVersion, newFormat string
	newVersionCmd := &cobra.Command{
		Use:     "version [description]",
		Short:   "Create a new migration file",
		Example: "  migrate new version init_users\n  migrate new version add_email -v 202604140002",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format := strings.ToLower(strings.TrimSpace(newFormat))
			template, err := migrationTemplate(format)
			if err != nil {
				return err
			}
			c, err := readConfigOrDefault(*cfgPath, *workingDir)
			if err != nil {
				return err
			}
			location, err := config.ReplaceEnvVar(c.MigrationSource)
			if err != nil {
				return errors.New("unable to resolve migration_source")
			}
			remote, err := sourceURL(location)
			if err != nil {
				return err
			}
			if remote != nil {
				return errors.New("remote migration source is read-only; generate the migration in a local working copy")
			}
			migrationDir := filepath.Join(c.WorkingDirectory, location)
			if err := os.MkdirAll(migrationDir, 0o755); err != nil {
				return err
			}
			version := strings.TrimSpace(newVersion)
			if version == "" {
				version = time.Now().UTC().Format("20060102150405")
			}
			version, err = sanitizeVersion(version)
			if err != nil {
				return err
			}
			desc, err := sanitizeDescription(args[0])
			if err != nil {
				return err
			}
			filename := fmt.Sprintf("V%s__%s.%s", version, desc, format)
			fullPath, err := secureJoinWithin(migrationDir, filename)
			if err != nil {
				return err
			}
			if _, err := os.Stat(fullPath); err == nil {
				return fmt.Errorf("migration file already exists: %s", filename)
			}
			f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = f.WriteString(template)
			return err
		},
	}
	newVersionCmd.Flags().StringVarP(&newVersion, "version", "v", "", "override migration version")
	newVersionCmd.Flags().StringVar(&newFormat, "format", source.FormatSQL, "migration format: sql|js|ts|mjs")
	newCmd.AddCommand(newVersionCmd)

	newCmd.AddCommand(newConfigCommand())

	// Run-scoped cleanup also runs when RunE fails; Cobra post hooks do not.
	for _, cmd := range root.Commands() {
		if cmd.PreRunE == nil || cmd.RunE == nil {
			continue
		}
		parallel := cmd.Flags().Int("parallel", defaultParallel, "maximum databases processed concurrently")
		run := cmd.RunE
		cmd.RunE = func(cmd *cobra.Command, args []string) (err error) {
			if multiConfig != nil {
				return runMultiCommand(cmd, args, multiConfig, prepared, *parallel, *noninteractive)
			}
			defer func() {
				if cleanup != nil {
					err = errors.Join(err, cleanup())
					cleanup = nil
				}
			}()
			return run(cmd, args)
		}
	}
	return root
}

func withDryRun(svc *migrate.Service, ctx context.Context, out io.Writer) (*migrate.Service, error) {
	cfg := svc.Config()
	cfg.DryRun = true
	cfg.DryRunOutput = out
	return migrate.NewService(ctx, cfg)
}

func readConfigOrDefault(path, workingDir string) (*config.FileConfig, error) {
	cfg, err := config.ReadProject(path, workingDir)
	if err == nil {
		return cfg, nil
	}
	if path != "" || !os.IsNotExist(err) {
		return nil, err
	}
	fallback := config.DefaultTemplate()
	if workingDir != "" {
		fallback.WorkingDirectory = workingDir
	}
	return &fallback, nil
}

func effectiveBuildVersion() string {
	info, _ := debug.ReadBuildInfo()
	return resolveBuildVersion(buildVersion, info)
}

func resolveBuildVersion(injected string, info *debug.BuildInfo) string {
	if version := strings.TrimSpace(injected); version != "" && version != "dev" {
		return version
	}
	// A downloaded module has a checksum. A local working tree may also carry
	// a VCS-derived version, but it is still a development build.
	if info != nil && info.Main.Sum != "" {
		if version := strings.TrimSpace(info.Main.Version); version != "" && version != "(devel)" {
			return version
		}
	}
	return "dev"
}

func printStatus(out io.Writer, items []migrate.MigrationStatus, output string) error {
	switch strings.ToLower(strings.TrimSpace(output)) {
	case "", "table":
		return printStatusTable(out, items)
	case "json":
		return printStatusJSON(out, items)
	default:
		return fmt.Errorf("unsupported output format %q; supported values: table,json", output)
	}
}

type statusOutputItem struct {
	Version  string         `json:"version"`
	Filename string         `json:"filename"`
	Hash     string         `json:"hash"`
	Status   migrate.Status `json:"status"`
}

func statusOutputItems(items []migrate.MigrationStatus) []statusOutputItem {
	outputItems := make([]statusOutputItem, 0, len(items))
	for _, item := range items {
		outputItems = append(outputItems, statusOutputItem{
			Version:  item.Migration.Version,
			Filename: item.Migration.Filename,
			Hash:     item.Migration.Hash,
			Status:   item.Status,
		})
	}
	return outputItems
}

func printStatusJSON(out io.Writer, items []migrate.MigrationStatus) error {
	return json.NewEncoder(out).Encode(statusOutputItems(items))
}

func printStatusTable(out io.Writer, items []migrate.MigrationStatus) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "Version\tFilename\tHash\tStatus"); err != nil {
		return err
	}
	for _, item := range items {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", item.Migration.Version, item.Migration.Filename, item.Migration.Hash, item.Status); err != nil {
			return err
		}
	}
	return w.Flush()
}

func sanitizeDescription(raw string) (string, error) {
	desc := strings.ReplaceAll(strings.TrimSpace(raw), " ", "_")
	if desc == "" {
		return "", errors.New("description must not be empty")
	}
	if strings.Contains(desc, "..") || strings.ContainsAny(desc, `/\`) {
		return "", errors.New("description contains unsafe path characters")
	}
	if !safeDescPattern.MatchString(desc) {
		return "", errors.New("description must match [a-zA-Z0-9_]+")
	}
	return desc, nil
}

func sanitizeVersion(raw string) (string, error) {
	version := strings.TrimSpace(raw)
	if version == "" {
		return "", errors.New("version must not be empty")
	}
	if strings.Contains(version, "..") || strings.ContainsAny(version, `/\`) {
		return "", errors.New("version contains unsafe path characters")
	}
	if !safeVersionPattern.MatchString(version) {
		return "", errors.New("version must match [a-zA-Z0-9_]+")
	}
	return version, nil
}

func secureJoinWithin(baseDir, name string) (string, error) {
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	baseClean := filepath.Clean(baseAbs)
	targetClean := filepath.Clean(filepath.Join(baseClean, name))

	basePrefix := baseClean + string(os.PathSeparator)
	if targetClean != baseClean && !strings.HasPrefix(targetClean, basePrefix) {
		return "", fmt.Errorf("migration file path escapes directory: %s", name)
	}
	return targetClean, nil
}
