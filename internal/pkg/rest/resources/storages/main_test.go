package storages_test

import (
	"testing"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	storagesMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/storages"
)

type mocks struct {
	storage *storagesMocks.Storage
}

func getInstance(t testing.TB) (*storages.Resources, *mocks) {
	t.Helper()

	m := mocks{
		storage: storagesMocks.NewStorage(t),
	}

	t.Cleanup(func() {
		m.storage.AssertExpectations(t)
	})

	instance := storages.New(m.storage, zap.NewNop())

	return instance, &m
}
