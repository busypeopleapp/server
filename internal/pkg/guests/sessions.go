package guests

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

const (
	// CodeLength is how many digits a one-time code has.
	CodeLength = 6
	// CodeLifetime is how long a code works.
	CodeLifetime = 10 * time.Minute
	// CodeAttempts is how many times a code may be tried.
	CodeAttempts = 5
	// CodeResendDelay is the time between two codes.
	CodeResendDelay = time.Minute
	// CodesPerDay is how many codes are sent to a guest in a day (UTC).
	CodesPerDay = 10
	// SessionLifetime is how long a browser is known: as long as the
	// longest invitation, so that a link asks for one code only.
	SessionLifetime = MaxInvitationDays * 24 * time.Hour
	// MaxNameLength is the length of the name a guest gives.
	MaxNameLength = 100
)

var (
	// ErrNoSuchLink is returned for the link of no invitation.
	ErrNoSuchLink = errors.New("no such invitation link")
	// ErrInvitationExpired is returned for the link of an expired
	// invitation.
	ErrInvitationExpired = errors.New("invitation is expired")
	// ErrInvitationRevoked is returned for the link of a revoked
	// invitation.
	ErrInvitationRevoked = errors.New("invitation is revoked")
	// ErrCallEnded is returned for the link of a call that ended.
	ErrCallEnded = errors.New("the call ended")
	// ErrLinkUnavailable is returned for a link that may work again: its
	// workspace is locked, its page in the trash, or the channel of its
	// call not public any more.
	ErrLinkUnavailable = errors.New("invitation link is unavailable")
	// ErrCodeTooSoon is returned when asking for a code too soon, or too
	// many times in a day; a *CodeTooSoonError tells when to try again.
	ErrCodeTooSoon = errors.New("too many codes asked")
	// ErrInvalidCode is returned for a wrong code; an *InvalidCodeError
	// tells the tries left.
	ErrInvalidCode = errors.New("invalid code")
	// ErrCodeExpired is returned when there is no code to give: it expired,
	// was used, or was never asked for.
	ErrCodeExpired = errors.New("code is expired")
	// ErrTooManyAttempts is returned when a code was tried too many times.
	ErrTooManyAttempts = errors.New("too many wrong codes")
	// ErrNoSuchSession is returned for a session that is over, unknown, or
	// of someone else than who the link is for.
	ErrNoSuchSession = errors.New("no such guest session")
	// ErrInvalidName is returned for a name that is empty, too long, or
	// with control characters.
	ErrInvalidName = errors.New("invalid guest name")
)

// CodeTooSoonError tells in how long another code may be asked for. It
// wraps [ErrCodeTooSoon].
type CodeTooSoonError struct {
	RetryIn time.Duration
}

// Error implements error.
func (e *CodeTooSoonError) Error() string {
	return fmt.Sprintf("%s: try again in %s", ErrCodeTooSoon, e.RetryIn)
}

// Unwrap gives ErrCodeTooSoon.
func (e *CodeTooSoonError) Unwrap() error { return ErrCodeTooSoon }

// InvalidCodeError tells how many tries a code has left. It wraps
// [ErrInvalidCode].
type InvalidCodeError struct {
	AttemptsLeft int
}

// Error implements error.
func (e *InvalidCodeError) Error() string {
	return fmt.Sprintf("%s: %d attempts left", ErrInvalidCode, e.AttemptsLeft)
}

// Unwrap gives ErrInvalidCode.
func (e *InvalidCodeError) Unwrap() error { return ErrInvalidCode }

// Link is what a link opens, and for whom.
type Link struct {
	Invitation Invitation
	// Guest identifies who it is for: the same for an address in a
	// workspace.
	Guest     types.IDV7
	Workspace workspaces.Workspace
}

// Session is a browser where a guest gave a code.
type Session struct {
	// Name is the one the guest gave; empty until then.
	Name      string
	ExpiresAt time.Time
}

// Device is where a guest gives their code from.
type Device struct {
	// UserAgent is the browser's user agent; cut as the members'
	// ([auth.TruncateUserAgent]).
	UserAgent string
	// IP is kept with the country and region it is in. Nil when unknown.
	IP net.IP
}

