package integrations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Errors of integrations.
var (
	// ErrNoSuchIntegration is returned for an integration that is not one
	// of the workspace's, or was removed.
	ErrNoSuchIntegration = errors.New("no such integration")
	// ErrUnavailable is returned when integrations are off in a workspace;
	// an *UnavailableError tells which switch.
	ErrUnavailable = errors.New("integrations are off")
	// ErrLimit is returned when adding one more integration than the
	// workspace may have.
	ErrLimit = errors.New("too many integrations")
	// ErrAlreadyAdded is returned when adding a manifest URL the workspace
	// already has.
	ErrAlreadyAdded = errors.New("integration already added")
	// ErrManifestChanged is returned when the manifest is not the one the
	// admin saw: its digest differs.
	ErrManifestChanged = errors.New("the manifest changed")
	// ErrUnreachable is returned when a manifest cannot be fetched.
	ErrUnreachable = errors.New("manifest unreachable")
	// ErrNoPendingUpdate is returned when approving an integration with no
	// update waiting.
	ErrNoPendingUpdate = errors.New("no update waiting for approval")
	// ErrInvalidCode is returned for a setup or settings code unknown,
	// expired or already used.
	ErrInvalidCode = errors.New("invalid code")
	// ErrNoSettings is returned when opening the settings of an integration
	// whose manifest has no settings_url.
	ErrNoSettings = errors.New("the integration has no settings page")
	// ErrNotSetUp is returned when opening the settings of an integration
	// that waits for its setup.
	ErrNotSetUp = errors.New("the integration is not set up")
	// ErrInvalidClient is returned when an integration fails to
	// authenticate: unknown, wrong secret, removed or not set up.
	ErrInvalidClient = errors.New("invalid client")
	// ErrInvalidToken is returned for an access token unknown or expired.
	ErrInvalidToken = errors.New("invalid token")
)

// StoppedBy names the switch that stops a workspace's integrations.
type StoppedBy string

// The switches.
const (
	StoppedByInstance  StoppedBy = "instance"
	StoppedByPlan      StoppedBy = "plan"
	StoppedByWorkspace StoppedBy = "workspace"
)

// UnavailableError tells which switch turned integrations off. It wraps
// [ErrUnavailable].
type UnavailableError struct {
	By StoppedBy
}

// Error implements error.
func (e *UnavailableError) Error() string {
	return fmt.Sprintf("integrations are off (%s)", e.By)
}

// Unwrap gives ErrUnavailable.
func (e *UnavailableError) Unwrap() error {
	return ErrUnavailable
}

// Integration is an integration added to a workspace.
type Integration struct {
	ID        types.IDV7
	Workspace types.IDV7
	// Bot is its bot user.
	Bot         types.IDV7
	ManifestURL string
	// Handle is how people mention its bot, without the @.
	Handle string
	// Manifest is the manifest its admins approved.
	Manifest       Manifest
	ManifestDigest string
	// Pending is a manifest asking for more scopes or events, waiting for
	// an admin's approval; nil without one.
	Pending       *Manifest
	PendingDigest string
	// SetUp tells the integration exchanged its setup code and holds a
	// secret.
	SetUp bool
	// LogoHash identifies its stored logo; empty without one.
	LogoHash string
	// Warning is the problem with its latest manifest fetch (unreachable,
	// invalid), since WarningSince; nil when it went well.
	Warning      *string
	WarningSince *time.Time
	AddedBy      *types.IDV7
	AddedAt      time.Time
	// RemovedAt is when its admins removed it; nil while in place.
	RemovedAt *time.Time
	// secretGeneration changes with each new secret.
	secretGeneration int32
	// secretHash is the SHA-256 of its client secret, nil without one.
	secretHash []byte
}

// Delivery is how the integration receives its events: by webhook when
// its manifest names one, else over the WebSocket.
func (in Integration) Delivery() string {
	if in.Manifest.WebhookURL != "" {
		return "webhook"
	}
	return "websocket"
}

// Mentionable tells whether mentioning the integration's bot asks it
// something: it is in place and set up, and hears bot.mentioned (its
// manifest asks for it, with a read scope). Whether integrations work in
// the workspace is told apart ([Instance.Availability]).
func (in Integration) Mentionable() bool {
	return in.RemovedAt == nil && in.SetUp && in.wants(EventBotMentioned)
}

// CanJoinCalls tells whether the integration's bot may be invited to calls:
// it is in place and set up, and hears call.invited (its manifest asks for
// it, with calls:read). Whether integrations work in the workspace is told
// apart ([Instance.Availability]).
func (in Integration) CanJoinCalls() bool {
	return in.RemovedAt == nil && in.SetUp && in.wants(EventCallInvited)
}

