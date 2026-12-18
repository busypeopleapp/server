package workspaces

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// Domain is the instance's domain (the `common.app_domain` setting).
func (i *Instance) Domain(ctx context.Context) (string, error) {
	domain, err := i.settings.GetString(ctx, settings.CommonCategory, settings.CommonAppDomain)
	if err != nil {
		return "", fmt.Errorf("failed to get app domain setting: %w", err)
	}
	return domain, nil
}

// AdminURL is the address of the instance admin UI:
// `<scheme>://admin.<domain>`, without a trailing slash.
func (i *Instance) AdminURL(ctx context.Context) (string, error) {
	link, err := i.BuildLink(ctx, types.NullIDV7{}, "/")
	return strings.TrimSuffix(link, "/"), err
}

// BuildLink builds an absolute URL from a relative link within a
// workspace, or within the instance admin UI (admin.<domain>) without a
// workspace. No link ever points to the bare domain.
func (i *Instance) BuildLink(
	ctx context.Context,
	workspace types.NullIDV7,
	relativeLink string,
	tx ...pgx.Tx,
) (string, error) {
	host := AdminSlug
	if workspace.Valid {
		ws, err := i.Get(ctx, workspace.IDV7, tx...)
		if err != nil {
			return "", fmt.Errorf("failed to get workspace: %w", err)
		}
		host = ws.Slug()
	}

	if relativeLink == "" || relativeLink[0] != '/' {
		relativeLink = "/" + relativeLink
	}

	domain, err := i.Domain(ctx)
	if err != nil {
		return "", err
	}

	insecure, err := i.settings.GetBool(ctx, settings.CommonCategory, settings.CommonInsecureMode)
	if err != nil {
		return "", fmt.Errorf("failed to get insecure mode setting: %w", err)
	}

	scheme := "https"
	if insecure {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s.%s%s", scheme, host, domain, relativeLink), nil
}
