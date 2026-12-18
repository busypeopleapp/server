package exports_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/exports"
	exportsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/exports"
)

func getInstance(t testing.TB) (*exports.Resources, *exportsMocks.Exports) {
	t.Helper()
	m := exportsMocks.NewExports(t)
	return exports.New(m, zap.NewNop()), m
}
