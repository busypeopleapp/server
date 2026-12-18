package integrations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// manifestRefreshAge is how old a manifest fetch is before the worker
// fetches it again.
const manifestRefreshAge = 24 * time.Hour

// Approve approves the update an integration waits for, as the admin saw
// it: [ErrNoPendingUpdate] without one, [ErrManifestChanged] when another
// one came meanwhile.
func (i *Instance) Approve(
	ctx context.Context,
	workspace, id types.IDV7,
	digest string,
	admin types.IDV7,
) (Integration, error) {
	var out Integration
	err := i.inTx(ctx, func(tx pgx.Tx) error {
		in, err := i.lockForUpdate(ctx, tx, workspace, id)
		if err != nil {
			return err
		}
		if in.Pending == nil {
			return ErrNoPendingUpdate
		}
		if in.PendingDigest != digest {
			return ErrManifestChanged
		}
		if out, err = i.applyManifest(ctx, tx, in, *in.Pending, true); err != nil {
			return err
		}
		if err = i.log(
			ctx,
			tx,
			repository.AdminLogActionUpdate,
			out,
			&admin,
			map[string]string{"update": "approved"},
		); err != nil {
			return err
		}
		return i.changed(ctx, tx, out, false)
	})
	if err != nil {
		return Integration{}, err
	}
	return out, nil
}

// Remove removes an integration from its workspace: its secret and
// tokens stop working at once, and its bot leaves the workspace. What the
// bot wrote stays its. Its deliveries waiting are dropped, and it is sent
// installation.deleted, once, as its last event. Adding the same manifest
// URL again brings both back.
func (i *Instance) Remove(ctx context.Context, workspace, id, admin types.IDV7) error {
	return i.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := i.lockForUpdate(ctx, tx, workspace, id); err != nil {
			return err
		}
		q := i.db.Write().GetRepository().WithTx(tx)
		if err := q.DeleteIntegrationTokens(ctx, id); err != nil {
			return db.Error(err)
		}
		row, err := q.RemoveIntegration(ctx, id)
		if err != nil {
			return db.Error(err)
		}
		in, err := fromRow(row)
		if err != nil {
			return err
		}
		if err = i.workspaces.RemoveMember(ctx, workspace, in.Bot, &admin, tx); err != nil {
			return fmt.Errorf("failed to remove an integration's bot: %w", err)
		}
		if err = i.installationDeleted(ctx, tx, in, admin); err != nil {
			return err
		}
		if err = i.log(ctx, tx, repository.AdminLogActionDelete, in, &admin, nil); err != nil {
			return err
		}
		return i.changed(ctx, tx, in, true)
	})
}

// Refresh fetches an integration's manifest again and applies it:
//   - unreachable or invalid, the approved one stays, with a warning to
//     the admins;
//   - asking for more scopes or events, those wait for an admin's
//     approval (the admins are notified) while the rest applies at once:
//     name, logo, description, URLs, and fewer scopes or events;
//   - otherwise, it applies at once.
func (i *Instance) Refresh(ctx context.Context, workspace, id types.IDV7) error {
	in, err := i.Get(ctx, workspace, id)
	if err != nil {
		return err
	}
	fetched, ferr := i.fetchManifest(ctx, in.ManifestURL)
	var logoURL string
	err = i.inTx(ctx, func(tx pgx.Tx) error {
		cur, lerr := i.lockForUpdate(ctx, tx, workspace, id)
		if lerr != nil {
			return lerr
		}
		if ferr != nil {
			return i.fetchFailed(ctx, tx, cur, ferr)
		}
		logoURL = fetched.LogoURL
		return i.fetched(ctx, tx, cur, fetched)
	})
	if err != nil || ferr != nil {
		return err
	}
	row, err := i.db.Read().GetRepository().SelectIntegrationByID(ctx, id)
	if err != nil {
		return db.Error(err)
	}
	i.refreshLogo(ctx, in, logoURL, db.ToString(row.LogoSource), len(row.Logo) > 0)
	return nil
}

