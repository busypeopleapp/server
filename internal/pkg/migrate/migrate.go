// Package migrate applies the pending database migrations, embedded in the
// server binary (its `migrate` mode). See README.md.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// Up applies the migrations of `migrations` the database doesn't have yet, in
// order, and tells about each on `out`. It keeps the same record as the goose
// command (the table goose_db_version), so both can be used on a database.
//
// An advisory lock lets one process migrate a database at a time: the others
// wait, then find nothing left to do. When a migration fails, the ones before
// it stay applied.
func Up(ctx context.Context, dsn string, migrations fs.FS, out io.Writer) (err error) {
	connCfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("invalid DSN: %w", err)
	}
	conn := stdlib.OpenDB(*connCfg)
	defer func() { err = errors.Join(err, conn.Close()) }()

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("failed to create the migrations lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("failed to read the migrations: %w", err)
	}

	results, err := provider.Up(ctx)
	if partial, ok := errors.AsType[*goose.PartialError](err); ok {
		report(out, partial.Applied)
		return fmt.Errorf("migration %s failed: %w", path.Base(partial.Failed.Source.Path), partial.Err)
	}
	if err != nil {
		return fmt.Errorf("failed to migrate the database: %w", err)
	}
	report(out, results)

	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("failed to read the version of the database: %w", err)
	}
	_, _ = fmt.Fprintf(out, "%d migrations applied, the database is at version %d\n", len(results), version)
	return nil
}

func report(out io.Writer, results []*goose.MigrationResult) {
	for _, r := range results {
		_, _ = fmt.Fprintf(out, "%s (%s)\n", path.Base(r.Source.Path), r.Duration.Round(time.Millisecond))
	}
}