// MaskEmail hides most of the local part of an address: it tells who holds
// a link which mailbox to open, not its address.
func MaskEmail(email string) string {
	at := strings.LastIndexByte(email, '@')
	if at <= 0 {
		return "***"
	}
	_, size := utf8.DecodeRuneInString(email)
	return email[:size] + "***" + email[at:]
}

// OpenLink returns what a link opens, checked to work now: its invitation
// is neither expired nor revoked, who sent it still manages the page, and
// guest access is on. It sends and records nothing.
func (i *Instance) OpenLink(ctx context.Context, token string) (Link, error) {
	// The primary: a revocation takes effect at once.
	row, err := i.db.Write().GetRepository().SelectGuestLink(ctx, hashToken(token))
	if db.IsErrNotFound(err) {
		return Link{}, ErrNoSuchLink
	}
	if err != nil {
		return Link{}, i.dbErr("find an invitation link", err)
	}
	v := invitationFromDB(&row.GuestsInvitation)
	endWithCall(&v, row.CallEndedAt)
	link, err := i.check(ctx, v, row.Guest.ID)
	if err == nil && row.Trashed {
		err = ErrLinkUnavailable
	}
	if err != nil {
		return Link{}, err
	}
	return link, nil
}

// check checks an invitation works now, as [Instance.OpenLink] does.
func (i *Instance) check(ctx context.Context, v Invitation, guest types.IDV7) (Link, error) {
	list := []Invitation{v}
	if err := i.settle(ctx, list); err != nil {
		return Link{}, err
	}
	switch list[0].State() {
	case StateRevoked:
		return Link{}, ErrInvitationRevoked
	case StateExpired:
		if v.Kind() == KindCall {
			return Link{}, ErrCallEnded
		}
		return Link{}, ErrInvitationExpired
	case StatePending, StateAccepted:
	}
	w, err := i.workspaces.Get(ctx, list[0].Workspace)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		return Link{}, ErrNoSuchLink
	}
	if err != nil {
		return Link{}, fmt.Errorf("failed to load the workspace: %w", err)
	}
	if w.State() == repository.WorkspaceStateLocked {
		return Link{}, ErrLinkUnavailable
	}
	if err = i.Availability(ctx, w.ID()); err != nil {
		return Link{}, err
	}
	return Link{Invitation: list[0], Guest: guest, Workspace: w}, nil
}

// Inviter is the name of who sent the invitation of a link.
func (i *Instance) Inviter(ctx context.Context, link Link) string {
	if link.Invitation.InvitedBy == nil {
		return link.Workspace.Name()
	}
	name, _, _ := i.inviter(ctx, link.Workspace, *link.Invitation.InvitedBy)
	return name
}

