package documents_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_ApproveAsGuest_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ctx := t.Context()
	insert := func(query string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	ws, page, ann := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	insert(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Acme', $2)`, ws, ws.String())
	insert(
		`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		ann,
		ann.String()+"@example.com",
	)
	insert(`INSERT INTO documents (id, workspace, profile, name) VALUES ($1, $2, 'page', 'Contract')`, page, ws)
	insert(`INSERT INTO documents_owners (document, "user") VALUES ($1, $2)`, page, ann)
	version := func(n int) {
		t.Helper()
		insert(`INSERT INTO documents_versions (id, document, version, diff) VALUES ($1, $2, $3, '{}')`,
			types.NewIDV7Random(), page, n)
	}
	version(1)
	i, m := getInstanceWithDB(t, db.NewDB(tx, tx))
	allowed := true
	m.wsSettings.EXPECT().Bool(mock.Anything, ws, documents.WorkspaceApprovals).
		RunAndReturn(func(context.Context, types.IDV7, workspacesettings.Key) (bool, error) { return allowed, nil }).
		Maybe()
	var notified []notifications.NotifyParams
	m.notifs.On("Notify", mock.Anything, mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		p, _ := args.Get(2).(notifications.NotifyParams)
		notified = append(notified, p)
	}).Return(nil, nil)
	guest := documents.ApprovalGuest{ID: types.NewIDV7Random(), Name: "Cleo", Email: "cleo@example.com"}
	decision := repository.DocumentApprovalDecisionApproved
	approve := func(version int32, note string) (documents.Approval, error) {
		return i.ApproveAsGuest(ctx, documents.ApproveAsGuestParams{
			Workspace: ws, Document: page, Version: version, Guest: guest, Decision: decision, Note: &note,
		})
	}

	own, open, err := i.GuestApproval(ctx, ws, page, 1, guest.ID)
	require.NoError(t, err)
	assert.Nil(t, own)
	assert.True(t, open)

	expectLive(m, documents.EventApprovalsChanged)
	expectLive(m, documents.EventApprovalsChanged)
	_, err = approve(1, "Fine")
	require.NoError(t, err)
	a, err := approve(1, "Fine by me")
	require.NoError(t, err)
	assert.Equal(t, &guest, a.Guest)
	var change integrationevents.Change
	for _, c := range m.integrations.Calls {
		if got, ok := c.Arguments.Get(2).(integrationevents.Change); ok && got.Type == integrationevents.PageApproved {
			change = got
		}
	}
	assert.True(t, change.NoActor, "not the member whose browser they may use")
	assert.Equal(t, page, change.Object)
	told, err := json.Marshal(change.Data)
	require.NoError(t, err)
	assert.Contains(t, string(told), `"name":"Cleo"`)
	assert.Contains(t, string(told), `"user":null`)
	assert.NotContains(t, string(told), "cleo@example.com")
	require.Len(t, notified, 2)
	assert.Equal(t, []types.IDV7{ann}, notified[0].Users)
	assert.Nil(t, notified[0].Actor)
	assert.Equal(t, notified[0].Key, notified[1].Key, "approving again refreshes the notification")
	var data map[string]any
	require.NoError(t, json.Unmarshal(notified[0].Data, &data))
	assert.Equal(t, map[string]any{"id": guest.ID.String(), "name": "Cleo"}, data["guest"], "without the email")

	all, err := i.Approvals(ctx, page, 1)
	require.NoError(t, err)
	require.Len(t, all, 1, "one approval per guest and version")
	assert.Equal(t, "Fine by me", *all[0].Note)
	own, _, err = i.GuestApproval(ctx, ws, page, 1, types.NewIDV7Random())
	require.NoError(t, err)
	assert.Nil(t, own, "another guest's")

	// Another decision replaces it; the integrations are not told.
	changes := len(m.integrations.Calls)
	expectLive(m, documents.EventApprovalsChanged)
	decision = repository.DocumentApprovalDecisionChangesRequested
	_, err = approve(1, "The dates are wrong")
	require.NoError(t, err)
	assert.Len(t, m.integrations.Calls, changes)
	require.Len(t, notified, 3)
	assert.Equal(t, notified[0].Key, notified[2].Key)
	assert.Contains(t, string(notified[2].Data), `"decision":"changes_requested"`)
	own, _, err = i.GuestApproval(ctx, ws, page, 1, guest.ID)
	require.NoError(t, err)
	assert.Equal(t, decision, own.Decision)
	assert.Equal(t, "The dates are wrong", *own.Note)
	decision = "refused"
	_, err = approve(1, "No")
	require.ErrorIs(t, err, documents.ErrInvalidDecision)
	decision = repository.DocumentApprovalDecisionApproved

	_, err = approve(1, strings.Repeat("é", documents.MaxApprovalNote+1))
	require.ErrorIs(t, err, documents.ErrInvalidDecision)
	version(2)
	_, err = approve(1, "Late")
	require.ErrorIs(t, err, documents.ErrNotLatestVersion)

	allowed = false
	_, err = approve(2, "Off")
	require.ErrorIs(t, err, documents.ErrNotAllowed)
	own, open, err = i.GuestApproval(ctx, ws, page, 1, guest.ID)
	require.NoError(t, err)
	assert.NotNil(t, own)
	assert.False(t, open)

	allowed = true
	insert(`UPDATE documents SET trashed_at = NOW() WHERE id = $1`, page)
	_, err = approve(2, "Gone")
	require.ErrorIs(t, err, documents.ErrTrashed)
}
