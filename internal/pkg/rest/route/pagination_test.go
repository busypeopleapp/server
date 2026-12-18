package route_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

func Test_PaginationInput_Parse(t *testing.T) {
	tests := [...]struct {
		name       string
		header     string
		wantOffset int32
		wantLimit  int32
		wantErr    string
	}{
		{
			name:       "empty range defaults",
			header:     "",
			wantOffset: 0,
			wantLimit:  route.DefaultPageSize,
		},
		{
			name:       "full range",
			header:     "items=2-10",
			wantOffset: 2,
			wantLimit:  9,
		},
		{
			name:       "range starting at zero",
			header:     "items=0-19",
			wantOffset: 0,
			wantLimit:  20,
		},
		{
			name:       "single element range",
			header:     "items=5-5",
			wantOffset: 5,
			wantLimit:  1,
		},
		{
			name:       "case insensitive unit",
			header:     "Items=0-9",
			wantOffset: 0,
			wantLimit:  10,
		},
		{
			name:       "uppercase unit",
			header:     "ITEMS=10-29",
			wantOffset: 10,
			wantLimit:  20,
		},
		{
			name:       "partial range without end",
			header:     "items=5-",
			wantOffset: 5,
			wantLimit:  route.DefaultPageSize,
		},
		{
			name:       "partial range without start",
			header:     "items=-49",
			wantOffset: 0,
			wantLimit:  50,
		},
		{
			name:       "partial range without start defaults size",
			header:     "items=-19",
			wantOffset: 0,
			wantLimit:  20,
		},
		{
			name:       "whitespace around values",
			header:     " items = 3 - 12 ",
			wantOffset: 3,
			wantLimit:  10,
		},
		{
			name:       "multiple ranges uses first",
			header:     "items=0-9, 10-19",
			wantOffset: 0,
			wantLimit:  10,
		},
		{
			name:       "wrong unit defaults",
			header:     "bytes=0-99",
			wantOffset: 0,
			wantLimit:  route.DefaultPageSize,
		},
		{
			name:       "no equals sign defaults",
			header:     "items0-99",
			wantOffset: 0,
			wantLimit:  route.DefaultPageSize,
		},
		{
			name:       "max page size boundary",
			header:     "items=0-99",
			wantOffset: 0,
			wantLimit:  route.MaxPageSize,
		},
		{
			name:    "no dash separator",
			header:  "items=99",
			wantErr: "missing '-' separator",
		},
		{
			name:    "end less than start",
			header:  "items=10-5",
			wantErr: "end must be >= start",
		},
		{
			name:    "size exceeds max",
			header:  "items=0-100",
			wantErr: "size exceeds maximum",
		},
		{
			name:    "invalid start value",
			header:  "items=abc-10",
			wantErr: "invalid start value",
		},
		{
			name:    "invalid end value",
			header:  "items=0-xyz",
			wantErr: "invalid end value",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &route.PaginationInput{RangeValue: tt.header}
			err := p.UnmarshalHeaders(t.Context())

			if tt.wantErr != "" {
				require.NotNil(t, err)
				assert.Equal(t, resterrors.InvalidRequest, err.Type)
				assert.Contains(t, err.Details[0], tt.wantErr)
				return
			}

			require.Nil(t, err)
			assert.Equal(t, tt.wantOffset, p.Offset())
			assert.Equal(t, tt.wantLimit, p.Limit())
		})
	}
}

func paginationCtx(t *testing.T, path string) context.Context {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	return route.WithRequest(t.Context(), r)
}

