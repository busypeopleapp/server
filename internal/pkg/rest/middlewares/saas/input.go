package saas

import (
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
)

// AuthenticatedSaaS requires a valid SaaS token in the [HeaderName]
// header. While the SaaS API is disabled (its setting is off, or there is
// no public key), every token is refused: 403 SaaSDisabled.
type AuthenticatedSaaS struct{}

// Check verifies the SaaS token of the request. A request made with an
// integration's token never passes.
func (a *AuthenticatedSaaS) Check(r *http.Request) error {
	if err := auth.RefuseIntegration(r.Context()); err != nil {
		return err
	}
	ctx := r.Context()
	v := GetVerifier(ctx)
	if v == nil {
		return resterrors.NewServer()
	}
	err := v.Verify(ctx, r.Header.Get(HeaderName))
	loc := locale.Get(ctx)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, saasPkg.ErrDisabled):
		return resterrors.NewSaaSDisabled()
	case errors.Is(err, saasPkg.ErrInvalidToken):
		return resterrors.NewBadAuthentication(loc.Get("invalid SaaS token"))
	default:
		return err
	}
}
