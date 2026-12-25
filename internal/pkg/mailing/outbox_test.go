package mailing_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func validMessage() *mailing.Message {
	return &mailing.Message{
		Recipient:  types.NewIDV7Random(),
		Subject:    "Test subject",
		Expiration: time.Now().Add(24 * time.Hour),
		Data: &mailing.MessageData{
			PreviewText: "Preview",
			Salutation:  "Hi",
			BeforeLines: []string{"Hello"},
			GoodBye:     "Bye",
			LegalText:   "Legal",
			ContactPreferences: mailing.MessageDataLink{
				Text: "Manage preferences",
				Link: "/contact",
			},
		},
	}
}

func expectEnabled(t *testing.T, m *mocks) {
	t.Helper()
	m.settings.On("GetBool", t.Context(), mock.Anything, settings.Key("enabled")).
		Return(true, nil).Once()
}

func TestNewMail(t *testing.T) {
	t.Run("returns error when mailing is disabled", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", t.Context(), mock.Anything, settings.Key("enabled")).
			Return(false, nil).Once()

		_, err := i.NewMail(t.Context(), validMessage())
		require.Error(t, err)
		require.ErrorContains(t, err, "mailing is disabled")
	})

	t.Run("returns error when recipient is zero", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Recipient = types.IDV7{}

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "user is invalid")
	})

	t.Run("returns error when workspace is valid but zero", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Workspace = types.NullIDV7{Valid: true, IDV7: types.IDV7{}}

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "workspace is invalid")
	})

	t.Run("returns error when subject is empty", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Subject = "   "

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "subject is missing or empty")
	})

	t.Run("returns error when expiration is zero", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Expiration = time.Time{}

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "expiration is missing")
	})

	t.Run("returns error when contact preferences link text is empty", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Data.ContactPreferences.Text = ""

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "link text is missing")
	})

	t.Run("returns error when contact preferences link URL is empty", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Data.ContactPreferences.Link = ""

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "link URL is missing")
	})

	t.Run("returns error when contact preferences link is not a valid URL", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Data.ContactPreferences.Link = "ftp://invalid"

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "not an absolute or relative URL")
	})

	t.Run("returns error when action link is invalid", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Data.Action = &mailing.MessageDataLink{
			Text: "Click here",
			Link: "not-a-url",
		}

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "invalid action link")
	})

	t.Run("returns error when help link is invalid", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Data.Help = &mailing.MessageDataLink{
			Text: "Click here",
			Link: "not-a-url",
		}

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "invalid help link")
	})

	t.Run("accepts absolute http link", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Data.ContactPreferences.Link = "https://example.com/prefs"

		returnedID := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertMail").
			WithArgs(
				types.NewNullIDV7FromIDV7(&msg.Recipient),
				msg.Workspace,
				msg.Subject,
				pgxmock.AnyArg(),
				testhelpers.PgxMockAnyTime{},
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "created_at", "sent_at", "expires_at", "opened_at",
				"recipient", "workspace", "subject", "data", "retries", "fatal", "address",
			}).AddRow(
				returnedID, time.Now(), nil, msg.Expiration, nil,
				types.NewNullIDV7FromIDV7(&msg.Recipient),
				msg.Workspace, msg.Subject, []byte("{}"), int16(0), false, nil,
			),
			).Times(1)

		id, err := i.NewMail(t.Context(), msg)
		require.NoError(t, err)
		assert.Equal(t, returnedID, id)
	})

	t.Run("succeeds with valid message", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		returnedID := types.NewIDV7Random()

		m.write.ExpectQuery("-- name: InsertMail").
			WithArgs(
				types.NewNullIDV7FromIDV7(&msg.Recipient),
				msg.Workspace,
				msg.Subject,
				pgxmock.AnyArg(),
				testhelpers.PgxMockAnyTime{},
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "created_at", "sent_at", "expires_at", "opened_at",
				"recipient", "workspace", "subject", "data", "retries", "fatal", "address",
			}).AddRow(
				returnedID, time.Now(), nil, msg.Expiration, nil,
				types.NewNullIDV7FromIDV7(&msg.Recipient),
				msg.Workspace, msg.Subject, []byte("{}"), int16(0), false, nil,
			),
			).Times(1)

		queued := testhelpers.WatchMetric(t, "bp_mailing_mails_queued_total", "template", "account_recover")
		msg.Template = "account_recover"
		id, err := i.NewMail(t.Context(), msg)
		require.NoError(t, err)
		assert.Equal(t, returnedID, id)
		queued(1)
	})

	t.Run("succeeds with valid message and action", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()
		msg.Data.Action = &mailing.MessageDataLink{
			Text: "Click here",
			Link: "https://example.com/action",
		}
		returnedID := types.NewIDV7Random()

		m.write.ExpectQuery("-- name: InsertMail").
			WithArgs(
				types.NewNullIDV7FromIDV7(&msg.Recipient),
				msg.Workspace,
				msg.Subject,
				pgxmock.AnyArg(),
				testhelpers.PgxMockAnyTime{},
				pgtype.Text{},
			).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "created_at", "sent_at", "expires_at", "opened_at",
				"recipient", "workspace", "subject", "data", "retries", "fatal", "address",
			}).AddRow(
				returnedID, time.Now(), nil, msg.Expiration, nil,
				types.NewNullIDV7FromIDV7(&msg.Recipient),
				msg.Workspace, msg.Subject, []byte("{}"), int16(0), false, nil,
			),
			).Times(1)

		id, err := i.NewMail(t.Context(), msg)
		require.NoError(t, err)
		assert.Equal(t, returnedID, id)
	})

	t.Run("returns error when db create fails", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)

		msg := validMessage()

		m.write.ExpectQuery("-- name: InsertMail").
			WithArgs(
				types.NewNullIDV7FromIDV7(&msg.Recipient),
				msg.Workspace,
				msg.Subject,
				pgxmock.AnyArg(),
				testhelpers.PgxMockAnyTime{},
				pgtype.Text{},
			).
			WillReturnError(errors.New("db error"))

		_, err := i.NewMail(t.Context(), msg)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to create mail")
	})
}