// HearsActions tells whether using an action of the bot's messages tells it
// something: it is in place and set up, and hears message.action (its
// manifest asks for it, with chats:read). Whether integrations work in the
// workspace is told apart ([Instance.Availability]).
func (in Integration) HearsActions() bool {
	return in.RemovedAt == nil && in.SetUp && in.wants(EventMessageAction)
}

// HearsForms tells whether the forms that people submit reach the bot, and
// with opened, the forms it is asked for: it is in place and set up, and
// hears form.submitted (and form.opened), with chats:read.
func (in Integration) HearsForms(opened bool) bool {
	return in.RemovedAt == nil && in.SetUp && in.wants(EventFormSubmitted) && (!opened || in.wants(EventFormOpened))
}

// OnlySends tells whether people cannot write to the bot in a direct chat:
// its manifest says it reads nothing there.
func (in Integration) OnlySends() bool {
	return in.Manifest.DirectChats == DirectChatsReadOnly
}

// CanOpenSettings tells whether admins may open the integration's own
// settings ([Instance.SettingsRedirect]): it is in place and set up, and its
// manifest has a settings_url. Whether integrations work in the workspace is
// told apart ([Instance.Availability]).
func (in Integration) CanOpenSettings() bool {
	return in.RemovedAt == nil && in.SetUp && in.Manifest.SettingsURL != ""
}

// Availability tells whether integrations work in a workspace: nil when
// all three switches are on, else an *UnavailableError naming the first
// one off (instance, plan, then workspace).
func (i *Instance) Availability(ctx context.Context, workspace types.IDV7) error {
	return switches{plans: i.plans, settings: i.settings, wsSettings: i.wsSettings}.availability(ctx, workspace)
}

// Max is how many integrations the workspace may have: its setting, which
// workspacesettings caps by its plan's limit.
func (i *Instance) Max(ctx context.Context, workspace types.IDV7) (int64, error) {
	n, err := i.wsSettings.Int(ctx, workspace, WorkspaceMax)
	if err != nil {
		return 0, fmt.Errorf("failed to read the most integrations: %w", err)
	}
	return n, nil
}

