package viaapprest_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
	viaapprestMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/viaapprest"
)

const publicURL = "https://api.example.com"

func getResolver(t *testing.T) (*viaapprest.Resolver, *viaapprestMocks.Logos) {
	t.Helper()
	logos := viaapprestMocks.NewLogos(t)
	return viaapprest.New(logos, rest.Config{PublicURL: publicURL + "/"}, zap.NewNop()), logos
}

func Test_Resolver_Mark(t *testing.T) {
	r, _ := getResolver(t)
	client := types.NewIDV7Random()
	assert.Equal(t, viaapp.Mark{
		App:     &client,
		Name:    "Claude",
		LogoURI: new(publicURL + "/oauth/clients/" + client.String() + "/logo?v=0123456789abcdef"),
	}, r.Mark(client, "Claude", "0123456789abcdef0123456789"))
	assert.Equal(t, viaapp.Mark{App: &client, Name: "Claude"}, r.Mark(client, "Claude", ""))
}

func Test_Resolver_Outputs(t *testing.T) {
	withLogo, withoutLogo := types.NewIDV7Random(), types.NewIDV7Random()
	marks := []*viaapp.Mark{
		{App: &withLogo, Name: "Claude"},
		nil,
		{App: &withoutLogo, Name: "Cursor"},
		{Name: "Gone"},
		{App: &withLogo, Name: "Claude"},
	}

	t.Run("outputs in order, logos read once and cached", func(t *testing.T) {
		r, logos := getResolver(t)
		logos.On("LogoHashes", mock.Anything, []types.IDV7{withLogo, withoutLogo}).
			Return(map[types.IDV7]string{withLogo: "abc"}, nil).Once()
		want := []*viaapprest.ViaAppOutput{
			{
				ID:      &withLogo,
				Name:    "Claude",
				LogoURI: new(publicURL + "/oauth/clients/" + withLogo.String() + "/logo?v=abc"),
			},
			nil,
			{ID: &withoutLogo, Name: "Cursor"},
			{Name: "Gone"},
			{
				ID:      &withLogo,
				Name:    "Claude",
				LogoURI: new(publicURL + "/oauth/clients/" + withLogo.String() + "/logo?v=abc"),
			},
		}
		assert.Equal(t, want, r.Outputs(t.Context(), marks...))
		// Cached, the app without a logo included: no new read.
		assert.Equal(t, want, r.Outputs(t.Context(), marks...))
	})

	t.Run("no app, no read", func(t *testing.T) {
		r, _ := getResolver(t)
		assert.Equal(t, []*viaapprest.ViaAppOutput{nil, {Name: "Gone"}},
			r.Outputs(t.Context(), nil, &viaapp.Mark{Name: "Gone"}))
		assert.Empty(t, r.Outputs(t.Context()))
	})

	t.Run("a failed read leaves the logos out, uncached", func(t *testing.T) {
		r, logos := getResolver(t)
		logos.On("LogoHashes", mock.Anything, []types.IDV7{withLogo}).Return(nil, errors.New("boom")).Once()
		assert.Equal(t, []*viaapprest.ViaAppOutput{{ID: &withLogo, Name: "Claude"}},
			r.Outputs(t.Context(), marks[0]))
		logos.On("LogoHashes", mock.Anything, []types.IDV7{withLogo}).
			Return(map[types.IDV7]string{withLogo: "abc"}, nil).Once()
		assert.Equal(t, new(publicURL+"/oauth/clients/"+withLogo.String()+"/logo?v=abc"),
			r.Outputs(t.Context(), marks[0])[0].LogoURI)
	})
}
