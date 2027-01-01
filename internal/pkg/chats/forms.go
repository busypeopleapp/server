package chats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchForm is returned for a form that does not exist, was deleted,
	// or is not the caller's.
	ErrNoSuchForm = errors.New("no such form")
	// ErrFormOver is returned for a form that ended, or was submitted too
	// many times.
	ErrFormOver = errors.New("the form is over")
	// ErrFormWaiting is returned when submitting a form whose integration
	// did not answer yet.
	ErrFormWaiting = errors.New("the form is waiting for its integration")
	// ErrFormSubmission is returned when submitting with another number than
	// the next one: the form was submitted meanwhile.
	ErrFormSubmission = errors.New("not the next submission of the form")
	// ErrFormAnswered is returned for an answer to an older submission, or to
	// one answered already.
	ErrFormAnswered = errors.New("the submission was answered, or another came since")
	// ErrFormValues is returned for values that are not an object, or too
	// big.
	ErrFormValues = errors.New("invalid values")
	// ErrNoSuchFormButton is returned for a button the form does not show.
	ErrNoSuchFormButton = errors.New("no such button in the form")
	// ErrPeopleOnly is returned when an AI app uses a button for people.
	ErrPeopleOnly = errors.New("only a person can use this button")
)

const (
	// FormAnswerTTL is how long an integration has to answer.
	FormAnswerTTL = time.Minute
	// FormTTL is how long a form is kept after its last change.
	FormTTL = time.Hour
	// MaxFormPicked is the most items of BusyPeople chosen in one
	// submission, each being checked for the person and the bot.
	MaxFormPicked = 200
	// FormFailureTimeout is the failure of a form whose integration did not
	// answer in time.
	FormFailureTimeout = "timeout"
	// FormStateExpired is the state told of a form deleted before its end.
	FormStateExpired = "expired"
)

// InvalidFormError tells an integration what is wrong with its answer.
type InvalidFormError struct {
	Problems []string
}

// Error implements error.
func (e *InvalidFormError) Error() string {
	return (&forms.InvalidError{Problems: e.Problems}).Error()
}

// BrokenRulesError gives the rules broken by what a person filled in, by
// input. It never holds the values.
type BrokenRulesError struct {
	Fields map[string][]forms.Rule
}

// Error implements error.
func (e *BrokenRulesError) Error() string {
	return fmt.Sprintf("the values break the rules of the form, inputs: %d", len(e.Fields))
}

// BotForm is a form a person opened, as their apps get it.
type BotForm struct {
	ID    types.IDV7
	State repository.ChatFormState
	// Submission is the last number submitted, 0 at first.
	Submission int32
	// Integration is who asks, and Name its name.
	Integration types.IDV7
	Name        string
	// Form is the step to fill in, without its context; nil before the first
	// one and at the end.
	Form *forms.Form
	// Values are the last ones submitted, while the form is the same.
	Values json.RawMessage
	// Errors are what the integration says of inputs, and Message of the
	// whole or at the end.
	Errors  map[string]forms.Text
	Message forms.Text
	// Failure is why the form came back without an answer.
	Failure string
	// Open is what to open at the end.
	Open *ActionTarget
	// TimeZone is the one its dates follow (today, now): the person's, else
	// the workspace's.
	TimeZone  string
	ExpiresAt time.Time
}

// FormSubmission is what a person sends.
type FormSubmission struct {
	// Number is the last one known, plus one.
	Number int32
	Button string
	// Values is a JSON object, by input.
	Values json.RawMessage
}

