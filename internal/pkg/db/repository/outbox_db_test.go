package repository_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// A message the broker refused is not selected again before its delay.
func TestOutbox_retry_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261228092508_add_retry_at_to_outbox.sql")
	_, err := tx.Exec(t.Context(), "DELETE FROM outbox")
	require.NoError(t, err)
	q := repository.New(tx)
	id := types.NewIDV7Random()
	_, err = q.InsertOutbox(t.Context(), &repository.InsertOutboxParams{
		ID: id, CreatedAt: time.Now(), Channel: "Normal", Priority: 10, Type: "UserLogin", Data: []byte("{}"),
	})
	require.NoError(t, err)

	rows, err := q.SelectOutboxToSend(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	require.NoError(t, q.UpdateOutboxRetry(t.Context(), &repository.UpdateOutboxRetryParams{ID: id, DelaySeconds: 10}))
	rows, err = q.SelectOutboxToSend(t.Context(), 10)
	require.NoError(t, err)
	assert.Empty(t, rows, "it waits")
	backlog, err := q.SelectOutboxBacklog(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 1, backlog.Pending, "it still counts in the backlog")

	_, err = tx.Exec(t.Context(), "UPDATE outbox SET retry_at = retry_at - INTERVAL '10 seconds'")
	require.NoError(t, err)
	rows, err = q.SelectOutboxToSend(t.Context(), 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.EqualValues(t, 1, rows[0].Retries)
}
