package integrations

import (
	"context"

	"busypeople.tech/server/internal/pkg/oauth"
)

// ManifestFetcher reads manifests and logos: over https from public
// addresses only, or, for a local integration (see [SettingsAllowLocal]),
// over http or https from any address.
type ManifestFetcher struct {
	public *oauth.HTTPFetcher
	local  *oauth.HTTPFetcher
}

// NewManifestFetcher creates the fetcher.
func NewManifestFetcher(public, local *oauth.HTTPFetcher) *ManifestFetcher {
	return &ManifestFetcher{public: public, local: local}
}

// Fetch reads a manifest.
func (f *ManifestFetcher) Fetch(ctx context.Context, url string, local bool) ([]byte, error) {
	if local {
		return f.local.Fetch(ctx, url)
	}
	return f.public.Fetch(ctx, url)
}

// FetchAsset reads a logo.
func (f *ManifestFetcher) FetchAsset(ctx context.Context, url string, local bool) (oauth.Asset, error) {
	if local {
		return f.local.FetchAsset(ctx, url)
	}
	return f.public.FetchAsset(ctx, url)
}
