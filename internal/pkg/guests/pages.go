package guests

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchFile is returned for a file the page does not show.
	ErrNoSuchFile = errors.New("no such file in the page")
	// ErrCannotApprove is returned when approving a page one was invited
	// to read only, or that takes no approval now: the workspace is
	// read-only or has none, or the page's project is archived.
	ErrCannotApprove = errors.New("the guest cannot approve this page")
	// ErrPageChanged is returned when approving a version that is not the
	// latest any more.
	ErrPageChanged = errors.New("the page changed since it was read")
	// ErrInvalidNote is returned for too long a note.
	ErrInvalidNote = errors.New("invalid approval note")
	// ErrNoteRequired is returned when asking for changes without telling
	// which.
	ErrNoteRequired = errors.New("asking for changes needs a note")
)

// Page is a page, as a guest reads it.
type Page struct {
	documents.GuestPage

	// CanApprove tells they may decide on this version now.
	CanApprove bool
	// Approval is their decision on this version; nil without one.
	Approval *documents.Approval
}

// Page reads the page of a link, for the guest it is for: its latest saved
// version, without what it refers to in the workspace.
func (i *Instance) Page(ctx context.Context, token, session string) (Page, error) {
	link, _, err := i.authenticate(ctx, KindPage, token, session)
	if err != nil {
		return Page{}, err
	}
	ws, id := link.Workspace.ID(), link.Invitation.Document
	out := Page{}
	if out.GuestPage, err = i.documents.GuestPage(ctx, ws, id); err != nil {
		return Page{}, pageErr(err)
	}
	var open bool
	if out.Approval, open, err = i.documents.GuestApproval(ctx, ws, id, out.Version, link.Guest); err != nil {
		return Page{}, pageErr(err)
	}
	out.CanApprove = open && canApprove(link)
	return out, nil
}

// ApprovePage decides on a version of the page of a link, which must be the
// latest ([ErrPageChanged]): approves it, or asks for changes, with a note,
// then required ([ErrNoteRequired]). Deciding again replaces the decision and
// the note. They must have given their name ([ErrInvalidName]).
func (i *Instance) ApprovePage(
	ctx context.Context,
	token, session string,
	version int32,
	decision documents.Decision,
	note *string,
) (documents.Approval, error) {
	link, s, err := i.authenticate(ctx, KindPage, token, session)
	if err != nil {
		return documents.Approval{}, err
	}
	if !canApprove(link) {
		return documents.Approval{}, ErrCannotApprove
	}
	if s.Name == "" {
		return documents.Approval{}, ErrInvalidName
	}
	if note != nil {
		if note = new(strings.TrimSpace(*note)); *note == "" {
			note = nil
		}
	}
	if note == nil && decision == repository.DocumentApprovalDecisionChangesRequested {
		return documents.Approval{}, ErrNoteRequired
	}
	// The page is checked to be one guests may be shown.
	if _, err = i.documents.GuestPageVersion(ctx, link.Workspace.ID(), link.Invitation.Document); err != nil {
		return documents.Approval{}, pageErr(err)
	}
	a, err := i.documents.ApproveAsGuest(ctx, documents.ApproveAsGuestParams{
		Workspace: link.Workspace.ID(), Document: link.Invitation.Document, Version: version,
		Decision: decision, Note: note,
		Guest: documents.ApprovalGuest{ID: link.Guest, Name: s.Name, Email: link.Invitation.Email},
	})
	switch {
	case err == nil:
		if decision == repository.DocumentApprovalDecisionApproved {
			InvitationsApprovalsTotal.Inc()
		}
		return a, nil
	case errors.Is(err, documents.ErrNotLatestVersion):
		return documents.Approval{}, ErrPageChanged
	case errors.Is(err, documents.ErrInvalidDecision):
		return documents.Approval{}, ErrInvalidNote
	case errors.Is(err, documents.ErrNotAllowed), errors.Is(err, projects.ErrProjectArchived):
		return documents.Approval{}, ErrCannotApprove
	}
	return documents.Approval{}, pageErr(err)
}

// PageVersion returns the number of the latest saved version of the page
// of a link.
func (i *Instance) PageVersion(ctx context.Context, token, session string) (int32, error) {
	link, _, err := i.authenticate(ctx, KindPage, token, session)
	if err != nil {
		return 0, err
	}
	n, err := i.documents.GuestPageVersion(ctx, link.Workspace.ID(), link.Invitation.Document)
	if err != nil {
		return 0, pageErr(err)
	}
	return n, nil
}

// PageFile opens a file the latest saved version of the page of a link
// shows, and no other. The caller closes it.
func (i *Instance) PageFile(
	ctx context.Context,
	token, session string,
	id types.IDV7,
) (*files.File, io.ReadCloser, error) {
	link, _, err := i.authenticate(ctx, KindPage, token, session)
	if err != nil {
		return nil, nil, err
	}
	has, err := i.documents.GuestPageHasFile(ctx, link.Workspace.ID(), link.Invitation.Document, id)
	if err != nil {
		return nil, nil, pageErr(err)
	}
	if !has {
		return nil, nil, ErrNoSuchFile
	}
	f, err := i.files.Get(ctx, id)
	if err == nil {
		err = files.RequireInWorkspace(f, link.Workspace.ID())
	}
	if errors.Is(err, files.ErrNoSuchFile) {
		return nil, nil, ErrNoSuchFile
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to find a file of a page: %w", err)
	}
	body, err := i.files.GetContent(ctx, f)
	if errors.Is(err, files.ErrNotReady) {
		return nil, nil, ErrNoSuchFile
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open a file of a page: %w", err)
	}
	return f, body, nil
}

// canApprove tells whether who a link is for may approve, or ask for changes, as far as the
// invitation and the workspace go.
func canApprove(link Link) bool {
	return link.Invitation.CanApprove && link.Workspace.State() == repository.WorkspaceStateActive
}

// pageErr reads the errors of a page: one that cannot be shown for now may
// come back.
func pageErr(err error) error {
	if errors.Is(err, documents.ErrDisabled) || errors.Is(err, documents.ErrNoSuchDocument) ||
		errors.Is(err, documents.ErrTrashed) {
		return ErrLinkUnavailable
	}
	return fmt.Errorf("failed to read a page for a guest: %w", err)
}
