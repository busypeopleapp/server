package repository_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/db/repository"
)

func TestQWithOptionalTX(t *testing.T) {
	q := repository.New(nil)

	t.Run("no tx returns same querier", func(t *testing.T) {
		got := repository.QWithOptionalTX(q)
		assert.Equal(t, q, got)
	})

	t.Run("nil tx returns same querier", func(t *testing.T) {
		got := repository.QWithOptionalTX(q, nil)
		assert.Equal(t, q, got)
	})
}
