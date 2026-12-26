package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_HandleGetIntegrationFolder(t *testing.T) {
	ws, bot := testhelpers.GetTestWorkspace(t), types.NewIDV7Random()
	in := documents.IntegrationFolderInput{}
	in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, bot
	folder, integration := types.NewIDV7Random(), types.NewIDV7Random()

	r, m := getInstance(t)
	m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil)
	m.documents.On("BotFolder", mock.Anything, ws.ID(), bot).Return(docsModule.Folder{
		ID: folder, Name: "Notes", System: docsModule.FolderIntegration, Restricted: true,
		Integration: types.NewNullIDV7FromIDV7(&integration),
	}, nil).Once()
	resp, err := r.HandleGetIntegrationFolder(t.Context(), in)
	require.NoError(t, err)
	out, ok := resp.Response.(documents.FolderOutput)
	require.True(t, ok)
	assert.Equal(t, folder, out.ID)
	assert.Equal(t, "integration", out.System)
	assert.Equal(t, integration, out.Integration.IDV7)
	assert.Equal(t, "manage", out.Access)

	m.documents.On("BotFolder", mock.Anything, ws.ID(), bot).
		Return(docsModule.Folder{}, docsModule.ErrNoIntegrationFolder).Once()
	_, err = r.HandleGetIntegrationFolder(t.Context(), in)
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, resterrors.NotFound, restErr.Type)
}

// An integration reads and changes the access of what it manages only.
func Test_FolderAccess_Integration(t *testing.T) {
	ws, bot, folder := testhelpers.GetTestWorkspace(t), types.NewIDV7Random(), types.NewIDV7Random()
	asMember(ws, bot)
	ctx := integrations.WithAccess(t.Context(), integrations.Access{})
	in := documents.FolderInput{FolderID: folder}
	in.WorkspaceID, in.Workspace, in.Session.User = ws.ID(), ws, bot
	r, m := getInstance(t)
	m.documents.On("RequireEnabled", mock.Anything, ws.ID()).Return(nil)
	level := func(l docsModule.Level) {
		m.documents.On("FolderLevels", mock.Anything, ws.ID(), docsModule.Viewer{User: bot}, []types.IDV7{folder}).
			Return(map[types.IDV7]docsModule.Level{folder: l}, nil).Once()
	}
	m.documents.On("FolderAccess", mock.Anything, ws.ID(), folder).Return(docsModule.AccessList{}, nil).Twice()

	level(docsModule.LevelEdit)
	_, err := r.HandleGetFolderAccess(ctx, in)
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, resterrors.Forbidden, restErr.Type)

	level(docsModule.LevelManage)
	_, err = r.HandleGetFolderAccess(ctx, in)
	require.NoError(t, err)

	level(docsModule.LevelView)
	_, err = r.HandleGetFolderAccess(t.Context(), in)
	require.NoError(t, err, "a person who sees it")
}
