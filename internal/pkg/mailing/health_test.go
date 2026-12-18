package mailing_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/mailing"
)

// maxAge is the health setting's default.
const maxAge = 5 * time.Minute

func TestEvaluateHealth(t *testing.T) {
	fresh := &repository.SelectMailsBacklogRow{Pending: 2, OldestSeconds: 12}
	late := &repository.SelectMailsBacklogRow{Pending: 40, OldestSeconds: maxAge.Seconds() + 1}

	tests := []struct {
		name    string
		ready   bool
		dialErr string
		backlog *repository.SelectMailsBacklogRow
		err     error
		want    health.Status
		message string
	}{
		{"sending", true, "", fresh, nil, health.StatusGreen, ""},
		{
			"not configured",
			false,
			"",
			fresh,
			nil,
			health.StatusYellow,
			"the mailer is not configured: mails are not sent",
		},
		{
			"SMTP unreachable",
			true,
			"dial tcp: refused",
			fresh,
			nil,
			health.StatusYellow,
			"the SMTP server could not be reached: mails wait",
		},
		{"outbox unreadable", true, "", nil, errors.New("down"), health.StatusYellow, "the mail outbox cannot be read"},
		{"late", true, "", late, nil, health.StatusYellow, "mails are late"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := mailing.EvaluateHealth(tt.ready, tt.dialErr, tt.backlog, tt.err, maxAge)
			assert.Equal(t, tt.want, res.Status)
			assert.Equal(t, tt.message, res.Message)
		})
	}
}

func TestInstance_CheckHealth_Disabled(t *testing.T) {
	i, m := getInstance(t)
	m.settings.EXPECT().GetBool(mock.Anything, mock.Anything, mock.Anything).Return(false, nil)

	res := i.CheckHealth(t.Context(), maxAge)

	assert.Equal(t, health.StatusGreen, res.Status)
	assert.Equal(t, false, res.Details["enabled"])
}

func TestInstance_CheckHealth_EnabledWithoutMailer(t *testing.T) {
	i, m := getInstance(t)
	m.settings.EXPECT().GetBool(mock.Anything, mock.Anything, mock.Anything).Return(true, nil)
	m.read.ExpectQuery("-- name: SelectMailsBacklog").
		WillReturnRows(m.read.NewRows([]string{"pending", "oldest_seconds", "expired_last_hour"}).
			AddRow(int64(0), float64(0), int64(0)))

	res := i.CheckHealth(t.Context(), maxAge)

	assert.Equal(t, health.StatusYellow, res.Status)
	assert.Equal(t, "the mailer is not configured: mails are not sent", res.Message)
}
