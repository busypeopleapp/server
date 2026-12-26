package guests

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxInvites is the most people invited at once.
	MaxInvites = 20
	// tokenBytes is the size of the secret token of a link.
	tokenBytes = 32
)

var (
	// ErrInvalidInvites is returned when inviting nobody, or more than
	// [MaxInvites] people at once.
	ErrInvalidInvites = errors.New("invite 1 to 20 people")
	// ErrInvalidState is returned for an unknown state to filter by.
	ErrInvalidState = errors.New("invalid invitation state")
	// ErrNoSuchInvitation is returned for an invitation that is not one of
	// the page's, or of the workspace's.
	ErrNoSuchInvitation = errors.New("no such invitation")
)

// State is where an invitation stands.
type State string

// The states.
const (
	// StatePending: they have not come in yet.
	StatePending State = "pending"
	// StateAccepted: they came in.
	StateAccepted State = "accepted"
	// StateExpired: its time is over.
	StateExpired State = "expired"
	// StateRevoked: someone revoked it, or who invited left the workspace
	// or no longer manages the page.
	StateRevoked State = "revoked"
)

// Kind is what an invitation opens.
type Kind string

// The kinds.
const (
	KindPage Kind = "page"
	KindCall Kind = "call"
)

// Invitation is someone without an account in the workspace, invited by
// email to open a page, or a call.
type Invitation struct {
	ID        types.IDV7
	Workspace types.IDV7
	Email     string
	// Name is the one they gave when they came in; empty until then.
	Name string
	// Document is the page it opens; zero for a call.
	Document types.IDV7
	// DocumentName is the page's name, in [Instance.Invitations] only.
	DocumentName string
	// Call is the call it opens; nil for a page, or for an event.
	Call *types.IDV7
	// Event is the event whose calls it opens: that of each occurrence, for
	// a series.
	Event *types.IDV7
	// EventTitle is the title of the event, in [Instance.Invitations] only:
	// empty when not every member may read it, or once it is deleted.
	EventTitle string
	// Chat and ChatName are the channel of the call, in
	// [Instance.Invitations] only.
	Chat     *types.IDV7
	ChatName string
	// CanApprove lets them approve the page.
	CanApprove bool
	// InvitedBy is who invited them last; nil once their account is gone.
	InvitedBy *types.IDV7
	CreatedAt time.Time
	// ExpiresAt is its end: for a call, when the call ended, or would be
	// ended; for an event, when the last of its calls is over ([NoEnd] for an
	// endless series).
	ExpiresAt time.Time
	OpenedAt  *time.Time
	RevokedAt *time.Time
}

// Kind tells what the invitation opens.
func (v Invitation) Kind() Kind {
	if v.Call != nil || v.Event != nil {
		return KindCall
	}
	return KindPage
}

// State tells where the invitation stands now.
func (v Invitation) State() State {
	switch {
	case v.RevokedAt != nil:
		return StateRevoked
	case !v.ExpiresAt.After(time.Now()):
		return StateExpired
	case v.OpenedAt != nil:
		return StateAccepted
	default:
		return StatePending
	}
}

// InvitationsParams are what [Instance.Invitations] lists.
type InvitationsParams struct {
	Workspace types.IDV7
	// State filters; empty for every invitation.
	State  State
	Limit  int32
	Offset int32
}

