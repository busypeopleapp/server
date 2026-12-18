package saasclient_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"testing"

	"busypeople.tech/server/pkg/saasclient"
)

func TestParsePrivateKey(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{
		"PEM":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"seed":   " " + base64.StdEncoding.EncodeToString(key.Seed()) + "\n",
		"64 key": base64.StdEncoding.EncodeToString(key),
	} {
		got, perr := saasclient.ParsePrivateKey(s)
		if perr != nil || !got.Equal(key) {
			t.Errorf("%s: %v", name, perr)
		}
	}
	for _, s := range []string{"", "not base64!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, perr := saasclient.ParsePrivateKey(s); !errors.Is(perr, saasclient.ErrInvalidKey) {
			t.Errorf("%q: %v", s, perr)
		}
	}
}

func TestPublicKey(t *testing.T) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	// The form the instance's saas.public_keys setting takes.
	if got := saasclient.PublicKey(key); got != base64.StdEncoding.EncodeToString(public) {
		t.Errorf("%s", got)
	}
}
