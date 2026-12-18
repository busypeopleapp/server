package testhelpers

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/stretchr/testify/require"
)

// SoftKey is a software WebAuthn security key for tests: an ECDSA P-256
// key pair that creates its credential with the "none" attestation and
// signs assertions, both in the W3C JSON form browsers send.
type SoftKey struct {
	// ID is the credential id.
	ID    []byte
	key   *ecdsa.PrivateKey
	count uint32
}

// NewSoftKey creates a software security key.
func NewSoftKey(t testing.TB) *SoftKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	id := make([]byte, 16)
	_, err = rand.Read(id)
	require.NoError(t, err)
	return &SoftKey{ID: id, key: key}
}

// Create answers creation options (the publicKey object of
// navigator.credentials.create) from origin, as the PublicKeyCredential
// JSON navigator.credentials.create gives.
func (k *SoftKey) Create(t testing.TB, options []byte, origin string) []byte {
	t.Helper()
	var opts struct {
		Challenge string `json:"challenge"`
		RP        struct {
			ID string `json:"id"`
		} `json:"rp"`
	}
	require.NoError(t, json.Unmarshal(options, &opts))
	clientData := k.clientData(t, "webauthn.create", opts.Challenge, origin)

	x, y := make([]byte, 32), make([]byte, 32)
	k.key.X.FillBytes(x)
	k.key.Y.FillBytes(y)
	cose, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	require.NoError(t, err)
	attested := make([]byte, 16, 18+len(k.ID)+len(cose))
	attested = binary.BigEndian.AppendUint16(attested, uint16(len(k.ID)))
	attested = append(attested, k.ID...)
	attested = append(attested, cose...)
	authData := append(k.authData(opts.RP.ID, 0x45), attested...)

	attestation, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData})
	require.NoError(t, err)
	return k.credential(t, map[string]string{
		"clientDataJSON":    b64(clientData),
		"attestationObject": b64(attestation),
	})
}

// Get answers request options (the publicKey object of
// navigator.credentials.get) from origin, as the PublicKeyCredential JSON
// navigator.credentials.get gives. Each assertion moves the key's sign
// count on.
func (k *SoftKey) Get(t testing.TB, options []byte, origin string) []byte {
	t.Helper()
	var opts struct {
		Challenge string `json:"challenge"`
		RPID      string `json:"rpId"`
	}
	require.NoError(t, json.Unmarshal(options, &opts))
	clientData := k.clientData(t, "webauthn.get", opts.Challenge, origin)
	k.count++
	authData := k.authData(opts.RPID, 0x05)
	digest := sha256.Sum256(clientData)
	signed := sha256.Sum256(append(authData, digest[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, k.key, signed[:])
	require.NoError(t, err)
	return k.credential(t, map[string]string{
		"clientDataJSON":    b64(clientData),
		"authenticatorData": b64(authData),
		"signature":         b64(sig),
	})
}

func (k *SoftKey) clientData(t testing.TB, kind, challenge, origin string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin})
	require.NoError(t, err)
	return data
}

// authData is the authenticator data of rpID with flags (UP 0x01, UV 0x04,
// AT 0x40) and the key's sign count.
func (k *SoftKey) authData(rpID string, flags byte) []byte {
	hash := sha256.Sum256([]byte(rpID))
	data := append(hash[:], flags)
	return binary.BigEndian.AppendUint32(data, k.count)
}

func (k *SoftKey) credential(t testing.TB, response map[string]string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"id":       b64(k.ID),
		"rawId":    b64(k.ID),
		"type":     "public-key",
		"response": response,
	})
	require.NoError(t, err)
	return data
}

func b64(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}
