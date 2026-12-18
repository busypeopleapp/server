package projectevents_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	eventsMocks "busypeople.tech/server/testhelpers/mocks/internals/projectevents"
)

func getInstance(t *testing.T) (*projectevents.Instance, *eventsMocks.Broker, pgxmock.PgxConnIface) {
	t.Helper()
	dbDriver, _, write := testhelpers.GetTestDB(t)
	b := eventsMocks.NewBroker(t)
	return projectevents.New(b, dbDriver, zap.NewNop()), b, write
}

// expectPublished expects one project event with the given recipients.
func expectPublished(b *eventsMocks.Broker, ws, project types.IDV7, recipients []types.IDV7) {
	b.On("Publish", mock.Anything, broker.ChannelProjects, mock.MatchedBy(func(msg messages.Message) bool {
		e, ok := msg.(*messages.ProjectEvent)
		if !ok || e.WorkspaceID != ws || e.ProjectID != project || e.EventType != "task.updated" ||
			len(e.Recipients) != len(recipients) {
			return false
		}
		for j := range recipients {
			if e.Recipients[j] != recipients[j] {
				return false
			}
		}
		return true
	}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

func TestInstance_Publish(t *testing.T) {
	ws, project := types.NewIDV7Random(), types.NewIDV7Random()
	scope := func(conn pgxmock.PgxConnIface, private bool) {
		conn.ExpectQuery("-- name: SelectProjectLiveScope").WithArgs(project).
			WillReturnRows(conn.NewRows([]string{"workspace", "private"}).AddRow(ws, private))
	}
	audience := func(conn pgxmock.PgxConnIface, users ...types.IDV7) {
		rows := conn.NewRows([]string{"user"})
		for _, u := range users {
			rows.AddRow(u)
		}
		conn.ExpectQuery("-- name: SelectPrivateProjectAudience").WithArgs(project, ws).WillReturnRows(rows)
	}
	begin := func(t *testing.T, conn pgxmock.PgxConnIface) pgxTx {
		t.Helper()
		conn.ExpectBegin()
		tx, err := conn.Begin(t.Context())
		require.NoError(t, err)
		return tx
	}

	t.Run("a public project's event goes to the whole workspace", func(t *testing.T) {
		i, b, conn := getInstance(t)
		tx := begin(t, conn)
		scope(conn, false)
		expectPublished(b, ws, project, nil)
		published := testhelpers.WatchMetric(t, "bp_projectevents_events_published_total", "type", "task.updated")
		require.NoError(t, i.Publish(t.Context(), tx, projectevents.Event{Project: project, Type: "task.updated"}))
		published(1)
	})

	t.Run("a private project's event goes to its audience, and to a removed member", func(t *testing.T) {
		i, b, conn := getInstance(t)
		member, admin, removed := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		tx := begin(t, conn)
		scope(conn, true)
		audience(conn, member, admin)
		expectPublished(b, ws, project, []types.IDV7{member, admin, removed})
		require.NoError(t, i.Publish(t.Context(), tx, projectevents.Event{
			Project: project, Type: "task.updated", Also: []types.IDV7{removed},
		}))
	})

	t.Run("nobody to tell, nothing published", func(t *testing.T) {
		i, _, conn := getInstance(t)
		tx := begin(t, conn)
		scope(conn, true)
		audience(conn)
		require.NoError(t, i.Publish(t.Context(), tx, projectevents.Event{Project: project, Type: "task.updated"}))
	})

	t.Run("an event for some users only skips the audience", func(t *testing.T) {
		i, b, conn := getInstance(t)
		owner := types.NewIDV7Random()
		tx := begin(t, conn)
		scope(conn, true)
		expectPublished(b, ws, project, []types.IDV7{owner})
		require.NoError(t, i.Publish(t.Context(), tx, projectevents.Event{
			Project: project, Type: "task.updated", Only: []types.IDV7{owner},
		}))
	})
}

func TestInstance_PublishGroup(t *testing.T) {
	ws, group := types.NewIDV7Random(), types.NewIDV7Random()
	scope := func(conn pgxmock.PgxConnIface, private bool) {
		conn.ExpectQuery("-- name: SelectProjectGroupLiveScope").WithArgs(group).
			WillReturnRows(conn.NewRows([]string{"workspace", "private"}).AddRow(ws, private))
	}
	audience := func(conn pgxmock.PgxConnIface, users ...types.IDV7) {
		rows := conn.NewRows([]string{"user"})
		for _, u := range users {
			rows.AddRow(u)
		}
		conn.ExpectQuery("-- name: SelectPrivateProjectGroupAudience").WithArgs(group, ws).WillReturnRows(rows)
	}
	published := func(b *eventsMocks.Broker, recipients int) {
		b.On("Publish", mock.Anything, broker.ChannelProjects, mock.MatchedBy(func(msg messages.Message) bool {
			e, ok := msg.(*messages.ProjectGroupEvent)
			return ok && e.WorkspaceID == ws && e.GroupID == group &&
				e.EventType == "project_group.updated" && len(e.Recipients) == recipients
		}), mock.Anything, mock.Anything).Return(types.NewIDV7Random(), nil).Once()
	}
	begin := func(t *testing.T, conn pgxmock.PgxConnIface) pgxTx {
		t.Helper()
		conn.ExpectBegin()
		tx, err := conn.Begin(t.Context())
		require.NoError(t, err)
		return tx
	}
	event := projectevents.GroupEvent{Group: group, Type: "project_group.updated"}

	t.Run("an open group's event goes to the whole workspace", func(t *testing.T) {
		i, b, conn := getInstance(t)
		tx := begin(t, conn)
		scope(conn, false)
		published(b, 0)
		require.NoError(t, i.PublishGroup(t.Context(), tx, event))
	})

	t.Run("a private group's event goes to its members and the workspace admins", func(t *testing.T) {
		i, b, conn := getInstance(t)
		tx := begin(t, conn)
		scope(conn, true)
		audience(conn, types.NewIDV7Random(), types.NewIDV7Random())
		published(b, 2)
		require.NoError(t, i.PublishGroup(t.Context(), tx, event))
	})

	t.Run("nobody to tell, nothing published", func(t *testing.T) {
		i, _, conn := getInstance(t)
		tx := begin(t, conn)
		scope(conn, true)
		audience(conn)
		require.NoError(t, i.PublishGroup(t.Context(), tx, event))
	})
}
