package documents

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
)

// pageVersion is the data of a page.updated change saving a version.
type pageVersion struct {
	Version int32 `json:"version"`
}

// pageComment is the data of a page.commented change.
type pageComment struct {
	Thread  types.IDV7 `json:"thread"`
	Comment types.IDV7 `json:"comment"`
}

// pageApproval is the data of a page.approved change. A guest is named,
// without their address.
type pageApproval struct {
	Approval pageApprovalData `json:"approval"`
}

type pageApprovalData struct {
	Version    int32              `json:"version"`
	User       *types.IDV7        `json:"user"`
	Guest      *approvalGuestData `json:"guest"`
	Note       *string            `json:"note"`
	ApprovedAt time.Time          `json:"approved_at"`
}

// pageChange tells the workspace's integrations about a change of a page
// (see [integrationevents]): created, updated (`changes` naming what) or
// commented. Other documents (task descriptions, comments) tell them
// nothing: tasks have their own events.
func (i *Instance) pageChange(
	ctx context.Context,
	tx pgx.Tx,
	d Document,
	eventType string,
	changes []string,
	data any,
) error {
	if !d.IsPage() {
		return nil
	}
	return i.integrations.Publish(ctx, tx, integrationevents.Change{
		Workspace: d.Workspace,
		Type:      eventType,
		Object:    d.ID,
		Changes:   changes,
		Data:      data,
	})
}

// pageCommented tells the workspace's integrations about a comment on a
// page.
func (i *Instance) pageCommented(
	ctx context.Context,
	tx pgx.Tx,
	workspace, document types.IDV7,
	c Comment,
	actor *types.IDV7,
) error {
	return i.integrations.Publish(ctx, tx, integrationevents.Change{
		Workspace: workspace,
		Type:      integrationevents.PageCommented,
		Actor:     actor,
		Object:    document,
		Data:      pageComment{Thread: c.Thread, Comment: c.ID},
	})
}

// pageApproved tells the workspace's integrations about the approval of a
// page, by a member or a guest; nothing for another decision.
func (i *Instance) pageApproved(ctx context.Context, tx pgx.Tx, workspace types.IDV7, a Approval) error {
	if a.Decision != repository.DocumentApprovalDecisionApproved {
		return nil
	}
	data := pageApprovalData{Version: a.Version, Note: a.Note, ApprovedAt: a.CreatedAt}
	change := integrationevents.Change{
		Workspace: workspace, Type: integrationevents.PageApproved, Object: a.Document,
	}
	if a.Guest != nil {
		change.NoActor = true
		data.Guest = &approvalGuestData{ID: a.Guest.ID, Name: a.Guest.Name}
	} else {
		change.Actor = &a.User
		data.User = &a.User
	}
	change.Data = pageApproval{Approval: data}
	return i.integrations.Publish(ctx, tx, change)
}

// commentMentioned tells the workspace's integrations about the members a
// comment of a page or a task newly mentions (see [integrationevents]):
// those whose bot is among them hear about it
// ([integrationevents.BotMentioned]). Mentions of members only: a group
// mention never reaches a bot. `before` is the comment's body before an
// edit, nil for a new comment; its author is left out.
func (i *Instance) commentMentioned(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	c Comment,
	body []NewBlock,
	before []Block,
) error {
	now := bodyMentions(body)
	var prev mentioned
	for _, b := range before {
		prev.collect(b.Content)
	}
	author := authorOf(c)
	added := slices.DeleteFunc(now.without(prev).members, func(u types.IDV7) bool {
		return author != nil && u == *author
	})
	if len(added) == 0 {
		return nil
	}
	change := integrationevents.Change{
		Workspace: workspace,
		Type:      integrationevents.BotMentioned,
		Actor:     author,
		Object:    c.document,
		Users:     added,
	}
	data := integrationevents.Mention{
		Where:    integrationevents.MentionInPageComment,
		Text:     mentionText(body),
		Mentions: now.members,
		Author:   author,
		Thread:   &c.Thread,
		Comment:  &c.ID,
	}
	if c.task != nil {
		change.Scope, change.Object = &c.task.Project, c.task.ID
		data.Where = integrationevents.MentionInTaskComment
	}
	change.Data = data
	return i.integrations.Publish(ctx, tx, change)
}

// bodyMentions are the members and groups a body mentions.
func bodyMentions(body []NewBlock) mentioned {
	var m mentioned
	for _, b := range body {
		m.collect(b.Content)
	}
	return m
}

// mentionText is a body as a [integrationevents.Mention] carries it: in
// Markdown, member mentions written `<@user id>` as in chat messages.
func mentionText(body []NewBlock) string {
	parts := make([]string, 0, len(body))
	for _, b := range body {
		var n proseMirrorNode
		if err := json.Unmarshal(b.Content, &n); err != nil {
			continue
		}
		var out strings.Builder
		mdRenderer{chatMentions: true}.renderBlock(&n, &out, 0)
		if text := strings.TrimRight(out.String(), "\n"); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}
