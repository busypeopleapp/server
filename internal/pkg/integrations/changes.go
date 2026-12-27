package integrations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

// Kinds of the notifications integrations send to the workspace's
// admins.
const (
	// NotificationUpdatePending tells an integration asks for more scopes
	// or events, waiting for an admin's approval.
	NotificationUpdatePending = "integration.update_pending"
	// NotificationManifestWarning tells an integration's manifest could
	// not be fetched, or is no longer valid: its last approved one stays.
	NotificationManifestWarning = "integration.manifest_warning"
	// NotificationWebhooksPaused tells an integration's webhook failed for
	// a day: its deliveries are paused until an admin resumes them or it
	// answers a probe.
	NotificationWebhooksPaused = "integration.webhooks_paused"
	// NotificationTermsChanged tells an integration's manifest changed its
	// terms, privacy policy, license or publisher.
	NotificationTermsChanged = "integration.terms_changed"
)

// notificationData is what an integration notification concerns.
type notificationData struct {
	Integration types.IDV7 `json:"integration"`
	// Name is the integration's name when notified.
	Name string `json:"name,omitempty"`
}

// Describe reads an integration notification in the digest emails.
func Describe(
	_ context.Context,
	_ pgx.Tx,
	n notifications.Notification,
	_ string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	switch n.Kind {
	case NotificationUpdatePending:
		return notifications.EmailLine{
			Kind: mailing.ItemOther,
			Text: l.Get("An integration asks for more access: an admin has to approve it"),
		}, true
	case NotificationManifestWarning:
		return notifications.EmailLine{
			Kind: mailing.ItemOther,
			Text: l.Get("An integration's manifest could not be read: it keeps the one approved"),
		}, true
	case NotificationWebhooksPaused:
		return notifications.EmailLine{
			Kind: mailing.ItemOther,
			Text: l.Get("An integration's webhook failed for a day: its events are paused"),
		}, true
	case NotificationTermsChanged:
		return notifications.EmailLine{
			Kind: mailing.ItemOther,
			Text: l.Get("An integration changed its terms, privacy policy, license or publisher"),
		}, true
	default:
		return notifications.EmailLine{}, false
	}
}

// registerDescribers tells notifications how the integration kinds read
// in the digest emails.
func (i *Instance) registerDescribers() {
	i.notifications.RegisterDescriber(NotificationUpdatePending, Describe)
	i.notifications.RegisterDescriber(NotificationManifestWarning, Describe)
	i.notifications.RegisterDescriber(NotificationWebhooksPaused, Describe)
	i.notifications.RegisterDescriber(NotificationTermsChanged, Describe)
}

// changed publishes that an integration was added, changed or removed,
// for the sockets of the workspace's admins, and, while its bot is a
// member, that the bot changed, for every member's.
func (i *Instance) changed(ctx context.Context, tx pgx.Tx, in Integration, removed bool) error {
	i.forgetListening(ctx, in.Workspace)
	if !removed {
		if err := i.workspaces.TouchBot(ctx, in.Workspace, in.Bot, tx); err != nil {
			return fmt.Errorf("failed to tell about an integration's bot: %w", err)
		}
		if err := i.pages.SyncFolder(ctx, tx, PagesFolder{
			Workspace: in.Workspace, Integration: in.ID, Bot: in.Bot, Name: in.Manifest.Name,
			Writes: Grants(in.Manifest.Scopes, ScopePagesWrite),
		}); err != nil {
			return fmt.Errorf("failed to keep an integration's folder: %w", err)
		}
	}
	admins, err := i.db.Write().GetRepository().WithTx(tx).SelectWorkspaceAdmins(ctx, in.Workspace)
	if err != nil {
		return db.Error(err)
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelChat, &messages.IntegrationChanged{
		WorkspaceID: in.Workspace, IntegrationID: in.ID, Removed: removed, Admins: admins,
	}, broker.WithTX(tx), broker.WithRoutingKey(in.Workspace.String())); err != nil {
		return fmt.Errorf("failed to publish an integration change: %w", err)
	}
	return nil
}

