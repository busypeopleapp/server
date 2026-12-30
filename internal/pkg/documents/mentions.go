package documents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/pkg/types"
)

// NotificationMention is the kind of the notification of a member
// mentioned in a document; its data is the document, the version and the
// block of the mention.
const NotificationMention = "document.mention"

// mentioned are the members and groups some content mentions.
type mentioned struct {
	members, groups []types.IDV7
}

// mentionData is the data of a mention notification.
type mentionData struct {
	Document types.IDV7 `json:"document"`
	Version  int32      `json:"version"`
	Block    types.IDV7 `json:"block"`
}

// mentionVersion is a version saved, as mention notifications read it.
type mentionVersion struct {
	number int32
	blocks []NewBlock
	// rowIDs are the ids of the blocks, stored.
	rowIDs   []types.IDV7
	previous []Block
	actor    *types.IDV7
	// stepsVersion, for a co-editing snapshot, is the step version it holds.
	stepsVersion *int32
	// moves maps the blocks it changed to the rows they replace.
	moves map[string]string
	// quiet notifies none of the members it newly mentions.
	quiet bool
}

// notifyMentions notifies the members a version newly mentions (the
// previous version did not), at the first block that does: those
// mentioned, and the active members of the groups mentioned that have at
// most [WorkspaceGroupMentionMax] of them, but the actor, and only those
// who see the document.
func (i *Instance) notifyMentions(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	v mentionVersion,
) error {
	var before mentioned
	for _, b := range v.previous {
		before.collect(b.Content)
	}
	n := mentionNotifier{
		i: i, q: q, tx: tx, doc: doc, version: v, seers: map[types.IDV7]bool{}, done: map[types.IDV7]bool{},
	}
	if v.actor != nil {
		n.done[*v.actor] = true
	}
	for idx, b := range v.blocks {
		var m mentioned
		m.collect(b.Content)
		m = m.without(before)
		if len(m.members) == 0 && len(m.groups) == 0 {
			continue
		}
		before = before.with(m)
		if err := n.notify(ctx, v.rowIDs[idx], m); err != nil {
			return err
		}
	}
	return nil
}

// mentionNotifier notifies the members a version mentions, each once.
type mentionNotifier struct {
	i        *Instance
	q        repository.TXQuerier
	tx       pgx.Tx
	doc      *repository.Document
	version  mentionVersion
	groupMax *int64
	// seers remembers who sees the document, done who is notified (or
	// never is: the actor).
	seers, done map[types.IDV7]bool
}

// notify notifies the members a block newly mentions.
func (n *mentionNotifier) notify(ctx context.Context, block types.IDV7, m mentioned) error {
	if len(m.groups) > 0 && n.groupMax == nil {
		groupMax, err := n.i.workspaceSettings.Int(ctx, n.doc.Workspace, WorkspaceGroupMentionMax)
		if err != nil {
			return fmt.Errorf("failed to read the group mention size: %w", err)
		}
		n.groupMax = &groupMax
	}
	users, err := n.i.mentionedMembers(ctx, n.q, n.doc.Workspace, m, n.groupMax)
	if err != nil {
		return err
	}
	users = slices.DeleteFunc(users, func(u types.IDV7) bool { return n.done[u] })
	if users, err = n.i.seeing(ctx, n.tx, documentFromDB(n.doc), users, n.seers); err != nil || len(users) == 0 {
		return err
	}
	for _, u := range users {
		n.done[u] = true
	}
	data, err := json.Marshal(mentionData{Document: n.doc.ID, Version: n.version.number, Block: block})
	if err != nil {
		return fmt.Errorf("failed to encode a mention: %w", err)
	}
	if _, err = n.i.notifications.Notify(ctx, n.tx, notifications.NotifyParams{
		Workspace: n.doc.Workspace,
		Users:     users,
		Kind:      NotificationMention,
		Data:      data,
		Key:       fmt.Sprintf("%s:%s:%d", NotificationMention, n.doc.ID, n.version.number),
		Actor:     n.version.actor,
	}); err != nil {
		return fmt.Errorf("failed to notify a mention: %w", err)
	}
	return nil
}

// mentionedMembers are the active members a block mentions, directly or
// through a group small enough.
func (i *Instance) mentionedMembers(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	m mentioned,
	groupMax *int64,
) ([]types.IDV7, error) {
	var users []types.IDV7
	if len(m.members) > 0 {
		members, err := q.SelectActiveMembersAmong(ctx, &repository.SelectActiveMembersAmongParams{
			Workspace: workspace, Users: m.members,
		})
		if err != nil {
			i.logger.Warn("failed to read mentioned members", zap.Error(err))
			return nil, db.Error(err)
		}
		users = append(users, members...)
	}
	for _, group := range m.groups {
		members, err := q.SelectActiveGroupMembers(ctx, &repository.SelectActiveGroupMembersParams{
			Workspace: workspace, GroupID: group,
		})
		if err != nil {
			i.logger.Warn("failed to read the members of a mentioned group", zap.Error(err))
			return nil, db.Error(err)
		}
		if int64(len(members)) <= *groupMax {
			users = append(users, members...)
		}
	}
	return users, nil
}

