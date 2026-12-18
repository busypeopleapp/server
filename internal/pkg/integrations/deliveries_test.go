package integrations_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

// hookURL is the webhook of the tests' integrations.
const hookURL = "https://bot.example/hook"

// claimColumns are the columns of a delivery claimed.
var claimColumns = []string{"event", "integration", "attempts", "created_at", "event_type", "payload"}

// webhookColumns are the columns of integrations_webhooks.
var webhookColumns = []string{"integration", "failing_since", "paused_at", "probe_at", "updated_at"}

// withHook is an integration with a webhook.
func withHook(ws types.IDV7) row {
	m := testManifest()
	m.WebhookURL = hookURL
	return newRow(ws, m)
}

// signingSecret is the signing secret the integration got at its setup.
func signingSecret(r row) string {
	mac := hmac.New(sha256.New, []byte("sensitive key"))
	mac.Write([]byte("integration-signing:" + r.id.String() + ":1"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// timeAround matches a time within a minute of want.
type timeAround struct {
	want time.Time
	by   time.Duration
}

// Match implements pgxmock.Argument.
func (a timeAround) Match(v any) bool {
	t, ok := v.(time.Time)
	if !ok {
		return false
	}
	by := a.by
	if by == 0 {
		by = time.Minute
	}
	return t.After(a.want.Add(-by)) && t.Before(a.want.Add(by))
}

// expectClaim expects a round without probes claiming deliveries.
func (m *mocks) expectClaim(rows *pgxmock.Rows) {
	m.write.ExpectQuery("-- name: ClaimIntegrationProbes").
		WithArgs(timeAround{want: time.Now().Add(integrations.ProbeInterval)}, int32(16)).
		WillReturnRows(pgxmock.NewRows([]string{"integration"}))
	m.write.ExpectQuery("-- name: ClaimIntegrationDeliveries").
		WithArgs(pgxmock.AnyArg(), []types.IDV7{}, int32(200), int32(2), int32(16)).
		WillReturnRows(rows)
}

// claimedRow is a delivery claimed for an integration.
func claimedRow(r row, event types.IDV7, attempts int32, created time.Time) *pgxmock.Rows {
	return pgxmock.NewRows(claimColumns).
		AddRow(event, r.id, attempts, created, "task.created", []byte(`{"id":"`+event.String()+`"}`))
}

// webhookRow is an integration's webhook row, paused when paused.
func webhookRow(r row, paused bool) *pgxmock.Rows {
	var pausedAt pgtype.Timestamptz
	if paused {
		pausedAt = db.FromTime(time.Now().Add(-time.Hour))
	}
	return pgxmock.NewRows(webhookColumns).
		AddRow(r.id, db.FromTime(time.Now().Add(-25*time.Hour)), pausedAt, pgtype.Timestamptz{}, time.Now())
}

func Test_Instance_DeliverOnce(t *testing.T) {
	ws := types.NewIDV7Random()

	t.Run("nothing due", func(t *testing.T) {
		i, m := getInstance(t)
		m.expectClaim(pgxmock.NewRows(claimColumns))
		assert.Equal(t, 0, i.DeliverOnce(t.Context()))
	})

	t.Run("delivered, signed", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		event := types.NewIDV7Random()
		m.expectClaim(claimedRow(r, event, 0, time.Now()))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.expectAvailable(ws)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowPrivateWebhooks).
			Return(false, nil).
			Once()
		body := []byte(`{"id":"` + event.String() + `"}`)
		var sent http.Header
		m.sender.On("Send", mock.Anything, hookURL, mock.Anything, body, integrations.ReachPublic).
			Run(func(args mock.Arguments) { sent = args.Get(2).(http.Header) }).
			Return(http.StatusNoContent, nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: SetIntegrationDeliveryDone").WithArgs(int32(204), event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: ClearIntegrationWebhook").WithArgs(r.id).
			WillReturnRows(pgxmock.NewRows(webhookColumns))
		m.write.ExpectCommit()

		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
		require.NotNil(t, sent)
		assert.Equal(t, "task.created", sent.Get(integrations.HeaderEvent))
		assert.Equal(t, event.String(), sent.Get(integrations.HeaderEventID))
		assert.Equal(t, r.id.String(), sent.Get(integrations.HeaderInstallation))
		assert.Equal(t, "application/json", sent.Get("Content-Type"))
		ts, err := strconv.ParseInt(sent.Get(integrations.HeaderTimestamp), 10, 64)
		require.NoError(t, err)
		assert.InDelta(t, time.Now().Unix(), ts, 5)
		assert.Regexp(t, `^v1=[0-9a-f]{64}$`, sent.Get(integrations.HeaderSignature))
		assert.Equal(t, integrations.SignWebhook(signingSecret(r), ts, body), sent.Get(integrations.HeaderSignature))
	})

	t.Run("failed, retried later", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		event := types.NewIDV7Random()
		m.expectClaim(claimedRow(r, event, 2, time.Now().Add(-time.Hour)))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.expectAvailable(ws)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowPrivateWebhooks).
			Return(false, nil).
			Once()
		m.sender.On("Send", mock.Anything, hookURL, mock.Anything, mock.Anything, integrations.ReachPublic).
			Return(http.StatusInternalServerError, nil).Once()
		// The third failure waits 2 minutes, give or take 20%.
		m.write.ExpectExec("-- name: SetIntegrationDeliveryFailed").
			WithArgs(db.FromInt4(500), db.FromString("answered 500"),
				timeAround{want: time.Now().Add(2 * time.Minute), by: 25 * time.Second}, event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetIntegrationWebhookFailing").WithArgs(r.id).WillReturnRows(webhookRow(r, false))
		m.write.ExpectQuery("-- name: PauseIntegrationWebhook").
			WithArgs(pgxmock.AnyArg(), r.id, timeAround{want: time.Now().Add(-integrations.PauseAfter)}).
			WillReturnRows(pgxmock.NewRows(webhookColumns))
		m.write.ExpectCommit()
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
	})

	t.Run("a day of failures pauses the webhook and tells the admins", func(t *testing.T) {
		i, m := getInstance(t)
		admin := types.NewIDV7Random()
		r := withHook(ws)
		event := types.NewIDV7Random()
		m.expectClaim(claimedRow(r, event, 30, time.Now().Add(-23*time.Hour)))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.expectAvailable(ws)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowPrivateWebhooks).
			Return(false, nil).
			Once()
		m.sender.On("Send", mock.Anything, hookURL, mock.Anything, mock.Anything, integrations.ReachPublic).
			Return(0, errors.New("connection refused")).Once()
		m.write.ExpectExec("-- name: SetIntegrationDeliveryFailed").
			WithArgs(pgtype.Int4{}, db.FromString("connection refused"), pgxmock.AnyArg(), event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetIntegrationWebhookFailing").WithArgs(r.id).WillReturnRows(webhookRow(r, false))
		m.write.ExpectQuery("-- name: PauseIntegrationWebhook").
			WithArgs(timeAround{want: time.Now().Add(integrations.ProbeInterval)}, r.id, pgxmock.AnyArg()).
			WillReturnRows(webhookRow(r, true))
		m.expectNotify(ws, integrations.NotificationWebhooksPaused, admin)
		m.expectChanged(admin)
		m.write.ExpectCommit()
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
	})

	t.Run("failing past the retry window, dropped", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		event := types.NewIDV7Random()
		m.expectClaim(claimedRow(r, event, 30, time.Now().Add(-25*time.Hour)))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.expectAvailable(ws)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowPrivateWebhooks).
			Return(true, nil).
			Once()
		m.sender.On("Send", mock.Anything, hookURL, mock.Anything, mock.Anything, integrations.ReachPrivate).
			Return(http.StatusBadGateway, nil).Once()
		m.write.ExpectExec("-- name: DropIntegrationDelivery").
			WithArgs("expired", true, db.FromInt4(502), db.FromString("answered 502"), event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SetIntegrationWebhookFailing").WithArgs(r.id).WillReturnRows(webhookRow(r, false))
		m.write.ExpectQuery("-- name: PauseIntegrationWebhook").WithArgs(pgxmock.AnyArg(), r.id, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(webhookColumns))
		m.write.ExpectCommit()
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
	})

	t.Run("integrations off, postponed without an attempt", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		event := types.NewIDV7Random()
		m.expectClaim(claimedRow(r, event, 0, time.Now()))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsEnabled).
			Return(false, nil).Once()
		m.write.ExpectExec("-- name: PostponeIntegrationDelivery").
			WithArgs(timeAround{want: time.Now().Add(5 * time.Minute)}, event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
		m.sender.AssertNotCalled(t, "Send", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("a removed integration's deliveries are dropped", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		r.removedAt = time.Now()
		event := types.NewIDV7Random()
		m.expectClaim(claimedRow(r, event, 0, time.Now()))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.write.ExpectExec("-- name: DropIntegrationDelivery").
			WithArgs("removed", false, pgtype.Int4{}, pgtype.Text{}, event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
	})

	t.Run("a removed integration still gets installation.deleted", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		r.removedAt = time.Now()
		event := types.NewIDV7Random()
		m.expectClaim(pgxmock.NewRows(claimColumns).
			AddRow(event, r.id, int32(0), time.Now(), "installation.deleted", []byte(`{}`)))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowPrivateWebhooks).
			Return(false, nil).
			Once()
		m.sender.On("Send", mock.Anything, hookURL, mock.MatchedBy(func(h http.Header) bool {
			return h.Get(integrations.HeaderEvent) == "installation.deleted"
		}), mock.Anything, integrations.ReachPublic).Return(http.StatusOK, nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: SetIntegrationDeliveryDone").WithArgs(int32(200), event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: ClearIntegrationWebhook").WithArgs(r.id).
			WillReturnRows(pgxmock.NewRows(webhookColumns))
		m.write.ExpectCommit()
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
	})

	t.Run("a webhook no longer in the manifest", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow(ws, testManifest())
		event := types.NewIDV7Random()
		m.expectClaim(claimedRow(r, event, 0, time.Now()))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.write.ExpectExec("-- name: DropIntegrationDelivery").
			WithArgs("no_webhook", false, pgtype.Int4{}, pgtype.Text{}, event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
	})

	t.Run("a probe answered resumes the webhook", func(t *testing.T) {
		i, m := getInstance(t)
		admin := types.NewIDV7Random()
		r := withHook(ws)
		event := types.NewIDV7Random()
		// The probe's send runs while the round claims the other
		// deliveries.
		m.write.MatchExpectationsInOrder(false)
		m.write.ExpectQuery("-- name: ClaimIntegrationProbes").WithArgs(pgxmock.AnyArg(), int32(16)).
			WillReturnRows(pgxmock.NewRows([]string{"integration"}).AddRow(r.id))
		m.write.ExpectQuery("-- name: SelectOldestPendingDelivery").WithArgs(r.id).
			WillReturnRows(claimedRow(r, event, 40, time.Now().Add(-20*time.Hour)))
		m.write.ExpectQuery("-- name: ClaimIntegrationDeliveries").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), int32(200), int32(2), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(claimColumns))
		m.write.ExpectQuery("-- name: SelectIntegrationByID").WithArgs(r.id).WillReturnRows(r.rows())
		m.expectAvailable(ws)
		m.settings.On("GetBool", mock.Anything, integrations.SettingsCategory, integrations.SettingsAllowPrivateWebhooks).
			Return(false, nil).
			Once()
		m.sender.On("Send", mock.Anything, hookURL, mock.Anything, mock.Anything, integrations.ReachPublic).
			Return(http.StatusOK, nil).Once()
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: SetIntegrationDeliveryDone").WithArgs(int32(200), event).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: ClearIntegrationWebhook").WithArgs(r.id).WillReturnRows(webhookRow(r, true))
		m.write.ExpectExec("-- name: RescheduleIntegrationDeliveries").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 12))
		m.expectChanged(admin)
		m.write.ExpectCommit()
		assert.Equal(t, 1, i.DeliverOnce(t.Context()))
	})
}

