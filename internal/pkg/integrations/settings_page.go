package integrations

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// SettingsCodeLifetime is how long a settings code may be exchanged.
const SettingsCodeLifetime = 5 * time.Minute

// settingsCode is what a settings code stands for, in the cache.
type settingsCode struct {
	Integration types.IDV7 `json:"integration"`
	Workspace   types.IDV7 `json:"workspace"`
	Admin       types.IDV7 `json:"admin"`
	ReturnURL   string     `json:"return_url"`
}

// SettingsAdmin is the workspace admin who opened an integration's
// settings, as the exchange of their code tells the integration.
type SettingsAdmin struct {
	User types.IDV7
	// Name is their first and last names, else their nickname, else their
	// email.
	Name string
	// Locale and TimeZone are the language and time zone that apply to them
	// (theirs, else the workspace's).
	Locale   repository.Locale
	TimeZone string
	// ReturnURL is where to send them back: the integration's page in the
	// web app.
	ReturnURL string
}

// SettingsRedirect gives where to send an admin's browser to change an
// integration's own settings: its manifest's settings_url with what
// [Instance.SetupRedirect] adds, its single-use code (valid
// [SettingsCodeLifetime]) proving who they are ([Instance.ExchangeSettings]).
// [ErrNoSettings] when the manifest has no settings_url, [ErrNotSetUp]
// before the setup, [ErrUnavailable] when integrations are off in the
// workspace.
func (i *Instance) SettingsRedirect(ctx context.Context, workspace, id, admin types.IDV7) (string, error) {
	in, err := i.Get(ctx, workspace, id)
	if err != nil {
		return "", err
	}
	if in.Manifest.SettingsURL == "" {
		return "", ErrNoSettings
	}
	if !in.SetUp {
		return "", ErrNotSetUp
	}
	if err = i.Availability(ctx, workspace); err != nil {
		return "", err
	}
	back, err := i.pageLink(ctx, workspace, id)
	if err != nil {
		return "", err
	}
	code := randomToken(secretBytes)
	if err = i.cache.Set(ctx, settingsCodeKey(code), settingsCode{
		Integration: id, Workspace: workspace, Admin: admin, ReturnURL: back,
	}, SettingsCodeLifetime); err != nil {
		return "", fmt.Errorf("failed to keep a settings code: %w", err)
	}
	return i.redirect(in.Manifest.SettingsURL, id, code, back)
}

// ExchangeSettings tells an integration, by its access token, who opened
// its settings with a code, once. It changes nothing of the integration.
// [ErrInvalidCode] for an unknown, expired or used code, one of another
// integration (which may still use it), or one whose admin no longer is an
// active admin of the workspace.
func (i *Instance) ExchangeSettings(ctx context.Context, access Access, code string) (SettingsAdmin, error) {
	var sc settingsCode
	if code == "" || i.cache.Get(ctx, settingsCodeKey(code), &sc) != nil {
		return SettingsAdmin{}, ErrInvalidCode
	}
	if sc.Integration != access.Integration || sc.Workspace != access.Workspace {
		return SettingsAdmin{}, ErrInvalidCode
	}
	// Read on the primary: an admin just revoked is refused.
	var m workspaces.WorkspaceMember
	err := i.inTx(ctx, func(tx pgx.Tx) error {
		var merr error
		m, merr = i.workspaces.GetMember(ctx, sc.Workspace, sc.Admin, tx)
		return merr
	})
	if errors.Is(err, workspaces.ErrNotMember) {
		return SettingsAdmin{}, ErrInvalidCode
	}
	if err != nil {
		return SettingsAdmin{}, fmt.Errorf("failed to read an admin: %w", err)
	}
	if m.Removed || !m.Active || !m.IsAdmin {
		return SettingsAdmin{}, ErrInvalidCode
	}
	locale, err := i.wsSettings.MemberLocale(ctx, sc.Workspace, m.Locale)
	if err != nil {
		return SettingsAdmin{}, fmt.Errorf("failed to read an admin's language: %w", err)
	}
	zone, err := i.workHours.Location(ctx, sc.Workspace, m.TimeZone)
	if err != nil {
		return SettingsAdmin{}, fmt.Errorf("failed to read an admin's time zone: %w", err)
	}
	// Used up last, so that a failure above lets the integration try again;
	// the counter lets only one of two exchanges at once through.
	if i.cache.Incr(ctx, settingsCodeKey(code)+":used", SettingsCodeLifetime) != 1 {
		return SettingsAdmin{}, ErrInvalidCode
	}
	i.cache.Delete(ctx, settingsCodeKey(code))
	return SettingsAdmin{
		User: m.UserID, Name: adminName(m), Locale: locale, TimeZone: zone.String(), ReturnURL: sc.ReturnURL,
	}, nil
}

// adminName is how an integration calls an admin: as the SDK names members,
// else by their email.
func adminName(m workspaces.WorkspaceMember) string {
	if name := strings.TrimSpace(strings.TrimSpace(m.FirstName) + " " + strings.TrimSpace(m.LastName)); name != "" {
		return name
	}
	if name := strings.TrimSpace(m.Nickname); name != "" {
		return name
	}
	return m.Email
}

// settingsCodeKey is the cache key of a settings code: its hash, apart from
// the setup codes', so that neither works in place of the other.
func settingsCodeKey(code string) string {
	return "integration_settings:" + hex.EncodeToString(hashToken(code))
}
