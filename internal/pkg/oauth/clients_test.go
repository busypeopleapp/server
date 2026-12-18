package oauth_test

import (
	"crypto/sha256"
	"net/netip"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

const metadataURL = "https://app.example/oauth/client.json"

func Test_Instance_RegisterClient(t *testing.T) {
	t.Run("a public client", func(t *testing.T) {
		i, m := getInstance(t)
		var hash []byte
		m.write.ExpectQuery("-- name: InsertOAuthClient").
			WithArgs(pgxmock.AnyArg(), false, oauth.AuthNone, captureBytes(&hash), "Notes app", pgxmock.AnyArg(), pgxmock.AnyArg(),
				[]string{"http://127.0.0.1/cb"}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(clientColumns).AddRow(
				types.NewIDV7Random(), "generated", false, oauth.AuthNone, nil, "Notes app", nil, nil,
				[]string{"http://127.0.0.1/cb"}, nil, time.Now(),
			))
		c, secret, err := i.RegisterClient(t.Context(), oauth.RegisterParams{
			Name: "Notes app", RedirectURIs: []string{"http://127.0.0.1/cb"},
		})
		require.NoError(t, err)
		assert.Empty(t, secret)
		assert.Empty(t, hash)
		assert.Equal(t, oauth.AuthNone, c.AuthMethod)
	})

	t.Run("a client asking for other grant types too", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: InsertOAuthClient").
			WithArgs(pgxmock.AnyArg(), false, oauth.AuthNone, pgxmock.AnyArg(), "Notes app", pgxmock.AnyArg(),
				pgxmock.AnyArg(), []string{"https://app.example/cb"}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(clientColumns).AddRow(
				types.NewIDV7Random(), "generated", false, oauth.AuthNone, nil, "Notes app", nil, nil,
				[]string{"https://app.example/cb"}, nil, time.Now(),
			))
		_, _, err := i.RegisterClient(t.Context(), oauth.RegisterParams{
			Name: "Notes app", RedirectURIs: []string{"https://app.example/cb"},
			GrantTypes:    []string{"authorization_code", "refresh_token", "client_credentials"},
			ResponseTypes: []string{"code", "token"},
		})
		require.NoError(t, err)
	})

	t.Run("a confidential client gets a secret, stored hashed", func(t *testing.T) {
		i, m := getInstance(t)
		var hash []byte
		m.write.ExpectQuery("-- name: InsertOAuthClient").
			WithArgs(pgxmock.AnyArg(), false, oauth.AuthSecretBasic, captureBytes(&hash), "app.example",
				pgxmock.AnyArg(), pgxmock.AnyArg(), []string{"https://app.example/cb"}, pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(clientColumns).AddRow(
				types.NewIDV7Random(), "generated", false, oauth.AuthSecretBasic, []byte("h"), "app.example", nil, nil,
				[]string{"https://app.example/cb"}, nil, time.Now(),
			))
		_, secret, err := i.RegisterClient(t.Context(), oauth.RegisterParams{
			AuthMethod: oauth.AuthSecretBasic, RedirectURIs: []string{"https://app.example/cb"},
		})
		require.NoError(t, err)
		require.NotEmpty(t, secret)
		sum := sha256.Sum256([]byte(secret))
		assert.Equal(t, sum[:], hash)
	})

	for name, p := range map[string]oauth.RegisterParams{
		"no redirect URI":           {},
		"a javascript redirect URI": {RedirectURIs: []string{"javascript:alert(1)"}},
		"a plain http redirect URI": {RedirectURIs: []string{"http://app.example/cb"}},
		"a redirect URI fragment":   {RedirectURIs: []string{"https://app.example/cb#x"}},
		"an implicit grant":         {RedirectURIs: []string{"https://app.example/cb"}, ResponseTypes: []string{"token"}},
		"no authorization code": {
			RedirectURIs: []string{"https://app.example/cb"}, GrantTypes: []string{"client_credentials"},
		},
		"an unknown auth method": {RedirectURIs: []string{"https://app.example/cb"}, AuthMethod: "private_key_jwt"},
		"an http logo":           {RedirectURIs: []string{"https://app.example/cb"}, LogoURI: "http://app.example/l.png"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			i, _ := getInstance(t)
			_, _, err := i.RegisterClient(t.Context(), p)
			assert.ErrorIs(t, err, oauth.ErrInvalidClientMetadata)
		})
	}
}

