package oauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"
	"golang.org/x/net/html"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// logoRefresh is how old a logo (or a failed fetch of it) may get
	// before it is fetched again.
	logoRefresh = 24 * time.Hour
	// logoQueueSize bounds the clients waiting for a logo fetch; more are
	// dropped, and queued again when next shown.
	logoQueueSize = 64
	// logoWorkers is how many logos are fetched at once.
	logoWorkers = 2
	// logoFetchTimeout bounds the whole fetch of a logo: a favicon may
	// take a few requests.
	logoFetchTimeout = 30 * time.Second
	// maxIconLinks is how many icons of a home page are tried.
	maxIconLinks = 3
	// appleTouchIconSize is the size of an apple-touch-icon that does not
	// say it.
	appleTouchIconSize = 180
	logoContentType    = "image/png"
)

// Logo is the copy of a client's logo the API serves: a PNG.
type Logo struct {
	Image       []byte
	ContentType string
	// Hash is the hex SHA-256 of the kept logo, whatever size is served.
	Hash string
}

// ClientLogo returns the logo of a client, by its row id, at most size
// pixels on its largest side (0 for the kept one, [LogoMaxSize] at most):
// [ErrNoLogo] when it has none.
func (i *Instance) ClientLogo(ctx context.Context, id types.IDV7, size int) (Logo, error) {
	row, err := i.db.Read().GetRepository().SelectOAuthClientLogo(ctx, id)
	if db.IsErrNotFound(err) {
		return Logo{}, ErrNoLogo
	}
	if err != nil {
		i.logger.Warn("failed to read an oauth client logo", zap.Error(err))
		return Logo{}, db.Error(err)
	}
	l := Logo{Image: row.Image, ContentType: row.ContentType, Hash: row.ImageHash}
	if size > 0 && size < LogoMaxSize {
		if l.Image, err = ScaleLogo(row.Image, size); err != nil {
			return Logo{}, err
		}
	}
	return l, nil
}

// RefreshLogo fetches the logo of a client, by its row id, when it is due:
// never fetched, its logo_uri or client_uri changed since, or fetched a
// day ago (whether it worked or not). The logo is its logo_uri, or else
// the favicon of its client_uri's host. A failed fetch keeps the logo it
// had; a client with neither URI loses it.
func (i *Instance) RefreshLogo(ctx context.Context, id types.IDV7) error {
	c, err := i.clientByID(ctx, id)
	if err != nil {
		return err
	}
	source := logoSource(c)
	q := i.db.Write().GetRepository()
	state, err := i.db.Read().GetRepository().SelectOAuthClientLogoState(ctx, id)
	stored := err == nil
	if err != nil && !db.IsErrNotFound(err) {
		return db.Error(err)
	}
	if !logoDue(source, stored, state.Source, state.FetchedAt) {
		return nil
	}
	if source == "" {
		return dbError(q.DeleteOAuthClientLogo(ctx, id))
	}
	image, err := i.fetchLogo(ctx, c)
	if err != nil {
		i.logger.Debug("failed to fetch an oauth client logo",
			zap.String("client_id", c.ClientID), zap.String("source", source), zap.Error(err))
		return dbError(q.MarkOAuthClientLogoFailed(ctx, &repository.MarkOAuthClientLogoFailedParams{
			Client: id, Source: source,
		}))
	}
	sum := sha256.Sum256(image)
	return dbError(q.UpsertOAuthClientLogo(ctx, &repository.UpsertOAuthClientLogoParams{
		Client: id, Source: source, Image: image, ContentType: logoContentType, ImageHash: hex.EncodeToString(sum[:]),
	}))
}