func TestNewMail_toAnAddress(t *testing.T) {
	outside := func() *mailing.Message {
		msg := validMessage()
		msg.Recipient = types.IDV7{}
		msg.Address = "john.smith@example.com"
		msg.Data.ContactPreferences = mailing.MessageDataLink{}
		msg.Data.Choices = []mailing.MessageDataLink{{Text: "Yes", Link: "/guest/event#t=x&a=yes"}}
		return msg
	}

	t.Run("queued without a user nor preferences", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(t, m)
		msg := outside()
		id := types.NewIDV7Random()
		m.write.ExpectQuery("-- name: InsertMail").
			WithArgs(
				types.NullIDV7{}, msg.Workspace, msg.Subject, pgxmock.AnyArg(),
				testhelpers.PgxMockAnyTime{}, db.FromString("john.smith@example.com"),
			).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "created_at", "sent_at", "expires_at", "opened_at",
				"recipient", "workspace", "subject", "data", "retries", "fatal", "address",
			}).AddRow(
				id, time.Now(), nil, msg.Expiration, nil,
				types.NullIDV7{}, msg.Workspace, msg.Subject, []byte("{}"), int16(0), false, msg.Address,
			))

		got, err := i.NewMail(t.Context(), msg)
		require.NoError(t, err)
		assert.Equal(t, id, got)
	})

	for name, tc := range map[string]struct {
		edit func(*mailing.Message)
		want string
	}{
		"both a user and an address": {func(m *mailing.Message) { m.Recipient = types.NewIDV7Random() }, "not both"},
		"not an address":             {func(m *mailing.Message) { m.Address = "john" }, "address is invalid"},
		"a name with the address":    {func(m *mailing.Message) { m.Address = "John <j@example.com>" }, "address is invalid"},
		"several addresses":          {func(m *mailing.Message) { m.Address = "a@example.com, b@example.com" }, "address is invalid"},
		"a header in the address":    {func(m *mailing.Message) { m.Address = "a@example.com\r\nBcc: b@example.com" }, "address is invalid"},
		"a choice without a link":    {func(m *mailing.Message) { m.Data.Choices[0].Link = "" }, "invalid choice link"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			i, m := getInstance(t)
			expectEnabled(t, m)
			msg := outside()
			tc.edit(msg)
			_, err := i.NewMail(t.Context(), msg)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestMessageData_LegalTextNotQueued(t *testing.T) {
	// The instance's setting applies when the mail is sent, to those queued
	// with a text before it too.
	data, err := json.Marshal(mailing.MessageData{Title: "Hello", LegalText: "Legal"})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "Legal")

	var queued mailing.MessageData
	require.NoError(t, json.Unmarshal([]byte(`{"title":"Hello","legalText":"Old address"}`), &queued))
	assert.Equal(t, mailing.MessageData{Title: "Hello"}, queued)
}

func TestApplySettings(t *testing.T) {
	const category = settings.Key("mailing")
	help := mailing.MessageDataLink{Text: "How it works", Link: "https://docs.x.test/en/page/"}

	for name, helpLinks := range map[string]bool{"keeps the help link": true, "drops the help link": false} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.settings.EXPECT().GetString(mock.Anything, category, settings.Key("legal_text")).Return(" ACME ", nil)
			m.settings.EXPECT().GetBool(mock.Anything, category, settings.Key("help_links")).Return(helpLinks, nil)

			data := mailing.MessageData{Title: "Hello", Help: &help}
			require.NoError(t, i.ApplySettings(t.Context(), &data))
			assert.Equal(t, "ACME", data.LegalText)
			assert.Equal(t, helpLinks, data.Help != nil)
		})
	}

	t.Run("returns error when a setting cannot be read", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.EXPECT().GetString(mock.Anything, category, settings.Key("legal_text")).Return("", nil)
		m.settings.EXPECT().GetBool(mock.Anything, category, settings.Key("help_links")).
			Return(false, errors.New("kaboom"))

		require.ErrorContains(t, i.ApplySettings(t.Context(), &mailing.MessageData{}), "help links setting")
	})
}

func TestHelpLinksSetting(t *testing.T) {
	setting, err := settings.GetSpecs("mailing", "help_links")
	require.NoError(t, err)
	assert.Equal(t, true, setting.Default)
}
