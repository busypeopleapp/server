package saas_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/saas"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

func Test_SettingsEnabled(t *testing.T) {
	specs, err := settings.GetSpecs(saas.SettingsCategory, saas.SettingsEnabled)
	require.NoError(t, err)
	assert.Equal(t, false, specs.Default, "an instance admin turns it on")
	assert.False(t, specs.Public)

	// withKeys is a settings handler whose public keys setting has a value.
	withKeys := func(t *testing.T, value string, failure error) *settings.Instance {
		t.Helper()
		store := cachestore.NewStorer(t)
		store.On("Once", mock.Anything, "settings:saas.public_keys", mock.Anything, mock.Anything, mock.Anything).
			Run(func(args mock.Arguments) {
				row, ok := args.Get(2).(**repository.Setting)
				require.True(t, ok)
				*row = &repository.Setting{
					Key:   "saas.public_keys",
					Value: db.FromString(value),
					Type:  repository.SettingTypeString,
				}
			}).
			Return(failure).Once()
		return settings.New(nil, nil, nil, nil, store, zap.NewNop())
	}

	t.Run("turned off without looking at the keys", func(t *testing.T) {
		require.NoError(t, specs.Validator(t.Context(), nil, false))
	})

	t.Run("turned on with a key", func(t *testing.T) {
		public, _ := newKey(t)
		require.NoError(t, specs.Validator(t.Context(), withKeys(t, public, nil), true))
	})

	t.Run("refused without a key", func(t *testing.T) {
		require.ErrorContains(t, specs.Validator(t.Context(), withKeys(t, " \n", nil), true), "public keys first")
	})

	t.Run("refused when the keys cannot be read", func(t *testing.T) {
		require.ErrorIs(t, specs.Validator(t.Context(), withKeys(t, "", assert.AnError), true), assert.AnError)
	})
}

func Test_ParsePublicKeys(t *testing.T) {
	first, _ := newKey(t)
	second, _ := newKey(t)

	t.Run("empty, there is none", func(t *testing.T) {
		keys, err := saas.ParsePublicKeys(" \n ")
		require.NoError(t, err)
		assert.Empty(t, keys)
	})

	t.Run("base64 keys, one per line", func(t *testing.T) {
		keys, err := saas.ParsePublicKeys(first + "\n" + second + "\n")
		require.NoError(t, err)
		require.Len(t, keys, 2)
		raw, _ := base64.StdEncoding.DecodeString(second)
		assert.Equal(t, ed25519.PublicKey(raw), keys[1])
	})

	t.Run("PEM blocks", func(t *testing.T) {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(t, err)
		der, err := x509.MarshalPKIXPublicKey(pub)
		require.NoError(t, err)
		block := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))

		keys, err := saas.ParsePublicKeys(block + block)
		require.NoError(t, err)
		require.Len(t, keys, 2)
		assert.Equal(t, pub, keys[0])
	})

	for name, value := range map[string]string{
		"not base64":         "not-a-key!",
		"not 32 bytes":       base64.StdEncoding.EncodeToString([]byte("short")),
		"another PEM block":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("x")})),
		"text around PEM":    string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("x")})) + "trailing",
		"a key then garbage": first + " " + strings.Repeat("A", 10),
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			_, err := saas.ParsePublicKeys(value)
			require.ErrorIs(t, err, saas.ErrInvalidPublicKeys)
		})
	}
}
