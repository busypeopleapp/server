package settings

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	module "busypeople.tech/server/internal/pkg/settings"
)

//go:generate bptool inputs -in $GOFILE

// RegisterPatchKeyRoute registers the PATCH route for updating a setting by key.
func (r *Resources) RegisterPatchKeyRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{key}",
		r.HandlePatchKey,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &SettingOutput{}, loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Setting")),
		route.WithResponse(
			http.StatusNotFound,
			&resterrors.Error{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Setting not found"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			resterrors.NewMfaNotSetUp(),
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Requiring a second factor from instance admins (auth.mfa_required_for_instance_admins) while the admin making the change has none",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Changes a setting")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Changes a setting value by its key",
			),
		),
	)
}

// HandlePatchKey handles the PATCH request to update a setting value by key.
func (r *Resources) HandlePatchKey(ctx context.Context, in InputPatchKey) (route.Response, error) {
	loc := locale.Get(ctx)
	cat, k, err := module.SplitKey(module.Key(in.Name))
	if err != nil {
		return route.Response{}, resterrors.NewBadRequest(
			loc.Get("key is not valid"),
		)
	}

	v := r.settings.Inspect(ctx, cat, k)
	if v == nil {
		return route.Response{}, resterrors.NewNotFound()
	}

	_, _, parser, err := module.ParseValue(v.Specs.Default)
	if err != nil {
		// should never happen
		return route.Response{}, err
	}

	val, err := parser(in.Value)
	if err != nil {
		return route.Response{}, resterrors.NewInvalidRequest(err.Error())
	}

	if err = r.checkMFASetUp(ctx, in, cat, k, val); err != nil {
		return route.Response{}, err
	}

	if err = r.settings.Set(ctx, cat, k, val); err != nil {
		if errors.Is(err, module.ErrInvalidValue) {
			return route.Response{}, resterrors.NewInvalidRequest(loc.Get(rootCause(err).Error()))
		}
		return route.Response{}, err
	}

	v = r.settings.Inspect(ctx, cat, k)
	if v == nil {
		return route.Response{}, resterrors.NewNotFound()
	}

	return route.Response{
		StatusCode: http.StatusOK,
		Response:   SettingToOutput(*v, false, loc),
	}, nil
}

// checkMFASetUp refuses to require a second factor from instance admins
// while the admin making the change has none: they would lock themselves
// out of the admin routes.
func (r *Resources) checkMFASetUp(ctx context.Context, in InputPatchKey, cat, k module.Key, val any) error {
	if cat != mfa.SettingsCategory || k != mfa.SettingRequiredForInstanceAdmins || val != true {
		return nil
	}
	has, err := r.mfa.HasFactor(ctx, in.User.ID())
	if err != nil {
		return fmt.Errorf("failed to check the admin's second factors: %w", err)
	}
	if !has {
		return resterrors.NewMfaNotSetUp()
	}
	return nil
}

// rootCause traverses the error chain (including multi-wrapped errors) and
// returns the deepest leaf error.
func rootCause(err error) error {
	for {
		switch e := err.(type) { //nolint:errorlint // intentional type switch for unwrap
		case interface{ Unwrap() []error }:
			errs := e.Unwrap()
			if len(errs) == 0 {
				return err
			}
			err = errs[len(errs)-1]
		case interface{ Unwrap() error }:
			u := e.Unwrap()
			if u == nil {
				return err
			}
			err = u
		default:
			return err
		}
	}
}
