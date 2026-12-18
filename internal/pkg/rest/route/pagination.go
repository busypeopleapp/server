package route

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-http-utils/headers"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// Pagination defaults and limits.
const (
	// DefaultPageSize is the number of items returned per page when no range is specified.
	DefaultPageSize = int32(20)
	MaxPageSize     = int32(100)
	paginationUnit  = "items"
)

// PaginationInput parses a Range header to extract offset and limit for paginated queries.
type PaginationInput struct {
	RangeValue string `header:"range" description:"Pagination value to get with 'items' as unit" example:"items=2-10"`

	offset int32
	limit  int32
}

// UnmarshalHeaders parses the Range header value and populates offset and size.
// Format: items=<start>-<end> (case insensitive unit).
// Partial ranges are supported: "5-" uses DefaultPageSize, "-250" starts from 0.
// Returns an error if the format is invalid, end < start, or size > MaxPageSize.
func (p *PaginationInput) UnmarshalHeaders(ctx context.Context) *resterrors.Error {
	if p.RangeValue == "" {
		p.offset = 0
		p.limit = DefaultPageSize
		return nil
	}

	loc := locale.Get(ctx)

	unit, ranges, found := strings.Cut(p.RangeValue, "=")
	if !found || !strings.EqualFold(strings.TrimSpace(unit), paginationUnit) {
		p.offset = 0
		p.limit = DefaultPageSize
		return nil
	}

	baseErr := loc.Get("pagination is invalid")

	raw := strings.TrimSpace(strings.SplitN(ranges, ",", 2)[0])
	rawFirst, rawLast, hasDash := strings.Cut(raw, "-")
	if !hasDash {
		return resterrors.NewInvalidRequest(
			baseErr + ": " + loc.GetC("pagination error", "missing '-' separator"),
		)
	}

	first, last, restErr := parseRangeParts(loc, baseErr, rawFirst, rawLast)
	if restErr != nil {
		return restErr
	}

	if last < first {
		return resterrors.NewInvalidRequest(
			baseErr + ": " + loc.GetC("pagination error", "end must be >= start"),
		)
	}

	size := last - first + 1
	if size > MaxPageSize {
		return resterrors.NewInvalidRequest(
			baseErr + ": " + loc.GetC("pagination error", "size exceeds maximum"),
		)
	}

	p.offset = first
	p.limit = size
	return nil
}

// Offset returns the parsed start offset.
func (p PaginationInput) Offset() int32 {
	return p.offset
}

// Limit returns the parsed page size.
func (p PaginationInput) Limit() int32 {
	return p.limit
}

// MakePaginatedResponse builds a Response for a paginated list.
// Returns 200 if all items fit, 206 with pagination headers otherwise.
// Returns a RangeNotSatisfiable error if offset is beyond total items.
func MakePaginatedResponse(
	ctx context.Context,
	resp any,
	count int64,
	offset int32,
	total int64,
) (Response, *resterrors.Error) {
	off := int64(offset)
	if off > 0 && off >= total {
		return Response{}, resterrors.NewRangeNotSatisfiable()
	}

	r := GetRequest(ctx)
	if r == nil || (total <= count && offset == 0) {
		return Response{
			StatusCode: http.StatusOK,
			Response:   resp,
		}, nil
	}

	end := off + count - 1
	if count == 0 {
		end = off
	}

	h := make(http.Header)
	h.Set(headers.ContentRange, fmt.Sprintf("%s=%d-%d/%d", paginationUnit, off, end, total))

	path := r.URL.Path
	pageSize := count
	if pageSize == 0 {
		pageSize = int64(DefaultPageSize)
	}

	var links []string
	// first
	links = append(links, fmt.Sprintf("<%s>; rel=\"first\"; range=\"0-%d\"", path, pageSize-1))
	// prev
	if off > 0 {
		prevStart := max(off-pageSize, 0)
		links = append(links, fmt.Sprintf("<%s>; rel=\"prev\"; range=\"%d-%d\"", path, prevStart, prevStart+pageSize-1))
	}
	// next
	if end+1 < total {
		nextEnd := end + pageSize
		if nextEnd >= total {
			nextEnd = total - 1
		}
		links = append(links, fmt.Sprintf("<%s>; rel=\"next\"; range=\"%d-%d\"", path, end+1, nextEnd))
	}
	// last
	lastStart := max(total-pageSize, 0)
	links = append(links, fmt.Sprintf("<%s>; rel=\"last\"; range=\"%d-%d\"", path, lastStart, total-1))

	h.Set(headers.Link, strings.Join(links, ", "))

	return Response{
		StatusCode: http.StatusPartialContent,
		Headers:    h,
		Response:   resp,
	}, nil
}

func parseRangeParts(loc i18n.Locale, baseErr, rawFirst, rawLast string) (int32, int32, *resterrors.Error) {
	rawFirst = strings.TrimSpace(rawFirst)
	rawLast = strings.TrimSpace(rawLast)

	var first int32
	if rawFirst == "" {
		first = 0
	} else {
		v, err := strconv.ParseInt(rawFirst, 10, 32)
		if err != nil {
			return 0, 0, resterrors.NewInvalidRequest(
				baseErr + ": " + loc.GetC("pagination error", "invalid start value"),
			)
		}
		first = int32(v)
	}

	var last int32
	if rawLast == "" {
		last = first + DefaultPageSize - 1
	} else {
		v, err := strconv.ParseInt(rawLast, 10, 32)
		if err != nil {
			return 0, 0, resterrors.NewInvalidRequest(
				baseErr + ": " + loc.GetC("pagination error", "invalid end value"),
			)
		}
		last = int32(v)
	}

	return first, last, nil
}

// LimitOr is the page size, or `def` when the request gave no Range: a
// route's own default page size (at most [MaxPageSize]).
func (p PaginationInput) LimitOr(def int32) int32 {
	if strings.TrimSpace(p.RangeValue) == "" {
		return min(def, MaxPageSize)
	}
	return p.limit
}