// OpenForm opens the form of a button of a bot's message, as a member of its
// chat, or gives back the one they are filling in; true when it is new.
// Without a form in the button, the bot is asked for it (form.opened).
func (i *Instance) OpenForm(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	key string,
	actor Actor,
	tx ...pgx.Tx,
) (BotForm, bool, error) {
	if actor.Bot {
		return BotForm{}, false, ErrForbidden
	}
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return BotForm{}, false, err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return BotForm{}, false, err
	}
	defer o.rollback(ctx)
	_, row, err := i.lockOnMessage(ctx, o, workspace, chat, message, actor)
	if err != nil {
		return BotForm{}, false, err
	}
	if row.DeletedAt.Valid {
		return BotForm{}, false, ErrMessageDeleted
	}
	now := time.Now()
	_, action, err := usableAction(row, ActionForm, key, now)
	if err != nil {
		return BotForm{}, false, err
	}
	first := action.Target.Form
	in, err := i.checkHeard(ctx, o, workspace, chat, row.Author.IDV7, func(in integrations.Integration) bool {
		return in.HearsForms(first == nil)
	})
	if err != nil {
		return BotForm{}, false, err
	}
	zone, locale, err := i.placeOf(ctx, workspace, actor.User, o.tx)
	if err != nil {
		return BotForm{}, false, err
	}
	ongoing, err := o.q.SelectOngoingChatForm(ctx, &repository.SelectOngoingChatFormParams{
		Workspace: workspace, Message: message, Key: key, UserID: actor.User,
	})
	if err == nil {
		out, viewErr := botForm(ongoing, in, zone)
		return out, false, viewErr
	}
	if !db.IsErrNotFound(err) {
		i.logger.Warn("failed to read an open form", zap.Error(err))
		return BotForm{}, false, db.Error(err)
	}
	params := &repository.InsertChatFormParams{
		Workspace: workspace, Chat: chat, Message: message, Key: key, UserID: actor.User,
		Integration: in.ID, Bot: row.Author.IDV7, State: repository.ChatFormStateWaiting,
		Deadline: db.FromTime(now.Add(FormAnswerTTL)),
	}
	if first != nil {
		params.State, params.Answered, params.Deadline = repository.ChatFormStateOpen, true, db.FromTimePTR(nil)
		if params.Form, err = json.Marshal(first); err != nil {
			return BotForm{}, false, fmt.Errorf("failed to encode a form: %w", err)
		}
	}
	created, err := o.q.InsertChatForm(ctx, params)
	if err != nil {
		i.logger.Warn("failed to open a form", zap.Error(err))
		return BotForm{}, false, db.Error(err)
	}
	if first == nil {
		if err = i.tellForm(ctx, o, integrationevents.FormOpened, created, integrations.FormObject{
			Locale: locale, TimeZone: zone.String(),
		}); err != nil {
			return BotForm{}, false, err
		}
	}
	out, err := botForm(created, in, zone)
	if err != nil {
		return BotForm{}, false, err
	}
	if err = o.commit(ctx); err != nil {
		return BotForm{}, false, err
	}
	FormsOpenedTotal.Inc()
	return out, true, nil
}

// Form reads a form its caller opened.
func (i *Instance) Form(ctx context.Context, workspace, id types.IDV7, actor Actor, tx ...pgx.Tx) (BotForm, error) {
	// On the primary: it is read right after it changed.
	row, err := i.formOf(ctx, repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...), workspace, id, actor)
	if err != nil {
		return BotForm{}, err
	}
	in, err := i.callBots.BotIntegration(ctx, workspace, row.Bot, tx...)
	if err != nil && !errors.Is(err, integrations.ErrNoSuchIntegration) {
		return BotForm{}, fmt.Errorf("failed to read the integration of a bot: %w", err)
	}
	zone, _, err := i.placeOf(ctx, workspace, actor.User, tx...)
	if err != nil {
		return BotForm{}, err
	}
	return botForm(row, in, zone)
}

