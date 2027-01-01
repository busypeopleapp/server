package chats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/auth"
	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/integration/forms"
)

//go:generate bptool inputs -in $GOFILE

// FormsResourceID is the REST resource identifier of the forms of bots.
const FormsResourceID = "forms"

// formAnswersPerMinute bounds the answers of a bot, which are out of the calls
// per minute of its integration.
const formAnswersPerMinute = 6000

// HandlePostForm opens the form of a button.
func (r *Resources) HandlePostForm(ctx context.Context, in PostFormInput) (route.Response, error) {
	f, created, err := r.chats.OpenForm(
		ctx, in.WorkspaceID, in.ID, in.MessageID, in.Key, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "open a form")
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return formResponse(status, f, in.Session)
}

// HandleGetForm reads a form of the caller.
func (r *Resources) HandleGetForm(ctx context.Context, in FormInput) (route.Response, error) {
	f, err := r.chats.Form(ctx, in.WorkspaceID, in.ID, userActor(in.AuthenticatedWorkspaceUser))
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read a form")
	}
	return formResponse(http.StatusOK, f, in.Session)
}

// HandlePostSubmission submits a form of the caller.
func (r *Resources) HandlePostSubmission(ctx context.Context, in PostSubmissionInput) (route.Response, error) {
	// Admins may choose what only they see.
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	f, err := r.chats.SubmitForm(ctx, in.WorkspaceID, in.ID, module.FormSubmission{
		Number: in.Submission, Button: in.Button, Values: in.Values,
	}, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "submit a form")
	}
	return formResponse(http.StatusAccepted, f, in.Session)
}

// HandleDeleteForm cancels a form of the caller.
func (r *Resources) HandleDeleteForm(ctx context.Context, in FormInput) (http.Header, error) {
	if err := r.chats.CancelForm(ctx, in.WorkspaceID, in.ID, userActor(in.AuthenticatedWorkspaceUser)); err != nil {
		return nil, handleErr(ctx, err, "cancel a form")
	}
	return nil, nil
}

// HandlePutForm takes the answer of an integration to a form.
func (r *Resources) HandlePutForm(ctx context.Context, in PutFormInput) (http.Header, error) {
	// Checked as a whole, for the integration to get every problem at once.
	raw, err := json.Marshal(struct {
		Submission *int32          `json:"submission,omitempty"`
		Result     string          `json:"result"`
		Form       json.RawMessage `json:"form,omitempty"`
		Errors     json.RawMessage `json:"errors,omitempty"`
		Message    json.RawMessage `json:"message,omitempty"`
		Open       json.RawMessage `json:"open,omitempty"`
	}{in.Submission, in.Result, in.Form, in.Errors, in.Message, in.Open})
	if err != nil {
		return nil, fmt.Errorf("failed to read the answer to a form: %w", err)
	}
	answer, err := forms.ParseAnswer(raw)
	if invalid, ok := errors.AsType[*forms.InvalidError](err); ok {
		return nil, resterrors.NewInvalidRequest(invalid.Problems...)
	}
	if err != nil {
		return nil, err
	}
	if err = r.chats.AnswerForm(
		ctx, in.WorkspaceID, in.ID, answer, userActor(in.AuthenticatedWorkspaceUser)); err != nil {
		return nil, handleErr(ctx, err, "answer a form")
	}
	return nil, nil
}

// RegisterFormRoutes registers the routes of the forms of bots.
func (r *Resources) RegisterFormRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/messages/{message_id}/forms", gate(r, r.HandlePostForm),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &FormOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The form already open")),
		route.WithResponse(http.StatusCreated, &FormOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The form opened")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Open the form of a button of a bot's message")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Opens the form of a button, by its key, or gives back the one the caller is filling in. Without a form in the button, the integration is asked for it (form.opened): the state is waiting until form.updated tells of its answer. Members of the chat only; 409 ButtonOver when the button can no longer be used, BotUnavailable when the integration does not answer now or its bot is no longer in the chat: try again later.",
		)),
	)
	rest.AddRoute(s, FormsResourceID, http.MethodGet, "/{id}", gate(r, r.HandleGetForm),
		route.WithRatelimitAuthenticated(formAnswersPerMinute),
		route.WithResponse(http.StatusOK, &FormOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The form")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a form")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads a form the caller opened: after the form.updated frame, or once connected again.",
		)),
	)
	rest.AddRoute(s, FormsResourceID, http.MethodPost, "/{id}/submissions", gate(r, r.HandlePostSubmission),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusAccepted, &FormOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The form, waiting for the integration")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Submit a form")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Sends what the caller filled in to the integration (form.submitted). 422 when it breaks the rules: fields gives those broken by each input, such as required, format, max_length, not_found (an item the caller does not see) or bot_access (one the bot does not see). 403 when the caller left the chat, or for an AI app using a button for people; 409 FormOver or ButtonOver when it can no longer be sent, BotUnavailable when the integration does not answer now or its bot is no longer in the chat (the form stays open: try again later), and Conflict when the number is not the next one or the form is waiting: read it again.",
		)),
	)
	rest.AddNoOutputRoute(s, FormsResourceID, http.MethodDelete, "/{id}", gate(r, r.HandleDeleteForm),
		route.WithRatelimitAuthenticated(formAnswersPerMinute),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "The form is canceled")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Cancel a form")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Ends a form the caller opened, without sending it. Nothing changes when it is over already.",
		)),
	)
	rest.AddNoOutputRoute(s, FormsResourceID, http.MethodPut, "/{id}", gate(r, r.HandlePutForm),
		route.WithDecodeBody(),
		route.WithScope(string(integrations.ScopeChatsWrite)),
		route.WithoutIntegrationCount(),
		route.WithRatelimitAuthenticated(formAnswersPerMinute),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "The answer is taken")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Answer a form")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The answer of an integration to form.opened or form.submitted, within 60 seconds: another form, errors, or the end. For the integration of the form only. 409 Conflict when the submission was answered or is not the last one, FormOver when the form is over; 422 with everything wrong in details. Not counted in the integration's calls per minute.",
		)),
	)
}

// formResponse answers a form to the app of a session. The command line app
// gets it without icons: it draws none, and its versions from before them
// refuse a form with a field they do not know.
func formResponse(status int, f module.BotForm, session repository.Session) (route.Response, error) {
	if f.Form != nil && session.ClientKind == auth.ClientKindCli.String() {
		f.Form = new(f.Form.WithoutIcons())
	}
	out, err := newFormOutput(f)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: status, Response: out}, nil
}