func Test_Instance_ResumeWebhooks(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("resumes a paused webhook", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectQuery("-- name: ClearIntegrationWebhook").WithArgs(r.id).WillReturnRows(webhookRow(r, true))
		m.write.ExpectExec("-- name: RescheduleIntegrationDeliveries").WithArgs(r.id).
			WillReturnResult(pgxmock.NewResult("UPDATE", 3))
		m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
		m.expectChanged(admin)
		m.write.ExpectCommit()
		in, err := i.ResumeWebhooks(t.Context(), ws, r.id, admin)
		require.NoError(t, err)
		assert.Equal(t, r.id, in.ID)
	})

	t.Run("a failing webhook not paused yet", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectQuery("-- name: ClearIntegrationWebhook").WithArgs(r.id).WillReturnRows(webhookRow(r, false))
		m.write.ExpectRollback()
		_, err := i.ResumeWebhooks(t.Context(), ws, r.id, admin)
		require.ErrorIs(t, err, integrations.ErrWebhooksNotPaused)
	})

	t.Run("a healthy webhook", func(t *testing.T) {
		i, m := getInstance(t)
		r := withHook(ws)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectIntegrationForUpdate").WithArgs(r.id, ws).WillReturnRows(r.rows())
		m.write.ExpectQuery("-- name: ClearIntegrationWebhook").WithArgs(r.id).
			WillReturnRows(pgxmock.NewRows(webhookColumns))
		m.write.ExpectRollback()
		_, err := i.ResumeWebhooks(t.Context(), ws, r.id, admin)
		require.ErrorIs(t, err, integrations.ErrWebhooksNotPaused)
	})
}