// InviteToPage invites people from outside the workspace, by email, to a
// page the viewer manages, and mails each their link: it opens the page
// until the workspace's number of days ([WorkspaceInvitationDays]).
// Inviting someone again gives them a new link and replaces the former
// one, revoked, expired or not.
func (i *Instance) InviteToPage(
	ctx context.Context,
	workspace, document types.IDV7,
	viewer documents.Viewer,
	emails []string,
	canApprove bool,
) ([]Invitation, error) {
	page, err := i.managedPage(ctx, workspace, document, viewer)
	if err != nil {
		return nil, err
	}
	if page.TrashedAt != nil {
		return nil, documents.ErrTrashed
	}
	if err = i.Availability(ctx, workspace); err != nil {
		return nil, err
	}
	addresses, err := i.checkAddresses(ctx, workspace, emails)
	if err != nil {
		return nil, err
	}
	days, err := i.workspaceSettings.Int(ctx, workspace, WorkspaceInvitationDays)
	if err != nil {
		return nil, fmt.Errorf("failed to read how long invitations last: %w", err)
	}
	w, err := i.workspaces.Get(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to load the workspace: %w", err)
	}
	inviter, l, inviterZone := i.inviter(ctx, w, viewer.User)
	zone, err := i.workHours.LocationOr(ctx, workspace, nil, inviterZone)
	if err != nil {
		return nil, fmt.Errorf("failed to read the time zone: %w", err)
	}
	return i.send(ctx, workspace, viewer.User, addresses, nil, func(
		q *repository.Queries, email, token string, hash []byte,
	) (*repository.GuestsInvitation, *mailing.Message, error) {
		row, rerr := q.UpsertGuestInvitation(ctx, &repository.UpsertGuestInvitationParams{
			Workspace: workspace, Email: email, Document: document, CanApprove: canApprove, TokenHash: hash,
			InvitedBy: viewer.User, ExpiresAt: time.Now().Add(time.Duration(days) * 24 * time.Hour),
		})
		if rerr != nil {
			return nil, nil, i.dbErr("invite someone to a page", rerr)
		}
		return row, mails.GuestPageInvitation(l, w, mails.GuestPage{
			Email: email, Token: token, Inviter: inviter, Page: page.Name, CanApprove: canApprove,
			ExpiresAt: row.ExpiresAt, Zone: zone,
		}), nil
	})
}

// PageInvitations lists who is invited to a page the viewer manages, the
// last first.
func (i *Instance) PageInvitations(
	ctx context.Context,
	workspace, document types.IDV7,
	viewer documents.Viewer,
) ([]Invitation, error) {
	if _, err := i.managedPage(ctx, workspace, document, viewer); err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectDocumentGuestInvitations(ctx,
		&repository.SelectDocumentGuestInvitationsParams{Workspace: workspace, Document: document})
	if err != nil {
		return nil, i.dbErr("list the people invited to a page", err)
	}
	out := make([]Invitation, 0, len(rows))
	for _, r := range rows {
		out = append(out, invitationFromDB(r))
	}
	return out, i.settle(ctx, out)
}

// RevokePageInvitation revokes an invitation to a page the viewer manages:
// who holds it loses access at once. Revoking it again changes nothing.
func (i *Instance) RevokePageInvitation(
	ctx context.Context,
	workspace, document types.IDV7,
	viewer documents.Viewer,
	id types.IDV7,
) error {
	if _, err := i.managedPage(ctx, workspace, document, viewer); err != nil {
		return err
	}
	return i.revoke(ctx, workspace, &document, nil, id)
}

// Invitations lists the invitations of a workspace to its pages and calls,
// the last first, and how many there are, for its admins.
func (i *Instance) Invitations(ctx context.Context, params InvitationsParams) ([]Invitation, int64, error) {
	if params.State != "" && !slices.Contains(
		[]State{StatePending, StateAccepted, StateExpired, StateRevoked}, params.State) {
		return nil, 0, ErrInvalidState
	}
	rows, err := i.db.Read().GetRepository().SelectGuestInvitations(ctx, &repository.SelectGuestInvitationsParams{
		Workspace: params.Workspace, State: string(params.State), MaxRows: params.Limit, Skip: params.Offset,
	})
	if err != nil {
		return nil, 0, i.dbErr("list the invitations of a workspace", err)
	}
	total := int64(0)
	out := make([]Invitation, 0, len(rows))
	for _, r := range rows {
		v := invitationFromDB(&r.GuestsInvitation)
		v.DocumentName, v.ChatName, v.EventTitle = r.DocumentName, r.ChatName, r.EventTitle
		if r.Chat.Valid {
			v.Chat = &r.Chat.IDV7
		}
		endWithCall(&v, r.CallEndedAt)
		out, total = append(out, v), r.Total
	}
	return out, total, i.settle(ctx, out)
}

