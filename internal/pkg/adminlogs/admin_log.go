package adminlogs

import (
	"net/netip"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// AdminLog is a single admin operation log entry.
type AdminLog struct {
	data *repository.AdminLog
}

// AdminLogFromDB creates an AdminLog instance from a *repository.AdminLog.
func AdminLogFromDB(data *repository.AdminLog) *AdminLog {
	return &AdminLog{data: data}
}

// ID returns the identifier of the log entry.
func (l *AdminLog) ID() types.IDV7 {
	return l.data.ID
}

// Admin returns the acting admin user ID, or nil for system-initiated events.
func (l *AdminLog) Admin() *types.IDV7 {
	if !l.data.Admin.Valid {
		return nil
	}
	id := l.data.Admin.IDV7
	return &id
}

// CreatedAt returns when the entry was recorded.
func (l *AdminLog) CreatedAt() time.Time {
	return l.data.CreatedAt
}

// Action returns the kind of action performed.
func (l *AdminLog) Action() repository.AdminLogAction {
	return l.data.Action
}

// SubjectType returns the kind of resource the action targeted.
func (l *AdminLog) SubjectType() repository.AdminLogSubjectType {
	return l.data.SubjectType
}

// SubjectID returns the identifier of the targeted resource.
func (l *AdminLog) SubjectID() string {
	return l.data.SubjectID
}

// Metadata returns the structured payload as raw JSON.
func (l *AdminLog) Metadata() []byte {
	return l.data.Metadata
}

// RequestID returns the originating HTTP request ID, or nil if not set.
func (l *AdminLog) RequestID() *types.IDV7 {
	if !l.data.RequestID.Valid {
		return nil
	}
	id := l.data.RequestID.IDV7
	return &id
}

// IPAddress returns the originating IP address, or nil if not set.
func (l *AdminLog) IPAddress() *netip.Addr {
	return l.data.IpAddress
}