// refreshDue refreshes the manifests fetched a day ago or more.
func (i *Instance) refreshDue(ctx context.Context) {
	rows, err := i.db.Read().GetRepository().SelectIntegrationsDue(ctx, &repository.SelectIntegrationsDueParams{
		Before: time.Now().Add(-manifestRefreshAge), Max: workerBatch,
	})
	if err != nil {
		i.logger.Warn("failed to list the manifests due", zap.Error(err))
		return
	}
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		if rerr := i.Refresh(ctx, r.Workspace, r.ID); rerr != nil && !errors.Is(rerr, ErrNoSuchIntegration) {
			i.logger.Warn("failed to refresh an integration's manifest",
				zap.String("integration", r.ID.String()), zap.Error(rerr))
		}
	}
}

// fetchFailed keeps the approved manifest and warns the admins, once
// until a fetch goes well again.
func (i *Instance) fetchFailed(ctx context.Context, tx pgx.Tx, in Integration, cause error) error {
	warning := cause.Error()
	row, err := i.db.Write().GetRepository().WithTx(tx).SetIntegrationFetched(
		ctx, &repository.SetIntegrationFetchedParams{ID: in.ID, Warning: db.FromString(warning)})
	if err != nil {
		return db.Error(err)
	}
	if in.Warning != nil {
		return nil
	}
	out, err := fromRow(row)
	if err != nil {
		return err
	}
	if err = i.notifyAdmins(ctx, tx, out, NotificationManifestWarning); err != nil {
		return err
	}
	return i.changed(ctx, tx, out, false)
}

// fetched applies a manifest fetched again.
func (i *Instance) fetched(ctx context.Context, tx pgx.Tx, in Integration, m Manifest) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	row, err := q.SetIntegrationFetched(ctx, &repository.SetIntegrationFetchedParams{ID: in.ID})
	if err != nil {
		return db.Error(err)
	}
	digest := m.Digest()
	if digest == in.ManifestDigest {
		return i.fetchedSame(ctx, tx, in, row)
	}
	if !widens(in.Manifest.Scopes, m.Scopes, in.Manifest.Events, m.Events) {
		applied, aerr := i.applyManifest(ctx, tx, in, m, true)
		if aerr != nil {
			return aerr
		}
		if aerr = i.notifyTermsChanged(ctx, tx, in.Manifest, applied); aerr != nil {
			return aerr
		}
		return i.changed(ctx, tx, applied, false)
	}
	// More scopes or events wait; the rest applies.
	out, err := i.applyManifest(ctx, tx, in, narrowTo(m, in.Manifest), false)
	if err != nil {
		return err
	}
	if err = i.notifyTermsChanged(ctx, tx, in.Manifest, out); err != nil {
		return err
	}
	if digest != in.PendingDigest {
		if _, err = q.SetIntegrationPending(ctx, &repository.SetIntegrationPendingParams{
			ID: in.ID, PendingManifest: m.JSON(), PendingDigest: db.FromString(digest),
		}); err != nil {
			return db.Error(err)
		}
		if err = i.notifyAdmins(ctx, tx, out, NotificationUpdatePending); err != nil {
			return err
		}
	}
	return i.changed(ctx, tx, out, false)
}

// fetchedSame ends a fetch that found the manifest approved: it drops
// the update waiting, if the integration went back on it, and tells the
// admins when the integration changed (a warning gone too).
func (i *Instance) fetchedSame(ctx context.Context, tx pgx.Tx, in Integration, row *repository.Integration) error {
	news := in.Warning != nil
	if in.Pending != nil {
		q := i.db.Write().GetRepository().WithTx(tx)
		if _, err := q.SetIntegrationPending(ctx, &repository.SetIntegrationPendingParams{ID: in.ID}); err != nil {
			return db.Error(err)
		}
		news = true
	}
	if !news {
		return nil
	}
	out, err := fromRow(row)
	if err != nil {
		return err
	}
	if in.Pending != nil {
		out.Pending, out.PendingDigest = nil, ""
	}
	return i.changed(ctx, tx, out, false)
}