// RevokeInvitation revokes an invitation of a workspace, for its admins:
// who holds it loses access at once. Revoking it again changes nothing. The
// organizer of an event may let them join its call again.
func (i *Instance) RevokeInvitation(ctx context.Context, workspace, id types.IDV7) error {
	return i.revoke(ctx, workspace, nil, nil, id)
}

// managedPage loads a page the viewer manages.
func (i *Instance) managedPage(
	ctx context.Context,
	workspace, document types.IDV7,
	viewer documents.Viewer,
) (documents.Document, error) {
	d, _, err := i.documents.AccessDocument(ctx, workspace, viewer, document, documents.LevelManage)
	if err != nil {
		return documents.Document{}, err
	}
	if !d.IsPage() {
		return documents.Document{}, documents.ErrNoSuchDocument
	}
	return d, nil
}

// checkAddresses reads the addresses to invite, once each, none of them a
// member's, with mailing on.
func (i *Instance) checkAddresses(ctx context.Context, workspace types.IDV7, emails []string) ([]string, error) {
	addresses, err := CleanAddresses(emails)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 || len(addresses) > MaxInvites {
		return nil, ErrInvalidInvites
	}
	if !i.mailing.Enabled(ctx) {
		return nil, ErrNoMailing
	}
	known, err := i.workspaces.ActiveMembersByEmail(ctx, workspace, addresses)
	if err != nil {
		return nil, fmt.Errorf("failed to check who to invite: %w", err)
	}
	if len(known) > 0 {
		return nil, &MembersError{Addresses: slices.DeleteFunc(addresses, func(a string) bool {
			_, member := known[a]
			return !member
		})}
	}
	return addresses, nil
}

