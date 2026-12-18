package mfa

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrNoSuchBrowser is returned for a trusted browser the user does not
// have.
var ErrNoSuchBrowser = errors.New("no such trusted browser")

// maxUserAgent is the longest user agent kept for a trusted browser.
const maxUserAgent = 256

// TrustedBrowser is a browser a user trusted in a workspace.
type TrustedBrowser struct {
	ID        types.IDV7
	Workspace types.IDV7
	UserAgent string
	Created   time.Time
	LastUsed  time.Time
	// Expires is when it stops skipping the second factor, from the
	// workspace's current trust days.
	Expires time.Time
}

// Device is a device token handed to a trusted browser, with when it
// stops skipping the second factor.
type Device struct {
	Token   string
	Expires time.Time
}

// TrustDays is how long a browser trusted in a workspace skips the second
// factor, in days, within the instance's cap; 0 when trust is off.
func (i *Instance) TrustDays(ctx context.Context, workspace types.IDV7) (int64, error) {
	days, err := i.wsSettings.Int(ctx, workspace, WorkspaceTrustDays)
	if err != nil {
		return 0, fmt.Errorf("failed to read the trust days: %w", err)
	}
	return max(days, 0), nil
}

// TrustBrowser trusts the browser of a user in a workspace after a second
// factor, returning its device token; none (a zero Device) when the
// workspace turned trust off.
func (i *Instance) TrustBrowser(ctx context.Context, user, workspace types.IDV7, userAgent string) (Device, error) {
	days, err := i.TrustDays(ctx, workspace)
	if err != nil || days == 0 {
		return Device{}, err
	}
	token, err := randomToken()
	if err != nil {
		return Device{}, err
	}
	row, err := i.db.Write().GetRepository().InsertTrustedBrowser(ctx, &repository.InsertTrustedBrowserParams{
		User:      user,
		Workspace: workspace,
		TokenHash: hashToken(token),
		UserAgent: truncate(userAgent, maxUserAgent),
	})
	if err != nil {
		return Device{}, db.Error(err)
	}
	return Device{Token: token, Expires: trustExpiry(row.Created, days)}, nil
}

// UseTrustedBrowser checks the device token of a browser signing in a user
// to a workspace. A token still trusted is replaced by a new one, returned
// with ok true; any other gives ok false.
func (i *Instance) UseTrustedBrowser(
	ctx context.Context,
	token string,
	user, workspace types.IDV7,
) (Device, bool, error) {
	if token == "" {
		return Device{}, false, nil
	}
	row, err := i.db.Read().GetRepository().SelectTrustedBrowserByToken(ctx, hashToken(token))
	if db.IsErrNotFound(err) {
		return Device{}, false, nil
	}
	if err != nil {
		return Device{}, false, db.Error(err)
	}
	if row.User != user || row.Workspace != workspace {
		return Device{}, false, nil
	}
	days, err := i.TrustDays(ctx, workspace)
	if err != nil {
		return Device{}, false, err
	}
	expires := trustExpiry(row.Created, days)
	if days == 0 || !time.Now().Before(expires) {
		return Device{}, false, nil
	}
	newToken, err := randomToken()
	if err != nil {
		return Device{}, false, err
	}
	rotated, err := i.db.Write().GetRepository().RotateTrustedBrowser(ctx, &repository.RotateTrustedBrowserParams{
		NewHash: hashToken(newToken),
		ID:      row.ID,
		OldHash: row.TokenHash,
	})
	if err != nil {
		return Device{}, false, db.Error(err)
	}
	if rotated == 0 { // used at the same time
		return Device{}, false, nil
	}
	return Device{Token: newToken, Expires: expires}, true, nil
}

// TrustedBrowsers lists the browsers a user trusted, last used first.
func (i *Instance) TrustedBrowsers(ctx context.Context, user types.IDV7) ([]TrustedBrowser, error) {
	rows, err := i.db.Read().GetRepository().SelectTrustedBrowsersByUser(ctx, user)
	if err != nil {
		return nil, db.Error(err)
	}
	days := map[types.IDV7]int64{}
	list := make([]TrustedBrowser, 0, len(rows))
	for _, row := range rows {
		d, ok := days[row.Workspace]
		if !ok {
			if d, err = i.TrustDays(ctx, row.Workspace); err != nil {
				return nil, err
			}
			days[row.Workspace] = d
		}
		list = append(list, TrustedBrowser{
			ID:        row.ID,
			Workspace: row.Workspace,
			UserAgent: row.UserAgent,
			Created:   row.Created,
			LastUsed:  row.LastUsed,
			Expires:   trustExpiry(row.Created, d),
		})
	}
	return list, nil
}

// DeleteTrustedBrowser stops trusting a browser of a user.
func (i *Instance) DeleteTrustedBrowser(ctx context.Context, user, id types.IDV7) error {
	deleted, err := i.db.Write().GetRepository().DeleteTrustedBrowser(ctx, &repository.DeleteTrustedBrowserParams{
		ID:   id,
		User: user,
	})
	if err != nil {
		return db.Error(err)
	}
	if deleted == 0 {
		return ErrNoSuchBrowser
	}
	return nil
}

// ForgetBrowsers stops trusting every browser of a user, as a password
// reset does.
func (i *Instance) ForgetBrowsers(ctx context.Context, user types.IDV7, tx ...pgx.Tx) error {
	if err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		DeleteTrustedBrowsersByUser(ctx, user); err != nil {
		return db.Error(err)
	}
	return nil
}

func trustExpiry(created time.Time, days int64) time.Time {
	return created.Add(time.Duration(days) * 24 * time.Hour)
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
