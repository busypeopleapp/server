package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleRecoverPost handles the POST request for user credentials recovering.
func (r *Resources) HandleRecoverPost(ctx context.Context, in RecoverPostInput) (http.Header, error) {
	if !r.mailing.Enabled(ctx) {
		return nil, resterrors.NewNoMailing()
	}

	tx, err := r.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	committed := false

	defer func(hasCommitted *bool) {
		if *hasCommitted {
			return
		}
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			r.logger.Warn("failed to rollback", zap.Error(rollbackErr))
		}
	}(&committed)

	usr, err := r.users.GetByEmail(ctx, in.Email, tx)
	if err != nil {
		// Do not tell that user does not exists.
		if errors.Is(err, users.ErrNoSuchUser) {
			users.AccountsRecoveriesTotal.Inc("ignored")
			return nil, nil
		}
		return nil, fmt.Errorf("failed to search user: %w", err)
	}

	// Do not tell that user cannot recover.
	if in.Workspace == nil && !usr.InstanceAdmin() {
		users.AccountsRecoveriesTotal.Inc("ignored")
		return nil, nil
	}
	if in.Workspace != nil {
		member, errMember := in.Workspace.IsMember(ctx, usr.ID(), tx)
		if errMember != nil {
			return nil, fmt.Errorf("failed to check user ws membership: %w", errMember)
		}
		if !member {
			users.AccountsRecoveriesTotal.Inc("ignored")
			return nil, nil
		}
	}

	msg, err := r.recoverMail(ctx, usr, in.Workspace, tx)
	if err != nil {
		return nil, err
	}

	_, err = r.mailing.NewMail(ctx, msg, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to send mail: %w", err)
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return nil, fmt.Errorf("failed to commit: %w", commitErr)
	}

	committed = true
	users.AccountsRecoveriesTotal.Inc("requested")
	return nil, nil
}

// RegisterRecoverPostRoute registers the POST request for user credentials recovering.
func (r *Resources) RegisterRecoverPostRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/recover",
		r.HandleRecoverPost,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusNoContent,
			&UserOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "If user exists, recover email is sent"),
		),
		route.WithResponse(
			http.StatusNotImplemented,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Mailing is disabled on this instance"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Ask for credentials recovery")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"If provided email address exists for a user and mailing is enabled, send a recovery email.",
			),
		),
		route.WithRatelimitAnonymous(5),
		route.WithRatelimitAuthenticated(5),
	)
}

// recoverMail builds the mail to recover an account from `ws`, nil for the
// instance's administration. It tells until when the link works in the time
// zone of the user, else of the workspace.
func (r *Resources) recoverMail(
	ctx context.Context,
	usr users.User,
	ws workspaces.Workspace,
	tx pgx.Tx,
) (*mailing.Message, error) {
	var id types.NullIDV7
	var zone *time.Location
	if ws != nil {
		var err error
		if zone, err = r.workHours.Location(ctx, ws.ID(), usr.TimeZone()); err != nil {
			return nil, fmt.Errorf("failed to read the time zone: %w", err)
		}
		id = ws.NullID()
	}
	msg, err := mails.AccountRecover(ctx, r.auth, usr, id, zone, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to generate mail: %w", err)
	}
	return msg, nil
}