// SubmitForm sends what a person filled in to the integration
// (form.submitted), once it follows the rules: a [*BrokenRulesError]
// otherwise, and nothing changes. The form then waits for an answer.
func (i *Instance) SubmitForm(
	ctx context.Context,
	workspace, id types.IDV7,
	s FormSubmission,
	actor Actor,
	tx ...pgx.Tx,
) (BotForm, error) {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return BotForm{}, err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return BotForm{}, err
	}
	defer o.rollback(ctx)
	row, in, err := i.lockForSubmission(ctx, o, workspace, id, s.Number, actor)
	if err != nil {
		return BotForm{}, err
	}
	step, err := formFromDB(row.Form)
	if err != nil {
		return BotForm{}, err
	}
	zone, locale, err := i.placeOf(ctx, workspace, actor.User, o.tx)
	if err != nil {
		return BotForm{}, err
	}
	now := time.Now()
	res, err := step.Check(forms.Submission{Button: s.Button, Values: s.Values, Now: now.In(zone)})
	switch {
	case errors.Is(err, forms.ErrNoSuchButton):
		return BotForm{}, ErrNoSuchFormButton
	case err != nil:
		return BotForm{}, ErrFormValues
	}
	app := viaapp.FromContext(ctx)
	if res.Button.PeopleOnly && app != nil {
		return BotForm{}, ErrPeopleOnly
	}
	if err = i.checkPicked(ctx, o, row, res, actor); err != nil {
		return BotForm{}, err
	}
	if len(res.Broken) > 0 {
		FormsSubmissionsTotal.Inc("refused")
		return BotForm{}, &BrokenRulesError{Fields: res.Broken}
	}
	filled, err := json.Marshal(res.Values)
	if err != nil {
		return BotForm{}, fmt.Errorf("failed to encode the values of a form: %w", err)
	}
	updated, err := i.saveForm(ctx, o, &repository.UpdateChatFormParams{
		Workspace: workspace, ID: id, State: repository.ChatFormStateWaiting, Submission: s.Number,
		Form: row.Form, Filled: filled, Deadline: db.FromTime(now.Add(FormAnswerTTL)),
	})
	if err != nil {
		return BotForm{}, err
	}
	if err = i.tellForm(ctx, o, integrationevents.FormSubmitted, updated, integrations.FormObject{
		Button: s.Button, Values: res.Values, Context: step.Context, ViaApp: app,
		Locale: locale, TimeZone: zone.String(),
	}); err != nil {
		return BotForm{}, err
	}
	out, err := botForm(updated, in, zone)
	if err != nil {
		return BotForm{}, err
	}
	if err = o.commit(ctx); err != nil {
		return BotForm{}, err
	}
	FormsSubmissionsTotal.Inc("sent")
	return out, nil
}

// CancelForm ends a form its caller opened. Nothing happens to one that is
// over.
func (i *Instance) CancelForm(ctx context.Context, workspace, id types.IDV7, actor Actor, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if _, err = i.formOf(ctx, o.q, workspace, id, actor); err != nil {
		return err
	}
	row, err := i.lockForm(ctx, o, workspace, id)
	if err != nil {
		return err
	}
	if !formOngoing(row) {
		return nil
	}
	if _, err = i.saveForm(ctx, o, &repository.UpdateChatFormParams{
		Workspace: workspace, ID: id, State: repository.ChatFormStateCanceled,
		Submission: row.Submission, Answered: row.Answered,
	}); err != nil {
		return err
	}
	return o.commit(ctx)
}

