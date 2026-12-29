package integrations

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/slugs"
	"busypeople.tech/server/pkg/types"
)

// BotEmailDomain is the domain of the bots' addresses: .invalid never
// resolves, and the outbox drops mails to it.
const BotEmailDomain = mailing.BotEmailDomain

// What a preview shows of a logo.
const (
	// previewLogoSize is its largest side, in pixels.
	previewLogoSize = 128
	// previewLogoTimeout is how long the preview waits for it: less than
	// the fetcher's own, since an admin is waiting.
	previewLogoTimeout = 3 * time.Second
)

// Preview is a manifest fetched and checked, before it is added.
type Preview struct {
	Manifest Manifest
	// Digest identifies it: adding it sends the digest back, so the admin
	// adds what they saw.
	Digest string
	// Logo is its logo, as a PNG of 128 pixels at most; nil without a usable
	// one. It is not stored, nor part of the digest.
	Logo []byte
}

// AddParams adds an integration to a workspace.
type AddParams struct {
	Workspace   types.IDV7
	ManifestURL string
	// Digest is the digest of the manifest the admin saw (a Preview's).
	Digest string
	// Admin is who adds it.
	Admin types.IDV7
}

// Preview fetches and checks a manifest, adding nothing: integrations
// must be on, the workspace below its most integrations, and the URL not
// one it has. [ErrUnavailable], [ErrLimit], [ErrAlreadyAdded],
// [ErrUnreachable], [ErrInvalidManifest]. A logo that cannot be read in
// time is left out.
func (i *Instance) Preview(ctx context.Context, workspace types.IDV7, manifestURL string) (Preview, error) {
	if err := i.checkAddable(ctx, i.db.Read().GetRepository(), workspace, manifestURL); err != nil {
		return Preview{}, err
	}
	m, err := i.fetchManifest(ctx, manifestURL)
	if err != nil {
		return Preview{}, err
	}
	return Preview{Manifest: m, Digest: m.Digest(), Logo: i.previewLogo(ctx, m.LogoURL)}, nil
}

// Add adds an integration to a workspace, from its manifest, as the admin
// approved it: its bot joins the workspace, and the integration waits for
// its setup (see [Instance.SetupRedirect]). A manifest URL the workspace
// removed earlier brings back the same integration and bot, with a handle
// made unique again. The same errors as Preview, and
// [ErrManifestChanged] when the manifest is not the one previewed.
func (i *Instance) Add(ctx context.Context, p AddParams) (Integration, error) {
	if err := i.checkAddable(ctx, i.db.Read().GetRepository(), p.Workspace, p.ManifestURL); err != nil {
		return Integration{}, err
	}
	m, err := i.fetchManifest(ctx, p.ManifestURL)
	if err != nil {
		return Integration{}, err
	}
	if m.Digest() != p.Digest {
		return Integration{}, ErrManifestChanged
	}

	return i.add(ctx, addition{
		workspace: p.Workspace, manifestURL: p.ManifestURL, manifest: m, admin: &p.Admin,
	}, func(_ pgx.Tx, q repository.Querier) error {
		return i.checkAddable(ctx, q, p.Workspace, p.ManifestURL)
	})
}

// addition is an integration to add.
type addition struct {
	workspace   types.IDV7
	manifestURL string
	manifest    Manifest
	// admin is who adds it, nil for the SaaS that manages the workspace.
	admin *types.IDV7
}