func Test_Instance_Client_MetadataDocument(t *testing.T) {
	notFound := func(m *mocks) {
		m.read.ExpectQuery("-- name: SelectOAuthClientByClientID").WithArgs(metadataURL).
			WillReturnRows(pgxmock.NewRows(clientColumns))
	}

	t.Run("fetches and keeps an unknown client", func(t *testing.T) {
		i, m := getInstance(t)
		notFound(m)
		m.fetcher.On("Fetch", mock.Anything, metadataURL).Return([]byte(`{
			"client_id": "`+metadataURL+`", "client_name": "Notes app",
			"redirect_uris": ["https://app.example/cb"]
		}`), nil).Once()
		m.write.ExpectQuery("-- name: UpsertOAuthMetadataClient").
			WithArgs(metadataURL, "Notes app", pgxmock.AnyArg(), pgxmock.AnyArg(), []string{"https://app.example/cb"}).
			WillReturnRows(pgxmock.NewRows(clientColumns).AddRow(
				types.NewIDV7Random(), metadataURL, true, oauth.AuthNone, nil, "Notes app", nil, nil,
				[]string{"https://app.example/cb"}, time.Now(), time.Now(),
			))
		c, err := i.Client(t.Context(), metadataURL)
		require.NoError(t, err)
		assert.True(t, c.MetadataDocument)
		assert.Equal(t, "Notes app", c.Name)
	})

	for name, doc := range map[string]string{
		"of another client_id": `{"client_id": "https://evil.example/c.json", "redirect_uris": ["https://app.example/cb"]}`,
		"confidential":         `{"client_id": "` + metadataURL + `", "token_endpoint_auth_method": "client_secret_basic", "redirect_uris": ["https://app.example/cb"]}`,
		"not JSON":             `<html>`,
		"without redirect URI": `{"client_id": "` + metadataURL + `"}`,
	} {
		t.Run("refuses a document "+name, func(t *testing.T) {
			i, m := getInstance(t)
			notFound(m)
			m.fetcher.On("Fetch", mock.Anything, metadataURL).Return([]byte(doc), nil).Once()
			_, err := i.Client(t.Context(), metadataURL)
			assert.ErrorIs(t, err, oauth.ErrInvalidClient)
		})
	}

	t.Run("refuses an unknown client id that is no metadata URL", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectOAuthClientByClientID").WithArgs("http://app.example/c.json").
			WillReturnRows(pgxmock.NewRows(clientColumns))
		_, err := i.Client(t.Context(), "http://app.example/c.json")
		assert.ErrorIs(t, err, oauth.ErrInvalidClient)
	})
}

func Test_Client_AllowsRedirect(t *testing.T) {
	c := oauth.Client{RedirectURIs: []string{"https://app.example/cb", "http://127.0.0.1/callback"}}
	for uri, want := range map[string]bool{
		"https://app.example/cb":            true,
		"https://app.example/cb2":           false,
		"http://127.0.0.1:53682/callback":   true,
		"http://127.0.0.1:53682/other":      false,
		"http://localhost:53682/callback":   false,
		"https://127.0.0.1:53682/callback":  false,
		"http://127.0.0.1/callback?x=1":     false,
		"http://127.0.0.1:1/callback#frag?": false,
	} {
		assert.Equal(t, want, c.AllowsRedirect(uri), uri)
	}
}

func Test_IsPublicAddress(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.216.34":    true,
		"2606:4700::1111":  true,
		"127.0.0.1":        false,
		"10.1.2.3":         false,
		"172.16.0.1":       false,
		"192.168.1.1":      false,
		"169.254.169.254":  false,
		"100.64.0.1":       false,
		"::1":              false,
		"fe80::1":          false,
		"fd00::1":          false,
		"::ffff:127.0.0.1": false,
		"0.0.0.0":          false,
	} {
		assert.Equal(t, want, oauth.IsPublicAddress(netip.MustParseAddr(addr)), addr)
	}
}

func Test_HTTPFetcher_Fetch(t *testing.T) {
	f := oauth.NewHTTPFetcher()
	for name, u := range map[string]string{
		"http":         "http://app.example/c.json",
		"no host":      "https:///c.json",
		"a private IP": "https://127.0.0.1/c.json",
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			_, err := f.Fetch(t.Context(), u)
			assert.Error(t, err)
		})
	}
}

// captureBytes is a pgxmock argument that keeps the []byte it matches.
func captureBytes(dest *[]byte) pgxmock.Argument {
	return byteCapture{dest: dest}
}

type byteCapture struct {
	dest *[]byte
}

func (c byteCapture) Match(v any) bool {
	b, ok := v.([]byte)
	*c.dest = b
	return ok
}
