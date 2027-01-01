package chats

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/integration/forms"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostAction uses a callback of a bot's message.
func (r *Resources) HandlePostAction(ctx context.Context, in PostActionInput) (http.Header, error) {
	if err := r.chats.UseAction(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.MessageID,
		in.Key,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "use the action of a message")
	}
	return nil, nil
}

// RegisterPostActionRoute registers POST /{id}/messages/{message_id}/actions.
func (r *Resources) RegisterPostActionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/messages/{message_id}/actions",
		gate(r, r.HandlePostAction),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "The bot is told")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Use a button of a bot's message")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Uses a callback of a bot's message, by its key: the integration gets message.action, with who used it. Members of the chat only; 409 ButtonOver when it expired or when someone already used one that works once, BotUnavailable when the integration does not answer now or its bot is no longer in the chat: try again later. The other buttons need no request.",
		)),
	)
}

// messageActions are the buttons of a message; nil when absent, which keeps
// them on an edit.
func messageActions(in []ActionInput) []module.Action {
	if in == nil {
		return nil
	}
	out := make([]module.Action, 0, len(in))
	for _, a := range in {
		action := module.Action{
			Name:      integrations.LocalizedText(a.Name),
			Style:     module.ActionStyle(a.Style),
			Disabled:  a.Disabled,
			ExpiresAt: a.ExpiresAt,
			Once:      a.Once,
		}
		if a.Icon != nil {
			action.Icon = &forms.Icon{Name: a.Icon.Name, Position: forms.IconPosition(a.Icon.Position)}
		}
		if t := a.Target; t != nil {
			action.Target = module.ActionTarget{
				Type: module.ActionTargetType(t.Type), ID: t.ID, URL: t.URL, Key: t.Key, RawForm: t.Form,
			}
		}
		out = append(out, action)
	}
	return out
}