// add adds an integration, or brings back a removed one. check runs first in
// the transaction: another one may have been added since the first checks.
func (i *Instance) add(
	ctx context.Context,
	a addition,
	check func(tx pgx.Tx, q repository.Querier) error,
) (Integration, error) {
	tx, err := i.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return Integration{}, db.Error(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := i.db.Write().GetRepository().WithTx(tx)
	if err = check(tx, q); err != nil {
		return Integration{}, err
	}

	var row *repository.Integration
	removed, err := q.SelectIntegrationByManifestURL(ctx, &repository.SelectIntegrationByManifestURLParams{
		Workspace: a.workspace, ManifestUrl: a.manifestURL,
	})
	switch {
	case err == nil:
		row, err = i.readd(ctx, tx, removed, a.manifest, a.admin)
	case db.IsErrNotFound(err):
		row, err = i.insert(ctx, tx, a)
	default:
		err = db.Error(err)
	}
	if err != nil {
		return Integration{}, err
	}
	in, err := fromRow(row)
	if err != nil {
		return Integration{}, err
	}
	if err = i.log(ctx, tx, repository.AdminLogActionCreate, in, a.admin, nil); err != nil {
		return Integration{}, err
	}
	if err = i.changed(ctx, tx, in, false); err != nil {
		return Integration{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Integration{}, db.Error(err)
	}
	i.refreshLogo(ctx, in, a.manifest.LogoURL, db.ToString(row.LogoSource), len(row.Logo) > 0)
	return in, nil
}

// previewLogo fetches the logo a preview shows; nil without a usable one.
func (i *Instance) previewLogo(ctx context.Context, logoURL string) []byte {
	if logoURL == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, previewLogoTimeout)
	defer cancel()
	logo := i.fetchLogo(ctx, logoURL)
	if logo == nil {
		return nil
	}
	logo, err := scaleLogo(logo, previewLogoSize)
	if err != nil {
		i.logger.Warn("failed to scale a previewed logo", zap.Error(err))
		return nil
	}
	return logo
}

// insert creates the bot and the integration.
func (i *Instance) insert(ctx context.Context, tx pgx.Tx, a addition) (*repository.Integration, error) {
	m := a.manifest
	bot, err := i.users.Create(ctx, users.CreateParams{
		Email:  strings.ToLower(randomToken(12)) + "@" + BotEmailDomain,
		Active: true,
		Bot:    true,
		Admin:  a.admin,
	}, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to create an integration's bot: %w", err)
	}
	handle, err := i.freeHandle(ctx, tx, a.workspace, types.IDV7{}, m)
	if err != nil {
		return nil, err
	}
	row, err := i.db.Write().GetRepository().WithTx(tx).InsertIntegration(ctx, &repository.InsertIntegrationParams{
		Workspace:      a.workspace,
		Bot:            bot.ID(),
		ManifestUrl:    a.manifestURL,
		Handle:         handle,
		Manifest:       m.JSON(),
		ManifestDigest: m.Digest(),
		AddedBy:        types.NewNullIDV7FromIDV7(a.admin),
	})
	if db.IsUniqueViolation(err) {
		return nil, ErrAlreadyAdded
	}
	if err != nil {
		i.logger.Warn("failed to add an integration", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = i.workspaces.AddBot(ctx, workspaces.AddBotParams{
		Workspace: a.workspace, User: bot.ID(), Name: m.Name, Actor: a.admin,
	}, tx); err != nil {
		return nil, fmt.Errorf("failed to add an integration's bot to the workspace: %w", err)
	}
	return row, nil
}

// readd brings back a removed integration, with its bot.
func (i *Instance) readd(
	ctx context.Context,
	tx pgx.Tx,
	removed *repository.Integration,
	m Manifest,
	admin *types.IDV7,
) (*repository.Integration, error) {
	handle, err := i.freeHandle(ctx, tx, removed.Workspace, removed.ID, m)
	if err != nil {
		return nil, err
	}
	row, err := i.db.Write().
		GetRepository().
		WithTx(tx).
		ReactivateIntegration(ctx, &repository.ReactivateIntegrationParams{
			ID:             removed.ID,
			Handle:         handle,
			Manifest:       m.JSON(),
			ManifestDigest: m.Digest(),
			AddedBy:        types.NewNullIDV7FromIDV7(admin),
		})
	if db.IsErrNotFound(err) {
		return nil, ErrAlreadyAdded
	}
	if err != nil {
		return nil, db.Error(err)
	}
	if err = i.workspaces.AddBot(ctx, workspaces.AddBotParams{
		Workspace: removed.Workspace, User: removed.Bot, Name: m.Name, Actor: admin,
	}, tx); err != nil {
		return nil, fmt.Errorf("failed to add an integration's bot back to the workspace: %w", err)
	}
	return row, nil
}

// checkAddable checks integrations are on, the URL is not one the
// workspace has, and it is below its most integrations.
func (i *Instance) checkAddable(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	manifestURL string,
) error {
	if err := i.Availability(ctx, workspace); err != nil {
		return err
	}
	existing, err := q.SelectIntegrationByManifestURL(ctx, &repository.SelectIntegrationByManifestURLParams{
		Workspace: workspace, ManifestUrl: manifestURL,
	})
	if err == nil && !existing.RemovedAt.Valid {
		return ErrAlreadyAdded
	}
	if err != nil && !db.IsErrNotFound(err) {
		return db.Error(err)
	}
	return i.checkRoom(ctx, q, workspace)
}

// checkRoom checks the workspace is below its most integrations.
func (i *Instance) checkRoom(ctx context.Context, q repository.Querier, workspace types.IDV7) error {
	count, err := q.CountIntegrations(ctx, workspace)
	if err != nil {
		return db.Error(err)
	}
	limit, err := i.Max(ctx, workspace)
	if err != nil {
		return err
	}
	if count >= limit {
		return ErrLimit
	}
	return nil
}

// fetchManifest fetches and checks a manifest.
func (i *Instance) fetchManifest(ctx context.Context, manifestURL string) (Manifest, error) {
	local := i.allowLocal(ctx)
	if p := checkURL(manifestURL, true, local); p != "" {
		return Manifest{}, &ManifestError{Problems: []string{"manifest_url: " + p}}
	}
	b, err := i.fetcher.Fetch(ctx, manifestURL, local)
	if err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return parseManifest(b, local)
}

// freeHandle gives the handle of a manifest's name, made unique among the
// workspace's integrations in place but `self`.
func (i *Instance) freeHandle(ctx context.Context, tx pgx.Tx, workspace, self types.IDV7, m Manifest) (string, error) {
	base := m.BaseHandle()
	taken, err := i.db.Write().GetRepository().WithTx(tx).SelectIntegrationHandles(
		ctx, &repository.SelectIntegrationHandlesParams{Workspace: workspace, OtherThan: self, Base: base})
	if err != nil {
		return "", db.Error(err)
	}
	return slugs.FirstFree(base, taken), nil
}