// SendCode mails a one-time code to who a link is for, in the language of
// `l`, replacing the former one. *CodeTooSoonError within
// [CodeResendDelay] of the last one, or after [CodesPerDay] in a day.
func (i *Instance) SendCode(ctx context.Context, token string, l i18n.Locale) error {
	link, err := i.OpenLink(ctx, token)
	if err != nil {
		return err
	}
	if !i.mailing.Enabled(ctx) {
		return ErrNoMailing
	}
	code, err := newCode()
	if err != nil {
		return err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])
	now := time.Now()
	n, err := q.RenewGuestCode(ctx, &repository.RenewGuestCodeParams{
		Workspace: link.Workspace.ID(), Guest: link.Guest, CodeHash: hashCode(token, code),
		ExpiresAt: now.Add(CodeLifetime), SentBefore: now.Add(-CodeResendDelay), MaxSent: CodesPerDay,
	})
	if err != nil {
		return i.dbErr("keep a code", err)
	}
	if n == 0 {
		last, lerr := q.SelectGuestCode(ctx, &repository.SelectGuestCodeParams{
			Workspace: link.Workspace.ID(), Guest: link.Guest,
		})
		if lerr != nil {
			return i.dbErr("read the last code", lerr)
		}
		return &CodeTooSoonError{RetryIn: retryIn(last, now)}
	}
	if _, err = i.mailing.NewMail(ctx, mails.GuestCode(l, link.Workspace, mails.GuestCodeData{
		Email: link.Invitation.Email, Code: code, ExpiresAt: now.Add(CodeLifetime),
		Call: link.Invitation.Kind() == KindCall,
	}), tx[0]); err != nil {
		return fmt.Errorf("failed to queue a code: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	InvitationsCodesSentTotal.Inc()
	return nil
}

// NewSession opens a session for who a link is for, with the code they
// were mailed, and returns its secret token. The session keeps the `device`
// it was opened from. *InvalidCodeError for a wrong
// code, [ErrTooManyAttempts] after [CodeAttempts] of them, [ErrCodeExpired]
// when another code is needed.
func (i *Instance) NewSession(ctx context.Context, token, code string, device Device) (string, Session, error) {
	link, err := i.OpenLink(ctx, token)
	if err != nil {
		return "", Session{}, err
	}
	hash := hashCode(token, code)
	if err = i.tryCode(ctx, link, hash); err != nil {
		switch {
		case errors.Is(err, ErrInvalidCode):
			InvitationsCodesCheckedTotal.Inc("invalid")
		case errors.Is(err, ErrCodeExpired):
			InvitationsCodesCheckedTotal.Inc("expired")
		case errors.Is(err, ErrTooManyAttempts):
			InvitationsCodesCheckedTotal.Inc("too_many")
		}
		return "", Session{}, err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return "", Session{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx[0])
	n, err := q.UseGuestCode(ctx, &repository.UseGuestCodeParams{
		Workspace: link.Workspace.ID(), Guest: link.Guest, CodeHash: hash,
	})
	if err != nil {
		return "", Session{}, i.dbErr("use a code", err)
	}
	if n == 0 {
		return "", Session{}, ErrCodeExpired
	}
	session, sessionHash := newToken()
	out := Session{Name: link.Invitation.Name, ExpiresAt: time.Now().Add(SessionLifetime)}
	insert := &repository.InsertGuestSessionParams{
		Workspace: link.Workspace.ID(), Guest: link.Guest, TokenHash: sessionHash, ExpiresAt: out.ExpiresAt,
		UserAgent: auth.TruncateUserAgent(device.UserAgent),
	}
	i.locate(insert, device.IP)
	if err = q.InsertGuestSession(ctx, insert); err != nil {
		return "", Session{}, i.dbErr("open a guest session", err)
	}
	if err = i.opened(ctx, q, link); err != nil {
		return "", Session{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return "", Session{}, err
	}
	InvitationsCodesCheckedTotal.Inc("valid")
	return session, out, nil
}

// Authenticate checks a link with the session of a browser: both must be
// of the same guest. Everything a guest opens goes through it, on each
// request.
func (i *Instance) Authenticate(ctx context.Context, token, session string) (Link, Session, error) {
	link, err := i.OpenLink(ctx, token)
	if err != nil {
		return Link{}, Session{}, err
	}
	q := i.db.Write().GetRepository()
	row, err := q.SelectGuestSession(ctx, &repository.SelectGuestSessionParams{
		TokenHash: hashToken(session), Workspace: link.Workspace.ID(), Guest: link.Guest,
	})
	if db.IsErrNotFound(err) {
		return Link{}, Session{}, ErrNoSuchSession
	}
	if err != nil {
		return Link{}, Session{}, i.dbErr("find a guest session", err)
	}
	if err = i.opened(ctx, q, link); err != nil {
		return Link{}, Session{}, err
	}
	return link, Session{Name: link.Invitation.Name, ExpiresAt: row.ExpiresAt}, nil
}

// authenticate is Authenticate, for a link of one kind: the others open
// nothing there.
func (i *Instance) authenticate(ctx context.Context, kind Kind, token, session string) (Link, Session, error) {
	link, s, err := i.Authenticate(ctx, token, session)
	if err == nil && link.Invitation.Kind() != kind {
		err = ErrNoSuchLink
	}
	if err != nil {
		return Link{}, Session{}, err
	}
	return link, s, nil
}

// SetName gives a guest the name members see, in all of the workspace.
func (i *Instance) SetName(ctx context.Context, token, session, name string) (Session, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength || strings.ContainsFunc(name, unprintable) {
		return Session{}, ErrInvalidName
	}
	link, s, err := i.Authenticate(ctx, token, session)
	if err != nil {
		return Session{}, err
	}
	if err = i.db.Write().GetRepository().RenameGuest(ctx, &repository.RenameGuestParams{
		Workspace: link.Workspace.ID(), Guest: link.Guest, Name: name,
	}); err != nil {
		return Session{}, i.dbErr("name a guest", err)
	}
	s.Name = name
	return s, nil
}

// locate sets the IP of a session, and the country and region it is in when
// they are known.
func (i *Instance) locate(s *repository.InsertGuestSessionParams, ip net.IP) {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return
	}
	s.Ip = new(addr.Unmap())
	if at, found := i.geoip.Lookup(ip); found {
		s.Country, s.Region = db.NullString(at.Country), db.NullString(at.Region)
	}
}

// tryCode counts a try of a guest's code, then compares it: tries made at
// once cannot pass [CodeAttempts] together.
func (i *Instance) tryCode(ctx context.Context, link Link, hash []byte) error {
	q := i.db.Write().GetRepository()
	row, err := q.TryGuestCode(ctx, &repository.TryGuestCodeParams{
		Workspace: link.Workspace.ID(), Guest: link.Guest, MaxAttempts: CodeAttempts,
	})
	if db.IsErrNotFound(err) {
		return i.noCode(ctx, q, link)
	}
	if err != nil {
		return i.dbErr("try a code", err)
	}
	if subtle.ConstantTimeCompare(row.CodeHash, hash) == 1 {
		return nil
	}
	if left := CodeAttempts - int(row.Attempts); left > 0 {
		return &InvalidCodeError{AttemptsLeft: left}
	}
	return ErrTooManyAttempts
}

// noCode tells why there is no code left to try.
func (i *Instance) noCode(ctx context.Context, q repository.Querier, link Link) error {
	last, err := q.SelectGuestCode(ctx, &repository.SelectGuestCodeParams{
		Workspace: link.Workspace.ID(), Guest: link.Guest,
	})
	switch {
	case db.IsErrNotFound(err):
		return ErrCodeExpired
	case err != nil:
		return i.dbErr("read the last code", err)
	case last.CodeHash != nil && last.ExpiresAt.After(time.Now()):
		return ErrTooManyAttempts
	}
	return ErrCodeExpired
}

// opened dates when the guest first came in with an invitation.
func (i *Instance) opened(ctx context.Context, q repository.Querier, link Link) error {
	if link.Invitation.OpenedAt != nil {
		return nil
	}
	if err := q.OpenGuestInvitation(ctx, &repository.OpenGuestInvitationParams{
		Workspace: link.Workspace.ID(), ID: link.Invitation.ID,
	}); err != nil {
		return i.dbErr("open an invitation", err)
	}
	return nil
}

// retryIn is the time before another code may be asked for.
func retryIn(last *repository.GuestsCode, now time.Time) time.Duration {
	wait := last.SentAt.Add(CodeResendDelay).Sub(now)
	if last.Sent >= CodesPerDay {
		wait = max(wait, now.UTC().Truncate(24*time.Hour).Add(24*time.Hour).Sub(now))
	}
	return max(wait, time.Second)
}

// newCode makes a one-time code of [CodeLength] digits.
func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("failed to make a code: %w", err)
	}
	return fmt.Sprintf("%0*d", CodeLength, n), nil
}

// hashCode is what is kept of a code. The secret of the link it was asked
// with, which is not kept either, is part of it: a code alone is short
// enough to be found from its hash.
func hashCode(token, code string) []byte {
	sum := sha256.Sum256([]byte(token + ":" + code))
	return sum[:]
}

// unprintable tells the characters refused in a name: those that do not
// show, or change how the text around shows.
func unprintable(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError
}
