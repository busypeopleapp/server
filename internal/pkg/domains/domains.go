package domains

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

const (
	// RecordPrefix is the label in front of a domain where its TXT record
	// goes: `_busypeople-verification.example.com`.
	RecordPrefix = "_busypeople-verification"
	// ValuePrefix starts the value of the TXT record, followed by the
	// domain's token.
	ValuePrefix = "busypeople-verification="
	// MaxDomains is the most domains a workspace adds.
	MaxDomains = 20
	// CheckInterval is how often a verified domain is checked again.
	CheckInterval = 24 * time.Hour
	// SuspensionGrace is how long a domain stays suspended before going
	// back to pending, which frees it for another workspace.
	SuspensionGrace = 7 * 24 * time.Hour
)

// Status is where a domain stands.
type Status string

// The statuses of a domain.
const (
	// StatusPending is a domain whose record was not found yet.
	StatusPending Status = "pending"
	// StatusVerified is a domain whose record was found, and still is.
	StatusVerified Status = "verified"
	// StatusSuspended is a verified domain whose last check did not find
	// the record: it does not count until a check finds it again.
	StatusSuspended Status = "suspended"
)

var (
	// ErrInvalidDomain is not a domain name.
	ErrInvalidDomain = errors.New("invalid domain")
	// ErrDomainExists is a domain the workspace already added.
	ErrDomainExists = errors.New("domain already added")
	// ErrTooManyDomains is a workspace with [MaxDomains] already.
	ErrTooManyDomains = errors.New("too many domains")
	// ErrNoSuchDomain is not a domain of the workspace.
	ErrNoSuchDomain = errors.New("no such domain")
	// ErrRecordNotFound is a domain whose TXT record was not found.
	ErrRecordNotFound = errors.New("verification record not found")
	// ErrLookupFailed is a DNS lookup that failed (not an answer without
	// the record): try again later.
	ErrLookupFailed = errors.New("DNS lookup failed")
	// ErrDomainTaken is a domain another workspace verified.
	ErrDomainTaken = errors.New("domain verified by another workspace")
)

// Domain is a domain of a workspace.
type Domain struct {
	ID        types.IDV7
	Workspace types.IDV7
	// Domain is lowercase, in ASCII (IDN as punycode).
	Domain string
	Status Status
	// RecordName and RecordValue are the TXT record to add to the DNS.
	RecordName    string
	RecordValue   string
	Created       time.Time
	VerifiedAt    *time.Time
	LastCheckedAt *time.Time
	SuspendedAt   *time.Time
}

// List returns the domains of a workspace, by name.
func (i *Instance) List(ctx context.Context, workspace types.IDV7) ([]Domain, error) {
	rows, err := i.db.Read().GetRepository().SelectWorkspaceDomains(ctx, workspace)
	if err != nil {
		return nil, db.Error(err)
	}
	out := make([]Domain, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRow(row))
	}
	return out, nil
}

// Add adds a pending domain to a workspace, with the token of its TXT
// record. admin is the workspace admin adding it.
func (i *Instance) Add(ctx context.Context, workspace types.IDV7, domain string, admin types.IDV7) (Domain, error) {
	name, ok := workspacesettings.NormalizeDomain(domain)
	if !ok {
		return Domain{}, ErrInvalidDomain
	}
	q := i.db.Write().GetRepository()
	count, err := q.CountWorkspaceDomains(ctx, workspace)
	if err != nil {
		return Domain{}, db.Error(err)
	}
	if count >= MaxDomains {
		return Domain{}, ErrTooManyDomains
	}
	token, err := newToken()
	if err != nil {
		return Domain{}, err
	}
	row, err := q.InsertWorkspaceDomain(ctx, &repository.InsertWorkspaceDomainParams{
		Workspace: workspace,
		Domain:    name,
		Token:     token,
	})
	if db.IsUniqueViolation(err) {
		return Domain{}, ErrDomainExists
	}
	if err != nil {
		return Domain{}, db.Error(err)
	}
	i.log(ctx, &admin, repository.AdminLogActionCreate, row, "")
	return fromRow(row), nil
}

