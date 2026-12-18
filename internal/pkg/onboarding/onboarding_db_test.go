package onboarding_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/onboarding"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	onboardingMocks "busypeople.tech/server/testhelpers/mocks/internals/onboarding"
)

const migration = "20261201170000_create_users_onboarding.sql"

// reportedMigration adds the steps the client reports.
const reportedMigration = "20261201210000_add_users_onboarding_reported.sql"

// world is a real database transaction with seeding helpers.
type world struct {
	t  *testing.T
	tx pgx.Tx
}

func (w world) exec(sql string, args ...any) {
	w.t.Helper()
	_, err := w.tx.Exec(context.Background(), sql, args...)
	require.NoError(w.t, err, sql)
}

func (w world) workspace() types.IDV7 {
	ws := types.NewIDV7Random()
	w.exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Setup', $2)`, ws, ws.String())
	return ws
}

func (w world) user(workspaces ...types.IDV7) types.IDV7 {
	id := types.NewIDV7Random()
	w.exec(`INSERT INTO users (id, email, instance_admin, active) VALUES ($1, $2, FALSE, TRUE)`,
		id, id.String()+"@setup.test")
	for _, ws := range workspaces {
		w.exec(`INSERT INTO users_workspaces ("user", workspace, active, added_on) VALUES ($1, $2, TRUE, $3)`,
			id, ws, time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC))
	}
	return id
}

// instance is the checklist on the transaction, calendars on or off,
// nicknames used.
func instance(t *testing.T, tx pgx.Tx, calendarsOn bool) *onboarding.Instance {
	t.Helper()
	return instanceWith(t, tx, calendarsOn, true)
}

// instanceWith is the checklist on the transaction, calendars and
// nicknames on or off.
func instanceWith(t *testing.T, tx pgx.Tx, calendarsOn, nicknames bool) *onboarding.Instance {
	t.Helper()
	settings := onboardingMocks.NewWorkspaceSettings(t)
	settings.On("Bool", mock.Anything, mock.Anything, calendars.WorkspaceEnabled).Return(calendarsOn, nil).Maybe()
	settings.On("Bool", mock.Anything, mock.Anything, workspacesettings.UseNicknames).Return(nicknames, nil).Maybe()
	return onboarding.New(settings, db.NewDB(tx, tx), zap.NewNop())
}

// statuses are a checklist's steps by key.
func statuses(c onboarding.Checklist) map[onboarding.Step]onboarding.StepStatus {
	out := map[onboarding.Step]onboarding.StepStatus{}
	for _, s := range c.Steps {
		out[s.Key] = s.Status
	}
	return out
}

