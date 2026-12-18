package testhelpers

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/route"
)

// GetTestPaginationInput creates a PaginationInput with the given offset and limit
// by building a Range header value and parsing it through UnmarshalHeaders.
func GetTestPaginationInput(t testing.TB, offset, limit int32) route.PaginationInput {
	t.Helper()

	end := offset + limit - 1
	p := route.PaginationInput{
		RangeValue: fmt.Sprintf("items=%d-%d", offset, end),
	}
	err := p.UnmarshalHeaders(context.Background())
	require.Nil(t, err)

	return p
}
