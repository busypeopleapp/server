package e2ee_test

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/e2ee"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	e2eeMocks "busypeople.tech/server/testhelpers/mocks/internals/e2ee"
)

var (
	identityColumns = []string{"user", "signing_key", "version", "created_at", "changed_at"}
	deviceColumns   = []string{
		"id", "user", "name", "credential", "signature", "identity_version", "created_at", "revoked_at",
	}
	errNoRows = pgx.ErrNoRows
)

type mocks struct {
	broker *e2eeMocks.Broker
	policy *e2eeMocks.WorkspacePolicy
	read   pgxmock.PgxConnIface
	write  pgxmock.PgxConnIface
}

func getInstance(t *testing.T) (*e2ee.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{broker: e2eeMocks.NewBroker(t), policy: e2eeMocks.NewWorkspacePolicy(t), read: read, write: write}
	return e2ee.New(m.broker, m.policy, dbDriver, zap.NewNop()), m
}

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return pub, priv
}

func identityRow(conn pgxmock.PgxConnIface, user types.IDV7, key []byte, version int32) *pgxmock.Rows {
	return conn.NewRows(identityColumns).AddRow(user, key, version, time.Now(), time.Now())
}

func expectPublished(m *mocks, change string) {
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(msg messages.Message) bool {
		e, ok := msg.(*messages.E2EEIdentityUpdated)
		return ok && e.Change == change
	}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
}

// expectIdentityRead expects the read of an identity and its devices.
func expectIdentityRead(m *mocks, user types.IDV7, key []byte, version int32) {
	m.read.ExpectQuery("-- name: SelectE2EEIdentity").
		WithArgs(user).
		WillReturnRows(identityRow(m.read, user, key, version))
	m.read.ExpectQuery("-- name: SelectUserE2EEDevices").WithArgs(user).WillReturnRows(m.read.NewRows(deviceColumns))
}

func TestInstance_SetIdentity(t *testing.T) {
	me := types.NewIDV7Random()

	t.Run("only an Ed25519 public key", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.SetIdentity(t.Context(), me, []byte("short"))
		require.ErrorIs(t, err, e2ee.ErrInvalidKey)
	})

	t.Run("the first key creates the identity", func(t *testing.T) {
		i, m := getInstance(t)
		key, _ := newKey(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertE2EEIdentity").WithArgs(me, []byte(key)).
			WillReturnRows(identityRow(m.write, me, key, 1))
		m.write.ExpectCommit()
		expectIdentityRead(m, me, key, 1)
		id, err := i.SetIdentity(t.Context(), me, key)
		require.NoError(t, err)
		assert.Equal(t, int32(1), id.Version)
	})

	t.Run("a different key is a new identity: devices revoked, change announced", func(t *testing.T) {
		i, m := getInstance(t)
		old, _ := newKey(t)
		key, _ := newKey(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertE2EEIdentity").WithArgs(me, []byte(key)).WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnRows(identityRow(m.write, me, old, 1))
		m.write.ExpectQuery("-- name: ReplaceE2EEIdentity").WithArgs([]byte(key), me).
			WillReturnRows(identityRow(m.write, me, key, 2))
		m.write.ExpectExec("-- name: RevokeUserE2EEDevices").
			WithArgs(me).
			WillReturnResult(pgxmock.NewResult("DELETE", 3))
		expectPublished(m, messages.E2EEIdentityNew)
		m.write.ExpectCommit()
		expectIdentityRead(m, me, key, 2)
		id, err := i.SetIdentity(t.Context(), me, key)
		require.NoError(t, err)
		assert.Equal(t, int32(2), id.Version)
	})

	t.Run("the same key changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		key, _ := newKey(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertE2EEIdentity").WithArgs(me, []byte(key)).WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnRows(identityRow(m.write, me, key, 4))
		m.write.ExpectCommit()
		expectIdentityRead(m, me, key, 4)
		_, err := i.SetIdentity(t.Context(), me, key)
		require.NoError(t, err)
	})
}

func TestInstance_Identity(t *testing.T) {
	me, stranger := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.read.ExpectQuery("-- name: SharesE2EEWorkspace").WithArgs(me, stranger).
		WillReturnRows(m.read.NewRows([]string{"exists"}).AddRow(false))
	_, err := i.Identity(t.Context(), me, stranger)
	require.ErrorIs(t, err, e2ee.ErrNoSuchUser)
}