func Test_Instance_Webhooks(t *testing.T) {
	i, m := getInstance(t)
	healthy, paused := types.NewIDV7Random(), types.NewIDV7Random()
	since, at := time.Now().Add(-25*time.Hour), time.Now().Add(-time.Hour)
	m.read.ExpectQuery("-- name: SelectIntegrationWebhooks").WithArgs([]types.IDV7{healthy, paused}).
		WillReturnRows(pgxmock.NewRows([]string{"integration", "failing_since", "paused_at", "pending", "dropped"}).
			AddRow(healthy, pgtype.Timestamptz{}, pgtype.Timestamptz{}, int64(0), int64(0)).
			AddRow(paused, db.FromTime(since), db.FromTime(at), int64(12), int64(3)))
	got, err := i.Webhooks(t.Context(), []types.IDV7{healthy, paused})
	require.NoError(t, err)
	assert.Equal(t, integrations.WebhookHealth{State: integrations.WebhookActive}, got[healthy])
	assert.Equal(t, integrations.WebhookPaused, got[paused].State)
	assert.Equal(t, int64(12), got[paused].Pending)
	assert.Equal(t, int64(3), got[paused].Dropped)
	assert.WithinDuration(t, since, *got[paused].FailingSince, time.Second)

	none, err := i.Webhooks(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, none)
}
