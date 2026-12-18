package viaapp_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

func Test_FromContext(t *testing.T) {
	t.Run("no mark", func(t *testing.T) {
		assert.Nil(t, viaapp.FromContext(t.Context()))
		app, name := viaapp.Columns(t.Context())
		assert.Equal(t, types.NullIDV7{}, app)
		assert.Equal(t, pgtype.Text{}, name)
	})

	t.Run("a mark", func(t *testing.T) {
		client := types.NewIDV7Random()
		m := viaapp.Mark{App: &client, Name: "Claude", LogoURI: new("https://api.example.com/logo")}
		ctx := viaapp.WithMark(t.Context(), m)
		assert.Equal(t, &m, viaapp.FromContext(ctx))
		app, name := viaapp.Columns(ctx)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&client), app)
		assert.Equal(t, db.FromString("Claude"), name)
	})
}

func Test_FromColumns(t *testing.T) {
	client := types.NewIDV7Random()
	assert.Nil(t, viaapp.FromColumns(types.NewNullIDV7FromIDV7(&client), pgtype.Text{}))
	assert.Equal(t, &viaapp.Mark{App: &client, Name: "Claude"},
		viaapp.FromColumns(types.NewNullIDV7FromIDV7(&client), db.FromString("Claude")))
	// The client is gone: the name stays.
	assert.Equal(t, &viaapp.Mark{Name: "Claude"}, viaapp.FromColumns(types.NullIDV7{}, db.FromString("Claude")))
}
