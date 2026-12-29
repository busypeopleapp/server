package integrations

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// undoTimeout is how long undoing a setup that failed may take, once the
// request that asked for it may be gone.
const undoTimeout = 10 * time.Second

// ErrSetupFailed is returned when an integration did not confirm the setup
// the server asked it for; a *SetupError tells what it answered.
var ErrSetupFailed = errors.New("the integration's setup failed")

// SetupError tells how a setup without an admin's browser failed. It wraps
// [ErrSetupFailed].
type SetupError struct {
	// Status is the HTTP status the integration answered, 0 when it could
	// not be reached or did not answer in time.
	Status int
}

// Error implements error.
func (e *SetupError) Error() string {
	switch e.Status {
	case 0:
		return "the integration did not answer its setup"
	case http.StatusNoContent:
		return "the integration confirmed its setup without getting its credentials"
	default:
		return fmt.Sprintf("the integration answered its setup with the status %d", e.Status)
	}
}

// Unwrap gives ErrSetupFailed.
func (e *SetupError) Unwrap() error {
	return ErrSetupFailed
}

// Put has an integration in place and set up in a workspace without an
// admin's browser, for the SaaS that manages it; true when it was added. It
// may be called again safely:
//
//   - not in the workspace: it is added with the manifest as it is now, then
//     set up;
//   - waiting for its setup: it is set up;
//   - set up: nothing changes;
//   - removed by an admin: nothing changes, and RemovedAt tells it.
//
// The workspace setting turning integrations on is turned on when nobody
// ever set it. The errors are those of Preview, but [ErrAlreadyAdded], and
// [ErrSetupFailed]: the integration then waits for its setup.
func (i *Instance) Put(ctx context.Context, workspace types.IDV7, manifestURL string) (Integration, bool, error) {
	in, err := i.byManifestURL(ctx, workspace, manifestURL)
	added := false
	if errors.Is(err, ErrNoSuchIntegration) {
		in, err = i.addManaged(ctx, workspace, manifestURL)
		added = err == nil
		if errors.Is(err, ErrAlreadyAdded) { // at the same time
			in, err = i.byManifestURL(ctx, workspace, manifestURL)
		}
	}
	if err != nil {
		return Integration{}, false, err
	}
	if in.RemovedAt != nil || in.SetUp {
		return in, added, nil
	}
	if !added {
		if err = i.checkEnabled(ctx, workspace); err != nil {
			return Integration{}, false, err
		}
		if err = i.inTx(ctx, func(tx pgx.Tx) error { return i.enable(ctx, tx, workspace) }); err != nil {
			return Integration{}, false, err
		}
		i.wsSettings.Forget(ctx, workspace)
	}
	in, err = i.setUp(ctx, in)
	if err != nil {
		return Integration{}, false, err
	}
	return in, added, nil
}

// addManaged adds an integration nobody approved: no admin is behind it.
// [ErrAlreadyAdded] when the workspace has it, or had it and removed it.
func (i *Instance) addManaged(ctx context.Context, workspace types.IDV7, manifestURL string) (Integration, error) {
	if err := i.checkEnabled(ctx, workspace); err != nil {
		return Integration{}, err
	}
	if err := i.checkRoom(ctx, i.db.Read().GetRepository(), workspace); err != nil {
		return Integration{}, err
	}
	m, err := i.fetchManifest(ctx, manifestURL)
	if err != nil {
		return Integration{}, err
	}
	in, err := i.add(ctx, addition{workspace: workspace, manifestURL: manifestURL, manifest: m},
		func(tx pgx.Tx, q repository.Querier) error {
			if enableErr := i.enable(ctx, tx, workspace); enableErr != nil {
				return enableErr
			}
			_, findErr := q.SelectIntegrationByManifestURL(ctx, &repository.SelectIntegrationByManifestURLParams{
				Workspace: workspace, ManifestUrl: manifestURL,
			})
			switch {
			case findErr == nil:
				return ErrAlreadyAdded
			case !db.IsErrNotFound(findErr):
				return db.Error(findErr)
			}
			return i.checkRoom(ctx, q, workspace)
		})
	if err != nil {
		return Integration{}, err
	}
	i.wsSettings.Forget(ctx, workspace)
	return in, nil
}

// checkEnabled checks integrations are on in a workspace, or only off
// because nobody ever set its setting: [Instance.enable] turns it on then.
func (i *Instance) checkEnabled(ctx context.Context, workspace types.IDV7) error {
	err := i.Availability(ctx, workspace)
	var off *UnavailableError
	if !errors.As(err, &off) || off.By != StoppedByWorkspace {
		return err
	}
	set, setErr := i.wsSettings.Customized(ctx, workspace, WorkspaceEnabled)
	if setErr != nil {
		return fmt.Errorf("failed to read whether the workspace turned integrations off: %w", setErr)
	}
	if set {
		return err
	}
	return nil
}

