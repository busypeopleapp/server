package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
)

// ListNotificationsInput filters the user's notifications.
type ListNotificationsInput struct {
	Unread bool `json:"unread,omitempty" jsonschema:"only the unread notifications"`
	Limit  int  `json:"limit,omitempty"  jsonschema:"how many notifications to return, 20 by default, 100 at most"`
	Offset int  `json:"offset,omitempty" jsonschema:"how many notifications to skip, for the next page"`
}

// ListNotificationsOutput is a page of notifications, newest first.
type ListNotificationsOutput struct {
	Notifications []Notification `json:"notifications"`
	Total         int64          `json:"total"         jsonschema:"how many notifications match, all pages included"`
}

// Notification is a notification of the user.
type Notification struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"              jsonschema:"what happened, such as task.assigned or chat.mention"`
	Data      map[string]any `json:"data,omitempty"    jsonschema:"what it is about: ids and names, depending on kind"`
	Actor     *UserRef       `json:"actor,omitempty"   jsonschema:"who did it"`
	CreatedAt time.Time      `json:"created_at"`
	ReadAt    *time.Time     `json:"read_at,omitempty"`
}

// MarkNotificationsReadInput designates notifications.
type MarkNotificationsReadInput struct {
	IDs []string `json:"ids,omitempty" jsonschema:"the notification ids; every notification when empty"`
}

// MarkNotificationsReadOutput tells how many notifications were marked.
type MarkNotificationsReadOutput struct {
	Marked int64 `json:"marked"`
}

// registerNotificationTools adds the tools on the user's notifications.
func (h *Handler) registerNotificationTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:        "list_notifications",
		title:       "List notifications",
		description: "Lists the user's notifications in this workspace, newest first, or only the unread ones.",
	}, h.listNotifications)
	addTool(h, full, read, toolSpec{
		name:         "mark_notifications_read",
		title:        "Mark notifications read",
		description:  "Marks notifications of the user read: those given, or all of them.",
		write:        true,
		readingState: true,
	}, h.markNotificationsRead)
}

func (h *Handler) listNotifications(
	ctx context.Context,
	c *Caller,
	in ListNotificationsInput,
) (ListNotificationsOutput, *oauth.Target, error) {
	params := notifications.ListParams{Workspace: c.Workspace.ID(), User: c.User.ID(), UnreadOnly: in.Unread}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	list, total, err := h.notifications.List(ctx, params)
	if err != nil {
		return ListNotificationsOutput{}, nil, fmt.Errorf("failed to list notifications: %w", err)
	}
	people := h.newPeople(ctx, c)
	out := ListNotificationsOutput{Notifications: make([]Notification, 0, len(list)), Total: total}
	for _, n := range list {
		item := Notification{
			ID:        n.ID.String(),
			Kind:      n.Kind,
			Actor:     people.refNull(ctx, n.Actor),
			CreatedAt: n.CreatedAt,
			ReadAt:    n.ReadAt,
		}
		if len(n.Data) > 0 {
			// Data is an object the server wrote; one it cannot read is left out.
			_ = json.Unmarshal(n.Data, &item.Data)
		}
		out.Notifications = append(out.Notifications, item)
	}
	return out, nil, nil
}

func (h *Handler) markNotificationsRead(
	ctx context.Context,
	c *Caller,
	in MarkNotificationsReadInput,
) (MarkNotificationsReadOutput, *oauth.Target, error) {
	ids, err := parseIDs("ids", in.IDs)
	if err != nil {
		return MarkNotificationsReadOutput{}, nil, err
	}
	n, err := h.notifications.MarkRead(ctx, c.Workspace.ID(), c.User.ID(), ids)
	if err != nil {
		return MarkNotificationsReadOutput{}, nil, fmt.Errorf("failed to mark notifications read: %w", err)
	}
	var target *oauth.Target
	if len(ids) == 1 {
		target = &oauth.Target{Type: "notification", ID: ids[0].String()}
	}
	return MarkNotificationsReadOutput{Marked: n}, target, nil
}
