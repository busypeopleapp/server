package roomtoken_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	return public, private
}

func TestSignVerify(t *testing.T) {
	public, private := newKey(t)
	otherPublic, _ := newKey(t)
	now := time.Now()
	claims := roomtoken.Claims{
		Node: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), Chat: types.NewIDV7Random(),
		Call: types.NewIDV7Random(), User: types.NewIDV7Random(), Device: "web", Kind: "video",
		Guest: true, IssuedAt: now.UnixMilli(), MaxPeople: 50, EndsAt: now.Add(time.Hour).Unix(),
		ExpiresAt: now.Add(time.Minute).Unix(),
	}
	token, err := roomtoken.Sign("r1", private, claims)
	require.NoError(t, err)
	keys := map[string]ed25519.PublicKey{"r1": public, "r2": otherPublic}

	t.Run("accepted, with its claims and key", func(t *testing.T) {
		got, errVerify := roomtoken.Verify(keys, claims.Node, token, now)
		require.NoError(t, errVerify)
		want := claims
		want.KeyID = "r1"
		assert.Equal(t, want, got)
	})

	head, signature, _ := strings.Cut(token, ".")
	payload, err := base64.RawURLEncoding.DecodeString(head)
	require.NoError(t, err)
	changed := base64.RawURLEncoding.EncodeToString(
		[]byte(strings.Replace(string(payload), `"device":"web"`, `"device":"app"`, 1)))
	otherKey := base64.RawURLEncoding.EncodeToString(
		[]byte(strings.Replace(string(payload), `"kid":"r1"`, `"kid":"r2"`, 1)))

	for name, tt := range map[string]struct {
		keys  map[string]ed25519.PublicKey
		node  types.IDV7
		token string
		now   time.Time
	}{
		"another node":     {keys, types.NewIDV7Random(), token, now},
		"no node":          {keys, types.IDV7{}, token, now},
		"an unknown key":   {map[string]ed25519.PublicKey{"r2": otherPublic}, claims.Node, token, now},
		"no key":           {nil, claims.Node, token, now},
		"a truncated key":  {map[string]ed25519.PublicKey{"r1": public[:8]}, claims.Node, token, now},
		"expired":          {keys, claims.Node, token, now.Add(time.Minute)},
		"changed claims":   {keys, claims.Node, changed + "." + signature, now},
		"another key's id": {keys, claims.Node, otherKey + "." + signature, now},
		"no signature":     {keys, claims.Node, head, now},
		"empty signature":  {keys, claims.Node, head + ".", now},
		"bad signature":    {keys, claims.Node, head + ".!", now},
		"bad claims":       {keys, claims.Node, "!." + signature, now},
		"claims not JSON":  {keys, claims.Node, "e30x." + signature, now},
		"empty":            {keys, claims.Node, "", now},
	} {
		t.Run("refused: "+name, func(t *testing.T) {
			got, errVerify := roomtoken.Verify(tt.keys, tt.node, tt.token, tt.now)
			require.ErrorIs(t, errVerify, roomtoken.ErrInvalid)
			assert.Zero(t, got)
		})
	}
}
