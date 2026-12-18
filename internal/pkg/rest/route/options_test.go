package route_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/route"
)

func applyOption(t *testing.T, opt route.Option) route.Options {
	t.Helper()
	var opts route.Options
	err := opt(&opts)
	require.NoError(t, err)
	return opts
}

func Test_WithDecodeBody(t *testing.T) {
	opts := applyOption(t, route.WithDecodeBody())
	assert.True(t, opts.DecodeBody)
}

func Test_WithDescription(t *testing.T) {
	opts := applyOption(t, route.WithDescription("a desc"))
	assert.Equal(t, "a desc", opts.Description)
}

func Test_WithSummary(t *testing.T) {
	opts := applyOption(t, route.WithSummary("a summary"))
	assert.Equal(t, "a summary", opts.Summary)
}

func Test_WithDeprecated(t *testing.T) {
	opts := applyOption(t, route.WithDeprecated())
	assert.True(t, opts.Deprecated)
}

func Test_WithoutSpecs(t *testing.T) {
	opts := applyOption(t, route.WithoutSpecs())
	assert.True(t, opts.HiddenFromSpecs)
}

func Test_WithPagination(t *testing.T) {
	opts := applyOption(t, route.WithPagination())
	assert.True(t, opts.PaginationInput)
}

func Test_WithPaginatedResponse(t *testing.T) {
	t.Run("sets responses for 200 206 416", func(t *testing.T) {
		opts := applyOption(t, route.WithPaginatedResponse(&struct{}{}, "list of items"))

		assert.True(t, opts.PaginationOutput)
		require.Len(t, opts.Responses, 3)
		assert.Equal(t, "list of items", opts.Responses[http.StatusOK].Description)
		assert.Equal(t, "list of items (pagination)", opts.Responses[http.StatusPartialContent].Description)
		assert.Equal(
			t,
			"requested range is not satisfiable",
			opts.Responses[http.StatusRequestedRangeNotSatisfiable].Description,
		)
	})

	t.Run("empty description returns error", func(t *testing.T) {
		var opts route.Options
		err := route.WithPaginatedResponse(&struct{}{}, "")(&opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "empty description")
	})

	t.Run("no content is nil", func(t *testing.T) {
		opts := applyOption(t, route.WithResponse(http.StatusNoContent, nil, "done"))

		assert.Nil(t, opts.Responses[http.StatusNoContent].Schema)
	})

	t.Run("a slice or a struct value is refused: the spec would have no schema", func(t *testing.T) {
		for _, schema := range []any{[]struct{}{}, struct{}{}, new([]struct{})} {
			var opts route.Options
			err := route.WithResponse(http.StatusOK, schema, "list")(&opts)
			require.ErrorContains(t, err, "is not a pointer to a struct")
		}
	})
}

func Test_WithResponse(t *testing.T) {
	t.Run("adds response", func(t *testing.T) {
		opts := applyOption(t, route.WithResponse(http.StatusOK, &struct{}{}, "success"))

		require.Len(t, opts.Responses, 1)
		assert.Equal(t, "success", opts.Responses[http.StatusOK].Description)
	})

	t.Run("invalid status code returns error", func(t *testing.T) {
		var opts route.Options
		err := route.WithResponse(0, &struct{}{}, "bad")(&opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "invalid status code")
	})

	t.Run("empty description returns error", func(t *testing.T) {
		var opts route.Options
		err := route.WithResponse(http.StatusOK, &struct{}{}, "")(&opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "empty description")
	})
}

func Test_WithReadTimeout(t *testing.T) {
	t.Run("sets read timeout", func(t *testing.T) {
		opts := applyOption(t, route.WithReadTimeout(5*time.Second))
		assert.Equal(t, 5*time.Second, opts.ReadTimeout)
	})

	t.Run("errors when greater than route timeout", func(t *testing.T) {
		var opts route.Options
		opts.Timeout = 2 * time.Second
		err := route.WithReadTimeout(5 * time.Second)(&opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "read timeout cannot be greater than route timeout")
	})

	t.Run("ok when equal to route timeout", func(t *testing.T) {
		var opts route.Options
		opts.Timeout = 5 * time.Second
		err := route.WithReadTimeout(5 * time.Second)(&opts)
		require.NoError(t, err)
		assert.Equal(t, 5*time.Second, opts.ReadTimeout)
	})

	t.Run("ok when route timeout not set", func(t *testing.T) {
		var opts route.Options
		err := route.WithReadTimeout(5 * time.Second)(&opts)
		require.NoError(t, err)
		assert.Equal(t, 5*time.Second, opts.ReadTimeout)
	})
}

func Test_WithRouteTimeout(t *testing.T) {
	t.Run("sets route timeout", func(t *testing.T) {
		opts := applyOption(t, route.WithRouteTimeout(30*time.Second))
		assert.Equal(t, 30*time.Second, opts.Timeout)
	})

	t.Run("errors when less than read timeout", func(t *testing.T) {
		var opts route.Options
		opts.ReadTimeout = 10 * time.Second
		err := route.WithRouteTimeout(5 * time.Second)(&opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "route timeout cannot be less than read timeout")
	})

	t.Run("ok when equal to read timeout", func(t *testing.T) {
		var opts route.Options
		opts.ReadTimeout = 5 * time.Second
		err := route.WithRouteTimeout(5 * time.Second)(&opts)
		require.NoError(t, err)
		assert.Equal(t, 5*time.Second, opts.Timeout)
	})

	t.Run("ok when read timeout not set", func(t *testing.T) {
		var opts route.Options
		err := route.WithRouteTimeout(30 * time.Second)(&opts)
		require.NoError(t, err)
		assert.Equal(t, 30*time.Second, opts.Timeout)
	})
}

func Test_WithRatelimitAnonymous(t *testing.T) {
	t.Run("sets rate limit", func(t *testing.T) {
		opts := applyOption(t, route.WithRatelimitAnonymous(50))
		assert.Equal(t, uint32(50), opts.RatelimitAnonymous)
	})

	t.Run("errors when zero", func(t *testing.T) {
		var opts route.Options
		err := route.WithRatelimitAnonymous(0)(&opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "rate limit cannot be 0")
	})
}

func Test_WithoutRatelimitAnonymous(t *testing.T) {
	opts := applyOption(t, route.WithoutRatelimitAnonymous())
	assert.True(t, opts.RatelimitAnonymousDisabled)
}

func Test_WithRatelimitAuthenticated(t *testing.T) {
	t.Run("sets rate limit", func(t *testing.T) {
		opts := applyOption(t, route.WithRatelimitAuthenticated(200))
		assert.Equal(t, uint32(200), opts.RatelimitAuthenticated)
	})

	t.Run("errors when zero", func(t *testing.T) {
		var opts route.Options
		err := route.WithRatelimitAuthenticated(0)(&opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "rate limit cannot be 0")
	})
}

func Test_WithoutRatelimitAuthenticated(t *testing.T) {
	opts := applyOption(t, route.WithoutRatelimitAuthenticated())
	assert.True(t, opts.RatelimitAuthenticatedDisabled)
}

func Test_WithCustomMetric(t *testing.T) {
	t.Run("sets the name", func(t *testing.T) {
		opts := applyOption(t, route.WithCustomMetric("task_statuses"))
		assert.Equal(t, "task_statuses", opts.CustomMetric)
	})

	t.Run("refuses invalid names", func(t *testing.T) {
		for _, name := range []string{"", "Tasks", "1tasks", "task-statuses", "a b", strings.Repeat("a", 65)} {
			var opts route.Options
			require.Error(t, route.WithCustomMetric(name)(&opts), name)
		}
	})
}