// enable turns integrations on in a workspace that never set its setting.
// The caller drops the cached settings once tx is committed.
func (i *Instance) enable(ctx context.Context, tx pgx.Tx, workspace types.IDV7) error {
	value, err := i.wsSettings.SetIfUnset(ctx, tx, workspace, WorkspaceEnabled, "true")
	if err != nil {
		return fmt.Errorf("failed to turn integrations on in the workspace: %w", err)
	}
	if value != "true" { // an admin turned them off, the cache did not tell yet
		return &UnavailableError{By: StoppedByWorkspace}
	}
	return nil
}

// setUp sets up an integration waiting for it, without an admin's browser:
// it posts to its setup_url what the browser would bring, and the integration
// exchanges the code before it answers. Nothing is locked meanwhile. Only a
// 204 is a success: otherwise the credentials given are dropped, since the
// integration may not have kept them.
func (i *Instance) setUp(ctx context.Context, in Integration) (Integration, error) {
	back, err := i.pageLink(ctx, in.Workspace, in.ID)
	if err != nil {
		return Integration{}, err
	}
	code, err := i.newSetupCode(ctx, setupCode{Integration: in.ID, Workspace: in.Workspace, Managed: true})
	if err != nil {
		return Integration{}, err
	}
	setupErr := i.postSetup(ctx, in, code, back)
	if setupErr == nil {
		now, errNow := i.byManifestURL(ctx, in.Workspace, in.ManifestURL)
		if errNow == nil && (now.SetUp || now.RemovedAt != nil) {
			return now, nil
		}
		// Confirmed, but it never exchanged the code.
		setupErr = &SetupError{Status: http.StatusNoContent}
		if errNow != nil {
			setupErr = errNow
		}
	}
	// The caller may have given up: what failed is undone all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()
	if err = i.undoSetup(ctx, in, code); err != nil {
		return Integration{}, fmt.Errorf("failed to undo a setup that failed: %w", err)
	}
	return Integration{}, setupErr
}

// postSetup posts a setup code to the integration; a *SetupError unless it
// answers 204.
func (i *Instance) postSetup(ctx context.Context, in Integration, code, back string) error {
	body, err := json.Marshal(struct {
		Code         string     `json:"code"`
		Installation types.IDV7 `json:"installation"`
		APIURL       string     `json:"api_url"`
		ReturnURL    string     `json:"return_url"`
	}{code, in.ID, string(i.publicURL), back})
	if err != nil {
		return fmt.Errorf("failed to encode an integration's setup: %w", err)
	}
	reach := ReachPublic
	if i.allowLocal(ctx) {
		reach = ReachLocal
	}
	status, err := i.sender.Send(ctx, in.Manifest.SetupURL, http.Header{
		"Content-Type": {"application/json"},
		"User-Agent":   {setupUserAgent},
	}, body, reach)
	if err == nil && status == http.StatusNoContent {
		return nil
	}
	i.logger.Info("an integration's setup failed",
		zap.Stringer("integration", in.ID), zap.Int("status", status), zap.Error(err))
	return &SetupError{Status: status}
}

// undoSetup leaves an integration whose setup failed waiting for another
// one: the code no longer works, even for an exchange under way, and the
// credentials it gave are dropped. Those of a setup an admin finished
// meanwhile stay.
func (i *Instance) undoSetup(ctx context.Context, in Integration, code string) error {
	// Before the lock: an exchange that gets it afterwards sees it.
	if err := i.cache.Set(ctx, setupCancelledKey(code), true, SetupCodeLifetime); err != nil {
		return fmt.Errorf("failed to cancel a setup code: %w", err)
	}
	i.cache.Delete(ctx, setupCodeKey(code))
	err := i.inTx(ctx, func(tx pgx.Tx) error {
		now, err := i.lockForUpdate(ctx, tx, in.Workspace, in.ID)
		if err != nil {
			return err
		}
		if !now.SetUp || !now.hasSecret(i.managedSecret(code)) {
			return nil
		}
		return i.dropSecret(ctx, tx, in.ID, nil, map[string]string{"setup": "failed"})
	})
	if errors.Is(err, ErrNoSuchIntegration) { // removed meanwhile
		return nil
	}
	return err
}

// managedSecret is the client secret that the exchange of the code of a
// setup without a browser gives: derived from the code and the instance's
// key, so that undoing the setup tells it from another one.
func (i *Instance) managedSecret(code string) string {
	mac := hmac.New(sha256.New, i.sensitiveKey)
	mac.Write([]byte("integration-client:" + code))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// byManifestURL gives the integration a manifest URL was added as in a
// workspace, removed or not, from the primary.
func (i *Instance) byManifestURL(ctx context.Context, workspace types.IDV7, manifestURL string) (Integration, error) {
	row, err := i.db.Write().GetRepository().SelectIntegrationByManifestURL(
		ctx, &repository.SelectIntegrationByManifestURLParams{Workspace: workspace, ManifestUrl: manifestURL})
	if db.IsErrNotFound(err) {
		return Integration{}, ErrNoSuchIntegration
	}
	if err != nil {
		return Integration{}, db.Error(err)
	}
	return fromRow(row)
}

// setupCancelledKey is the cache key telling a setup code was cancelled.
func setupCancelledKey(code string) string {
	return setupCodeKey(code) + ":cancelled"
}
