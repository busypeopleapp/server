package mails_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_WorkspaceExportReady(t *testing.T) {
	user := testhelpers.GetTestUser(t)
	ws := types.NewIDV7Random()
	expires := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	msg, err := mails.WorkspaceExportReady(t.Context(), user, mails.WorkspaceExportParams{
		WorkspaceName: "Acme", Workspace: types.NewNullIDV7FromIDV7(&ws), Own: true, ExpiresAt: expires,
	})
	require.NoError(t, err)
	assert.Equal(t, "workspace_export_ready", msg.Template)
	assert.Equal(t, user.ID(), msg.Recipient)
	assert.Equal(t, ws, msg.Workspace.IDV7)
	assert.Equal(t, expires, msg.Expiration, "the mail goes with the archive")
	assert.Equal(t, mails.ExportsPath, msg.Data.Action.Link)
	assert.Contains(t, msg.Subject, "Acme")
	assert.Len(t, msg.Data.Notes, 2)
}

func Test_WorkspaceExportFailed(t *testing.T) {
	user := testhelpers.GetTestUser(t)

	msg, err := mails.WorkspaceExportFailed(t.Context(), user, mails.WorkspaceExportParams{WorkspaceName: "Acme"})
	require.NoError(t, err)
	assert.Equal(t, "workspace_export_failed", msg.Template)
	assert.False(t, msg.Workspace.Valid, "without a membership, the link opens the instance")
	assert.Equal(t, mails.ExportsPath, msg.Data.Action.Link)
}