func Test_MakePaginatedResponse(t *testing.T) {
	t.Run("all items fit returns 200", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")
		list := []string{"a", "b", "c"}

		resp, restErr := route.MakePaginatedResponse(ctx, list, 3, 0, 3)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, list, resp.Response)
		assert.Nil(t, resp.Headers)
	})

	t.Run("first page returns 206 with no prev link", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")
		list := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}

		resp, restErr := route.MakePaginatedResponse(ctx, list, 10, 0, 25)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, list, resp.Response)
		assert.Equal(t, "items=0-9/25", resp.Headers.Get("Content-Range"))
		assert.Contains(t, resp.Headers.Get("Link"), `rel="first"`)
		assert.NotContains(t, resp.Headers.Get("Link"), `rel="prev"`)
		assert.Contains(t, resp.Headers.Get("Link"), `rel="next"`)
		assert.Contains(t, resp.Headers.Get("Link"), `rel="last"`)
		assert.Contains(t, resp.Headers.Get("Link"), `range="0-9"`)
		assert.Contains(t, resp.Headers.Get("Link"), `range="10-19"`)
		assert.Contains(t, resp.Headers.Get("Link"), `range="15-24"`)
	})

	t.Run("middle page has prev and next links", func(t *testing.T) {
		ctx := paginationCtx(t, "/things")
		list := []int{1, 2, 3, 4, 5}

		resp, restErr := route.MakePaginatedResponse(ctx, list, 5, 10, 25)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "items=10-14/25", resp.Headers.Get("Content-Range"))
		assert.Contains(t, resp.Headers.Get("Link"), `</things>; rel="first"; range="0-4"`)
		assert.Contains(t, resp.Headers.Get("Link"), `</things>; rel="prev"; range="5-9"`)
		assert.Contains(t, resp.Headers.Get("Link"), `</things>; rel="next"; range="15-19"`)
		assert.Contains(t, resp.Headers.Get("Link"), `</things>; rel="last"; range="20-24"`)
	})

	t.Run("last page has prev but no next link", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")
		list := []int{1, 2, 3, 4, 5}

		resp, restErr := route.MakePaginatedResponse(ctx, list, 5, 20, 25)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "items=20-24/25", resp.Headers.Get("Content-Range"))
		assert.Contains(t, resp.Headers.Get("Link"), `rel="prev"`)
		assert.Contains(t, resp.Headers.Get("Link"), `range="15-19"`)
		assert.NotContains(t, resp.Headers.Get("Link"), `rel="next"`)
	})

	t.Run("prev link clamps to zero", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")
		list := []int{1, 2, 3}

		resp, restErr := route.MakePaginatedResponse(ctx, list, 3, 2, 10)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Contains(t, resp.Headers.Get("Link"), `rel="prev"; range="0-2"`)
	})

	t.Run("empty list returns 206", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")
		var list []string

		resp, restErr := route.MakePaginatedResponse(ctx, list, 0, 0, 10)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "items=0-0/10", resp.Headers.Get("Content-Range"))
	})

	t.Run("single item total returns 200", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")
		list := []string{"only"}

		resp, restErr := route.MakePaginatedResponse(ctx, list, 1, 0, 1)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Nil(t, resp.Headers)
	})

	t.Run("no request in context returns 200", func(t *testing.T) {
		list := []int{1, 2, 3}

		resp, restErr := route.MakePaginatedResponse(t.Context(), list, 3, 0, 10)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Nil(t, resp.Headers)
	})

	t.Run("offset beyond total returns 416", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")

		_, restErr := route.MakePaginatedResponse(ctx, []string{}, 0, 20, 13)

		require.NotNil(t, restErr)
		assert.Equal(t, resterrors.RangeNotSatisfiable, restErr.Type)
	})

	t.Run("offset equal to total returns 416", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")

		_, restErr := route.MakePaginatedResponse(ctx, []string{}, 0, 10, 10)

		require.NotNil(t, restErr)
		assert.Equal(t, resterrors.RangeNotSatisfiable, restErr.Type)
	})

	t.Run("offset zero with zero total returns 200", func(t *testing.T) {
		ctx := paginationCtx(t, "/items")

		resp, restErr := route.MakePaginatedResponse(ctx, []string{}, 0, 0, 0)

		require.Nil(t, restErr)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}
