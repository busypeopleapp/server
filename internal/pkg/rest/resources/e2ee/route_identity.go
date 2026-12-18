package e2ee

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetIdentity returns the caller's identity.
func (r *Resources) HandleGetIdentity(ctx context.Context, in UserInput) (route.Response, error) {
	id, err := r.e2ee.Identity(ctx, in.User.ID(), in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read identity")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getIdentityOutput(id)}, nil
}

// HandlePutIdentity sets the caller's signing key.
func (r *Resources) HandlePutIdentity(ctx context.Context, in PutIdentityInput) (route.Response, error) {
	id, err := r.e2ee.SetIdentity(ctx, in.User.ID(), in.SigningKey)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "set identity")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getIdentityOutput(id)}, nil
}

// HandleGetUserIdentity returns another user's identity.
func (r *Resources) HandleGetUserIdentity(ctx context.Context, in PeerInput) (route.Response, error) {
	id, err := r.e2ee.Identity(ctx, in.User.ID(), in.UserID)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read identity")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getIdentityOutput(id)}, nil
}

// HandleGetIdentities returns the identities of several users, the batch
// sibling of [Resources.HandleGetUserIdentity].
func (r *Resources) HandleGetIdentities(ctx context.Context, in GetIdentitiesInput) (route.Response, error) {
	list, err := r.e2ee.Identities(ctx, in.User.ID(), in.UserIDs)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read identities")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   IdentitiesOutput{List: slicesteroid.Map(list, getIdentityOutput)},
	}, nil
}

// HandlePostDevice registers a device of the caller.
func (r *Resources) HandlePostDevice(ctx context.Context, in PostDeviceInput) (route.Response, error) {
	d, err := r.e2ee.AddDevice(ctx, in.User.ID(), module.AddDeviceParams{
		Name: in.Name, Credential: in.Credential, Signature: in.Signature,
	})
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "add device")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getDeviceOutput(d)}, nil
}

// HandleDeleteDevice revokes a device of the caller.
func (r *Resources) HandleDeleteDevice(ctx context.Context, in DeviceInput) (http.Header, error) {
	if err := r.e2ee.RevokeDevice(ctx, in.User.ID(), in.ID); err != nil {
		return nil, handleErr(ctx, err, "revoke device")
	}
	return nil, nil
}

// HandlePostKeyPackages adds key packages to a device of the caller.
func (r *Resources) HandlePostKeyPackages(ctx context.Context, in PostKeyPackagesInput) (route.Response, error) {
	count, err := r.e2ee.AddKeyPackages(ctx, in.User.ID(), in.ID, in.KeyPackages, in.LastResort)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "add key packages")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   KeyPackagesCountOutput{Count: numbers.Unsigned[uint64](count)},
	}, nil
}

// HandleGetKeyPackages tells how many key packages a device has left.
func (r *Resources) HandleGetKeyPackages(ctx context.Context, in DeviceInput) (route.Response, error) {
	count, err := r.e2ee.KeyPackagesCount(ctx, in.User.ID(), in.ID)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "count key packages")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   KeyPackagesCountOutput{Count: numbers.Unsigned[uint64](count)},
	}, nil
}

// HandlePostClaim claims key packages of users' devices.
func (r *Resources) HandlePostClaim(ctx context.Context, in PostClaimInput) (route.Response, error) {
	claimed, err := r.e2ee.ClaimKeyPackages(ctx, in.User.ID(), in.Users)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "claim key packages")
	}
	out := ClaimOutput{List: make([]ClaimedKeyPackageOutput, 0, len(claimed))}
	for _, c := range claimed {
		out.List = append(out.List, ClaimedKeyPackageOutput{
			User: c.User, Device: c.Device, KeyPackage: c.KeyPackage, LastResort: c.LastResort,
		})
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetIdentityRoute registers GET /identity.
func (r *Resources) RegisterGetIdentityRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/identity", r.HandleGetIdentity,
		route.WithResponse(http.StatusOK, &IdentityOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The caller's identity")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read my encryption identity")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the caller's signing key and active devices, 404 before they set one",
		)),
	)
}

// RegisterPutIdentityRoute registers PUT /identity.
func (r *Resources) RegisterPutIdentityRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/identity", r.HandlePutIdentity,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &IdentityOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The caller's identity")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set my signing key")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Sets the caller's signing key. A different key than the current one is a new identity: every device is revoked, contacts' verifications lapse and private chats tell their members.",
		)),
	)
}

// RegisterGetIdentitiesRoute registers GET /users/identities.
func (r *Resources) RegisterGetIdentitiesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/users/identities",
		r.HandleGetIdentities,
		route.WithResponse(
			http.StatusOK,
			&IdentitiesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The users' identities"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read several users' encryption identities")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns, in one call, the signing keys and active devices of up to 100 users, like GET /users/{user_id}/identity for each. Users without an identity, and users the caller shares no workspace with, are left out.",
		)),
	)
}

// RegisterGetUserIdentityRoute registers GET /users/{user_id}/identity.
func (r *Resources) RegisterGetUserIdentityRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/users/{user_id}/identity", r.HandleGetUserIdentity,
		route.WithResponse(http.StatusOK, &IdentityOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The user's identity")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a user's encryption identity")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the signing key and active devices of a user the caller shares a workspace with",
		)),
	)
}

// RegisterPostDeviceRoute registers POST /devices.
func (r *Resources) RegisterPostDeviceRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/devices", r.HandlePostDevice,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &DeviceOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Device added")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a device")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Registers a device of the caller: its MLS credential, signed by the caller's signing key",
		)),
	)
}

// RegisterDeleteDeviceRoute registers DELETE /devices/{id}.
func (r *Resources) RegisterDeleteDeviceRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/devices/{id}", r.HandleDeleteDevice,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Device revoked")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke a device")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes a device of the caller: it gets no more keys and leaves the groups of private chats",
		)),
	)
}

// RegisterPostKeyPackagesRoute registers POST /devices/{id}/key-packages.
func (r *Resources) RegisterPostKeyPackagesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/devices/{id}/key-packages",
		r.HandlePostKeyPackages,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&KeyPackagesCountOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Key packages left"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add key packages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds one-time MLS KeyPackages to a device of the caller, and replaces its last-resort one when given",
		)),
	)
}

// RegisterGetKeyPackagesRoute registers GET /devices/{id}/key-packages.
func (r *Resources) RegisterGetKeyPackagesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/devices/{id}/key-packages",
		r.HandleGetKeyPackages,
		route.WithResponse(
			http.StatusOK,
			&KeyPackagesCountOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Key packages left"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Count key packages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Tells how many one-time key packages a device of the caller has left, to top them up",
		)),
	)
}

// RegisterPostClaimRoute registers POST /key-packages/claim.
func (r *Resources) RegisterPostClaimRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/key-packages/claim", r.HandlePostClaim,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ClaimOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Key packages")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Claim key packages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Takes a key package of every active device of users the caller shares a workspace with, to add them to a group",
		)),
	)
}
