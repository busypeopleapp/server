package testhelpers

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// RealDBEnv names the PostgreSQL URL tests that need real SQL run on. It
// must be a database with the migrations applied (a development one):
// every test runs in a transaction that is rolled back.
const RealDBEnv = "BP_TEST_DATABASE_URL"

// RealDBTx is a transaction on the database of [RealDBEnv], rolled back
// when the test ends, for tests of what SQL does (mocks cannot). The Up
// section of each migration named (a file of db/migrations) runs in it
// first, unless already applied, so a test covers a migration not applied
// yet. Without
// [RealDBEnv], the test is skipped.
func RealDBTx(t testing.TB, migrations ...string) pgx.Tx {
	t.Helper()
	url := os.Getenv(RealDBEnv)
	if url == "" {
		t.Skipf("%s is not set: real SQL is not tested", RealDBEnv)
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	require.NoError(t, err)
	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = tx.Rollback(ctx)
		_ = conn.Close(ctx)
	})
	for _, name := range migrations {
		RunMigration(t, tx, name)
	}
	return tx
}

// RunMigration runs the Up section of a migration (a file of
// db/migrations) in a transaction, after seeding what it migrates, unless
// goose already applied it to the database: false then.
func RunMigration(t testing.TB, tx pgx.Tx, name string) bool {
	t.Helper()
	version, err := strconv.ParseInt(strings.SplitN(name, "_", 2)[0], 10, 64)
	require.NoError(t, err, name)
	var applied bool
	err = tx.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = $1 AND is_applied)`, version).Scan(&applied)
	require.NoError(t, err)
	if applied {
		return false
	}
	_, err = tx.Exec(context.Background(), migrationUp(t, name))
	require.NoError(t, err, name)
	return true
}

// RunMigrationDown runs the Down section of a migration (a file of
// db/migrations) in a transaction, to test that it undoes the Up section.
func RunMigrationDown(t testing.TB, tx pgx.Tx, name string) {
	t.Helper()
	_, err := tx.Exec(context.Background(), migrationDown(t, name))
	require.NoError(t, err, name)
}

// migrationUp is the Up section of a migration of db/migrations.
func migrationUp(t testing.TB, name string) string {
	t.Helper()
	up, _, _ := strings.Cut(migrationFile(t, name), "-- +goose Down")
	return withoutGooseAnnotations(up)
}

// migrationDown is the Down section of a migration of db/migrations.
func migrationDown(t testing.TB, name string) string {
	t.Helper()
	_, down, found := strings.Cut(migrationFile(t, name), "-- +goose Down")
	require.True(t, found, "%s has no Down section", name)
	return withoutGooseAnnotations(down)
}

// migrationFile is the content of a migration of db/migrations.
func migrationFile(t testing.TB, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "db", "migrations", name))
	require.NoError(t, err)
	return string(raw)
}

// withoutGooseAnnotations drops the goose annotation lines of SQL.
func withoutGooseAnnotations(sql string) string {
	var b strings.Builder
	for line := range strings.Lines(sql) {
		if !strings.HasPrefix(strings.TrimSpace(line), "-- +goose") {
			b.WriteString(line)
		}
	}
	return b.String()
}