func Test_Onboarding_SQL(t *testing.T) {
	t.Run("members from before the checklist start completed, when they joined", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t)
		w := world{t, tx}
		ws := w.workspace()
		old := w.user(ws)
		if !testhelpers.RunMigration(t, tx, migration) {
			t.Skip("the migration is applied: its backfill is tested while it is not")
		}
		testhelpers.RunMigration(t, tx, reportedMigration)
		newcomer := w.user(ws)

		i := instance(t, tx, true)
		c, err := i.Get(t.Context(), ws, old)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateCompleted, c.State)
		require.NotNil(t, c.CompletedAt)
		assert.True(t, c.CompletedAt.Equal(time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC)))

		c, err = i.Get(t.Context(), ws, newcomer)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateActive, c.State)
		assert.Nil(t, c.CompletedAt)
	})

	t.Run("a nickname completes the profile only when the workspace uses nicknames", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration, reportedMigration)
		w := world{t, tx}
		ws := w.workspace()
		me := w.user(ws)
		w.exec(`INSERT INTO users_names ("user", nickname) VALUES ($1, 'Ada')`, me)
		for nicknames, want := range map[bool]onboarding.StepStatus{true: onboarding.StepDone, false: onboarding.StepTodo} {
			c, err := instanceWith(t, tx, true, nicknames).Get(t.Context(), ws, me)
			require.NoError(t, err)
			assert.Equal(t, want, statuses(c)[onboarding.StepProfile], "nicknames %v", nicknames)
		}
	})

	t.Run("each step is done from what the member did", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration, reportedMigration)
		w := world{t, tx}
		ws := w.workspace()
		me, other := w.user(ws), w.user(ws)
		i := instance(t, tx, true)
		check := func(t *testing.T, step onboarding.Step, want onboarding.StepStatus) {
			t.Helper()
			c, err := i.Get(t.Context(), ws, me)
			require.NoError(t, err)
			assert.Equal(t, want, statuses(c)[step], step)
		}

		// Nothing done yet; projects is done while the workspace has none.
		c, err := i.Get(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Equal(t, map[onboarding.Step]onboarding.StepStatus{
			onboarding.StepProfile: onboarding.StepTodo, onboarding.StepTimeZone: onboarding.StepTodo,
			onboarding.StepEncryption: onboarding.StepTodo, onboarding.StepCalls: onboarding.StepTodo,
			onboarding.StepPalette: onboarding.StepTodo, onboarding.StepProjects: onboarding.StepDone,
			onboarding.StepCalendarApp: onboarding.StepTodo, onboarding.StepHello: onboarding.StepTodo,
		}, statuses(c))
		assert.Equal(t, []onboarding.Step{
			onboarding.StepProfile, onboarding.StepTimeZone, onboarding.StepEncryption, onboarding.StepCalls,
			onboarding.StepPalette, onboarding.StepProjects, onboarding.StepCalendarApp, onboarding.StepHello,
		}, func() []onboarding.Step {
			var keys []onboarding.Step
			for _, s := range c.Steps {
				keys = append(keys, s.Key)
			}
			return keys
		}(), "in order")

		// profile: a first name alone is not enough, a nickname is.
		w.exec(`INSERT INTO users_names ("user", first_name) VALUES ($1, 'Ada')`, me)
		check(t, onboarding.StepProfile, onboarding.StepTodo)
		w.exec(`UPDATE users_names SET last_name = 'Lovelace' WHERE "user" = $1`, me)
		check(t, onboarding.StepProfile, onboarding.StepDone)

		w.exec(`UPDATE users SET time_zone = 'Europe/Paris' WHERE id = $1`, me)
		check(t, onboarding.StepTimeZone, onboarding.StepDone)

		// encryption: an identity, and an active device.
		w.exec(`INSERT INTO e2ee_identities ("user", signing_key) VALUES ($1, $2)`, me, make([]byte, 32))
		check(t, onboarding.StepEncryption, onboarding.StepTodo)
		w.exec(`INSERT INTO e2ee_devices (id, "user", name, credential, signature, identity_version)
			VALUES ($1, $2, 'laptop', '\x01', '\x01', 1)`, types.NewIDV7Random(), me)
		check(t, onboarding.StepEncryption, onboarding.StepDone)

		// calls and palette: reported by the client, each on its own; no
		// other step is.
		_, err = i.Done(t.Context(), ws, me, onboarding.StepHello)
		require.ErrorIs(t, err, onboarding.ErrNotReported)
		_, err = i.Done(t.Context(), ws, me, "nope")
		require.ErrorIs(t, err, onboarding.ErrUnknownStep)
		c, err = i.Done(t.Context(), ws, me, onboarding.StepCalls)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StepDone, statuses(c)[onboarding.StepCalls])
		assert.Equal(t, onboarding.StepTodo, statuses(c)[onboarding.StepPalette])
		c, err = i.Done(t.Context(), ws, me, onboarding.StepPalette)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StepDone, statuses(c)[onboarding.StepPalette])
		assert.Equal(t, onboarding.StepDone, statuses(c)[onboarding.StepCalls], "still done")
		for _, step := range c.Steps {
			if step.Key == onboarding.StepCalls || step.Key == onboarding.StepPalette {
				assert.NotNil(t, step.DoneAt, step.Key)
			}
		}

		// projects: once the workspace has one, being a member of one.
		project := types.NewIDV7Random()
		w.exec(`INSERT INTO projects (id, name, workspace, slug) VALUES ($1, 'Web', $2, 'web')`, project, ws)
		check(t, onboarding.StepProjects, onboarding.StepTodo)
		w.exec(`INSERT INTO users_projects ("user", project) VALUES ($1, $2)`, me, project)
		check(t, onboarding.StepProjects, onboarding.StepDone)

		// calendar_app: an app password (or an .ics feed).
		w.exec(`INSERT INTO calendars_app_passwords (workspace, id, "user", name, token_hash)
			VALUES ($1, $2, $3, 'phone', $4)`, ws, types.NewIDV7Random(), me, []byte{1})
		check(t, onboarding.StepCalendarApp, onboarding.StepDone)

		// hello: a private channel does not count, a public one does.
		channel := func(visibility string) types.IDV7 {
			id := types.NewIDV7Random()
			var epoch *int64
			if visibility == "private" {
				epoch = new(int64(0))
			}
			w.exec(`INSERT INTO chats (id, workspace, kind, visibility, name, mls_epoch)
				VALUES ($1, $2, 'channel', $3, $4, $5)`, id, ws, visibility, id.String(), epoch)
			return id
		}
		post := func(chat, author types.IDV7) {
			w.exec(`INSERT INTO chats_messages (workspace, id, chat, seq, kind, author, mentions)
				VALUES ($1, $2, $3, 1, 'text', $4, '{}')`, ws, types.NewIDV7Random(), chat, author)
		}
		post(channel("private"), me)
		post(channel("public"), other)
		check(t, onboarding.StepHello, onboarding.StepTodo)
		post(channel("public"), me)
		check(t, onboarding.StepHello, onboarding.StepDone)

		c, err = i.Get(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateCompleted, c.State, "every step done")
	})

	t.Run("the calendar step is left out while calendars are off", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration, reportedMigration)
		w := world{t, tx}
		ws := w.workspace()
		me := w.user(ws)
		c, err := instance(t, tx, false).Get(t.Context(), ws, me)
		require.NoError(t, err)
		assert.NotContains(t, statuses(c), onboarding.StepCalendarApp)
		assert.Len(t, c.Steps, 7)
	})

	t.Run("skip, unskip, dismiss and undismiss; completed by done and skipped steps", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration, reportedMigration)
		w := world{t, tx}
		ws := w.workspace()
		me := w.user(ws)
		i := instance(t, tx, false)
		ctx := t.Context()

		_, err := i.Skip(ctx, ws, me, "nope", true)
		require.ErrorIs(t, err, onboarding.ErrUnknownStep)

		c, err := i.Skip(ctx, ws, me, onboarding.StepHello, true)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StepSkipped, statuses(c)[onboarding.StepHello])
		c, err = i.Skip(ctx, ws, me, onboarding.StepHello, false)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StepTodo, statuses(c)[onboarding.StepHello])

		// A step done stays done.
		c, err = i.Skip(ctx, ws, me, onboarding.StepProjects, true)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StepDone, statuses(c)[onboarding.StepProjects])

		c, err = i.Dismiss(ctx, ws, me, true)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateDismissed, c.State)
		require.NotNil(t, c.DismissedAt)
		c, err = i.Dismiss(ctx, ws, me, false)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateActive, c.State)
		assert.Nil(t, c.DismissedAt)

		// Done: profile, calls (reported); skipped: the rest. projects is done
		// (no project).
		w.exec(`INSERT INTO users_names ("user", nickname) VALUES ($1, 'ada')`, me)
		c, err = i.Done(ctx, ws, me, onboarding.StepCalls)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateActive, c.State)
		for _, step := range []onboarding.Step{
			onboarding.StepTimeZone, onboarding.StepEncryption, onboarding.StepPalette, onboarding.StepHello,
		} {
			c, err = i.Skip(ctx, ws, me, step, true)
			require.NoError(t, err)
		}
		assert.Equal(t, onboarding.StateCompleted, c.State)
		completedAt := c.CompletedAt
		require.NotNil(t, completedAt)

		// Completed stays completed, at the same time, a step brought back.
		c, err = i.Skip(ctx, ws, me, onboarding.StepHello, false)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateCompleted, c.State)
		assert.True(t, c.CompletedAt.Equal(*completedAt))
	})

	t.Run("the checklists of two workspaces are independent", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration, reportedMigration)
		w := world{t, tx}
		a, b := w.workspace(), w.workspace()
		me := w.user(a, b)
		i := instance(t, tx, false)

		_, err := i.Skip(t.Context(), a, me, onboarding.StepHello, true)
		require.NoError(t, err)
		_, err = i.Dismiss(t.Context(), a, me, true)
		require.NoError(t, err)

		c, err := i.Get(t.Context(), b, me)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateActive, c.State)
		assert.Equal(t, onboarding.StepTodo, statuses(c)[onboarding.StepHello])
	})

	t.Run("a reset starts it over, as for a new member, reported steps too", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration, reportedMigration)
		w := world{t, tx}
		ws := w.workspace()
		me := w.user(ws)
		i := instance(t, tx, false)
		ctx := t.Context()
		_, err := i.Done(ctx, ws, me, onboarding.StepCalls)
		require.NoError(t, err)
		_, err = i.Done(ctx, ws, me, onboarding.StepPalette)
		require.NoError(t, err)
		_, err = i.Skip(ctx, ws, me, onboarding.StepHello, true)
		require.NoError(t, err)
		_, err = i.Dismiss(ctx, ws, me, true)
		require.NoError(t, err)

		c, err := i.Reset(ctx, ws, me)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateActive, c.State)
		assert.Nil(t, c.DismissedAt)
		assert.Nil(t, c.CompletedAt)
		assert.Equal(t, onboarding.StepTodo, statuses(c)[onboarding.StepCalls])
		assert.Equal(t, onboarding.StepTodo, statuses(c)[onboarding.StepPalette])
		assert.Equal(t, onboarding.StepTodo, statuses(c)[onboarding.StepHello])
	})

	t.Run("a member from before the checklist resets it too", func(t *testing.T) {
		tx := testhelpers.RealDBTx(t, migration, reportedMigration)
		w := world{t, tx}
		ws := w.workspace()
		me := w.user(ws)
		w.exec(`INSERT INTO users_onboarding ("user", workspace, completed_at) VALUES ($1, $2, NOW())`, me, ws)
		i := instance(t, tx, false)
		c, err := i.Get(t.Context(), ws, me)
		require.NoError(t, err)
		require.Equal(t, onboarding.StateCompleted, c.State)
		c, err = i.Reset(t.Context(), ws, me)
		require.NoError(t, err)
		assert.Equal(t, onboarding.StateActive, c.State)
	})
}
