package migrate_test

import (
	"context"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/db/migrations"
	"busypeople.tech/server/internal/pkg/migrate"
	"busypeople.tech/server/testhelpers"
)

func TestUpInvalidDSN(t *testing.T) {
	t.Parallel()
	require.ErrorContains(t, migrate.Up(t.Context(), "port=no", migrations.FS, t.Output()), "invalid DSN")
}

// Every migration file is embedded.
func TestEmbedded(t *testing.T) {
	t.Parallel()
	onDisk, err := fs.Glob(os.DirFS("../../../db/migrations"), "*.sql")
	require.NoError(t, err)
	embedded, err := fs.Glob(migrations.FS, "*.sql")
	require.NoError(t, err)
	require.NotEmpty(t, embedded)
	require.Equal(t, onDisk, embedded)
}

func TestUp(t *testing.T) {
	t.Parallel()
	dsn := emptyDatabase(t)

	var out strings.Builder
	require.NoError(t, migrate.Up(t.Context(), dsn, migrations.FS, &out))
	require.Contains(t, out.String(), "create_users_table.sql")

	out.Reset()
	require.NoError(t, migrate.Up(t.Context(), dsn, migrations.FS, &out))
	require.True(t, strings.HasPrefix(out.String(), "0 migrations applied"), out.String())
}

func TestUpFailure(t *testing.T) {
	t.Parallel()
	dsn := emptyDatabase(t)
	files := fstest.MapFS{
		"1_first.sql":  {Data: []byte("-- +goose Up\nCREATE TABLE first (id INT);\n")},
		"2_second.sql": {Data: []byte("-- +goose Up\nCREATE TABLE first (id INT);\n")},
	}

	var out strings.Builder
	require.ErrorContains(t, migrate.Up(t.Context(), dsn, files, &out), "migration 2_second.sql failed")
	require.Contains(t, out.String(), "1_first.sql")

	delete(files, "2_second.sql")
	out.Reset()
	require.NoError(t, migrate.Up(t.Context(), dsn, files, &out))
	require.Equal(t, "0 migrations applied, the database is at version 1\n", out.String())
}

// emptyDatabase creates a database next to the one of
// [testhelpers.RealDBEnv], dropped when the test ends. Without it, the test is
// skipped.
func emptyDatabase(t *testing.T) string {
	t.Helper()
	base := os.Getenv(testhelpers.RealDBEnv)
	if base == "" {
		t.Skipf("%s is not set: real SQL is not tested", testhelpers.RealDBEnv)
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, base)
	require.NoError(t, err)
	name := "migrate_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = conn.Exec(ctx, "CREATE DATABASE "+name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		_ = conn.Close(ctx)
	})
	u, err := url.Parse(base)
	require.NoError(t, err)
	u.Path = "/" + name
	return u.String()
}
