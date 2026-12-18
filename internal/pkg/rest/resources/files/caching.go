package files

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/rest/route"
)

// immutableCache is the cache policy of a file's content and renditions:
// they never change once stored (a new picture is a new file), and only
// the caller may keep them.
const immutableCache = "private, max-age=31536000, immutable"

// cachedResponse answers 304 Not Modified when the client already holds
// this version (If-None-Match), with the cache headers; false otherwise.
func cachedResponse(ctx context.Context, etag string) (route.Response, bool) {
	req := route.GetRequest(ctx)
	if req == nil {
		return route.Response{}, false
	}
	for candidate := range strings.SplitSeq(req.Header.Get(headers.IfNoneMatch), ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == etag || candidate == "*" {
			return route.Response{StatusCode: http.StatusNotModified, Headers: cacheHeaders(http.Header{}, etag)}, true
		}
	}
	return route.Response{}, false
}

// cacheHeaders adds the cache policy and the entity tag to headers.
func cacheHeaders(h http.Header, etag string) http.Header {
	h.Set(headers.CacheControl, immutableCache)
	h.Set(headers.ETag, etag)
	return h
}

// contentETag is the entity tag of a file's content: its SHA-256, else its
// identifier.
func contentETag(id string, hash []byte) string {
	if len(hash) == 0 {
		return `"` + id + `"`
	}
	return `"` + hex.EncodeToString(hash) + `"`
}