// LogoHashes are the hashes of the logos of clients ([Client.LogoHash]),
// for those that have one.
func (i *Instance) LogoHashes(ctx context.Context, clients []types.IDV7) (map[types.IDV7]string, error) {
	out := make(map[types.IDV7]string, len(clients))
	if len(clients) == 0 {
		return out, nil
	}
	rows, err := i.db.Read().GetRepository().SelectOAuthClientLogoHashes(ctx, clients)
	if err != nil {
		i.logger.Warn("failed to read the hashes of oauth client logos", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, r := range rows {
		out[r.Client] = r.ImageHash
	}
	return out, nil
}

// withLogoState sets the hash of a client's logo, and queues a fetch of it
// when one is due.
func (i *Instance) withLogoState(ctx context.Context, c *Client) {
	state, err := i.db.Read().GetRepository().SelectOAuthClientLogoState(ctx, c.ID)
	if err != nil && !db.IsErrNotFound(err) {
		i.logger.Warn("failed to read the state of an oauth client logo", zap.Error(err))
		return
	}
	i.withLogo(c, err == nil, state.Source, state.ImageHash, state.FetchedAt)
}

// withLogo sets the hash of a client's logo from what is kept of it, and
// queues a fetch of it when one is due.
func (i *Instance) withLogo(c *Client, stored bool, source string, hash pgtype.Text, fetchedAt time.Time) {
	if stored && logoSource(*c) != "" {
		c.LogoHash = db.ToString(hash)
	}
	if logoDue(logoSource(*c), stored, source, fetchedAt) {
		i.queueLogo(c.ID)
	}
}

// queueLogo queues a client for the logo workers, once. A full queue
// drops it: it is queued again when next shown.
func (i *Instance) queueLogo(id types.IDV7) {
	if _, queued := i.logoPending.LoadOrStore(id, struct{}{}); queued {
		return
	}
	select {
	case i.logoQueue <- id:
	default:
		i.logoPending.Delete(id)
	}
}

// startLogoWorkers fetches the queued logos until runningCtx is cancelled.
func (i *Instance) startLogoWorkers() {
	for range logoWorkers {
		go func() {
			for {
				select {
				case id := <-i.logoQueue:
					i.refreshQueuedLogo(id)
				case <-i.runningCtx.Done():
					return
				}
			}
		}()
	}
}

// refreshQueuedLogo fetches a queued client's logo.
func (i *Instance) refreshQueuedLogo(id types.IDV7) {
	defer i.logoPending.Delete(id)
	ctx, cancel := context.WithTimeout(i.runningCtx, logoFetchTimeout)
	defer cancel()
	if err := i.RefreshLogo(ctx, id); err != nil && !errors.Is(err, ErrInvalidClient) {
		i.logger.Warn("failed to refresh an oauth client logo", zap.Error(err))
	}
}

// fetchLogo fetches a client's logo: its logo_uri, or the favicon of its
// client_uri's host (`/favicon.ico`, or an icon its home page names).
func (i *Instance) fetchLogo(ctx context.Context, c Client) ([]byte, error) {
	if c.LogoURI != "" {
		return i.fetchImage(ctx, c.LogoURI)
	}
	u, err := url.Parse(c.URI)
	if err != nil || u.Scheme != schemeHTTPS || u.Host == "" {
		return nil, errors.New("client_uri is no https URL")
	}
	home := &url.URL{Scheme: schemeHTTPS, Host: u.Host, Path: "/"}
	image, err := i.fetchImage(ctx, home.JoinPath("favicon.ico").String())
	if err == nil {
		return image, nil
	}
	page, perr := i.fetcher.FetchAsset(ctx, home.String())
	if perr != nil {
		return nil, fmt.Errorf("no favicon (%w), and no home page: %w", err, perr)
	}
	for _, icon := range iconLinks(page) {
		if image, err = i.fetchImage(ctx, icon); err == nil {
			return image, nil
		}
	}
	return nil, fmt.Errorf("no usable favicon: %w", err)
}

// fetchImage fetches an image whole, and normalizes it.
func (i *Instance) fetchImage(ctx context.Context, u string) ([]byte, error) {
	a, err := i.fetcher.FetchAsset(ctx, u)
	if err != nil {
		return nil, err
	}
	if !a.Complete {
		return nil, fmt.Errorf("%w: larger than %d bytes", errUnsupportedImage, MaxAssetSize)
	}
	return NormalizeLogo(a.Body)
}

// logoSource is where a client's logo comes from: its logo_uri, or its
// client_uri for a favicon; empty for neither.
func logoSource(c Client) string {
	if c.LogoURI != "" {
		return c.LogoURI
	}
	return c.URI
}

// dbError is [db.Error] of an error, nil for none.
func dbError(err error) error {
	if err == nil {
		return nil
	}
	return db.Error(err)
}

// logoDue reports whether a client's logo needs fetching (or, without
// source, deleting).
func logoDue(source string, stored bool, storedSource string, fetchedAt time.Time) bool {
	if source == "" {
		return stored
	}
	return !stored || storedSource != source || time.Since(fetchedAt) >= logoRefresh
}

// iconLink is an icon a home page names.
type iconLink struct {
	href string
	size int
}

// iconLinks returns the https URLs of the icons (`<link rel="icon">`,
// `rel="apple-touch-icon"`) a home page names in its head, largest first,
// leaving SVG ones out.
func iconLinks(page Asset) []string {
	base, err := url.Parse(page.URL)
	if err != nil {
		return nil
	}
	var links []iconLink
	z := html.NewTokenizer(bytes.NewReader(page.Body))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		name, hasAttr := z.TagName()
		if (tt == html.EndTagToken && string(name) == "head") || string(name) == "body" {
			break
		}
		if (tt != html.StartTagToken && tt != html.SelfClosingTagToken) || string(name) != "link" || !hasAttr {
			continue
		}
		if l, ok := readIconLink(z, base); ok {
			links = append(links, l)
		}
	}
	slices.SortStableFunc(links, func(a, b iconLink) int { return b.size - a.size })
	out := make([]string, 0, min(len(links), maxIconLinks))
	for _, l := range links[:min(len(links), maxIconLinks)] {
		out = append(out, l.href)
	}
	return out
}

// readIconLink reads the attributes of a `<link>`: an icon, not SVG, at an
// https URL.
func readIconLink(z *html.Tokenizer, base *url.URL) (iconLink, bool) {
	attrs := map[string]string{}
	for {
		k, v, more := z.TagAttr()
		attrs[strings.ToLower(string(k))] = string(v)
		if !more {
			break
		}
	}
	rels := strings.Fields(strings.ToLower(attrs["rel"]))
	touch := slices.Contains(rels, "apple-touch-icon") || slices.Contains(rels, "apple-touch-icon-precomposed")
	if !touch && !slices.Contains(rels, "icon") {
		return iconLink{}, false
	}
	if strings.Contains(strings.ToLower(attrs["type"]), "svg") {
		return iconLink{}, false
	}
	u, err := base.Parse(strings.TrimSpace(attrs["href"]))
	if err != nil || u.Scheme != schemeHTTPS || strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
		return iconLink{}, false
	}
	l := iconLink{href: u.String()}
	if touch {
		l.size = appleTouchIconSize
	}
	for s := range strings.FieldsSeq(strings.ToLower(attrs["sizes"])) {
		if w, _, ok := strings.Cut(s, "x"); ok {
			if n, cerr := strconv.Atoi(w); cerr == nil && n > l.size {
				l.size = n
			}
		}
	}
	return l, true
}