// notifyAdmins notifies the workspace's admins about an integration, once
// per kind and integration until they read it.
func (i *Instance) notifyAdmins(ctx context.Context, tx pgx.Tx, in Integration, kind string) error {
	admins, err := i.db.Write().GetRepository().WithTx(tx).SelectWorkspaceAdmins(ctx, in.Workspace)
	if err != nil {
		return db.Error(err)
	}
	data, err := json.Marshal(notificationData{Integration: in.ID, Name: in.Manifest.Name})
	if err != nil {
		return err
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: in.Workspace,
		Users:     admins,
		Kind:      kind,
		Data:      data,
		Key:       kind + ":" + in.ID.String(),
		Refresh:   true,
	}); err != nil {
		return fmt.Errorf("failed to notify the admins about an integration: %w", err)
	}
	return nil
}

// log writes an admin log entry about an integration.
func (i *Instance) log(
	ctx context.Context,
	tx pgx.Tx,
	action repository.AdminLogAction,
	in Integration,
	admin *types.IDV7,
	metadata map[string]string,
) error {
	if metadata == nil {
		metadata = map[string]string{}
	}
	metadata["workspace"] = in.Workspace.String()
	metadata["manifest_url"] = in.ManifestURL
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeIntegration,
		SubjectID:   in.ID.String(),
		Metadata:    metadata,
	}, tx); err != nil {
		return fmt.Errorf("failed to write an admin log entry: %w", err)
	}
	return nil
}

// refreshLogo fetches the logo of a manifest when its URL changed, and
// stores it; a failed fetch keeps the logo the integration had. Without a
// logo URL, the logo is dropped.
func (i *Instance) refreshLogo(ctx context.Context, in Integration, logoURL, storedSource string, stored bool) {
	id := in.ID
	if logoURL == storedSource && (stored || logoURL == "") {
		return
	}
	params := &repository.SetIntegrationLogoParams{ID: id}
	if logoURL != "" {
		logo := i.fetchLogo(ctx, logoURL)
		if logo == nil {
			return
		}
		sum := sha256.Sum256(logo)
		params.Logo = logo
		params.LogoHash = db.FromString(hex.EncodeToString(sum[:8]))
		params.LogoSource = db.FromString(logoURL)
	}
	if err := i.db.Write().GetRepository().SetIntegrationLogo(ctx, params); err != nil {
		i.logger.Warn("failed to store an integration's logo", zap.Error(err))
		return
	}
	// Its logo URL changed: the admins' integration and the members' bot.
	if err := i.inTx(ctx, func(tx pgx.Tx) error { return i.changed(ctx, tx, in, false) }); err != nil {
		i.logger.Warn("failed to tell about an integration's new logo", zap.Error(err))
	}
}

// fetchLogo fetches the logo at a manifest's logo URL, as a PNG; nil when it
// cannot be fetched or is not a usable image.
func (i *Instance) fetchLogo(ctx context.Context, logoURL string) []byte {
	asset, err := i.fetcher.FetchAsset(ctx, logoURL, i.allowLocal(ctx))
	if err != nil {
		i.logger.Debug("failed to fetch an integration's logo", zap.Error(err))
		return nil
	}
	logo, err := oauth.NormalizeLogo(asset.Body)
	if err != nil {
		i.logger.Debug("an integration's logo is not a usable image", zap.Error(err))
		return nil
	}
	return logo
}

// scaleLogo scales a normalized logo down to size pixels at most.
func scaleLogo(b []byte, size int) ([]byte, error) {
	out, err := oauth.ScaleLogo(b, size)
	if err != nil {
		return nil, fmt.Errorf("failed to scale an integration's logo: %w", err)
	}
	return out, nil
}
