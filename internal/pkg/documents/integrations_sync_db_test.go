package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_SyncIntegrationFolder_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261226155514_add_integrations_folders.sql")
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.workspaces.On("IsMember", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	ws, person := types.NewIDV7Random(), types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	user := func(id types.IDV7, kind string) {
		exec(`INSERT INTO users (id, email, instance_admin, active, kind) VALUES ($1, $2, FALSE, TRUE, $3)`,
			id, id.String()+"@busy.test", kind)
	}
	user(person, "person")
	integration := func() documents.IntegrationFolder {
		f := documents.IntegrationFolder{
			Workspace:   ws,
			Integration: types.NewIDV7Random(),
			Bot:         types.NewIDV7Random(),
			Name:        "Minutes",
			Create:      true,
		}
		user(f.Bot, "bot")
		exec(`INSERT INTO integrations (id, workspace, bot, manifest_url, handle, manifest, manifest_digest)
			VALUES ($1, $2, $3, $4, $5, '{}', 'x')`, f.Integration, ws, f.Bot,
			"https://bot.example.com/"+f.Integration.String(), f.Integration.String())
		return f
	}
	level := func(user types.IDV7, folder types.IDV7) documents.Level {
		t.Helper()
		levels, err := i.FolderLevels(t.Context(), ws, documents.Viewer{User: user}, []types.IDV7{folder})
		require.NoError(t, err)
		return levels[folder]
	}
	// A folder people named so does not get in the way.
	_, err := i.CreateFolder(t.Context(), ws, types.NullIDV7{}, "Integrations", &person, tx)
	require.NoError(t, err)

	minutes, other := integration(), integration()
	readOnly := integration()
	readOnly.Create = false
	require.NoError(t, i.SyncIntegrationFolder(t.Context(), readOnly, tx))
	_, err = i.BotFolder(t.Context(), ws, readOnly.Bot)
	require.ErrorIs(t, err, documents.ErrNoIntegrationFolder, "it writes no page")

	require.NoError(t, i.SyncIntegrationFolder(t.Context(), minutes, tx))
	require.NoError(t, i.SyncIntegrationFolder(t.Context(), other, tx), "the same name")
	folder, err := i.BotFolder(t.Context(), ws, minutes.Bot)
	require.NoError(t, err)
	assert.Equal(t, "Minutes", folder.Name)
	assert.Equal(t, documents.FolderIntegration, folder.System)
	assert.Equal(t, minutes.Integration, folder.Integration.IDV7)
	path, err := i.Path(t.Context(), ws, folder.ID)
	require.NoError(t, err)
	require.Len(t, path, 2)
	root := path[0]
	assert.Equal(t, documents.FolderIntegrations, root.System)

	t.Run("private to its bot", func(t *testing.T) {
		assert.Equal(t, documents.LevelManage, level(minutes.Bot, folder.ID))
		for _, u := range []types.IDV7{person, other.Bot} {
			assert.Equal(t, documents.LevelNone, level(u, folder.ID))
		}
		for _, u := range []types.IDV7{person, minutes.Bot} {
			assert.Equal(t, documents.LevelNone, level(u, root.ID), "/integrations is for the admins")
		}
		sub, errCreate := i.CreateFolder(
			t.Context(),
			ws,
			types.NewNullIDV7FromIDV7(&folder.ID),
			"2027",
			&minutes.Bot,
			tx,
		)
		require.NoError(t, errCreate)
		assert.Equal(t, documents.LevelManage, level(minutes.Bot, sub.ID))
		assert.Equal(t, documents.LevelNone, level(person, sub.ID))
	})

	t.Run("shared by its bot, then taken back", func(t *testing.T) {
		page := types.NewIDV7Random()
		exec(`INSERT INTO documents (id, workspace, folder, name, "rank") VALUES ($1, $2, $3, 'Monday', 'V')`,
			page, ws, folder.ID)
		reader, editor := types.NewIDV7Random(), types.NewIDV7Random()
		user(reader, "person")
		user(editor, "person")
		shared := func(u types.IDV7) documents.Level {
			t.Helper()
			items, errShared := i.Shared(t.Context(), documents.SharedParams{
				Workspace: ws, Viewer: documents.Viewer{User: u}, Limit: 10,
			})
			require.NoError(t, errShared)
			assert.Empty(t, items.Folders, "its folder stays hidden")
			return items.Levels[page]
		}
		share := func(levels map[types.IDV7]documents.Level) {
			t.Helper()
			entries := make([]documents.NewEntry, 0, len(levels))
			for u, l := range levels {
				entries = append(entries, documents.NewEntry{
					Principal: documents.PrincipalUser, ID: types.NewNullIDV7FromIDV7(&u), Level: l,
				})
			}
			require.NoError(t, i.SetDocumentAccess(t.Context(), ws, page, false, entries, &minutes.Bot, tx))
		}
		assert.Equal(t, documents.LevelNone, shared(reader))
		share(map[types.IDV7]documents.Level{reader: documents.LevelView, editor: documents.LevelEdit})
		assert.Equal(t, documents.LevelView, shared(reader))
		assert.Equal(t, documents.LevelEdit, shared(editor))
		share(map[types.IDV7]documents.Level{reader: documents.LevelEdit})
		assert.Equal(t, documents.LevelEdit, shared(reader))
		assert.Equal(t, documents.LevelNone, shared(editor))
	})

	t.Run("nobody changes it", func(t *testing.T) {
		for _, id := range []types.IDV7{root.ID, folder.ID} {
			_, errChange := i.RenameFolder(t.Context(), ws, id, "Mine", tx)
			require.ErrorIs(t, errChange, documents.ErrSystemFolder)
			require.ErrorIs(t, i.TrashFolder(t.Context(), ws, id, &person, tx), documents.ErrSystemFolder)
			_, errChange = i.MoveFolder(t.Context(), ws, id, types.NullIDV7{}, documents.Position{}, tx)
			require.ErrorIs(t, errChange, documents.ErrSystemFolder)
			require.ErrorIs(t, i.SetFolderAccess(t.Context(), ws, id, false, nil, &minutes.Bot, tx),
				documents.ErrSystemFolder)
		}
		_, errCreate := i.CreateFolder(t.Context(), ws, types.NewNullIDV7FromIDV7(&root.ID), "Mine", &person, tx)
		require.ErrorIs(t, errCreate, documents.ErrSystemFolder)
	})

	t.Run("its bot shares it, and keeps it", func(t *testing.T) {
		entry := documents.NewEntry{
			Principal: documents.PrincipalUser, ID: types.NewNullIDV7FromIDV7(&person), Level: documents.LevelView,
		}
		require.NoError(t, i.SetFolderAccess(t.Context(), ws, folder.ID, true, []documents.NewEntry{entry},
			&minutes.Bot, tx))
		assert.Equal(t, documents.LevelView, level(person, folder.ID))
		require.NoError(t, i.SetFolderAccess(t.Context(), ws, folder.ID, true, nil, &minutes.Bot, tx))
		assert.Equal(t, documents.LevelNone, level(person, folder.ID))
		assert.Equal(t, documents.LevelManage, level(minutes.Bot, folder.ID))
	})

	t.Run("follows the integration, removed then added again", func(t *testing.T) {
		minutes.Name, minutes.Create = "Notes", false
		require.NoError(t, i.SyncIntegrationFolder(t.Context(), minutes, tx))
		exec(`UPDATE integrations SET removed_at = NOW() WHERE id = $1`, minutes.Integration)
		_, errFolder := i.BotFolder(t.Context(), ws, minutes.Bot)
		require.ErrorIs(t, errFolder, documents.ErrNoIntegrationFolder)
		kept, errFolder := i.GetFolder(t.Context(), ws, folder.ID)
		require.NoError(t, errFolder)
		assert.Equal(t, "Notes", kept.Name)
		exec(`UPDATE integrations SET removed_at = NULL WHERE id = $1`, minutes.Integration)
		minutes.Create = true
		require.NoError(t, i.SyncIntegrationFolder(t.Context(), minutes, tx))
		again, errFolder := i.BotFolder(t.Context(), ws, minutes.Bot)
		require.NoError(t, errFolder)
		assert.Equal(t, folder.ID, again.ID)
	})
}
