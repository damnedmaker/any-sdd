package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/damnedmaker/any-sdd/internal/config"
	"github.com/damnedmaker/any-sdd/internal/engine"
	"github.com/damnedmaker/any-sdd/internal/sdd"
)

func newAdminCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "admin",
		Short: "Administer the local database (backup, origin import, moving a spec between tenants)",
		Long: `Commands for the operator of a local database. They open the database directly,
never a remote, and need a local principal with the admin role in every tenant.`,
	}
	cmd.AddCommand(newAdminExportCmd(), newAdminImportCmd(), newAdminImportOriginCmd(), newAdminMoveSpecCmd())
	return cmd
}

// adminOpen checks the admin gate from config alone (so a refused run never
// opens or creates the database), opens the local engine and runs f.
func adminOpen(cmd *cobra.Command, f func(ctx context.Context, e *engine.Engine, p sdd.Principal) error) (err error) {
	cfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	if cfg.Remote.URL != "" {
		return &ConfigError{Err: errors.New("admin commands are local only: unset remote.url (they read and write the local database directly)")}
	}
	tenant, err := localTenant(cmd)
	if err != nil {
		return err
	}
	p, err := engine.RequireAdmin(cfg, tenant)
	if err != nil {
		return err
	}
	// The first SIGINT or SIGTERM cancels the context so deferred cleanup
	// removes temp and spool files; a second one kills the process.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()
	e, err := engine.New(ctx, cfg, tenant)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, e.Close()) }()
	return f(ctx, e, p)
}

// adminRun is adminOpen for the backup commands: it prints the report of f.
func adminRun(cmd *cobra.Command, f func(ctx context.Context, e *engine.Engine, p sdd.Principal) (engine.BackupReport, error)) error {
	var rep engine.BackupReport
	err := adminOpen(cmd, func(ctx context.Context, e *engine.Engine, p sdd.Principal) (err error) {
		rep, err = f(ctx, e, p)
		return err
	})
	if errors.Is(err, sdd.ErrExists) {
		return fmt.Errorf("the database already holds specs: import into an empty database, or pass --replace to wipe it and restore: %w", err)
	}
	if err != nil {
		return err
	}
	return printResult(cmd, rep, func(w io.Writer) error {
		total, err := printRows(w, rep.Rows)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%d tables, %d rows (%s, schema %d)\n", len(rep.Rows), total, rep.Dialect, rep.SchemaVersion)
		return err
	})
}

// printRows prints the row count of each table and returns their sum.
func printRows(w io.Writer, rows map[string]int64) (total int64, err error) {
	for _, t := range slices.Sorted(maps.Keys(rows)) {
		total += rows[t]
		if _, err := fmt.Fprintf(w, "%-16s %d\n", t, rows[t]); err != nil {
			return total, err
		}
	}
	return total, nil
}

func newAdminExportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export --out <backup.tar.gz>",
		Short: "Write a full backup of the local database (every tenant, every table) to a .tar.gz",
		Long: `Write a full copy of the local database: specs, document versions, approvals,
tasks, cards, comments, decisions, to-dos, edges, links, history and the RAG
cursor of every tenant, ids kept. The archive is portable: import it into SQLite
or Postgres. Admin only. Stop the server first; the archive is spooled in the
directory of --out, so that needs room for
the uncompressed data. The file appears only when the export succeeded.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, _ := cmd.Flags().GetString("out")
			if out == "" {
				return usagef("--out is required")
			}
			dir := filepath.Dir(out)
			return adminRun(cmd, func(ctx context.Context, e *engine.Engine, p sdd.Principal) (rep engine.BackupReport, err error) {
				// Write beside --out and rename on success, so a failed export
				// never touches an existing --out file.
				f, err := os.CreateTemp(dir, ".any-sdd-export-*")
				if err != nil {
					return rep, err
				}
				rep, err = e.AdminExport(ctx, p, f, dir)
				if err == nil {
					err = f.Sync() // a crash after the rename must not leave an empty --out
				}
				if err = errors.Join(err, f.Close()); err == nil {
					err = os.Rename(f.Name(), out)
				}
				if err != nil {
					_ = os.Remove(f.Name())
				}
				return rep, err
			})
		},
	}
	cmd.Flags().String("out", "", "archive file to write (required)")
	return cmd
}

func newAdminImportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import <backup.tar.gz> [--replace]",
		Short: "Restore a full backup into the local database",
		Long: `Restore an archive written by admin export, from SQLite or Postgres into either.
The database must hold no spec unless --replace is given, which wipes every
tenant's data first. The archive must carry the schema version of this binary:
restore an older archive with the binary that wrote it, then export again.
Admin only. Stop the server first.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			replace, _ := cmd.Flags().GetBool("replace")
			return adminRun(cmd, func(ctx context.Context, e *engine.Engine, p sdd.Principal) (engine.BackupReport, error) {
				f, err := os.Open(args[0])
				if err != nil {
					return engine.BackupReport{}, err
				}
				defer func() { _ = f.Close() }()
				return e.AdminImport(ctx, p, f, replace)
			})
		},
	}
	cmd.Flags().Bool("replace", false, "wipe the database (every tenant) before restoring")
	return cmd
}