// AnswerForm takes the answer of a bot to a form opened or submitted: the
// next step, what to correct, or the end. A late one is taken as long as
// nothing was submitted since. What is wrong is an [*InvalidFormError].
func (i *Instance) AnswerForm(
	ctx context.Context,
	workspace, id types.IDV7,
	a *forms.Answer,
	actor Actor,
	tx ...pgx.Tx,
) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	found, err := o.q.SelectChatForm(ctx, &repository.SelectChatFormParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) || err == nil && (!actor.Bot || found.Bot != actor.User) {
		return ErrNoSuchForm
	}
	if err != nil {
		i.logger.Warn("failed to read a form", zap.Error(err))
		return db.Error(err)
	}
	// The chat first, as everywhere: a button that works once changes its
	// message.
	chatRow, err := o.q.SelectChatForUpdate(ctx, &repository.SelectChatForUpdateParams{
		Workspace: workspace, ID: found.Chat,
	})
	if err != nil {
		i.logger.Warn("failed to lock the chat of a form", zap.Error(err))
		return db.Error(err)
	}
	row, err := i.lockForm(ctx, o, workspace, id)
	if err != nil {
		return err
	}
	if !formOngoing(row) {
		return ErrFormOver
	}
	if row.Answered || int(row.Submission) != a.Submission {
		return ErrFormAnswered
	}
	params := &repository.UpdateChatFormParams{
		Workspace: workspace, ID: id, Submission: row.Submission, Answered: true,
		State: repository.ChatFormStateOpen, Form: row.Form, Filled: row.Filled,
	}
	switch a.Result {
	case forms.ResultForm:
		err = i.answerNext(ctx, o, params, a, actor)
	case forms.ResultErrors:
		err = answerErrors(params, row, a)
	case forms.ResultDone:
		c := chatFromDB(chatRow)
		err = i.answerDone(ctx, o, &c, params, row, a, actor)
	default:
		err = &InvalidFormError{Problems: []string{"result: unknown"}}
	}
	if err != nil {
		return err
	}
	if _, err = i.saveForm(ctx, o, params); err != nil {
		return err
	}
	if err = o.commit(ctx); err != nil {
		return err
	}
	FormsAnswersTotal.Inc(string(a.Result))
	return nil
}

// answerNext replaces the step of a form.
func (i *Instance) answerNext(
	ctx context.Context,
	o *op,
	params *repository.UpdateChatFormParams,
	a *forms.Answer,
	actor Actor,
) error {
	in, err := i.callBots.BotIntegration(ctx, params.Workspace, actor.User, o.tx)
	if err != nil {
		return fmt.Errorf("failed to read the integration of a bot: %w", err)
	}
	problems, err := i.formNeeds(ctx, o, params.Workspace, in, a.Form, actor)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return &InvalidFormError{Problems: problems}
	}
	if params.Form, err = json.Marshal(a.Form); err != nil {
		return fmt.Errorf("failed to encode a form: %w", err)
	}
	params.Filled = nil
	return nil
}

// answerDone ends a form, and marks its button as used when it works once.
func (i *Instance) answerDone(
	ctx context.Context,
	o *op,
	c *Chat,
	params *repository.UpdateChatFormParams,
	row *repository.ChatsForm,
	a *forms.Answer,
	actor Actor,
) error {
	// What was typed is not kept.
	params.State, params.Form, params.Filled = repository.ChatFormStateDone, nil, nil
	var err error
	if params.Notice, err = encodeText(a.Message); err != nil {
		return err
	}
	if a.Open != nil {
		if params.Opens, err = i.formOpens(ctx, o, params.Workspace, a.Open, actor); err != nil {
			return err
		}
	}
	return i.useFormAction(ctx, o, c, row)
}

// formOpens encodes what the end of a form opens, once the bot sees it.
func (i *Instance) formOpens(
	ctx context.Context,
	o *op,
	workspace types.IDV7,
	open *forms.Open,
	actor Actor,
) ([]byte, error) {
	target := ActionTarget{Type: ActionTargetType(open.Type), URL: open.URL}
	if open.Type != forms.OpenURL {
		id, err := types.NewIDV7(open.ID)
		if err != nil {
			return nil, &InvalidFormError{Problems: []string{"open.id: is not an id of BusyPeople"}}
		}
		target.ID = &id
		sees, err := i.locate(ctx, o, workspace, &target, actor)
		if err != nil {
			return nil, err
		}
		if !sees {
			return nil, &InvalidFormError{Problems: []string{"open: the bot sees no such " + string(open.Type)}}
		}
	}
	raw, err := json.Marshal(target)
	if err != nil {
		return nil, fmt.Errorf("failed to encode what a form opens: %w", err)
	}
	return raw, nil
}

