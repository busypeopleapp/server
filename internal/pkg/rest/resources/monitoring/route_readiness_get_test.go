package monitoring_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/rest/resources/monitoring"
	usersMock "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func report(status health.Status, checks map[string]health.Result) health.Report {
	r := health.Report{Status: status, CheckedAt: time.Now(), Checks: map[string]health.CheckReport{}}
	for name, res := range checks {
		r.Checks[name] = health.CheckReport{Result: res, Duration: 3 * time.Millisecond}
	}
	return r
}

func TestHandleReadiness(t *testing.T) {
	tests := []struct {
		name   string
		status health.Status
		want   int
	}{
		{"green is ready", health.StatusGreen, http.StatusOK},
		{"yellow is ready", health.StatusYellow, http.StatusOK},
		{"red is not ready", health.StatusRed, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, m := getInstance(t)
			m.health.EXPECT().Run(mock.Anything).Return(report(tt.status, map[string]health.Result{
				"db": {Status: tt.status, Message: "why"},
			}))

			resp, err := r.HandleReadiness(t.Context(), monitoring.ReadinessGetInput{})

			require.NoError(t, err)
			assert.Equal(t, tt.want, resp.StatusCode)
			out, ok := resp.Response.(monitoring.ReadinessOutput)
			require.True(t, ok)
			assert.Equal(t, tt.status, out.Status)
			assert.Equal(t, tt.status, out.Checks["db"].Status)
			assert.Equal(t, int64(3), out.Checks["db"].DurationMS)
		})
	}
}

func TestHandleReadiness_DetailsForInstanceAdminsOnly(t *testing.T) {
	rep := report(health.StatusYellow, map[string]health.Result{
		"mailing": health.Yellow(
			"the SMTP server could not be reached: mails wait",
			map[string]any{"smtp_error": "dial tcp 10.0.0.3:587"},
		),
	})

	t.Run("anonymous", func(t *testing.T) {
		r, m := getInstance(t)
		m.health.EXPECT().Run(mock.Anything).Return(rep)

		resp, err := r.HandleReadiness(t.Context(), monitoring.ReadinessGetInput{})

		require.NoError(t, err)
		check := resp.Response.(monitoring.ReadinessOutput).Checks["mailing"]
		assert.Equal(t, health.StatusYellow, check.Status)
		assert.Empty(t, check.Message)
		assert.Nil(t, check.Details)
	})

	t.Run("member", func(t *testing.T) {
		r, m := getInstance(t)
		m.health.EXPECT().Run(mock.Anything).Return(rep)
		user := usersMock.NewUser(t)
		user.EXPECT().InstanceAdmin().Return(false)

		resp, err := r.HandleReadiness(t.Context(), monitoring.ReadinessGetInput{User: user})

		require.NoError(t, err)
		assert.Empty(t, resp.Response.(monitoring.ReadinessOutput).Checks["mailing"].Message)
	})

	t.Run("instance admin", func(t *testing.T) {
		r, m := getInstance(t)
		m.health.EXPECT().Run(mock.Anything).Return(rep)
		user := usersMock.NewUser(t)
		user.EXPECT().InstanceAdmin().Return(true)

		resp, err := r.HandleReadiness(t.Context(), monitoring.ReadinessGetInput{User: user})

		require.NoError(t, err)
		check := resp.Response.(monitoring.ReadinessOutput).Checks["mailing"]
		assert.Equal(t, "the SMTP server could not be reached: mails wait", check.Message)
		assert.Equal(t, "dial tcp 10.0.0.3:587", check.Details["smtp_error"])
	})
}