// declaredTenant refuses a tenant that tenancy.tenants does not list, so a
// typo cannot put specs into a tenant nobody sees; --allow-undeclared-tenant
// skips the check.
func declaredTenant(cmd *cobra.Command, tenant string) error {
	if allow, _ := cmd.Flags().GetBool("allow-undeclared-tenant"); allow {
		return nil
	}
	cfg, err := loadConfig(cmd)
	if err != nil {
		return err
	}
	if tenant == "" || tenant == cfg.Tenancy.DefaultTenant || len(cfg.Tenancy.Tenants) == 0 ||
		slices.ContainsFunc(cfg.Tenancy.Tenants, func(t config.TenantConfig) bool { return t.Name == tenant }) {
		return nil
	}
	return usagef("tenant %q is not in tenancy.tenants; for a tenant of the feed pass --allow-undeclared-tenant", tenant)
}

func newAdminImportOriginCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import-origin <file.ndjson | ->",
		Short: "Add specs from another system, keeping their dates, authors and ids",
		Long: `Add specs with their documents, tasks, comments and decisions to the tenant of
--tenant (else tenancy.default_tenant), keeping created_at, updated_at, the
author name (shown as "imported:<author>") and external_ref. The input is one
JSON object per spec (see docs/guides/import.md). Each spec is one
transaction. An item whose external_ref is already in the tenant is skipped and
left as it is, so a rerun adds only what is missing. Admin only; the server may
keep running on Postgres.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tenant, err := localTenant(cmd)
			if err != nil {
				return err
			}
			if err := declaredTenant(cmd, tenant); err != nil {
				return err
			}
			var rep engine.OriginReport
			err = adminOpen(cmd, func(ctx context.Context, e *engine.Engine, p sdd.Principal) (err error) {
				in := cmd.InOrStdin()
				if args[0] != "-" {
					f, err := os.Open(args[0])
					if err != nil {
						return err
					}
					defer func() { _ = f.Close() }()
					in = f
				}
				rep, err = e.AdminImportOrigin(ctx, p, in)
				return err
			})
			if err != nil {
				return err
			}
			return printResult(cmd, rep, func(w io.Writer) error {
				for _, k := range slices.Sorted(maps.Keys(rep.Created)) {
					if _, err := fmt.Fprintf(w, "%-10s %d created, %d skipped\n", k, rep.Created[k], rep.Skipped[k]); err != nil {
						return err
					}
				}
				_, err := fmt.Fprintf(w, "tenant %s\n", rep.Tenant)
				return err
			})
		},
	}
	cmd.Flags().Bool("allow-undeclared-tenant", false, "import into a --tenant that tenancy.tenants does not list (a tenant of the feed)")
	return cmd
}

func newAdminMoveSpecCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "move-spec <spec> --to <tenant> [--dry-run]",
		Short: "Move a spec and everything belonging to it to another tenant",
		Long: `Move a spec from the tenant of --tenant (else tenancy.default_tenant) to another
tenant of the same database, in one transaction: documents with their versions,
cards, tasks, comments, decisions, to-dos, approvals, history, edges, links and
subscriptions.
Ids, dates and authors stay; the spec gets the lowest rank of the new tenant.

It refuses when the new tenant has a spec of that name or an item with the same
external_ref, and when an edge joins the spec or one of its tasks to a spec that
stays behind. --dry-run makes the same checks and prints what would move.

The next push (worker role or rag push of the new tenant) moves the copies in
any-rag. Old web links lead to the new tenant for a login that is granted it; API
and MCP requests must name the new tenant.

Admin only; the server may keep running on Postgres, where other requests wait
for the move. A SQLite file of one tenant (--tenant) is refused: it holds no
other.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			to, _ := cmd.Flags().GetString("to")
			dryRun, _ := cmd.Flags().GetBool("dry-run")
			if to == "" {
				return usagef("--to is required")
			}
			if err := config.CheckTenant(to); err != nil {
				return usagef("--to: %w", err)
			}
			if err := declaredTenant(cmd, to); err != nil {
				return err
			}
			var rep engine.MoveReport
			err := adminOpen(cmd, func(ctx context.Context, e *engine.Engine, p sdd.Principal) (err error) {
				rep, err = e.AdminMoveSpec(ctx, p, args[0], sdd.TenantID(to), dryRun)
				return err
			})
			if err != nil {
				return err
			}
			return printResult(cmd, rep, func(w io.Writer) error {
				total, err := printRows(w, rep.Rows)
				if err != nil {
					return err
				}
				verb := "moved"
				if rep.DryRun {
					verb = "dry run, would move"
				}
				_, err = fmt.Fprintf(w, "%s S-%d %s from tenant %s to %s, %d rows\n", verb, rep.ID, rep.Name, rep.From, rep.To, total)
				return err
			})
		},
	}
	cmd.Flags().String("to", "", "tenant to move the spec to (required)")
	cmd.Flags().Bool("dry-run", false, "print what would move and change nothing")
	cmd.Flags().Bool("allow-undeclared-tenant", false, "move to a tenant that tenancy.tenants does not list (a tenant of the feed)")
	return cmd
}
