package types_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
)

type patchPayload struct {
	Status  types.Patch[types.IDV7] `json:"status,omitzero"`
	DueDate types.Patch[time.Time]  `json:"due_date,omitzero"`
}

func TestPatch_UnmarshalJSON(t *testing.T) {
	t.Run("absent key leaves the patch unset", func(t *testing.T) {
		var p patchPayload
		require.NoError(t, json.Unmarshal([]byte(`{}`), &p))
		assert.False(t, p.Status.Set)
		assert.Nil(t, p.Status.Value)
		assert.False(t, p.Status.Clear())
	})

	t.Run("null clears", func(t *testing.T) {
		var p patchPayload
		require.NoError(t, json.Unmarshal([]byte(`{"status": null, "due_date": null}`), &p))
		assert.True(t, p.Status.Set)
		assert.Nil(t, p.Status.Value)
		assert.True(t, p.Status.Clear())
		assert.True(t, p.DueDate.Clear())
	})

	t.Run("value sets", func(t *testing.T) {
		id := types.NewIDV7Random()
		var p patchPayload
		require.NoError(t, json.Unmarshal(
			[]byte(`{"status": "`+id.String()+`", "due_date": "2026-11-01T08:30:00Z"}`), &p))
		assert.True(t, p.Status.Set)
		require.NotNil(t, p.Status.Value)
		assert.Equal(t, id, *p.Status.Value)
		assert.False(t, p.Status.Clear())
		require.NotNil(t, p.DueDate.Value)
		assert.True(t, p.DueDate.Value.Equal(time.Date(2026, 11, 1, 8, 30, 0, 0, time.UTC)))
	})

	t.Run("invalid value is an error", func(t *testing.T) {
		var p patchPayload
		require.Error(t, json.Unmarshal([]byte(`{"status": "not-a-uuid"}`), &p))
	})
}
