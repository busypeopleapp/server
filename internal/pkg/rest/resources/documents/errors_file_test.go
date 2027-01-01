package documents_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func TestFileError(t *testing.T) {
	t.Run("a file that cannot be shown is named", func(t *testing.T) {
		file := types.NewIDV7Random()
		err := documents.ContentError(t.Context(), fmt.Errorf("block 2: %w", &docsModule.InvalidFileError{File: file}))
		require.NotNil(t, err)
		assert.Equal(t, resterrors.InvalidRequest, err.Type)
		require.NotNil(t, err.Data)
		assert.Equal(t, []string{file.String()}, err.Data.InvalidFiles)
	})

	t.Run("an integration lacks files:read", func(t *testing.T) {
		ctx := integrations.WithAccess(t.Context(), integrations.Access{})
		err := documents.ContentError(ctx, docsModule.ErrFilesScope)
		require.NotNil(t, err)
		assert.Equal(t, resterrors.IntegrationScope, err.Type)
		assert.Equal(t, []string{"files:read"}, err.Details)
	})

	t.Run("another error is not its own", func(t *testing.T) {
		assert.Nil(t, documents.FileError(t.Context(), errors.New("other")))
	})
}
