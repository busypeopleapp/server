package locale

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
)

var (
	// Header is the HTTP header name used to transmit the locale.
	Header = http.CanonicalHeaderKey("X-BusyPeople-Locale")

	ctxValue = ctxValueKey("locale")
)

type ctxValueKey string

// Middleware returns an [http.Handler] that detects the request locale and stores it in the context.
func (c *Middleware) Middleware(next http.Handler) http.Handler {
	defaultLocale := repository.LocaleEnUS
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := defaultLocale
		hdr := r.Header.Get(Header)
		if hdr == "" {
			v = localeFromAcceptLanguage(r)
			goto afterSearch
		}
		for _, l := range repository.AllLocaleValues() {
			if strings.EqualFold(string(l), hdr) {
				v = l
				break
			}
		}
	afterSearch:
		w.Header().Set(Header, string(v))
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxValue, v)))
	})
}

// WithID returns a context with a locale, for code that serves requests
// outside the REST pipeline (the MCP server uses its user's).
func WithID(ctx context.Context, id repository.Locale) context.Context {
	return context.WithValue(ctx, ctxValue, id)
}

// GetID returns the locale identifier for the given context.
func GetID(ctx context.Context) repository.Locale {
	loc, ok := ctx.Value(ctxValue).(repository.Locale)
	if ok {
		return loc
	}
	return repository.LocaleEnUS
}

// Get returns the locale for the given context.
func Get(ctx context.Context) i18n.Locale {
	loc, _ := i18n.Get(GetID(ctx))
	return loc
}

type langTag struct {
	tag string
	q   float64
}

func parseAcceptLanguage(header string) []langTag {
	var tags []langTag
	for part := range strings.SplitSeq(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag := part
		q := 1.0
		if before, after, found := strings.Cut(part, ";"); found {
			tag = strings.TrimSpace(before)
			qStr := strings.TrimSpace(after)
			if strings.HasPrefix(qStr, "q=") {
				if parsed, err := strconv.ParseFloat(qStr[2:], 64); err == nil {
					q = parsed
				}
			}
		}
		tags = append(tags, langTag{tag: strings.ToLower(tag), q: q})
	}
	return tags
}

func matchLocaleScore(tag string, q float64, locale repository.Locale) (float64, bool) {
	normalized := strings.ToLower(strings.ReplaceAll(string(locale), "_", "-"))
	lang, _, _ := strings.Cut(normalized, "-")

	switch tag {
	case normalized:
		return q, true
	case lang:
		return q - 0.0001, true
	default:
		return 0, false
	}
}

// localeFromAcceptLanguage parses the Accept-Language header and returns the
// closest matching locale from repository.AllLocaleValues().
// Falls back to repository.LocaleEnUS if no match is found.
func localeFromAcceptLanguage(r *http.Request) repository.Locale {
	header := r.Header.Get(headers.AcceptLanguage)
	if header == "" {
		return repository.LocaleEnUS
	}

	bestLocale := repository.LocaleEnUS
	bestScore := -1.0

	for _, t := range parseAcceptLanguage(header) {
		for _, l := range repository.AllLocaleValues() {
			if score, ok := matchLocaleScore(t.tag, t.q, l); ok && score > bestScore {
				bestScore = score
				bestLocale = l
			}
		}
	}

	return bestLocale
}