// applyManifest makes a manifest the approved one: the bot takes its
// name, and the handle follows the name. Clears the waiting update when
// clearPending.
func (i *Instance) applyManifest(
	ctx context.Context,
	tx pgx.Tx,
	in Integration,
	m Manifest,
	clearPending bool,
) (Integration, error) {
	handle := in.Handle
	if m.BaseHandle() != in.Manifest.BaseHandle() {
		var err error
		if handle, err = i.freeHandle(ctx, tx, in.Workspace, in.ID, m); err != nil {
			return Integration{}, err
		}
	}
	row, err := i.db.Write().
		GetRepository().
		WithTx(tx).
		SetIntegrationManifest(ctx, &repository.SetIntegrationManifestParams{
			ID: in.ID, Manifest: m.JSON(), ManifestDigest: m.Digest(), Handle: handle, ClearPending: clearPending,
		})
	if err != nil {
		return Integration{}, db.Error(err)
	}
	if m.Name != in.Manifest.Name {
		if err = i.workspaces.RenameBot(ctx, in.Workspace, in.Bot, m.Name, tx); err != nil {
			return Integration{}, fmt.Errorf("failed to rename an integration's bot: %w", err)
		}
	}
	out, err := fromRow(row)
	if err != nil {
		return Integration{}, err
	}
	if !slices.Equal(in.Manifest.Scopes, m.Scopes) || !slices.Equal(in.Manifest.Events, m.Events) {
		if _, err = i.storeEvent(ctx, tx, out, newEvent{
			event: EventInstallationUpdated, object: installationObject(out), at: time.Now(),
		}); err != nil {
			return Integration{}, err
		}
	}
	return out, nil
}

// installationDeleted stores installation.deleted for an integration
// removed, its last event, and drops its other deliveries waiting.
func (i *Instance) installationDeleted(ctx context.Context, tx pgx.Tx, in Integration, admin types.IDV7) error {
	id, err := i.storeEvent(ctx, tx, in, newEvent{
		event:  EventInstallationDeleted,
		actor:  &Actor{ID: admin, Kind: ActorPerson},
		object: installationObject(in),
		at:     time.Now(),
	})
	if err != nil {
		return err
	}
	n, err := i.db.Write().GetRepository().WithTx(tx).DropIntegrationDeliveries(ctx,
		&repository.DropIntegrationDeliveriesParams{Integration: in.ID, Reason: dropRemoved, KeepEvent: id})
	if err != nil {
		return db.Error(err)
	}
	if n > 0 {
		DeliveriesDroppedTotal.Add(float64(n), dropRemoved)
	}
	return nil
}

// notifyTermsChanged tells the admins when the manifest applied changed
// the integration's terms, privacy policy, license or publisher. A field
// the approved manifest did not have (one from before it was required)
// tells nothing.
func (i *Instance) notifyTermsChanged(ctx context.Context, tx pgx.Tx, before Manifest, in Integration) error {
	if !termsChanged(before, in.Manifest) {
		return nil
	}
	return i.notifyAdmins(ctx, tx, in, NotificationTermsChanged)
}

// termsChanged tells whether after changed a term of before that before
// had.
func termsChanged(before, after Manifest) bool {
	changed := func(a, b string) bool { return a != "" && a != b }
	return changed(before.TermsURL, after.TermsURL) ||
		changed(before.PrivacyURL, after.PrivacyURL) ||
		changed(before.License, after.License) ||
		(before.Publisher != Publisher{} && before.Publisher != after.Publisher)
}

// narrowTo is a manifest without what it asks for beyond `approved`: its
// scopes and events the approved manifest grants, the rest as it is.
func narrowTo(m, approved Manifest) Manifest {
	out := m
	out.Scopes = slices.DeleteFunc(slices.Clone(m.Scopes), func(s Scope) bool {
		return !Grants(approved.Scopes, s)
	})
	out.Events = slices.DeleteFunc(slices.Clone(m.Events), func(e Event) bool {
		return !slices.Contains(approved.Events, e) || !e.Allowed(out.Scopes)
	})
	return out
}
