package integrations

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// ErrCannotJoinCalls is returned for a member who cannot be invited to calls
// as a bot: a person, or the bot of an integration that is off, not set up,
// or does not ask for it (see [Integration.CanJoinCalls]).
var ErrCannotJoinCalls = errors.New("not a bot that joins calls")

// DirectoryModule is the fx module of the [Directory].
var DirectoryModule = fx.Module("integrationsdirectory",
	fx.Provide(fx.Annotate(
		NewDirectory,
		fx.From(new(*plans.Instance), new(*settings.Instance), new(*workspacesettings.Instance)),
	)),
)

// Directory tells the integrations behind the bots of a workspace, and
// which of them join calls. It is apart from
// [Instance], which reads the calendars, for what the calendars need to
// use it: the chats.
type Directory struct {
	switches  switches
	publicURL string
	db        db.Handler
	logger    *zap.Logger
}

// NewDirectory creates the directory. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func NewDirectory(
	p Plans,
	s Settings,
	ws WorkspaceSettings,
	publicURL PublicURL,
	handler db.Handler,
	logger *zap.Logger,
) *Directory {
	return &Directory{
		switches:  switches{plans: p, settings: s, wsSettings: ws},
		publicURL: strings.TrimSuffix(string(publicURL), "/"),
		db:        handler,
		logger:    log.ComponentLogger(logger, "integrationsdirectory"),
	}
}

// CallBots gives, of some members of a workspace, the integrations of those
// that are bots able to join calls now, by bot: none while integrations are
// off. Read on the primary, in tx if any.
func (d *Directory) CallBots(
	ctx context.Context,
	workspace types.IDV7,
	users []types.IDV7,
	tx ...pgx.Tx,
) (map[types.IDV7]Integration, error) {
	out := map[types.IDV7]Integration{}
	if len(users) == 0 {
		return out, nil
	}
	q := d.db.Write().GetRepository()
	if len(tx) > 0 && tx[0] != nil {
		q = q.WithTx(tx[0])
	}
	rows, err := q.SelectIntegrationsByBots(ctx, &repository.SelectIntegrationsByBotsParams{
		Workspace: workspace, Bots: users,
	})
	if err != nil {
		d.logger.Warn("failed to read the integrations of bots", zap.Error(err))
		return nil, db.Error(err)
	}
	list, err := fromRows(rows)
	if err != nil {
		return nil, err
	}
	for _, in := range list {
		if in.CanJoinCalls() {
			out[in.Bot] = in
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	err = d.switches.availability(ctx, workspace)
	if errors.Is(err, ErrUnavailable) {
		return map[types.IDV7]Integration{}, nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CallBot gives the integration of a bot able to join calls now, as
// [Directory.CallBots]: [ErrCannotJoinCalls] for any other member.
func (d *Directory) CallBot(ctx context.Context, workspace, bot types.IDV7, tx ...pgx.Tx) (Integration, error) {
	bots, err := d.CallBots(ctx, workspace, []types.IDV7{bot}, tx...)
	if err != nil {
		return Integration{}, err
	}
	in, ok := bots[bot]
	if !ok {
		return Integration{}, ErrCannotJoinCalls
	}
	return in, nil
}

// BotIntegration gives the integration in place behind a bot of a
// workspace, whether integrations are on or not ([Directory.Availability]):
// [ErrNoSuchIntegration] for a person, or the bot of one removed. Read on
// the primary, in tx if any.
func (d *Directory) BotIntegration(
	ctx context.Context,
	workspace, bot types.IDV7,
	tx ...pgx.Tx,
) (Integration, error) {
	q := d.db.Write().GetRepository()
	if len(tx) > 0 && tx[0] != nil {
		q = q.WithTx(tx[0])
	}
	rows, err := q.SelectIntegrationsByBots(ctx, &repository.SelectIntegrationsByBotsParams{
		Workspace: workspace, Bots: []types.IDV7{bot},
	})
	if err != nil {
		d.logger.Warn("failed to read the integration of a bot", zap.Error(err))
		return Integration{}, db.Error(err)
	}
	list, err := fromRows(rows)
	if err != nil {
		return Integration{}, err
	}
	if len(list) == 0 || list[0].RemovedAt != nil {
		return Integration{}, ErrNoSuchIntegration
	}
	return list[0], nil
}

// Availability is [Instance.Availability].
func (d *Directory) Availability(ctx context.Context, workspace types.IDV7) error {
	return d.switches.availability(ctx, workspace)
}

// LogoURL is the address of an integration's logo, from the hash of the
// stored one; empty without a logo.
func (d *Directory) LogoURL(integration types.IDV7, hash string) string {
	path := Integration{ID: integration, LogoHash: hash}.LogoPath()
	if path == "" {
		return ""
	}
	return d.publicURL + path
}