// seeing keeps the members who see a document; `known` remembers it for
// a version.
func (i *Instance) seeing(
	ctx context.Context,
	tx pgx.Tx,
	d Document,
	users []types.IDV7,
	known map[types.IDV7]bool,
) ([]types.IDV7, error) {
	out := make([]types.IDV7, 0, len(users))
	for _, u := range users {
		sees, ok := known[u]
		if !ok {
			admin, err := i.isWorkspaceAdmin(ctx, d.Workspace, u, tx)
			if err != nil {
				return nil, err
			}
			a := i.newAccess(d.Workspace, Viewer{User: u, Admin: admin})
			a.tx = []pgx.Tx{tx}
			levels, err := a.documentLevels(ctx, []Document{d})
			if err != nil {
				return nil, err
			}
			sees = levels[d.ID] >= LevelView
			known[u] = sees
		}
		if sees && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out, nil
}

// isWorkspaceAdmin tells whether a member administers a workspace.
func (i *Instance) isWorkspaceAdmin(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) (bool, error) {
	w, err := i.workspaces.Get(ctx, workspace, tx...)
	if err != nil {
		return false, fmt.Errorf("failed to get workspace: %w", err)
	}
	admin, err := w.IsAdmin(ctx, user, tx...)
	if err != nil {
		return false, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	return admin, nil
}

// DescribeMention reads a mention notification in an email: who mentioned
// the member, in which document.
func (i *Instance) DescribeMention(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data mentionData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	d, err := i.Get(ctx, data.Document, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	name := emailName(d, l)
	if actor == "" {
		return documentLine(l, mailing.ItemMention, name, l.Get("You were mentioned in %s", name)), true
	}
	return documentLine(l, mailing.ItemMention, name, l.Get("%s mentioned you in %s", actor, name)), true
}

// collect adds the members and groups content mentions, at any depth.
func (m *mentioned) collect(content []byte) {
	if !bytes.Contains(content, []byte(`"`+nodeMention+`"`)) {
		return
	}
	if node, err := decodeNode(content); err == nil {
		m.walk(node)
	}
}

// walk adds the members and groups a node and what it holds mention.
func (m *mentioned) walk(node map[string]any) {
	if typ, _ := node["type"].(string); typ == nodeMention {
		attrs, _ := node["attrs"].(map[string]any)
		kind, _ := attrs[keyKind].(string)
		raw, _ := attrs["id"].(string)
		if id, err := types.NewIDV7(raw); err == nil {
			switch ReferenceKind(kind) {
			case ReferenceMember:
				m.members = appendNew(m.members, id)
			case ReferenceGroup:
				m.groups = appendNew(m.groups, id)
			case ReferencePage, ReferenceTask, ReferenceProject, ReferenceMessage, ReferenceEvent:
			}
		}
	}
	children, _ := node["content"].([]any)
	for _, raw := range children {
		if child, ok := raw.(map[string]any); ok {
			m.walk(child)
		}
	}
}

// without returns the mentions not in other.
func (m *mentioned) without(other mentioned) mentioned {
	keep := func(in, known []types.IDV7) []types.IDV7 {
		return slices.DeleteFunc(slices.Clone(in), func(id types.IDV7) bool { return slices.Contains(known, id) })
	}
	return mentioned{members: keep(m.members, other.members), groups: keep(m.groups, other.groups)}
}

// with returns the mentions and those of other.
func (m *mentioned) with(other mentioned) mentioned {
	out := mentioned{members: slices.Clone(m.members), groups: slices.Clone(m.groups)}
	for _, id := range other.members {
		out.members = appendNew(out.members, id)
	}
	for _, id := range other.groups {
		out.groups = appendNew(out.groups, id)
	}
	return out
}

// appendNew appends an id not yet in a list.
func appendNew(ids []types.IDV7, id types.IDV7) []types.IDV7 {
	if slices.Contains(ids, id) {
		return ids
	}
	return append(ids, id)
}

// emailName is how an email names a document: a page by its name, a
// description or a comment, which have none, by what it is.
func emailName(d Document, l i18n.Locale) string {
	switch d.Profile {
	case ProfileTaskDescription:
		return l.Get("a task description")
	case ProfileMilestoneDescription:
		return l.Get("a milestone description")
	case ProfileComment:
		return l.Get("a comment")
	case ProfilePage:
	}
	return d.Name
}