func TestInstance_Identities(t *testing.T) {
	me, peer, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	key, _ := newKey(t)

	t.Run("the visible identities come with their devices, in one read each", func(t *testing.T) {
		i, m := getInstance(t)
		users := []types.IDV7{peer, other, me}
		m.read.ExpectQuery("-- name: SelectSharedE2EEIdentities").WithArgs(users, me).
			WillReturnRows(identityRow(m.read, me, key, 1).AddRow(peer, []byte(key), int32(3), time.Now(), time.Now()))
		phone, laptop := types.NewIDV7Random(), types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectUsersE2EEDevices").WithArgs([]types.IDV7{me, peer}).
			WillReturnRows(m.read.NewRows(deviceColumns).
				AddRow(phone, peer, "phone", []byte("c"), []byte("s"), int32(3), time.Now(), nil).
				AddRow(laptop, peer, "laptop", []byte("c"), []byte("s"), int32(3), time.Now(), nil))

		got, err := i.Identities(t.Context(), me, users)
		require.NoError(t, err)
		require.Len(t, got, 2, "a user without an identity or sharing no workspace is left out")
		assert.Equal(t, me, got[0].User)
		assert.Empty(t, got[0].Devices)
		assert.Equal(t, peer, got[1].User)
		assert.Equal(t, int32(3), got[1].Version)
		require.Len(t, got[1].Devices, 2)
		assert.Equal(t, phone, got[1].Devices[0].ID)
	})

	t.Run("nothing visible reads no devices", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectSharedE2EEIdentities").WithArgs([]types.IDV7{other}, me).
			WillReturnRows(m.read.NewRows(identityColumns))

		got, err := i.Identities(t.Context(), me, []types.IDV7{other})
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func TestInstance_AddDevice(t *testing.T) {
	me := types.NewIDV7Random()
	key, priv := newKey(t)
	credential := []byte("mls credential")

	t.Run("a credential not signed by the identity is refused", func(t *testing.T) {
		i, m := getInstance(t)
		_, other := newKey(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnRows(identityRow(m.write, me, key, 1))
		m.write.ExpectRollback()
		_, err := i.AddDevice(t.Context(), me, e2ee.AddDeviceParams{
			Name: "laptop", Credential: credential, Signature: ed25519.Sign(other, credential),
		})
		require.ErrorIs(t, err, e2ee.ErrInvalidSignature)
	})

	t.Run("a signed device is added and announced", func(t *testing.T) {
		i, m := getInstance(t)
		signature := ed25519.Sign(priv, credential)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnRows(identityRow(m.write, me, key, 3))
		m.write.ExpectQuery("-- name: CountUserE2EEDevices").WithArgs(me).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectQuery("-- name: InsertE2EEDevice").WithArgs(me, "laptop", credential, signature, int32(3)).
			WillReturnRows(m.write.NewRows(deviceColumns).
				AddRow(id, me, "laptop", credential, signature, int32(3), time.Now(), pgtype.Timestamptz{}))
		expectPublished(m, messages.E2EEDeviceAdded)
		m.write.ExpectCommit()
		d, err := i.AddDevice(
			t.Context(),
			me,
			e2ee.AddDeviceParams{Name: " laptop ", Credential: credential, Signature: signature},
		)
		require.NoError(t, err)
		assert.Equal(t, id, d.ID)
	})

	t.Run("no device before an identity", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(me).WillReturnError(errNoRows)
		m.write.ExpectRollback()
		_, err := i.AddDevice(t.Context(), me, e2ee.AddDeviceParams{
			Name: "laptop", Credential: credential, Signature: ed25519.Sign(priv, credential),
		})
		require.ErrorIs(t, err, e2ee.ErrNoIdentity)
	})
}

func TestInstance_ClaimKeyPackages(t *testing.T) {
	me, peer := types.NewIDV7Random(), types.NewIDV7Random()
	withPackages, without := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SharesE2EEWorkspace").WithArgs(me, peer).
		WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectUserE2EEDevices").WithArgs(peer).
		WillReturnRows(m.write.NewRows(deviceColumns).
			AddRow(withPackages, peer, "a", []byte("c"), []byte("s"), int32(1), time.Now(), pgtype.Timestamptz{}).
			AddRow(without, peer, "b", []byte("c"), []byte("s"), int32(1), time.Now(), pgtype.Timestamptz{}))
	m.write.ExpectQuery("-- name: ClaimE2EEKeyPackage").WithArgs(withPackages).
		WillReturnRows(m.write.NewRows([]string{"key_package", "last_resort"}).AddRow([]byte("kp"), false))
	m.write.ExpectQuery("-- name: ClaimE2EEKeyPackage").WithArgs(without).WillReturnError(errNoRows)
	m.write.ExpectCommit()

	claimedTotal := testhelpers.WatchMetric(t, "bp_e2ee_keys_key_packages_claimed_total")
	claimed, err := i.ClaimKeyPackages(t.Context(), me, []types.IDV7{peer})
	require.NoError(t, err)
	claimedTotal(1)
	require.Len(t, claimed, 1)
	assert.Equal(t, withPackages, claimed[0].Device)
}

func TestInstance_Links(t *testing.T) {
	me := types.NewIDV7Random()

	t.Run("only an X25519 public key opens a link", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.OpenLink(t.Context(), me, []byte("nope"))
		require.ErrorIs(t, err, e2ee.ErrInvalidLink)
	})

	t.Run("a link is consumed once", func(t *testing.T) {
		i, m := getInstance(t)
		priv, err := ecdh.X25519().GenerateKey(rand.Reader)
		require.NoError(t, err)
		id := types.NewIDV7Random()
		m.write.ExpectExec("-- name: DeleteExpiredE2EEDeviceLinks").WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectQuery("-- name: InsertE2EEDeviceLink").WithArgs(me, priv.PublicKey().Bytes(), pgxmock.AnyArg()).
			WillReturnRows(m.write.NewRows([]string{"id", "user", "public_key", "payload", "created_at", "expires_at"}).
				AddRow(id, me, priv.PublicKey().Bytes(), []byte(nil), time.Now(), time.Now().Add(e2ee.LinkTTL)))
		link, err := i.OpenLink(t.Context(), me, priv.PublicKey().Bytes())
		require.NoError(t, err)
		assert.False(t, link.Answered)

		m.write.ExpectQuery("-- name: ConsumeE2EEDeviceLink").WithArgs(id, me).
			WillReturnRows(m.write.NewRows([]string{"payload"}).AddRow([]byte("sealed")))
		linked := testhelpers.WatchMetric(t, "bp_e2ee_keys_device_links_total", "result", "linked")
		payload, err := i.ConsumeLink(t.Context(), me, id)
		require.NoError(t, err)
		linked(1)
		assert.Equal(t, []byte("sealed"), payload)

		m.write.ExpectQuery("-- name: ConsumeE2EEDeviceLink").WithArgs(id, me).WillReturnError(errNoRows)
		notFound := testhelpers.WatchMetric(t, "bp_e2ee_keys_device_links_total", "result", "not_found")
		_, err = i.ConsumeLink(t.Context(), me, id)
		require.ErrorIs(t, err, e2ee.ErrNoSuchLink)
		notFound(1)
	})
}

func TestInstance_Verify(t *testing.T) {
	me, peer := types.NewIDV7Random(), types.NewIDV7Random()
	key, _ := newKey(t)
	i, m := getInstance(t)
	m.write.ExpectQuery("-- name: SharesE2EEWorkspace").WithArgs(me, peer).
		WillReturnRows(m.write.NewRows([]string{"exists"}).AddRow(true))
	m.write.ExpectQuery("-- name: SelectE2EEIdentity").WithArgs(peer).WillReturnRows(identityRow(m.write, peer, key, 3))
	require.ErrorIs(t, i.Verify(t.Context(), me, peer, 2), e2ee.ErrStaleIdentity)
}

func TestSafetyCode(t *testing.T) {
	a, b := types.NewIDV7Random(), types.NewIDV7Random()
	keyA, _ := newKey(t)
	keyB, _ := newKey(t)
	code := e2ee.SafetyCode(a, keyA, b, keyB)
	assert.Len(t, code, 60)
	assert.Regexp(t, `^[0-9]{60}$`, code)
	assert.Equal(t, code, e2ee.SafetyCode(b, keyB, a, keyA), "same for both parties")
	keyC, _ := newKey(t)
	assert.NotEqual(t, code, e2ee.SafetyCode(a, keyA, b, keyC), "a new key changes it")
}

// TestSafetyCodeVector pins the algorithm clients must reproduce, with a
// vector computed independently from its description.
func TestSafetyCodeVector(t *testing.T) {
	a, err := types.NewIDV7("01900000-0000-7000-8000-0000000000a1")
	require.NoError(t, err)
	b, err := types.NewIDV7("01900000-0000-7000-8000-0000000000b1")
	require.NoError(t, err)
	keyA, keyB := make([]byte, 32), make([]byte, 32)
	for j := range 32 {
		keyA[j], keyB[j] = byte(j), byte(32+j)
	}
	assert.Equal(t, "126101023978626566296044720845376434733241188676348447123119", e2ee.SafetyCode(a, keyA, b, keyB))
}

func TestInstance_AddKeyPackages(t *testing.T) {
	me, device := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.write.ExpectBegin()
	ownDevice(m.write, device, me)
	m.write.ExpectQuery("-- name: CountE2EEKeyPackages").WithArgs(device).
		WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(2)))
	m.write.ExpectExec("-- name: InsertE2EEKeyPackages").WithArgs(device, [][]byte{[]byte("a"), []byte("b")}).
		WillReturnResult(pgxmock.NewResult("INSERT", 2))
	m.write.ExpectCommit()

	uploaded := testhelpers.WatchMetric(t, "bp_e2ee_keys_key_packages_uploaded_total")
	count, err := i.AddKeyPackages(t.Context(), me, device, [][]byte{[]byte("a"), []byte("b")}, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(4), count)
	uploaded(2)
}
