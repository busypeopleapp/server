package plans_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	plansMock "busypeople.tech/server/testhelpers/mocks/internals/plans"
)

type mocks struct {
	broker *plansMock.Broker
	cache  *cachestoreMock.Storer
	read   pgxmock.PgxConnIface
	write  pgxmock.PgxConnIface
}

const (
	testFeature plans.Feature  = "test_feature"
	testLimit   plans.LimitKey = "test_limit"
)

func init() {
	if err := plans.RegisterFeature(plans.FeatureInfo{Key: testFeature, Title: "Test feature"}); err != nil {
		panic(err)
	}
	if err := plans.RegisterLimit(plans.LimitInfo{Key: testLimit, Title: "Test limit"}); err != nil {
		panic(err)
	}
}

func getInstance(t testing.TB) (*plans.Instance, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	cache := cachestoreMock.NewStorer(t)
	b := plansMock.NewBroker(t)

	t.Cleanup(func() {
		cache.AssertExpectations(t)
	})

	i := plans.New(b, cache, dbDriver, zap.NewNop())

	return i, &mocks{
		broker: b,
		cache:  cache,
		read:   readMock,
		write:  writeMock,
	}
}
