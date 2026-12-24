package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// WhoamiInput takes nothing.
type WhoamiInput struct{}

// WhoamiOutput is the caller and their workspace.
type WhoamiOutput struct {
	User      UserRef      `json:"user"`
	Workspace WorkspaceRef `json:"workspace"`
	Admin     bool         `json:"admin"               jsonschema:"whether the user is an admin of the workspace"`
	CanWrite  bool         `json:"can_write"           jsonschema:"whether this app may change things, or only read"`
	Locale    string       `json:"locale"              jsonschema:"the user's language, such as en_US or fr_FR"`
	TimeZone  string       `json:"time_zone,omitempty" jsonschema:"the user's time zone, such as Europe/Paris"`
}

// WorkspaceRef designates a workspace.
type WorkspaceRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// SearchMembersInput finds members of the workspace.
type SearchMembersInput struct {
	Query  string `json:"query,omitempty"  jsonschema:"words of the name, nickname or email (3 characters or more); all members when empty"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"how many members to return, 20 by default, 100 at most"`
	Offset int    `json:"offset,omitempty" jsonschema:"how many members to skip, for the next page"`
}

// SearchMembersOutput is a page of members.
type SearchMembersOutput struct {
	Members []Member `json:"members"`
	Total   int64    `json:"total"   jsonschema:"how many members match, all pages included"`
}

// Member is a member of the workspace.
type Member struct {
	UserRef

	Admin    bool   `json:"admin"`
	Position string `json:"position,omitempty"  jsonschema:"their job or role in the workspace"`
	TimeZone string `json:"time_zone,omitempty"`
}

// registerTools adds every tool to the servers.
func (h *Handler) registerTools(full, read *sdk.Server) {
	h.registerContextTools(full, read)
	h.registerProjectTools(full, read)
	h.registerDocumentTools(full, read)
	h.registerCalendarTools(full, read)
	h.registerReminderTools(full, read)
	h.registerChannelTools(full, read)
	h.registerNotificationTools(full, read)
	h.registerEmojiTools(full, read)
	h.registerFileTools(full, read)
}

// registerContextTools adds the tools on the user and the workspace.
func (h *Handler) registerContextTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "whoami",
		title: "Who am I",
		description: "Tells who the app acts as: the user, the BusyPeople workspace, whether the user is a " +
			"workspace admin, their language and time zone, and whether the app may change things or only read.",
	}, h.whoami)
	addTool(h, full, read, toolSpec{
		name:  "search_members",
		title: "Search members",
		description: "Finds members of the workspace by name, nickname or email, to get the user ids other tools " +
			"take (task assignees, event attendees...).",
	}, h.searchMembers)
}

func (h *Handler) whoami(ctx context.Context, c *Caller, _ WhoamiInput) (WhoamiOutput, *oauth.Target, error) {
	names, err := c.User.GetNames(ctx, c.Workspace.NullID())
	if err != nil {
		return WhoamiOutput{}, nil, fmt.Errorf("failed to get the user's names: %w", err)
	}
	out := WhoamiOutput{
		User: UserRef{
			ID:    c.User.ID().String(),
			Name:  names.DisplayName(c.User.Email(), h.useNicknames(ctx, c.Workspace.ID())),
			Email: c.User.Email(),
		},
		Workspace: WorkspaceRef{ID: c.Workspace.ID().String(), Name: c.Workspace.Name(), Slug: c.Workspace.Slug()},
		Admin:     c.Admin,
		CanWrite:  c.CanWrite(),
		Locale:    string(c.User.Locale().Code()),
	}
	if tz := c.User.TimeZone(); tz != nil {
		out.TimeZone = *tz
	}
	return out, nil, nil
}

func (h *Handler) searchMembers(
	ctx context.Context,
	c *Caller,
	in SearchMembersInput,
) (SearchMembersOutput, *oauth.Target, error) {
	params := workspaces.SearchMembersParams{Workspace: c.Workspace.ID(), Order: workspaces.MembersOrderName}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	if q := strings.TrimSpace(in.Query); q != "" {
		if len([]rune(q)) < 3 {
			return SearchMembersOutput{}, nil, Invalid("query needs 3 characters or more")
		}
		params.Text = &q
	}
	members, total, err := h.workspaces.SearchMembers(ctx, params)
	if err != nil {
		return SearchMembersOutput{}, nil, fmt.Errorf("failed to search members: %w", err)
	}
	nicknames := h.useNicknames(ctx, c.Workspace.ID())
	out := SearchMembersOutput{Members: make([]Member, 0, len(members)), Total: total}
	for _, m := range members {
		if m.Removed || !m.Active {
			continue
		}
		names := users.Names{FirstName: &m.FirstName, LastName: &m.LastName, NickName: &m.Nickname}
		mb := Member{
			ID:    m.UserID.String(),
			Name:  names.DisplayName(m.Email, nicknames),
			Email: m.Email,
			Admin: m.IsAdmin,
		}
		if m.Position != nil {
			mb.Position = *m.Position
		}
		if m.TimeZone != nil {
			mb.TimeZone = *m.TimeZone
		}
		out.Members = append(out.Members, mb)
	}
	return out, nil, nil
}
