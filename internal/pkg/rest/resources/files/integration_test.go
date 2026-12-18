package files_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/files"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// integrationCtx is the context of a call of an integration holding
// scopes, on a route open to any integration.
func integrationCtx(t *testing.T, scopes ...integrations.Scope) context.Context {
	t.Helper()
	ctx := integrations.WithAccess(t.Context(), integrations.Access{
		Integration: types.NewIDV7Random(), Workspace: testWorkspaceID, Bot: types.NewIDV7Random(), Scopes: scopes,
	})
	return route.WithScopeContext(ctx, route.ScopeAnyIntegration)
}

func Test_Resource_IntegrationFiles(t *testing.T) {
	t.Run("a library file needs files:read", func(t *testing.T) {
		r, m := getInstance(t)
		in := wsUser(t)
		m.files.On("Get", mock.Anything, testFileID).Return(readyFile(t, testWorkspaceID), nil).Twice()

		_, err := r.HandleGetByID(integrationCtx(t, integrations.ScopeChatsRead),
			files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok, "%v", err)
		assert.Equal(t, resterrors.IntegrationScope, restErr.Type)
		assert.Equal(t, []string{"files:read"}, restErr.Details)

		m.files.On("GetVariants", mock.Anything, testFileID).Return(nil, nil).Once()
		_, err = r.HandleGetByID(integrationCtx(t, integrations.ScopeFilesRead),
			files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		require.NoError(t, err)
	})

	t.Run("a chat file needs chats:read, then follows the chat as a bot", func(t *testing.T) {
		r, m := getInstance(t)
		in := adminUser(t, false)
		f := chatFile(t, otherUserID, &testMessageID)
		m.files.On("Get", mock.Anything, testFileID).Return(f, nil).Twice()

		_, err := r.HandleGetByID(integrationCtx(t, integrations.ScopeFilesRead),
			files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.IntegrationScope, restType(t, err))

		m.chats.On("CheckFileAccess", mock.Anything, mock.Anything,
			chats.Actor{User: in.User.ID(), Bot: true}).Return(chats.ErrNoSuchFile).Once()
		_, err = r.HandleGetByID(integrationCtx(t, integrations.ScopeChatsRead),
			files.GetInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})

	t.Run("an integration writes only the files it uploaded", func(t *testing.T) {
		r, m := getInstance(t)
		in := wsUser(t)
		m.files.On("Get", mock.Anything, testFileID).Return(readyFile(t, testWorkspaceID), nil).Once()

		_, err := r.HandleDelete(integrationCtx(t, integrations.ScopeFilesWrite),
			files.DeleteInput{AuthenticatedWorkspaceUser: in, ID: testFileID})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})
}