// send invites addresses, within the sending limits: `invite` keeps the
// invitation of each, with the hash of its token, and makes its mail.
// `check` refuses them once no one else invites in the workspace.
func (i *Instance) send(
	ctx context.Context,
	workspace, user types.IDV7,
	addresses []string,
	check func(q *repository.Queries) error,
	invite func(q *repository.Queries, email, token string, hash []byte) (
		*repository.GuestsInvitation, *mailing.Message, error,
	),
) ([]Invitation, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	if err = i.CountInvitations(ctx, tx[0], workspace, user, len(addresses)); err != nil {
		return nil, err
	}
	q := i.db.Write().GetRepository().WithTx(tx[0])
	if check != nil {
		if err = check(q); err != nil {
			return nil, err
		}
	}
	out := make([]Invitation, 0, len(addresses))
	for _, email := range addresses {
		if err = q.UpsertGuest(ctx, &repository.UpsertGuestParams{Workspace: workspace, Email: email}); err != nil {
			return nil, i.dbErr("know who is invited", err)
		}
		token, hash := newToken()
		row, mail, ierr := invite(q, email, token, hash)
		if ierr != nil {
			return nil, ierr
		}
		if _, err = i.mailing.NewMail(ctx, mail, tx[0]); err != nil {
			return nil, fmt.Errorf("failed to queue an invitation: %w", err)
		}
		out = append(out, invitationFromDB(row))
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	InvitationsSentTotal.Add(float64(len(out)))
	return out, nil
}

// inviter is the name of who invites, the language of their mails and
// their profile's time zone, nil without one; the workspace's name when
// theirs cannot be read.
func (i *Instance) inviter(
	ctx context.Context,
	w workspaces.Workspace,
	user types.IDV7,
) (string, i18n.Locale, *string) {
	u, err := i.users.Get(ctx, user)
	if err != nil {
		return w.Name(), i18n.DefaultLocale, nil
	}
	return cmp.Or(i.nameOf(ctx, w, u, i.nicknames(ctx, w.ID())), w.Name()), u.Locale(), u.TimeZone()
}

// nameOf is a member's name in a workspace; empty when they gave none, or
// when it cannot be read: their address is never told instead.
func (i *Instance) nameOf(ctx context.Context, w workspaces.Workspace, u users.User, nicknames bool) string {
	names, err := u.GetNames(ctx, w.NullID())
	if err != nil {
		i.logger.Warn("failed to read a member's names", zap.Error(err))
		return ""
	}
	return names.DisplayName("", nicknames)
}

// nicknames tells whether a workspace names its members by their
// nicknames.
func (i *Instance) nicknames(ctx context.Context, workspace types.IDV7) bool {
	on, err := i.workspaceSettings.Bool(ctx, workspace, workspacesettings.UseNicknames)
	if err != nil {
		i.logger.Warn("failed to read whether the workspace uses nicknames", zap.Error(err))
		return true
	}
	return on
}

// revoke revokes an invitation of a workspace, of a page or a call when
// given.
func (i *Instance) revoke(ctx context.Context, workspace types.IDV7, document, call *types.IDV7, id types.IDV7) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])
	if document == nil && call == nil {
		if err = q.DenyEventGuest(ctx, &repository.DenyEventGuestParams{Workspace: workspace, ID: id}); err != nil {
			return i.dbErr("take a guest off the call of an event", err)
		}
	}
	page, ofCall := types.NewNullIDV7FromIDV7(document), types.NewNullIDV7FromIDV7(call)
	revoked, err := i.revokeRows(ctx, tx[0], &repository.RevokeGuestInvitationsParams{
		Workspace: workspace, Ids: []types.IDV7{id}, Document: page, CallID: ofCall,
	})
	if err != nil {
		return err
	}
	if revoked > 0 {
		if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
			return err
		}
		InvitationsRevokedTotal.Inc("member")
		return nil
	}
	n, err := q.CountGuestInvitation(ctx, &repository.CountGuestInvitationParams{
		Workspace: workspace, ID: id, Document: page, CallID: ofCall,
	})
	if err != nil {
		return i.dbErr("find an invitation", err)
	}
	if n == 0 {
		return ErrNoSuchInvitation
	}
	return nil
}

// revokeRows revokes invitations, and takes their guests out of the calls
// they were in, in a transaction when given. Returns how many it revoked.
func (i *Instance) revokeRows(
	ctx context.Context,
	tx pgx.Tx,
	params *repository.RevokeGuestInvitationsParams,
) (int, error) {
	var txs []pgx.Tx
	var q repository.Querier = i.db.Write().GetRepository()
	if tx != nil {
		txs, q = append(txs, tx), i.db.Write().GetRepository().WithTx(tx)
	}
	rows, err := q.RevokeGuestInvitations(ctx, params)
	if err != nil {
		return 0, i.dbErr("revoke an invitation", err)
	}
	for _, r := range rows {
		var calls []types.IDV7
		switch {
		case r.Call.Valid:
			calls = append(calls, r.Call.IDV7)
		case r.Event.Valid:
			ongoing, cerr := q.SelectOngoingEventCalls(ctx, &repository.SelectOngoingEventCallsParams{
				Workspace: params.Workspace, Event: r.Event.IDV7,
			})
			if cerr != nil {
				return 0, i.dbErr("list the calls of an event", cerr)
			}
			for _, c := range ongoing {
				calls = append(calls, c.ID)
			}
		}
		for _, call := range calls {
			if err = i.chats.RemoveCallGuest(ctx, params.Workspace, call, r.Guest, txs...); err != nil {
				return 0, fmt.Errorf("failed to take a guest out of a call: %w", err)
			}
		}
	}
	return len(rows), nil
}