// List gives the integrations in place in a workspace, oldest first.
func (i *Instance) List(ctx context.Context, workspace types.IDV7) ([]Integration, error) {
	rows, err := i.db.Read().GetRepository().SelectIntegrations(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to list integrations", zap.Error(err))
		return nil, db.Error(err)
	}
	out, err := fromRows(rows)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Count is how many integrations a workspace has in place.
func (i *Instance) Count(ctx context.Context, workspace types.IDV7) (int64, error) {
	n, err := i.db.Read().GetRepository().CountIntegrations(ctx, workspace)
	if err != nil {
		return 0, db.Error(err)
	}
	return n, nil
}

// Get gives an integration in place in a workspace.
func (i *Instance) Get(ctx context.Context, workspace, id types.IDV7) (Integration, error) {
	row, err := i.db.Read().GetRepository().SelectIntegration(ctx, &repository.SelectIntegrationParams{
		ID: id, Workspace: workspace,
	})
	if db.IsErrNotFound(err) {
		return Integration{}, ErrNoSuchIntegration
	}
	if err != nil {
		return Integration{}, db.Error(err)
	}
	in, err := fromRow(row)
	if err != nil {
		return Integration{}, err
	}
	if in.RemovedAt != nil {
		return Integration{}, ErrNoSuchIntegration
	}
	return in, nil
}

// Bots gives the integrations of some bots of a workspace, removed ones
// included, by bot.
func (i *Instance) Bots(
	ctx context.Context,
	workspace types.IDV7,
	bots []types.IDV7,
) (map[types.IDV7]Integration, error) {
	out := make(map[types.IDV7]Integration, len(bots))
	if len(bots) == 0 {
		return out, nil
	}
	rows, err := i.db.Read().GetRepository().SelectIntegrationsByBots(ctx, &repository.SelectIntegrationsByBotsParams{
		Workspace: workspace, Bots: bots,
	})
	if err != nil {
		return nil, db.Error(err)
	}
	list, err := fromRows(rows)
	if err != nil {
		return nil, err
	}
	for _, in := range list {
		out[in.Bot] = in
	}
	return out, nil
}

// Logo gives an integration's logo, as a PNG of size pixels at most (64,
// 128 or 256), and its hash; ErrNoSuchIntegration without one. Logos are
// public, as the bots' pictures: an image request sends no credentials.
func (i *Instance) Logo(ctx context.Context, id types.IDV7, size int) ([]byte, string, error) {
	row, err := i.db.Read().GetRepository().SelectIntegrationLogo(ctx, id)
	if db.IsErrNotFound(err) || (err == nil && len(row.Logo) == 0) {
		return nil, "", ErrNoSuchIntegration
	}
	if err != nil {
		return nil, "", db.Error(err)
	}
	b, err := scaleLogo(row.Logo, size)
	if err != nil {
		return nil, "", err
	}
	return b, db.ToString(row.LogoHash), nil
}

// switches are what turns the integrations of a workspace on and off.
type switches struct {
	plans      Plans
	settings   Settings
	wsSettings WorkspaceSettings
}

// availability is [Instance.Availability].
func (s switches) availability(ctx context.Context, workspace types.IDV7) error {
	on, err := s.settings.GetBool(ctx, SettingsCategory, SettingsEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether integrations are allowed: %w", err)
	}
	if !on {
		return &UnavailableError{By: StoppedByInstance}
	}
	ent, err := s.plans.Entitlements(ctx, workspace)
	if err != nil {
		return fmt.Errorf("failed to read the workspace's plan: %w", err)
	}
	if !ent.Includes(PlanFeature) {
		return &UnavailableError{By: StoppedByPlan}
	}
	on, err = s.wsSettings.Bool(ctx, workspace, WorkspaceEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether the workspace turned integrations on: %w", err)
	}
	if !on {
		return &UnavailableError{By: StoppedByWorkspace}
	}
	return nil
}

// fromRow reads an integration row.
func fromRow(r *repository.Integration) (Integration, error) {
	m, err := manifestFromJSON(r.Manifest)
	if err != nil {
		return Integration{}, err
	}
	in := Integration{
		ID:               r.ID,
		Workspace:        r.Workspace,
		Bot:              r.Bot,
		ManifestURL:      r.ManifestUrl,
		Handle:           r.Handle,
		Manifest:         m,
		ManifestDigest:   r.ManifestDigest,
		PendingDigest:    db.ToString(r.PendingDigest),
		SetUp:            r.State == stateActive && len(r.SecretHash) > 0,
		LogoHash:         db.ToString(r.LogoHash),
		Warning:          db.ToStringPTR(r.ManifestWarning),
		WarningSince:     db.ToTimePTR(r.ManifestWarningAt),
		AddedBy:          idPtr(r.AddedBy),
		AddedAt:          r.AddedAt,
		RemovedAt:        db.ToTimePTR(r.RemovedAt),
		secretGeneration: r.SecretGeneration,
		secretHash:       r.SecretHash,
	}
	if len(r.PendingManifest) > 0 {
		p, perr := manifestFromJSON(r.PendingManifest)
		if perr != nil {
			return Integration{}, perr
		}
		in.Pending = &p
	}
	return in, nil
}

// fromRows reads integration rows.
func fromRows(rows []*repository.Integration) ([]Integration, error) {
	out := make([]Integration, 0, len(rows))
	for _, r := range rows {
		in, err := fromRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

// lockForUpdate reads an integration in place, locked for the
// transaction.
func (i *Instance) lockForUpdate(ctx context.Context, tx pgx.Tx, workspace, id types.IDV7) (Integration, error) {
	row, err := i.db.Write().GetRepository().WithTx(tx).SelectIntegrationForUpdate(
		ctx, &repository.SelectIntegrationForUpdateParams{ID: id, Workspace: workspace})
	if db.IsErrNotFound(err) {
		return Integration{}, ErrNoSuchIntegration
	}
	if err != nil {
		return Integration{}, db.Error(err)
	}
	in, err := fromRow(row)
	if err != nil {
		return Integration{}, err
	}
	if in.RemovedAt != nil {
		return Integration{}, ErrNoSuchIntegration
	}
	return in, nil
}

// idPtr is a nullable id as a pointer, nil when null.
func idPtr(v types.NullIDV7) *types.IDV7 {
	if !v.Valid {
		return nil
	}
	return new(v.IDV7)
}

// stateActive is the state of an integration that ran its setup.
const stateActive = "active"

// randomToken returns n random bytes, base64url.
func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashToken is the SHA-256 kept of a token, secret or code.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// inTx runs fn in a transaction, committed when fn returns nil.
func (i *Instance) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := i.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return db.Error(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return db.Error(err)
	}
	return nil
}

// LogoPath is where the API serves the integration's logo, its v
// parameter changing with the logo; empty without one.
func (in Integration) LogoPath() string {
	if in.LogoHash == "" {
		return ""
	}
	return "/integrations/" + in.ID.String() + "/logo?v=" + in.LogoHash
}

// hasSecret tells whether secret is the integration's client secret.
func (in Integration) hasSecret(secret string) bool {
	return subtle.ConstantTimeCompare(in.secretHash, hashToken(secret)) == 1
}