// useFormAction marks the button of a form that is done as used, when it
// works once: for the first person only. Nothing when it is gone.
func (i *Instance) useFormAction(ctx context.Context, o *op, c *Chat, form *repository.ChatsForm) error {
	msg, err := i.message(ctx, o.q, c, form.Message)
	if errors.Is(err, ErrNoSuchMessage) {
		return nil
	}
	if err != nil {
		return err
	}
	if msg.DeletedAt.Valid {
		return nil
	}
	now := time.Now()
	// The time to use it may end while the form is filled in.
	payload, action, err := usableAction(msg, ActionForm, form.Key, time.Time{})
	if errors.Is(err, ErrNoSuchAction) || errors.Is(err, ErrActionOver) {
		return nil
	}
	if err != nil {
		return err
	}
	if !action.Once {
		return nil
	}
	action.Used = &ActionUse{By: form.User, At: now}
	_, err = i.saveActions(ctx, o, c, form.Message, payload)
	return err
}

// lockForSubmission locks a form to submit it, once everything still allows
// it: the person in the chat, the button, and the bot that hears of it.
func (i *Instance) lockForSubmission(
	ctx context.Context,
	o *op,
	workspace, id types.IDV7,
	number int32,
	actor Actor,
) (*repository.ChatsForm, integrations.Integration, error) {
	none := integrations.Integration{}
	found, err := i.formOf(ctx, o.q, workspace, id, actor)
	if err != nil {
		return nil, none, err
	}
	_, msg, err := i.lockOnMessage(ctx, o, workspace, found.Chat, found.Message, actor)
	if errors.Is(err, ErrNoSuchChat) || errors.Is(err, ErrNotMember) {
		return nil, none, ErrForbidden
	}
	if err != nil {
		return nil, none, err
	}
	row, err := i.lockForm(ctx, o, workspace, id)
	if err != nil {
		return nil, none, err
	}
	switch {
	case row.State == repository.ChatFormStateWaiting:
		return nil, none, ErrFormWaiting
	case !formOngoing(row), msg.DeletedAt.Valid, row.Submission >= forms.MaxSubmissions:
		return nil, none, ErrFormOver
	case number != row.Submission+1:
		return nil, none, ErrFormSubmission
	}
	if _, _, err = usableAction(msg, ActionForm, row.Key, time.Now()); err != nil {
		if errors.Is(err, ErrNoSuchAction) {
			err = ErrActionOver
		}
		return nil, none, err
	}
	in, err := i.checkHeard(ctx, o, workspace, row.Chat, row.Bot, func(in integrations.Integration) bool {
		return in.HearsForms(false)
	})
	return row, in, err
}

