package pulse_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/pulse"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	pulseMocks "busypeople.tech/server/testhelpers/mocks/internals/pulse"
)

// world is a real database transaction with seeding helpers.
type world struct {
	t  *testing.T
	tx pgx.Tx
	ws types.IDV7
}

func (w world) exec(sql string, args ...any) {
	w.t.Helper()
	_, err := w.tx.Exec(context.Background(), sql, args...)
	require.NoError(w.t, err, sql)
}

// member adds a member who joined at `joined`.
func (w world) member(joined time.Time, nickname string) types.IDV7 {
	id := types.NewIDV7Random()
	w.exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		id, id.String()+"@pulse.test")
	w.exec(`INSERT INTO users_workspaces ("user", workspace, active, added_on) VALUES ($1, $2, TRUE, $3)`,
		id, w.ws, joined)
	if nickname != "" {
		w.exec(`INSERT INTO users_names ("user", nickname) VALUES ($1, $2)`, id, nickname)
	}
	return id
}

// activity records a project activity at `at`.
func (w world) activity(at time.Time, actor, project types.IDV7, subject string, subjectID types.IDV7,
	action string, details *string,
) {
	w.exec(`INSERT INTO projects_activities (id, "user", project, subject, subject_id, action, created_at, details)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		types.NewIDV7Random(), actor, project, subject, subjectID, action, at, details)
}

func Test_Instance_Feed_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261201190000_add_pulse_indexes.sql")
	w := world{t: t, tx: tx, ws: types.NewIDV7Random()}
	w.exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Pulse', $2)`, w.ws, w.ws.String())
	base := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	at := func(hours int) time.Time { return base.Add(time.Duration(hours) * time.Hour) }

	me := w.member(at(0), "me")
	ada := w.member(at(1), "Ada")

	mine, theirs := types.NewIDV7Random(), types.NewIDV7Random()
	w.exec(`INSERT INTO projects (id, name, workspace, slug) VALUES ($1, 'Web', $2, 'web'), ($3, 'Ops', $2, 'ops')`,
		mine, w.ws, theirs)
	w.exec(`INSERT INTO users_projects ("user", project) VALUES ($1, $2), ($3, $2), ($3, $4)`, me, mine, ada, theirs)
	task, hidden, milestone := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	w.exec(`INSERT INTO tasks (id, project, workspace, number, name, position) VALUES ($1, $2, $3, 7, 'Specs', 0),
		($4, $5, $3, 8, 'Hidden', 0)`, task, mine, w.ws, hidden, theirs)
	w.exec(`INSERT INTO projects_milestones (id, project, name) VALUES ($1, $2, 'Beta')`, milestone, mine)

	w.activity(at(2), ada, mine, "task", task, "create", nil)
	w.activity(at(3), ada, mine, "task", task, "complete", nil)
	w.activity(at(4), me, mine, "task", task, "complete", new("reopened"))
	w.activity(at(5), me, mine, "task", task, "update", new("status")) // not an event of Pulse
	w.activity(at(6), me, mine, "sprint", mine, "complete", new("2"))
	w.activity(at(6), me, mine, "sprint", mine, "create", new("3"))
	w.activity(at(7), me, mine, "milestone", milestone, "complete", nil)
	w.activity(at(8), me, mine, "milestone", milestone, "complete", new("reopened")) // not an event
	w.activity(at(9), ada, theirs, "task", hidden, "create", nil)                    // another project

	// page adds a page created at `created`, shared with the workspace's
	// members unless restricted.
	page := func(name string, created time.Time, restricted bool) types.IDV7 {
		id := types.NewIDV7Random()
		w.exec(`INSERT INTO documents (id, name, workspace, profile, restricted, created_by, created_at)
			VALUES ($1, $2, $3, 'page', $4, $5, $6)`, id, name, w.ws, restricted, ada, created)
		if !restricted {
			w.exec(`INSERT INTO documents_acl (workspace, document, principal, level)
				VALUES ($1, $2, 'workspace_members', 'view')`, w.ws, id)
		}
		return id
	}
	handbook := page("Handbook", at(10), false)
	secret := page("Secret", at(11), true)
	w.exec(`INSERT INTO documents_approvals (document, version, "user", decision, created_at)
		VALUES ($1, 1, $2, 'approved', $3), ($4, 1, $2, 'approved', $5)`, handbook, me, at(12), secret, at(13))

	cleo := types.NewIDV7Random()
	for _, id := range []types.IDV7{handbook, secret} {
		w.exec(`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, 1, '{}')`,
			types.NewIDV7Random(), id)
		w.exec(`INSERT INTO documents_guests_approvals (document, version, guest, name, email, created_at)
			VALUES ($1, 1, $2, 'Cleo', 'cleo@e.co', $3)`, id, cleo, at(14))
		w.exec(`INSERT INTO documents_guests_approvals (document, version, guest, name, email, decision, created_at)
			VALUES ($1, 1, $2, 'Dan', 'dan@e.co', 'changes_requested', $3)`, id, types.NewIDV7Random(), at(14))
	}

	docs := pulseMocks.NewDocuments(t)
	docs.On("PageFilter", mock.Anything, w.ws, documents.Viewer{User: me}).
		Return(documents.PageFilter{Viewer: me}, nil)
	nicknames := pulseMocks.NewWorkspaceSettings(t)
	nicknames.On("Bool", mock.Anything, w.ws, workspacesettings.UseNicknames).Return(true, nil)
	i := pulse.New(docs, nicknames, db.NewDB(tx, tx), passThrough(t), zaptest.NewLogger(t))
	feed := func(t *testing.T, since *time.Time, limit, offset int32) ([]pulse.Event, int64) {
		t.Helper()
		events, total, err := i.Feed(t.Context(), pulse.FeedParams{
			Workspace: w.ws, Viewer: documents.Viewer{User: me}, Since: since, Limit: limit, Offset: offset,
		})
		require.NoError(t, err)
		return events, total
	}
	types := func(events []pulse.Event) []pulse.EventType {
		out := make([]pulse.EventType, 0, len(events))
		for _, e := range events {
			out = append(out, e.Type)
		}
		return out
	}

	t.Run("each type, newest first; another project and a restricted page hidden", func(t *testing.T) {
		events, total := feed(t, nil, 100, 0)
		assert.Equal(t, []pulse.EventType{
			pulse.PagePublished, pulse.PagePublished, pulse.PageCreated, pulse.MilestoneCompleted,
			pulse.SprintStarted, pulse.SprintClosed, pulse.TaskReopened, pulse.TaskCompleted, pulse.TaskCreated,
			pulse.MemberJoined, pulse.MemberJoined,
		}, types(events))
		assert.Equal(t, int64(11), total)

		assert.Equal(t, &pulse.Guest{ID: cleo, Name: "Cleo"}, events[0].Guest)
		assert.Nil(t, events[0].Actor)
		assert.Equal(t, me, *events[1].Actor)
		assert.Nil(t, events[1].Guest)
		assert.NotEqual(t, events[0].ID, events[1].ID)

		created := events[8]
		require.NotNil(t, created.Project)
		assert.Equal(t, "web", created.Project.Slug)
		assert.Equal(t, pulse.Target{Kind: pulse.TargetTask, ID: &task, Name: "Specs", Number: 7}, created.Target)
		assert.Equal(t, ada, *created.Actor)

		started := events[4]
		assert.Equal(t, pulse.Target{Kind: pulse.TargetSprint, Number: 3}, started.Target)

		assert.Nil(t, events[0].Project, "pages are outside projects")
		assert.Equal(t, "Handbook", events[0].Target.Name)
		assert.Equal(t, "Ada", events[9].Target.Name, "a member by their display name")
	})

	t.Run("a workspace without nicknames names members otherwise", func(t *testing.T) {
		off := pulseMocks.NewWorkspaceSettings(t)
		off.On("Bool", mock.Anything, w.ws, workspacesettings.UseNicknames).Return(false, nil)
		events, _, err := pulse.New(docs, off, db.NewDB(tx, tx), passThrough(t), zaptest.NewLogger(t)).
			Feed(t.Context(), pulse.FeedParams{Workspace: w.ws, Viewer: documents.Viewer{User: me}, Limit: 100})
		require.NoError(t, err)
		assert.Equal(t, ada.String()+"@pulse.test", events[9].Target.Name, "their email, without other names")
	})

	t.Run("since, and pages", func(t *testing.T) {
		since := at(6)
		events, total := feed(t, &since, 100, 0)
		assert.Equal(t, []pulse.EventType{pulse.PagePublished, pulse.PagePublished, pulse.PageCreated,
			pulse.MilestoneCompleted},
			types(events))
		assert.Equal(t, int64(4), total)

		events, total = feed(t, nil, 2, 3)
		assert.Equal(t, []pulse.EventType{pulse.MilestoneCompleted, pulse.SprintStarted}, types(events))
		assert.Equal(t, int64(11), total)
	})

	t.Run("what a member erased from the workspace did stays, without its author", func(t *testing.T) {
		w.exec(`UPDATE projects_activities SET "user" = NULL WHERE project = $1 AND "user" = $2`, mine, ada)
		events, total := feed(t, nil, 100, 0)
		assert.Equal(t, int64(11), total)
		assert.Equal(t, pulse.TaskCreated, events[8].Type)
		assert.Nil(t, events[8].Actor)
		assert.Equal(t, "Specs", events[8].Target.Name)
	})
}

// passThrough is a cache that always loads, through JSON as the store does.
func passThrough(t *testing.T) *cachestoreMocks.Storer {
	t.Helper()
	store := cachestoreMocks.NewStorer(t)
	store.On("Once", mock.Anything, mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, "pulse:feed:")
	}), mock.Anything, pulse.FeedCacheTTL, mock.Anything).
		Return(nil).Run(func(args mock.Arguments) {
		fn, ok := args.Get(4).(cachestore.OnceFn)
		require.True(t, ok)
		v, err := fn(t.Context())
		require.NoError(t, err)
		data, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(data, args.Get(2)))
	}).Maybe()
	return store
}
