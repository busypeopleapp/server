package adminlogs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/pkg/types"
)

// CreateParams represents the parameters to record an admin log entry.
type CreateParams struct {
	// Admin is the acting admin user ID. nil records a system-initiated event.
	Admin *types.IDV7
	// Action is the kind of action being recorded.
	Action repository.AdminLogAction
	// SubjectType is the kind of resource the action targeted.
	SubjectType repository.AdminLogSubjectType
	// SubjectID is the identifier of the targeted resource.
	SubjectID string
	// Metadata is the structured payload. nil/empty stores `{}`.
	Metadata map[string]string
	// RequestID is the originating HTTP request ID.
	// nil falls back to the request ID stored in ctx by the requestid
	// middleware; if none is present, the entry has no request ID.
	RequestID *types.IDV7
	// IPAddress is the originating IP address.
	// nil falls back to the address stored in ctx by the remoteaddr
	// middleware; if none is present, the entry has no IP address.
	IPAddress *netip.Addr
}

// Create records a new admin log entry and returns it.
func (i *Instance) Create(ctx context.Context, params CreateParams, tx ...pgx.Tx) (*AdminLog, error) {
	metadata := []byte("{}")
	if len(params.Metadata) > 0 {
		var err error
		metadata, err = json.Marshal(params.Metadata)
		if err != nil {
			return nil, fmt.Errorf("encode metadata: %w", err)
		}
	}

	requestID := params.RequestID
	if requestID == nil && requestid.Has(ctx) {
		id := requestid.Get(ctx)
		requestID = &id
	}

	ipAddress := params.IPAddress
	if ipAddress == nil {
		if addr, ok := netip.AddrFromSlice(remoteaddr.Get(ctx).IP); ok {
			unmapped := addr.Unmap()
			ipAddress = &unmapped
		}
	}

	dbParams := &repository.InsertAdminLogParams{
		Action:      params.Action,
		SubjectType: params.SubjectType,
		SubjectID:   params.SubjectID,
		Metadata:    metadata,
		Admin:       types.NewNullIDV7FromIDV7(params.Admin),
		RequestID:   types.NewNullIDV7FromIDV7(requestID),
		IpAddress:   ipAddress,
	}

	queries := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	row, err := queries.InsertAdminLog(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to create admin log")
		return nil, db.Error(err)
	}
	EntriesTotal.Inc(string(params.Action), string(params.SubjectType))
	return AdminLogFromDB(row), nil
}