// formOf reads a form of its caller.
func (i *Instance) formOf(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, id types.IDV7,
	actor Actor,
) (*repository.ChatsForm, error) {
	row, err := q.SelectChatForm(ctx, &repository.SelectChatFormParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) || err == nil && row.User != actor.User {
		return nil, ErrNoSuchForm
	}
	if err != nil {
		i.logger.Warn("failed to read a form", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

func (i *Instance) lockForm(ctx context.Context, o *op, workspace, id types.IDV7) (*repository.ChatsForm, error) {
	row, err := o.q.SelectChatFormForUpdate(ctx, &repository.SelectChatFormForUpdateParams{
		Workspace: workspace, ID: id,
	})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchForm
	}
	if err != nil {
		i.logger.Warn("failed to lock a form", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

// saveForm saves a form that is locked, and tells its person's apps.
func (i *Instance) saveForm(
	ctx context.Context,
	o *op,
	params *repository.UpdateChatFormParams,
) (*repository.ChatsForm, error) {
	row, err := o.q.UpdateChatForm(ctx, params)
	if err != nil {
		i.logger.Warn("failed to save a form", zap.Error(err))
		return nil, db.Error(err)
	}
	o.after = append(o.after, func(ctx context.Context) {
		i.relayForm(
			ctx,
			row.Workspace,
			row.User,
			formUpdate{ID: row.ID, State: string(row.State), Submission: row.Submission},
		)
	})
	return row, nil
}

// tellForm tells a bot about a form. obj has the person's language and time
// zone.
func (i *Instance) tellForm(
	ctx context.Context,
	o *op,
	event string,
	row *repository.ChatsForm,
	obj integrations.FormObject,
) error {
	obj.Form, obj.Submission, obj.Key, obj.Chat, obj.Message = row.ID, row.Submission, row.Key, row.Chat, row.Message
	if err := i.integrations.Publish(ctx, o.tx, integrationevents.Change{
		Workspace: row.Workspace, Type: event, Actor: &row.User, Scope: &row.Chat, Object: row.ID,
		Users: []types.IDV7{row.Bot}, Data: obj,
	}); err != nil {
		return fmt.Errorf("failed to tell a bot about a form: %w", err)
	}
	return nil
}

// placeOf gives the time zone and the language of a person.
func (i *Instance) placeOf(
	ctx context.Context,
	workspace, user types.IDV7,
	tx ...pgx.Tx,
) (*time.Location, string, error) {
	u, err := i.users.Get(ctx, user, tx...)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read who uses a form: %w", err)
	}
	zone, err := i.workHours.Location(ctx, workspace, u.TimeZone())
	if err != nil {
		return nil, "", fmt.Errorf("failed to read the time zone of who uses a form: %w", err)
	}
	return zone, string(u.Locale().Code()), nil
}

// answerErrors keeps the step, with what to correct.
func answerErrors(params *repository.UpdateChatFormParams, row *repository.ChatsForm, a *forms.Answer) error {
	step, err := formFromDB(row.Form)
	if err != nil {
		return err
	}
	shown := step.Shown(row.Filled)
	var problems []string
	for id := range a.Errors {
		if !shown[id] {
			problems = append(problems, fmt.Sprintf("errors.%s: the form shows no such input", id))
		}
	}
	if len(problems) > 0 {
		return &InvalidFormError{Problems: problems}
	}
	if len(a.Errors) > 0 {
		if params.Problems, err = json.Marshal(a.Errors); err != nil {
			return fmt.Errorf("failed to encode the errors of a form: %w", err)
		}
	}
	params.Notice, err = encodeText(a.Message)
	return err
}

// botForm is a form as its person gets it.
func botForm(row *repository.ChatsForm, in integrations.Integration, zone *time.Location) (BotForm, error) {
	out := BotForm{
		ID: row.ID, State: row.State, Submission: row.Submission, Integration: row.Integration,
		Name: in.Manifest.Name, Values: row.Filled, Failure: db.ToString(row.Failure),
		TimeZone: zone.String(), ExpiresAt: row.UpdatedAt.Add(FormTTL),
	}
	if len(row.Form) > 0 {
		f, err := formFromDB(row.Form)
		if err != nil {
			return BotForm{}, err
		}
		out.Form = new(f.ForApp())
	}
	for _, part := range []struct {
		raw []byte
		out any
	}{{row.Problems, &out.Errors}, {row.Notice, &out.Message}, {row.Opens, &out.Open}} {
		if len(part.raw) == 0 {
			continue
		}
		if err := json.Unmarshal(part.raw, part.out); err != nil {
			return BotForm{}, fmt.Errorf("failed to decode a form: %w", err)
		}
	}
	return out, nil
}

func formFromDB(raw []byte) (*forms.Form, error) {
	var f forms.Form
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("failed to decode a form: %w", err)
	}
	return &f, nil
}

// formOngoing tells whether a form is being filled in, or waits.
func formOngoing(row *repository.ChatsForm) bool {
	return row.State == repository.ChatFormStateOpen || row.State == repository.ChatFormStateWaiting
}

// encodeText encodes a text to store; nil for none.
func encodeText(t forms.Text) ([]byte, error) {
	if len(t) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the message of a form: %w", err)
	}
	return raw, nil
}
