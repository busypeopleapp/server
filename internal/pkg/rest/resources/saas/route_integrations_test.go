package saas_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/saas"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resources_HandlePutIntegration(t *testing.T) {
	const manifestURL = "https://bot.example.com/manifest.json"
	input := saas.PutIntegrationInput{ExternalID: "acme", ManifestURL: manifestURL}
	in := integrations.Integration{
		ID: types.NewIDV7Random(), ManifestURL: manifestURL, Manifest: integrations.Manifest{Name: "Bot"}, SetUp: true,
	}
	removed := in
	removed.SetUp, removed.RemovedAt = false, new(time.Now())

	for name, tc := range map[string]struct {
		in     integrations.Integration
		added  bool
		status int
		state  string
	}{
		"added is 201":         {in, true, http.StatusCreated, saas.IntegrationActive},
		"there already is 200": {in, false, http.StatusOK, saas.IntegrationActive},
		"removed is 200":       {removed, false, http.StatusOK, saas.IntegrationRemoved},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.saas.On("PutIntegration", mock.Anything, "acme", manifestURL).Return(tc.in, tc.added, nil).Once()
			resp, err := r.HandlePutIntegration(t.Context(), input)
			require.NoError(t, err)
			assert.Equal(t, tc.status, resp.StatusCode)
			assert.Equal(t, saas.IntegrationOutput{
				ID: in.ID, Name: "Bot", ManifestURL: manifestURL, State: tc.state,
			}, resp.Response)
		})
	}

	for name, tc := range map[string]struct {
		err    error
		want   resterrors.ErrorType
		status int
	}{
		"integrations off": {
			&integrations.UnavailableError{By: integrations.StoppedByWorkspace}, resterrors.IntegrationsOff, 403,
		},
		"as many as it may":  {integrations.ErrLimit, resterrors.PlanQuota, 403},
		"no such workspace":  {workspaces.ErrNoSuchWorkspace, resterrors.NotFound, 404},
		"an unread manifest": {fmt.Errorf("%w: x", integrations.ErrUnreachable), resterrors.ManifestUnreachable, 422},
		"an invalid manifest": {
			&integrations.ManifestError{Problems: []string{"name: required"}}, resterrors.InvalidManifest, 422,
		},
		"a failed setup": {&integrations.SetupError{Status: 500}, resterrors.IntegrationSetupFailed, 502},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.saas.On("PutIntegration", mock.Anything, "acme", manifestURL).
				Return(integrations.Integration{}, false, tc.err).Once()
			_, err := r.HandlePutIntegration(t.Context(), input)
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.want, restErr.Type)
			assert.Equal(t, tc.status, restErr.Type.GetStatus())
		})
	}

	t.Run("anything else is not told", func(t *testing.T) {
		r, m := getInstance(t)
		m.saas.On("PutIntegration", mock.Anything, "acme", manifestURL).
			Return(integrations.Integration{}, false, errors.New("boom")).Once()
		_, err := r.HandlePutIntegration(t.Context(), input)
		var restErr *resterrors.Error
		require.Error(t, err)
		assert.NotErrorAs(t, err, &restErr)
	})
}