// settle revokes, among invitations still open, those whose inviter left
// the workspace, or no longer manages the page: losing it takes many ways (their access, a
// group, a move of the page...), so it is checked whenever an invitation
// is read or used.
func (i *Instance) settle(ctx context.Context, list []Invitation) error {
	type key struct{ inviter, document types.IDV7 }
	checked := map[key]bool{}
	for n, v := range list {
		if s := v.State(); s != StatePending && s != StateAccepted {
			continue
		}
		ok := false
		if v.InvitedBy != nil {
			k := key{*v.InvitedBy, v.Document}
			if _, known := checked[k]; !known {
				manages, err := i.manages(ctx, v.Workspace, v.Document, *v.InvitedBy)
				if err != nil {
					return err
				}
				checked[k] = manages
			}
			ok = checked[k]
		}
		if ok {
			continue
		}
		revoked, err := i.revokeRows(ctx, nil, &repository.RevokeGuestInvitationsParams{
			Workspace: v.Workspace, Ids: []types.IDV7{v.ID},
		})
		if err != nil {
			return err
		}
		InvitationsRevokedTotal.Add(float64(revoked), "access")
		list[n].RevokedAt = new(time.Now())
	}
	return nil
}

// manages tells whether a member may still invite to what they invited to:
// they are in the workspace and manage the page, if any. A no of the read
// replica, which may be late, is asked again to the primary.
func (i *Instance) manages(ctx context.Context, workspace, document, user types.IDV7) (bool, error) {
	ok, err := i.managesIn(ctx, nil, workspace, document, user)
	if ok || err != nil {
		return ok, err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return false, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	return i.managesIn(ctx, tx[0], workspace, document, user)
}

// managesIn is manages, read in a transaction when given.
func (i *Instance) managesIn(
	ctx context.Context,
	tx pgx.Tx,
	workspace, document, user types.IDV7,
) (bool, error) {
	var txs []pgx.Tx
	if tx != nil {
		txs = append(txs, tx)
	}
	member, err := i.workspaces.IsMember(ctx, workspace, user, txs...)
	if err != nil {
		return false, fmt.Errorf("failed to check who invited is a member: %w", err)
	}
	if !member {
		return false, nil
	}
	admin, err := i.workspaces.IsAdmin(ctx, workspace, user, txs...)
	if err != nil {
		return false, fmt.Errorf("failed to check who invited is an admin: %w", err)
	}
	if document.Zero() {
		return true, nil
	}
	viewer := documents.Viewer{User: user, Admin: admin}
	if tx != nil {
		_, _, err = i.documents.AccessDocumentInTx(ctx, tx, workspace, viewer, document, documents.LevelManage)
	} else {
		_, _, err = i.documents.AccessDocument(ctx, workspace, viewer, document, documents.LevelManage)
	}
	switch {
	case err == nil, errors.Is(err, documents.ErrDisabled):
		// Pages turned off are no loss of access: they may come back.
		return true, nil
	case errors.Is(err, documents.ErrForbidden), errors.Is(err, documents.ErrNoSuchDocument):
		return false, nil
	}
	return false, fmt.Errorf("failed to check who invited manages the page: %w", err)
}

// newToken makes the secret token of a link, and the hash kept of it.
func newToken() (string, []byte) {
	b := make([]byte, tokenBytes)
	_, _ = rand.Read(b) // Never fails (crypto/rand).
	token := base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func invitationFromDB(r *repository.GuestsInvitation) Invitation {
	out := Invitation{
		ID: r.ID, Workspace: r.Workspace, Email: r.Email, Name: r.Name, Document: r.Document.IDV7,
		CanApprove: r.CanApprove, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt,
		OpenedAt: db.ToTimePTR(r.OpenedAt), RevokedAt: db.ToTimePTR(r.RevokedAt),
	}
	if r.InvitedBy.Valid {
		out.InvitedBy = &r.InvitedBy.IDV7
	}
	if r.Call.Valid {
		out.Call = &r.Call.IDV7
	}
	if r.Event.Valid {
		out.Event = &r.Event.IDV7
	}
	return out
}

// endWithCall ends an invitation when its call ended.
func endWithCall(v *Invitation, at pgtype.Timestamptz) {
	if at.Valid && at.Time.Before(v.ExpiresAt) {
		v.ExpiresAt = at.Time
	}
}
