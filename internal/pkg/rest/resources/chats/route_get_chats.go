package chats

import (
	"context"
	"fmt"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetChats lists the caller's chats, most recently active first.
func (r *Resources) HandleGetChats(ctx context.Context, in GetChatsInput) (route.Response, error) {
	p := module.ListParams{WithHidden: in.WithHidden, WithArchived: in.WithArchived}
	if in.Kind != "" {
		kind := repository.ChatKind(in.Kind)
		p.Kind = &kind
	}
	list, err := r.chats.ListMine(ctx, in.WorkspaceID, in.User.ID(), p)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list chats: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   ListOutput{List: slicesteroid.Map(list, getChatOutput)},
	}, nil
}

// HandleGetDirectory lists the workspace's public channels.
func (r *Resources) HandleGetDirectory(ctx context.Context, in GetDirectoryInput) (route.Response, error) {
	list, total, err := r.chats.Directory(
		ctx, in.WorkspaceID, in.User.ID(), in.Name, in.Order == "members", in.Offset(), in.Limit(),
	)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the channel directory: %w", err)
	}
	out := DirectoryOutput{List: make([]DirectoryEntryOutput, 0, len(list))}
	for _, e := range list {
		out.List = append(out.List, DirectoryEntryOutput{
			ChatOutput: getChatOutput(module.ChatWithMember{Chat: e.Chat}),
			IsMember:   e.IsMember,
		})
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetChatsRoute registers GET /.
func (r *Resources) RegisterGetChatsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/", gate(r, r.HandleGetChats),
		route.WithResponse(http.StatusOK, &ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The caller's chats")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my chats")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the chats the caller is a member of in the session workspace, most recently active first, with the caller's membership",
		)),
		route.WithScope("chats:read"),
	)
}

// RegisterGetDirectoryRoute registers GET /directory.
func (r *Resources) RegisterGetDirectoryRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/directory",
		gate(r, r.HandleGetDirectory),
		route.WithPagination(),
		route.WithPaginatedResponse(
			&DirectoryOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Public channels"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List public channels")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the public channels of the session workspace that are not archived, the default channel first then by name, or most members first with order=members; their messages are readable after joining",
		)),
		route.WithScope("chats:read"),
	)
}