// Verify looks up the TXT record of a domain of a workspace, and verifies
// it when found ([ErrRecordNotFound] otherwise, [ErrLookupFailed] when the
// DNS did not answer). A suspended domain found again is verified again.
func (i *Instance) Verify(ctx context.Context, workspace, id, admin types.IDV7) (Domain, error) {
	row, err := i.db.Read().GetRepository().SelectWorkspaceDomain(ctx, &repository.SelectWorkspaceDomainParams{
		ID:        id,
		Workspace: workspace,
	})
	if db.IsErrNotFound(err) {
		return Domain{}, ErrNoSuchDomain
	}
	if err != nil {
		return Domain{}, db.Error(err)
	}
	q := i.db.Write().GetRepository()
	taken, err := q.WorkspaceDomainVerifiedElsewhere(ctx, &repository.WorkspaceDomainVerifiedElsewhereParams{
		Domain:    row.Domain,
		Workspace: workspace,
	})
	if err != nil {
		return Domain{}, db.Error(err)
	}
	if taken {
		return Domain{}, ErrDomainTaken
	}
	found, err := i.lookup(ctx, row)
	if err != nil {
		return Domain{}, err
	}
	if !found {
		return Domain{}, ErrRecordNotFound
	}
	verified, err := q.VerifyWorkspaceDomain(ctx, &repository.VerifyWorkspaceDomainParams{ID: id, Workspace: workspace})
	if db.IsUniqueViolation(err) {
		return Domain{}, ErrDomainTaken
	}
	if db.IsErrNotFound(err) {
		return Domain{}, ErrNoSuchDomain
	}
	if err != nil {
		return Domain{}, db.Error(err)
	}
	i.log(ctx, &admin, repository.AdminLogActionUpdate, verified, string(StatusVerified))
	return fromRow(verified), nil
}

// Remove removes a domain of a workspace.
func (i *Instance) Remove(ctx context.Context, workspace, id, admin types.IDV7) error {
	q := i.db.Write().GetRepository()
	row, err := q.SelectWorkspaceDomain(ctx, &repository.SelectWorkspaceDomainParams{ID: id, Workspace: workspace})
	if db.IsErrNotFound(err) {
		return ErrNoSuchDomain
	}
	if err != nil {
		return db.Error(err)
	}
	n, err := q.DeleteWorkspaceDomain(ctx, &repository.DeleteWorkspaceDomainParams{ID: id, Workspace: workspace})
	if err != nil {
		return db.Error(err)
	}
	if n == 0 {
		return ErrNoSuchDomain
	}
	i.log(ctx, &admin, repository.AdminLogActionDelete, row, "")
	return nil
}

// Covers tells whether an email address is on a domain the workspace
// verified, and whose last check found its record: the workspace's own
// identity providers can sign it in.
func (i *Instance) Covers(ctx context.Context, workspace types.IDV7, email string) (bool, error) {
	domain, ok := workspacesettings.EmailDomain(email)
	if !ok {
		return false, nil
	}
	covered, err := i.db.Read().GetRepository().WorkspaceDomainCovered(ctx, &repository.WorkspaceDomainCoveredParams{
		Workspace: workspace,
		Domain:    domain,
	})
	if err != nil {
		return false, db.Error(err)
	}
	return covered, nil
}

// lookup tells whether the TXT record of a domain holds its token. An
// answer without it (no such name included) is not found; a failed lookup
// is [ErrLookupFailed].
func (i *Instance) lookup(ctx context.Context, row *repository.WorkspaceDomain) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	records, err := i.resolver.LookupTXT(ctx, recordName(row.Domain))
	if dnsErr, ok := errors.AsType[*net.DNSError](err); ok && dnsErr.IsNotFound {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrLookupFailed, err)
	}
	want := ValuePrefix + row.Token
	for _, r := range records {
		if strings.TrimSpace(r) == want {
			return true, nil
		}
	}
	return false, nil
}

// log records a change of a domain in the admin log; admin is nil for the
// daily checks. A failure is only logged.
func (i *Instance) log(
	ctx context.Context,
	admin *types.IDV7,
	action repository.AdminLogAction,
	row *repository.WorkspaceDomain,
	status string,
) {
	metadata := map[string]string{"workspace": row.Workspace.String(), "domain": row.Domain}
	if status != "" {
		metadata["status"] = status
	}
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeWorkspaceDomain,
		SubjectID:   row.ID.String(),
		Metadata:    metadata,
	}); err != nil {
		i.logger.Warn("failed to record a domain change in the admin log", zap.Error(err))
	}
}

// lookupTimeout bounds a DNS lookup.
const lookupTimeout = 10 * time.Second

// fromRow is the Domain of a row.
func fromRow(row *repository.WorkspaceDomain) Domain {
	d := Domain{
		ID:            row.ID,
		Workspace:     row.Workspace,
		Domain:        row.Domain,
		Status:        StatusPending,
		RecordName:    recordName(row.Domain),
		RecordValue:   ValuePrefix + row.Token,
		Created:       row.Created,
		VerifiedAt:    db.ToTimePTR(row.VerifiedAt),
		LastCheckedAt: db.ToTimePTR(row.LastCheckedAt),
		SuspendedAt:   db.ToTimePTR(row.SuspendedAt),
	}
	switch {
	case d.SuspendedAt != nil:
		d.Status = StatusSuspended
	case d.VerifiedAt != nil:
		d.Status = StatusVerified
	}
	return d
}

// recordName is where the TXT record of a domain goes.
func recordName(domain string) string {
	return RecordPrefix + "." + domain
}

// newToken is a random token for a TXT record.
func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate a token: %w", err)
	}
	return hex.EncodeToString(b), nil
}
