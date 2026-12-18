package files

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

// IntegrationFile is a file of the workspace's library, as the
// file.created and file.deleted events of integrations carry it.
type IntegrationFile struct {
	ID        types.IDV7     `json:"id"`
	Name      string         `json:"name"`
	MimeType  string         `json:"mime_type"`
	SizeBytes int64          `json:"size_bytes"`
	Uploader  types.NullIDV7 `json:"uploader,omitzero"`
	CreatedAt time.Time      `json:"created_at"`
}

// fileChange tells the workspace's integrations that a file of its
// library was uploaded or deleted (see [integrationevents]). Chat files,
// call backgrounds, profile pictures and custom emoji tell them nothing.
func (i *Instance) fileChange(ctx context.Context, tx pgx.Tx, f *File, eventType string, size int64) error {
	if f.Chat().Valid || f.Background() || f.ProfilePicture() || f.Emoji() {
		return nil
	}
	c := integrationevents.Change{
		Workspace: f.Workspace(),
		Type:      eventType,
		Object:    f.ID(),
		Data: IntegrationFile{
			ID: f.ID(), Name: f.Name(), MimeType: f.MimeType(), SizeBytes: size,
			Uploader: f.Uploader(), CreatedAt: f.CreatedAt(),
		},
	}
	if eventType == integrationevents.FileCreated && f.Uploader().Valid {
		c.Actor = new(f.Uploader().IDV7)
	}
	return i.integrations.Publish(ctx, tx, c)
}
