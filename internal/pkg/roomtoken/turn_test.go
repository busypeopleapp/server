package roomtoken_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
)

func TestTURNCredentials(t *testing.T) {
	user, expires := types.NewIDV7Random(), time.Unix(1_800_000_000, 0)

	t.Run("without a key, as coturn takes them", func(t *testing.T) {
		username, credential := roomtoken.TURNCredentials("secret", "", user, expires)
		wantUsername, wantCredential := chats.TURNCredentials("secret", user, expires)
		assert.Equal(t, wantUsername, username)
		assert.Equal(t, wantCredential, credential)

		got, err := roomtoken.ParseTURNUsername(username)
		require.NoError(t, err)
		assert.Equal(t, roomtoken.TURNUser{ExpiresAt: expires, User: user}, got)
	})

	t.Run("with a key, which the username names", func(t *testing.T) {
		username, credential := roomtoken.TURNCredentials("secret", "t1", user, expires)
		assert.Equal(t, strconv.FormatInt(expires.Unix(), 10)+":"+user.String()+":t1", username)
		assert.Equal(t, roomtoken.TURNCredential("secret", username), credential)

		got, err := roomtoken.ParseTURNUsername(username)
		require.NoError(t, err)
		assert.Equal(t, roomtoken.TURNUser{ExpiresAt: expires, User: user, KeyID: "t1"}, got)
	})
}

func TestParseTURNUsername_refuses(t *testing.T) {
	id := types.NewIDV7Random().String()
	for _, username := range []string{"", "1800000000", "x:" + id, "1:not-an-id", "1:" + id + ":", "1:" + id + ":a:b"} {
		_, err := roomtoken.ParseTURNUsername(username)
		require.ErrorIs(t, err, roomtoken.ErrInvalidTURNUsername, username)
	}
}
