package storer_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/bloberror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

// azuriteContainer is the container the Azurite test creates when missing.
const azuriteContainer = "bp-test"

// TestAzureBlob_Azurite runs the driver against a real Azurite, at the
// account URL of BP_TEST_AZURITE_URL (e.g.
// http://127.0.0.1:10000/devstoreaccount1), with the well-known
// devstoreaccount1 key. Skipped without the variable.
func TestAzureBlob_Azurite(t *testing.T) {
	accountURL := os.Getenv("BP_TEST_AZURITE_URL")
	if accountURL == "" {
		t.Skip("BP_TEST_AZURITE_URL is not set")
	}

	cred, err := azblob.NewSharedKeyCredential(testAzureAccount, testAzureKey)
	require.NoError(t, err)
	client, err := azblob.NewClientWithSharedKeyCredential(accountURL, cred, nil)
	require.NoError(t, err)
	if _, err = client.CreateContainer(t.Context(), azuriteContainer, nil); err != nil &&
		!bloberror.HasCode(err, bloberror.ContainerAlreadyExists) {
		require.NoError(t, err)
	}

	a, err := storer.NewAzureBlob(t.Context(), storer.DriverConfig{
		Type: repository.StorageTypeAzblob,
		Settings: mustMarshalJSON(t, map[string]any{
			"account_url": accountURL,
			"container":   azuriteContainer,
			"account_key": testAzureKey,
		}),
	})
	require.NoError(t, err)

	prefix := "azurite-test/" + types.NewIDV7Random().String() + "/"
	t.Cleanup(func() {
		for _, name := range []string{"small", "large"} {
			_ = a.Delete(t.Context(), prefix+name)
		}
	})

	t.Run("round trip, overwrite, exists, delete", func(t *testing.T) {
		name := prefix + "small"
		require.NoError(t, a.Put(t.Context(), name, strings.NewReader("v1")))
		require.NoError(t, a.Put(t.Context(), name, unseekable{strings.NewReader("v2")}))
		assert.Equal(t, "v2", string(azureGet(t, a, name)))

		ok, existsErr := a.Exists(t.Context(), name)
		require.NoError(t, existsErr)
		assert.True(t, ok)

		require.NoError(t, a.Delete(t.Context(), name))
		require.NoError(t, a.Delete(t.Context(), name), "delete is idempotent")

		ok, existsErr = a.Exists(t.Context(), name)
		require.NoError(t, existsErr)
		assert.False(t, ok)

		_, getErr := a.Get(t.Context(), name)
		require.Error(t, getErr)
	})

	t.Run("body larger than one block", func(t *testing.T) {
		name := prefix + "large"
		want := make([]byte, 2*storer.AzureBlobBlockSize+1<<20)
		for i := range want {
			want[i] = byte(i / 1021)
		}
		require.NoError(t, a.Put(t.Context(), name, unseekable{bytes.NewReader(want)}))

		assert.Equal(t, want, azureGet(t, a, name))
	})
}
