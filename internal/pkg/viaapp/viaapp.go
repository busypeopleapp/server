// Package viaapp marks the content written with an AI app: an OAuth client
// of the MCP server, acting as a member. The MCP server puts the app in the
// context of its tool calls; the packages that write content read it there
// and store it next to the content, which their outputs give back. See
// README.md.
package viaapp

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// Mark is the app a content was written with.
type Mark struct {
	// App is the app's OAuth client; nil once the client is deleted.
	App *types.IDV7 `json:"id"`
	// Name is the app's name when the content was written.
	Name string `json:"name"`
	// LogoURI is the URL of the app's logo on the API, when it has one.
	// Only set on the mark of the context (and so in the live events
	// built from it): stored marks get theirs when read.
	LogoURI *string `json:"logo_uri"`
}

// ctxKey is the context key of the mark.
type ctxKey struct{}

// WithMark is a context whose writes are made with an app.
func WithMark(ctx context.Context, m Mark) context.Context {
	return context.WithValue(ctx, ctxKey{}, m)
}

// FromContext is the app the context's writes are made with; nil when a
// member writes in BusyPeople.
func FromContext(ctx context.Context) *Mark {
	m, ok := ctx.Value(ctxKey{}).(Mark)
	if !ok {
		return nil
	}
	return &m
}

// Columns are the columns storing the context's mark: the app's client and
// its name, both NULL when there is none.
func Columns(ctx context.Context) (types.NullIDV7, pgtype.Text) {
	m := FromContext(ctx)
	if m == nil {
		return types.NullIDV7{}, pgtype.Text{}
	}
	return types.NewNullIDV7FromIDV7(m.App), db.FromString(m.Name)
}

// FromColumns reads a stored mark; nil when the content was not written
// with an app.
func FromColumns(app types.NullIDV7, name pgtype.Text) *Mark {
	if !name.Valid {
		return nil
	}
	m := &Mark{Name: name.String}
	if app.Valid {
		m.App = new(app.IDV7)
	}
	return m
}
