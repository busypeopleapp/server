package documents_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// staleCollabMigration resets the co-editing states plain saves left.
const staleCollabMigration = "20261215155647_reset_stale_documents_collab.sql"

// seedVersions creates a page with versions 1 to latest.
func seedVersions(t *testing.T, tx pgx.Tx, latest int32) types.IDV7 {
	t.Helper()
	ctx := context.Background()
	ws, doc := types.NewIDV7Random(), types.NewIDV7Random()
	_, err := tx.Exec(ctx, `INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Collab', $2)`, ws, ws.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO documents (id, workspace, name) VALUES ($1, $2, 'Plans')`, doc, ws)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO documents_versions (document, version, diff)
		SELECT $1, n, '{}' FROM generate_series(1, $2::INT) n`, doc, latest)
	require.NoError(t, err)
	return doc
}

// seedCollab sets a page's co-editing state: version steps, all held by
// its snapshot.
func seedCollab(t *testing.T, tx pgx.Tx, doc types.IDV7, version, snapshot int32) {
	t.Helper()
	ctx := context.Background()
	_, err := tx.Exec(ctx, `INSERT INTO documents_collab (document, version, snapshot_version, snapshot_steps)
		VALUES ($1, $2, $3, $2)`, doc, version, snapshot)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO documents_steps (document, version, step, client_id)
		SELECT $1, n, '{}', 'tab-1' FROM generate_series(1, $2::INT) n`, doc, version)
	require.NoError(t, err)
}

func collabState(t *testing.T, tx pgx.Tx, doc types.IDV7) documents.Collab {
	t.Helper()
	i, _ := getInstance(t)
	state, err := i.Collab(t.Context(), doc, tx)
	require.NoError(t, err)
	return state
}

func Test_ResetCollab_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	q := repository.New(tx)
	reset := func(doc types.IDV7, number int32) error {
		_, err := q.ResetCollab(t.Context(), &repository.ResetCollabParams{Document: doc, SnapshotVersion: number})
		return err
	}

	t.Run("a co-edited page starts again from the version saved", func(t *testing.T) {
		doc := seedVersions(t, tx, 12)
		seedCollab(t, tx, doc, 7, 11)
		require.NoError(t, reset(doc, 12))
		assert.Equal(t, documents.Collab{Version: 8, BaseVersion: 8, DocumentVersion: 12, SnapshotSteps: 8},
			collabState(t, tx, doc))
	})

	t.Run("a page never co-edited moves past the editors who have it open", func(t *testing.T) {
		doc := seedVersions(t, tx, 2)
		require.NoError(t, reset(doc, 2))
		assert.Equal(t, documents.Collab{Version: 1, BaseVersion: 1, DocumentVersion: 2, SnapshotSteps: 1},
			collabState(t, tx, doc))
	})

	t.Run("a first version creates no state", func(t *testing.T) {
		doc := seedVersions(t, tx, 1)
		require.True(t, db.IsErrNotFound(reset(doc, 1)))
		assert.Equal(t, documents.Collab{DocumentVersion: 1}, collabState(t, tx, doc))
	})

	t.Run("a first version of a page whose editors sent steps resets them", func(t *testing.T) {
		doc := seedVersions(t, tx, 1)
		seedCollab(t, tx, doc, 1, 0)
		require.NoError(t, reset(doc, 1))
		assert.Equal(t, documents.Collab{Version: 2, BaseVersion: 2, DocumentVersion: 1, SnapshotSteps: 2},
			collabState(t, tx, doc))
	})
}

func Test_StaleCollabMigration_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	stale, current := seedVersions(t, tx, 12), seedVersions(t, tx, 3)
	seedCollab(t, tx, stale, 7, 11)
	seedCollab(t, tx, current, 4, 3)
	if !testhelpers.RunMigration(t, tx, staleCollabMigration) {
		t.Skip("already applied")
	}

	assert.Equal(t, documents.Collab{Version: 8, BaseVersion: 8, DocumentVersion: 12, SnapshotSteps: 8},
		collabState(t, tx, stale))
	assert.Equal(t, documents.Collab{Version: 4, DocumentVersion: 3, SnapshotSteps: 4}, collabState(t, tx, current))
	var steps int
	require.NoError(t, tx.QueryRow(t.Context(),
		`SELECT COUNT(*) FROM documents_steps WHERE document = $1`, stale).Scan(&steps))
	assert.Zero(t, steps)
}
