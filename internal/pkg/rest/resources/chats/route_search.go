package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetSearch searches messages.
func (r *Resources) HandleGetSearch(ctx context.Context, in GetSearchInput) (route.Response, error) {
	p := module.SearchParams{
		Query:       in.Query,
		After:       in.After,
		Before:      in.Before,
		ByRelevance: in.Sort == "relevant",
		Offset:      in.Offset,
		Limit:       in.Limit,
	}
	if in.Chat.Valid {
		p.Chat = new(in.Chat.IDV7)
	}
	if in.Author.Valid {
		p.Author = new(in.Author.IDV7)
	}
	list, more, err := r.chats.Search(ctx, in.WorkspaceID, userActor(in.AuthenticatedWorkspaceUser), p)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "search messages")
	}
	return route.Response{StatusCode: http.StatusOK, Response: SearchOutput{
		List: slicesteroid.Map(
			list,
			func(res module.SearchResult) SearchResultOutput { return r.searchResultOutput(ctx, res) },
		),
		More: more,
	}}, nil
}

// RegisterGetSearchRoute registers GET /search.
func (r *Resources) RegisterGetSearchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/search", gate(r, r.HandleGetSearch),
		route.WithResponse(http.StatusOK, &SearchOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Messages found")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Search messages")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Finds messages in every public channel, joined or not (but those the caller is banned from), and in the closed channels and topics the caller is a member of, word by word as prefixes, regardless of case and accents. The topics of deleted tasks (archived) are searched only when chat names one. Private chats (direct chats, groups and private channels) are never searched, deleted messages never found.",
		)),
		route.WithScope("chats:read"),
	)
}
