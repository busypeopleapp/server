package mails_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_SessionsEndedByAdmin(t *testing.T) {
	user := testhelpers.GetTestUser(t)

	instance, err := mails.SessionsEndedByAdmin(t.Context(), user, types.NullIDV7{})
	require.NoError(t, err)
	assert.Equal(t, "sessions_ended_by_admin", instance.Template)
	assert.Equal(t, user.ID(), instance.Recipient)
	assert.False(t, instance.Workspace.Valid)

	ws := types.NewIDV7Random()
	inWorkspace, err := mails.SessionsEndedByAdmin(t.Context(), user, types.NewNullIDV7FromIDV7(&ws))
	require.NoError(t, err)
	assert.Equal(t, ws, inWorkspace.Workspace.IDV7)
	assert.Contains(t, inWorkspace.Data.Lead, "workspace")
	assert.NotEqual(t, instance.Data.Lead, inWorkspace.Data.Lead)
}
