// Package botviews reads pages and calendar events as an integration's bot
// sees them, for the integrations' events, and keeps the folders of their
// pages. It keeps the integrations
// package from importing documents and calendars, which register their
// settings: everything importing integrations (the REST authentication
// does) would register them too. See README.md.
package botviews

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module of the bot views: it provides the pages and
// calendar events integrations read.
var Module = fx.Module("botviews",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*documents.Instance), new(*calendars.Instance)),
		fx.As(new(integrations.Pages)),
		fx.As(new(integrations.CalendarEvents)),
	)),
)

// Instance reads pages and calendar events as a bot sees them.
type Instance struct {
	documents Documents
	calendars Calendars
}

// New creates the bot views. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(docs Documents, cals Calendars) *Instance {
	return &Instance{documents: docs, calendars: cals}
}

// SyncFolder keeps the folder of an integration's pages, in tx: created
// once it writes pages, renamed after it.
func (i *Instance) SyncFolder(ctx context.Context, tx pgx.Tx, f integrations.PagesFolder) error {
	return i.documents.SyncIntegrationFolder(ctx, documents.IntegrationFolder{
		Workspace: f.Workspace, Integration: f.Integration, Bot: f.Bot, Name: f.Name, Create: f.Writes,
	}, tx)
}

// PageForBot reads a page as a bot sees it, in tx (on the primary): false
// when the bot may not view it, or pages are off in the workspace.
func (i *Instance) PageForBot(
	ctx context.Context,
	tx pgx.Tx,
	workspace, bot, id types.IDV7,
) (integrations.PageObject, bool, error) {
	d, _, err := i.documents.AccessDocumentInTx(ctx, tx, workspace, documents.Viewer{User: bot}, id,
		documents.LevelView)
	if errors.Is(err, documents.ErrNoSuchDocument) || errors.Is(err, documents.ErrForbidden) ||
		errors.Is(err, documents.ErrDisabled) {
		return integrations.PageObject{}, false, nil
	}
	if err != nil {
		return integrations.PageObject{}, false, fmt.Errorf("failed to read a page for an integration: %w", err)
	}
	return integrations.PageObject{
		ID:        d.ID,
		Name:      d.Name,
		Folder:    d.Folder,
		Project:   d.Project,
		CreatedBy: d.CreatedBy,
		CreatedAt: d.CreatedAt,
		UpdatedAt: d.UpdatedAt,
		TrashedAt: d.TrashedAt,
	}, true, nil
}

// EventForBot reads a calendar event as a bot sees it, in tx (on the
// primary): false when the bot does not see it, or only masked (a
// private event), or calendars are off in the workspace.
func (i *Instance) EventForBot(
	ctx context.Context,
	tx pgx.Tx,
	workspace, bot, id types.IDV7,
) (integrations.CalendarEventObject, bool, error) {
	e, err := i.calendars.EventInTx(ctx, tx, workspace, id, calendars.Actor{User: bot})
	if errors.Is(err, calendars.ErrNoSuchEvent) || errors.Is(err, calendars.ErrNoSuchCalendar) ||
		errors.Is(err, calendars.ErrDisabled) {
		return integrations.CalendarEventObject{}, false, nil
	}
	if err != nil {
		return integrations.CalendarEventObject{}, false,
			fmt.Errorf("failed to read a calendar event for an integration: %w", err)
	}
	if e.Masked {
		return integrations.CalendarEventObject{}, false, nil
	}
	out := integrations.CalendarEventObject{
		ID:          e.ID,
		Calendar:    e.Calendar,
		Parent:      e.Parent,
		Title:       e.Title,
		Description: e.Description,
		Location:    e.Location,
		Start:       e.Start,
		End:         e.End,
		AllDay:      e.AllDay,
		TimeZone:    e.TimeZone,
		Busy:        e.Busy,
		Status:      string(e.Status),
		Recurrence:  e.Recurrence,
		CreatedBy:   e.CreatedBy,
		CreatedAt:   e.CreatedAt,
		UpdatedAt:   e.UpdatedAt,
	}
	for _, a := range e.Attendees {
		out.Attendees = append(out.Attendees, a.User)
	}
	return out, true, nil
}
