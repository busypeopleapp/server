package oauth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// Limits of a fetch.
const (
	fetchTimeout = 5 * time.Second
	// MaxMetadataDocumentSize bounds a client metadata document.
	MaxMetadataDocumentSize = 64 << 10
	// MaxAssetSize bounds what is read of a logo, or of the home page that
	// names a favicon.
	MaxAssetSize = 256 << 10
	// MaxAssetRedirects is how many https redirects an asset fetch follows.
	MaxAssetRedirects = 3
)

// errForbiddenAddress is a URL that resolves to an address the server does
// not call (loopback, private, link-local...).
var errForbiddenAddress = errors.New("address not allowed")

// HTTPFetcher fetches client metadata documents and logos over https from
// public addresses only, within a few seconds and a size limit: their URLs
// come from anyone who starts an authorization or registers a client.
// Metadata documents are fetched without following redirects.
type HTTPFetcher struct {
	client      *http.Client
	assetClient *http.Client
	// allowHTTP lets it fetch over plain http too (a local fetcher).
	allowHTTP bool
}

// Asset is what an asset fetch read.
type Asset struct {
	// Body is at most [MaxAssetSize] bytes.
	Body []byte
	// Complete is false when the body went on past [MaxAssetSize].
	Complete bool
	// URL is where the body came from, after redirects.
	URL string
}

// NewHTTPFetcher creates the fetcher, which dials public addresses only.
func NewHTTPFetcher() *HTTPFetcher {
	return NewHTTPFetcherFor(IsPublicAddress, nil)
}

// NewLocalHTTPFetcher creates a fetcher for development only: it dials
// any address, loopback and private ones included, over http or https.
func NewLocalHTTPFetcher() *HTTPFetcher {
	f := NewHTTPFetcherFor(func(netip.Addr) bool { return true }, nil)
	f.allowHTTP = true
	f.assetClient.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		if len(via) > MaxAssetRedirects {
			return fmt.Errorf("more than %d redirects", MaxAssetRedirects)
		}
		return nil
	}
	return f
}

// NewHTTPFetcherFor creates a fetcher that dials only the addresses allow
// accepts, checked on the address actually dialed (after name resolution,
// at each redirect), and trusts roots for TLS (the system's when nil).
func NewHTTPFetcherFor(allow func(netip.Addr) bool, roots *x509.CertPool) *HTTPFetcher {
	dialer := &net.Dialer{Timeout: fetchTimeout, Control: addressControl(allow)}
	transport := func() *http.Transport {
		return &http.Transport{
			DialContext:            dialer.DialContext,
			TLSClientConfig:        &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    fetchTimeout,
			ResponseHeaderTimeout:  fetchTimeout,
			MaxResponseHeaderBytes: 16 << 10,
		}
	}
	return &HTTPFetcher{
		client: &http.Client{
			Timeout:       fetchTimeout,
			Transport:     transport(),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		assetClient: &http.Client{
			Timeout:       fetchTimeout,
			Transport:     transport(),
			CheckRedirect: checkAssetRedirect,
		},
	}
}

// Fetch reads the document at an https URL (or http, for a local
// fetcher).
func (f *HTTPFetcher) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !f.schemeAllowed(u.Scheme) || u.Host == "" {
		return nil, fmt.Errorf("%w: not an https URL", ErrInvalidClient)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch the client metadata document: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: metadata document answered %d", ErrInvalidClient, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxMetadataDocumentSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read the client metadata document: %w", err)
	}
	if len(b) > MaxMetadataDocumentSize {
		return nil, fmt.Errorf("%w: metadata document too large", ErrInvalidClient)
	}
	return b, nil
}

// FetchAsset reads a logo, or the home page that names a favicon, at an
// https URL: following at most [MaxAssetRedirects] redirects, to https
// only, and reading at most [MaxAssetSize] bytes.
func (f *HTTPFetcher) FetchAsset(ctx context.Context, rawURL string) (Asset, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !f.schemeAllowed(u.Scheme) || u.Host == "" {
		return Asset{}, errors.New("not an https URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Asset{}, err
	}
	req.Header.Set("Accept", "image/png,image/webp,image/jpeg,image/gif,image/x-icon,text/html;q=0.5")
	resp, err := f.assetClient.Do(req)
	if err != nil {
		return Asset{}, fmt.Errorf("failed to fetch an asset: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Asset{}, fmt.Errorf("the asset answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxAssetSize+1))
	if err != nil {
		return Asset{}, fmt.Errorf("failed to read an asset: %w", err)
	}
	a := Asset{Body: b, Complete: len(b) <= MaxAssetSize, URL: resp.Request.URL.String()}
	if !a.Complete {
		a.Body = b[:MaxAssetSize]
	}
	return a, nil
}

// IsPublicAddress reports whether an address is a public unicast one.
func IsPublicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() &&
		!ip.IsLinkLocalUnicast() && !sharedAddressSpace.Contains(ip)
}

// addressControl refuses to connect to an address allow does not accept,
// after name resolution, so a name cannot point the server at its own
// network.
func addressControl(allow func(netip.Addr) bool) func(_, address string, _ syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		if !allow(ip) {
			return fmt.Errorf("%w: %s", errForbiddenAddress, ip)
		}
		return nil
	}
}

// schemeAllowed tells whether the fetcher reads URLs of a scheme: https,
// and http for a local fetcher.
func (f *HTTPFetcher) schemeAllowed(scheme string) bool {
	return scheme == schemeHTTPS || (f.allowHTTP && scheme == schemeHTTP)
}

// checkAssetRedirect follows at most [MaxAssetRedirects] redirects, to
// https only.
func checkAssetRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > MaxAssetRedirects {
		return fmt.Errorf("more than %d redirects", MaxAssetRedirects)
	}
	if req.URL.Scheme != schemeHTTPS {
		return errors.New("redirected to another scheme than https")
	}
	return nil
}

// sharedAddressSpace is the carrier-grade NAT range (RFC 6598), which
// IsPrivate leaves out.
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")
