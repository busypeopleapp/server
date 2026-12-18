package chats

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostTopic opens the topic of a task.
func (r *Resources) HandlePostTopic(ctx context.Context, in PostTopicInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.chats.OpenTopic(ctx, in.WorkspaceID, in.Task, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "open topic")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getChatOutput(c)}, nil
}

// RegisterPostTopicRoute registers POST /topics.
func (r *Resources) RegisterPostTopicRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/topics", gate(r, r.HandlePostTopic),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ChatOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The task's topic")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Open a task topic")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the topic of a task the caller can see, creating it the first time with the task's creator and assignee, and makes the caller a member",
		)),
	)
}
