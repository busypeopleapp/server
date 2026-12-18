package guest

import (
	"context"
	"net/http"
	"time"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

const (
	// fileTimeout bounds the download of a file, all of it.
	fileTimeout = 30 * time.Minute
	// noStore keeps what guests read out of the caches: their access may
	// end at any time.
	noStore = "private, no-store"
)

// HandleGetPage reads the page of a link.
func (r *Resources) HandleGetPage(ctx context.Context, in SessionInput) (route.Response, error) {
	p, err := r.guests.Page(ctx, in.Link, in.GuestSession)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "read a page")
	}
	out := PageOutput{
		Name: p.Name, Version: p.Version, SavedAt: p.SavedAt, Content: p.Content, CanApprove: p.CanApprove,
	}
	if p.Approval != nil {
		out.Approval = new(getApprovalOutput(*p.Approval))
	}
	return route.Response{
		StatusCode: http.StatusOK, Headers: http.Header{headers.CacheControl: {noStore}}, Response: out,
	}, nil
}

// HandleGetPageVersion reads the number of the latest version of a page.
func (r *Resources) HandleGetPageVersion(ctx context.Context, in SessionInput) (route.Response, error) {
	n, err := r.guests.PageVersion(ctx, in.Link, in.GuestSession)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "read the version of a page")
	}
	return route.Response{
		StatusCode: http.StatusOK, Headers: http.Header{headers.CacheControl: {noStore}},
		Response: PageVersionOutput{Version: n},
	}, nil
}

// HandleGetPageFile streams a file of the page of a link.
func (r *Resources) HandleGetPageFile(ctx context.Context, in PageFileInput) (route.Response, error) {
	f, body, err := r.guests.PageFile(ctx, in.Link, in.GuestSession, in.ID)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "read a file of a page")
	}
	return route.Response{
		Body: body, ContentType: f.MimeType(), ContentLength: f.SizeBytes(),
		Headers: http.Header{
			headers.CacheControl:       {noStore},
			headers.ContentDisposition: {files.ContentDisposition(f.Name(), f.MimeType())},
		},
	}, nil
}

// HandlePutPageApproval approves the page of a link, or asks for changes.
func (r *Resources) HandlePutPageApproval(ctx context.Context, in PutPageApprovalInput) (route.Response, error) {
	decision := repository.DocumentApprovalDecisionApproved
	if in.Decision != "" {
		decision = documents.Decision(in.Decision)
	}
	a, err := r.guests.ApprovePage(ctx, in.Link, in.GuestSession, in.Version, decision, in.Note)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "approve a page")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getApprovalOutput(a)}, nil
}

// RegisterGetPageRoute registers GET /page.
func (r *Resources) RegisterGetPageRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/page", r.HandleGetPage,
		route.WithResponse(http.StatusOK, &PageOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The page")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a page as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads the latest saved version of the page a link opens. What it refers to in the workspace comes without its data, and comments are left out. 403 GuestLinkUnavailable while the workspace has its pages off.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(60),
	)
}

// RegisterGetPageVersionRoute registers GET /page/version.
func (r *Resources) RegisterGetPageVersionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/page/version", r.HandleGetPageVersion,
		route.WithResponse(http.StatusOK, &PageVersionOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The version")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read the version of a page as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads the number of the latest saved version only: to ask every minute, to tell that a newer one exists.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(60),
	)
}

// RegisterGetPageFileRoute registers GET /page/files/{id}.
func (r *Resources) RegisterGetPageFileRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/page/files/{id}", r.HandleGetPageFile,
		route.WithRouteTimeout(fileTimeout),
		withSessionErrors(),
		route.WithResponse(http.StatusOK, &route.BinaryResponse{}, loc.GetD(route.SPECS_DOC_DOMAIN, "File content")),
		route.WithResponse(http.StatusNotFound, resterrors.NewNotFound(), loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The page's latest version shows no such file (NotFound), or the link is unknown (GuestLinkInvalid)",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Download a file of a page as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Streams an image or an attachment of the latest saved version of the page, and no other file.",
		)),
		route.WithRatelimitAnonymous(300),
	)
}

// RegisterPutPageApprovalRoute registers PUT /page/approval.
func (r *Resources) RegisterPutPageApprovalRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/page/approval", r.HandlePutPageApproval,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ApprovalOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The decision")),
		route.WithResponse(http.StatusConflict, resterrors.NewPageChanged(), loc.GetD(
			route.SPECS_DOC_DOMAIN, "A newer version exists: read it, then decide on it (PageChanged)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Approve a page, or ask for changes, as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Approves the version read, which must still be the latest, or asks for changes, with a note telling which; again to change the decision or the note. The members see who decided, with their name, email and note. 403 GuestCannotApprove when can_approve is false in GET /guest/page; the guest must have given their name.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(30),
	)
}
