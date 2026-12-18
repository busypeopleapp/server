package workspaces_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Domains(t *testing.T) {
	wsID, adminID := types.NewIDV7Random(), types.NewIDV7Random()
	domain := domains.Domain{
		ID:          types.NewIDV7Random(),
		Workspace:   wsID,
		Domain:      "example.com",
		Status:      domains.StatusPending,
		RecordName:  "_busypeople-verification.example.com",
		RecordValue: "busypeople-verification=tok",
		Created:     time.Now(),
	}
	domainInput := func(t *testing.T) workspaces.DomainInput {
		var in workspaces.DomainInput
		in.WorkspaceID = wsID
		in.User = testhelpers.GetTestUser(t, adminID)
		in.DomainID = domain.ID
		return in
	}
	restType := func(t *testing.T, err error) resterrors.ErrorType {
		t.Helper()
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok, err)
		return restErr.Type
	}

	t.Run("lists the domains", func(t *testing.T) {
		r, m := getInstance(t)
		m.domains.EXPECT().List(mock.Anything, wsID).Return([]domains.Domain{domain}, nil).Once()
		var in workspaces.GetDomainsInput
		in.WorkspaceID = wsID
		resp, err := r.HandleGetDomains(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.DomainsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, "pending", out.List[0].Status)
		assert.Equal(t, domain.RecordName, out.List[0].RecordName)
	})

	t.Run("adds a domain", func(t *testing.T) {
		for name, tc := range map[string]struct {
			err error
			typ resterrors.ErrorType
		}{
			"added":            {},
			"not a domain":     {err: domains.ErrInvalidDomain, typ: resterrors.InvalidRequest},
			"too many domains": {err: domains.ErrTooManyDomains, typ: resterrors.InvalidRequest},
			"added already":    {err: domains.ErrDomainExists, typ: resterrors.Conflict},
		} {
			t.Run(name, func(t *testing.T) {
				r, m := getInstance(t)
				m.domains.EXPECT().Add(mock.Anything, wsID, "example.com", adminID).Return(domain, tc.err).Once()
				var in workspaces.PostDomainInput
				in.WorkspaceID = wsID
				in.User = testhelpers.GetTestUser(t, adminID)
				in.Domain = "example.com"
				resp, err := r.HandlePostDomain(t.Context(), in)
				if tc.err == nil {
					require.NoError(t, err)
					assert.Equal(t, http.StatusCreated, resp.StatusCode)
					return
				}
				assert.Equal(t, tc.typ, restType(t, err))
			})
		}
	})

	t.Run("verifies a domain", func(t *testing.T) {
		for name, tc := range map[string]struct {
			err error
			typ resterrors.ErrorType
		}{
			"verified":             {},
			"record not found":     {err: domains.ErrRecordNotFound, typ: resterrors.DomainNotVerified},
			"DNS failure":          {err: domains.ErrLookupFailed, typ: resterrors.DomainNotVerified},
			"taken":                {err: domains.ErrDomainTaken, typ: resterrors.DomainTaken},
			"of another workspace": {err: domains.ErrNoSuchDomain, typ: resterrors.NotFound},
		} {
			t.Run(name, func(t *testing.T) {
				r, m := getInstance(t)
				m.domains.EXPECT().Verify(mock.Anything, wsID, domain.ID, adminID).Return(domain, tc.err).Once()
				resp, err := r.HandlePostDomainVerify(t.Context(), domainInput(t))
				if tc.err == nil {
					require.NoError(t, err)
					assert.Equal(t, http.StatusOK, resp.StatusCode)
					return
				}
				assert.Equal(t, tc.typ, restType(t, err))
			})
		}
	})

	t.Run("removes a domain", func(t *testing.T) {
		r, m := getInstance(t)
		m.domains.EXPECT().Remove(mock.Anything, wsID, domain.ID, adminID).Return(nil).Once()
		_, err := r.HandleDeleteDomain(t.Context(), domainInput(t))
		require.NoError(t, err)

		m.domains.EXPECT().Remove(mock.Anything, wsID, domain.ID, adminID).Return(domains.ErrNoSuchDomain).Once()
		_, err = r.HandleDeleteDomain(t.Context(), domainInput(t))
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})
}
