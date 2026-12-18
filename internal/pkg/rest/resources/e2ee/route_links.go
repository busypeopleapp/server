package e2ee

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/numbers"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostLink opens a device link.
func (r *Resources) HandlePostLink(ctx context.Context, in PostLinkInput) (route.Response, error) {
	l, err := r.e2ee.OpenLink(ctx, in.User.ID(), in.PublicKey)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "open device link")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getLinkOutput(l)}, nil
}

// HandleGetLink reads a device link.
func (r *Resources) HandleGetLink(ctx context.Context, in LinkInput) (route.Response, error) {
	l, err := r.e2ee.Link(ctx, in.User.ID(), in.ID)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read device link")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getLinkOutput(l)}, nil
}

// HandlePutLink answers a device link.
func (r *Resources) HandlePutLink(ctx context.Context, in PutLinkInput) (http.Header, error) {
	if err := r.e2ee.AnswerLink(ctx, in.User.ID(), in.ID, in.Payload); err != nil {
		return nil, handleErr(ctx, err, "answer device link")
	}
	return nil, nil
}

// HandlePostConsumeLink takes the payload of a device link.
func (r *Resources) HandlePostConsumeLink(ctx context.Context, in LinkInput) (route.Response, error) {
	payload, err := r.e2ee.ConsumeLink(ctx, in.User.ID(), in.ID)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "consume device link")
	}
	return route.Response{StatusCode: http.StatusOK, Response: PayloadOutput{Payload: payload}}, nil
}

// HandleGetVerifications lists the peers the caller verified.
func (r *Resources) HandleGetVerifications(ctx context.Context, in UserInput) (route.Response, error) {
	list, err := r.e2ee.Verifications(ctx, in.User.ID())
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list verifications")
	}
	out := VerificationsOutput{List: make([]VerificationOutput, 0, len(list))}
	for _, v := range list {
		out.List = append(out.List, VerificationOutput{
			Peer:            v.Peer,
			IdentityVersion: numbers.Unsigned[uint32](v.IdentityVersion),
			VerifiedAt:      v.VerifiedAt,
			Changed:         v.Changed,
		})
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePutVerification marks a peer verified.
func (r *Resources) HandlePutVerification(ctx context.Context, in PutVerificationInput) (http.Header, error) {
	if err := r.e2ee.Verify(ctx, in.User.ID(), in.UserID, in.Version); err != nil {
		return nil, handleErr(ctx, err, "verify")
	}
	return nil, nil
}

// HandleDeleteVerification removes the mark on a peer.
func (r *Resources) HandleDeleteVerification(ctx context.Context, in PeerInput) (http.Header, error) {
	if err := r.e2ee.Unverify(ctx, in.User.ID(), in.UserID); err != nil {
		return nil, handleErr(ctx, err, "unverify")
	}
	return nil, nil
}

// RegisterPostLinkRoute registers POST /links.
func (r *Resources) RegisterPostLinkRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/links", r.HandlePostLink,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &LinkOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Device link")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Link a new device")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Starts linking a new device: it shows the link and its public key as a QR or short code; an existing device answers it within 10 minutes",
		)),
	)
}

// RegisterGetLinkRoute registers GET /links/{id}.
func (r *Resources) RegisterGetLinkRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/links/{id}", r.HandleGetLink,
		route.WithResponse(http.StatusOK, &LinkOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Device link")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a device link")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns a device link of the caller, for an existing device to check the public key the new one shows",
		)),
	)
}

// RegisterPutLinkRoute registers PUT /links/{id}.
func (r *Resources) RegisterPutLinkRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/links/{id}", r.HandlePutLink,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Link answered")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Answer a device link")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Posts, from an existing device, the signing key encrypted to the link's public key, once",
		)),
	)
}

// RegisterPostConsumeLinkRoute registers POST /links/{id}/consume.
func (r *Resources) RegisterPostConsumeLinkRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/links/{id}/consume", r.HandlePostConsumeLink,
		route.WithResponse(http.StatusOK, &PayloadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Link payload")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Take a device link's payload")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns, to the new device, the encrypted signing key an existing device posted; the link is gone afterwards",
		)),
	)
}

// RegisterGetVerificationsRoute registers GET /verifications.
func (r *Resources) RegisterGetVerificationsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/verifications", r.HandleGetVerifications,
		route.WithResponse(http.StatusOK, &VerificationsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Verifications")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my verifications")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the peers the caller verified by comparing safety codes, with whether their identity changed since",
		)),
	)
}

// RegisterPutVerificationRoute registers PUT /verifications/{user_id}.
func (r *Resources) RegisterPutVerificationRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/verifications/{user_id}", r.HandlePutVerification,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Verified")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Verify a peer")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Marks a peer verified at their current identity version, after comparing safety codes",
		)),
	)
}

// RegisterDeleteVerificationRoute registers DELETE /verifications/{user_id}.
func (r *Resources) RegisterDeleteVerificationRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/verifications/{user_id}", r.HandleDeleteVerification,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Unverified")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Unverify a peer")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Removes the mark on a peer")),
	)
}
