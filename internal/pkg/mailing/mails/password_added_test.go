package mails_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_PasswordAdded(t *testing.T) {
	user := testhelpers.GetTestUser(t)
	ws := types.NewIDV7Random()

	msg, err := mails.PasswordAdded(t.Context(), user, types.NewNullIDV7FromIDV7(&ws))
	require.NoError(t, err)
	assert.Equal(t, "password_added", msg.Template)
	assert.Equal(t, user.ID(), msg.Recipient)
	assert.Equal(t, ws, msg.Workspace.IDV7)
	assert.Equal(t, msg.Data.Title, msg.Subject)
}
