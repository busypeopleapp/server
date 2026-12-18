// Package onboarding holds the "Get set up" checklist of members in each
// workspace: its steps, done from what they did (never stored), and what
// they skipped or dismissed. See README.md.
package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module for the onboarding checklist.
var Module = fx.Module("onboarding",
	fx.Provide(fx.Annotate(New, fx.From(new(*workspacesettings.Instance)))),
)

// Step is a step of the checklist.
type Step string

const (
	// StepProfile is done once the member's name is set: a first and last
	// name, or a nickname.
	StepProfile Step = "profile"
	// StepTimeZone is done once their profile has a time zone.
	StepTimeZone Step = "time_zone"
	// StepEncryption is done once they have an encryption identity with an
	// active device.
	StepEncryption Step = "encryption"
	// StepCalls is done once the client reports it (camera, microphone
	// and speaker are chosen in the browser).
	StepCalls Step = "calls"
	// StepPalette is done once the client reports the member opened the
	// command palette.
	StepPalette Step = "palette"
	// StepProjects is done once they are a member of a project of the
	// workspace, or right away when it has none.
	StepProjects Step = "projects"
	// StepCalendarApp is done once they have a CalDAV app password or an
	// .ics feed in the workspace; left out while calendars are off.
	StepCalendarApp Step = "calendar_app"
	// StepHello is done once they wrote in a channel of the workspace that
	// is not private.
	StepHello Step = "hello"
)

// Steps are the steps of the checklist, in order.
var Steps = []Step{
	StepProfile, StepTimeZone, StepEncryption, StepCalls, StepPalette, StepProjects, StepCalendarApp, StepHello,
}

// ReportedSteps are the steps the client reports done ([Instance.Done]):
// the server cannot read them.
var ReportedSteps = []Step{StepCalls, StepPalette}

// StepStatus is where a step stands.
type StepStatus string

const (
	// StepDone is a step done, whether skipped or not.
	StepDone StepStatus = "done"
	// StepSkipped is a step skipped and not done.
	StepSkipped StepStatus = "skipped"
	// StepTodo is a step neither done nor skipped.
	StepTodo StepStatus = "todo"
)

// State is where the checklist stands.
type State string

const (
	// StateActive is a checklist shown: neither completed nor dismissed.
	StateActive State = "active"
	// StateCompleted is a checklist whose steps all were done or skipped
	// once (kept afterwards).
	StateCompleted State = "completed"
	// StateDismissed is a checklist dismissed before it was completed.
	StateDismissed State = "dismissed"
)

// ErrUnknownStep is returned for a step that is not one of [Steps].
var ErrUnknownStep = errors.New("unknown onboarding step")

// ErrNotReported is returned when reporting done a step the server reads
// itself, not one of [ReportedSteps].
var ErrNotReported = errors.New("this onboarding step is not reported by the client")

// StepState is a step of a member's checklist.
type StepState struct {
	Key    Step
	Status StepStatus
	// DoneAt is when it was done, when known (encryption, calls,
	// projects, calendar_app); SkippedAt when it was skipped.
	DoneAt    *time.Time
	SkippedAt *time.Time
}

// Checklist is a member's checklist in a workspace.
type Checklist struct {
	State       State
	CompletedAt *time.Time
	DismissedAt *time.Time
	Steps       []StepState
}

// Instance reads and changes the checklists.
type Instance struct {
	workspaceSettings WorkspaceSettings
	db                db.Handler
	logger            *zap.Logger
}

// New creates the onboarding checklists. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(ws WorkspaceSettings, handler db.Handler, logger *zap.Logger) *Instance {
	return &Instance{workspaceSettings: ws, db: handler, logger: log.ComponentLogger(logger, "onboarding")}
}

// Get returns a member's checklist in a workspace, its steps read live,
// in one query (and a setting). The first time every step is done or
// skipped, it is recorded completed.
func (i *Instance) Get(ctx context.Context, workspace, user types.IDV7) (Checklist, error) {
	withCalendars, err := i.workspaceSettings.Bool(ctx, workspace, calendars.WorkspaceEnabled)
	if err != nil {
		return Checklist{}, fmt.Errorf("failed to read whether calendars are on: %w", err)
	}
	nicknames, err := i.workspaceSettings.Bool(ctx, workspace, workspacesettings.UseNicknames)
	if err != nil {
		return Checklist{}, fmt.Errorf("failed to read whether the workspace uses nicknames: %w", err)
	}
	q := i.db.Write().GetRepository()
	row, err := q.SelectOnboarding(ctx, &repository.SelectOnboardingParams{
		Workspace: workspace, UserID: user, UseNicknames: nicknames,
	})
	if err != nil {
		i.logger.Warn("failed to read an onboarding checklist", zap.Error(err))
		return Checklist{}, db.Error(err)
	}
	out, err := checklist(row, withCalendars)
	if err != nil {
		return Checklist{}, err
	}
	if out.CompletedAt == nil && finished(out.Steps) {
		at, errDone := q.CompleteOnboarding(ctx, &repository.CompleteOnboardingParams{
			Workspace: workspace, UserID: user,
		})
		if errDone != nil {
			i.logger.Warn("failed to complete an onboarding checklist", zap.Error(errDone))
			return Checklist{}, db.Error(errDone)
		}
		out.CompletedAt, out.State = &at, StateCompleted
	}
	return out, nil
}

// Skip marks a step skipped, or not (`skip` false), and returns the
// checklist: ErrUnknownStep for another step; a step done is left as is.
func (i *Instance) Skip(ctx context.Context, workspace, user types.IDV7, step Step, skip bool) (Checklist, error) {
	if !isStep(step) {
		return Checklist{}, ErrUnknownStep
	}
	current, err := i.Get(ctx, workspace, user)
	if err != nil {
		return Checklist{}, err
	}
	for _, s := range current.Steps {
		if s.Key == step && s.Status == StepDone {
			return current, nil
		}
	}
	q := i.db.Write().GetRepository()
	if skip {
		err = q.SkipOnboardingStep(ctx, &repository.SkipOnboardingStepParams{
			Workspace: workspace, UserID: user, Step: string(step),
		})
	} else {
		err = q.UnskipOnboardingStep(ctx, &repository.UnskipOnboardingStepParams{
			Workspace: workspace, UserID: user, Step: string(step),
		})
	}
	if err != nil {
		i.logger.Warn("failed to skip an onboarding step", zap.Error(err))
		return Checklist{}, db.Error(err)
	}
	return i.Get(ctx, workspace, user)
}

// Done records a step the client reports done ([ReportedSteps]: calls),
// and returns the checklist: ErrUnknownStep for another step,
// ErrNotReported for one the server reads itself.
func (i *Instance) Done(ctx context.Context, workspace, user types.IDV7, step Step) (Checklist, error) {
	if !isStep(step) {
		return Checklist{}, ErrUnknownStep
	}
	if !slices.Contains(ReportedSteps, step) {
		return Checklist{}, ErrNotReported
	}
	if err := i.db.Write().GetRepository().ReportOnboardingStep(ctx, &repository.ReportOnboardingStepParams{
		Workspace: workspace, UserID: user, Step: string(step),
	}); err != nil {
		i.logger.Warn("failed to report an onboarding step", zap.Error(err))
		return Checklist{}, db.Error(err)
	}
	return i.Get(ctx, workspace, user)
}

// Dismiss hides the checklist, or brings it back (`dismiss` false), and
// returns it.
func (i *Instance) Dismiss(ctx context.Context, workspace, user types.IDV7, dismiss bool) (Checklist, error) {
	if err := i.db.Write().GetRepository().SetOnboardingDismissed(ctx, &repository.SetOnboardingDismissedParams{
		Workspace: workspace, UserID: user, Dismissed: dismiss,
	}); err != nil {
		i.logger.Warn("failed to dismiss an onboarding checklist", zap.Error(err))
		return Checklist{}, db.Error(err)
	}
	return i.Get(ctx, workspace, user)
}

// Reset starts a member's checklist in a workspace over, as for a new
// member: what they skipped, dismissed and completed is forgotten, and it
// is active again, its steps read live (completed at once when they all
// are done). Returns it.
func (i *Instance) Reset(ctx context.Context, workspace, user types.IDV7) (Checklist, error) {
	if err := i.db.Write().GetRepository().ResetOnboarding(ctx, &repository.ResetOnboardingParams{
		Workspace: workspace, UserID: user,
	}); err != nil {
		i.logger.Warn("failed to reset an onboarding checklist", zap.Error(err))
		return Checklist{}, db.Error(err)
	}
	return i.Get(ctx, workspace, user)
}

// checklist reads a checklist row: its steps (calendar_app only with
// calendars on) and its state.
func checklist(row *repository.SelectOnboardingRow, withCalendars bool) (Checklist, error) {
	var skipped, reported map[Step]time.Time
	if err := json.Unmarshal(row.Skipped, &skipped); err != nil {
		return Checklist{}, fmt.Errorf("failed to read skipped onboarding steps: %w", err)
	}
	if err := json.Unmarshal(row.Reported, &reported); err != nil {
		return Checklist{}, fmt.Errorf("failed to read reported onboarding steps: %w", err)
	}
	done := map[Step]bool{
		StepProfile:     row.Profile,
		StepTimeZone:    row.TimeZone,
		StepEncryption:  at(row.EncryptionAt) != nil,
		StepProjects:    !row.HasProjects || at(row.ProjectsAt) != nil,
		StepCalendarApp: at(row.CalendarAppAt) != nil,
		StepHello:       row.Hello,
		// Reported by the client: set below.
		StepCalls:   false,
		StepPalette: false,
	}
	doneAt := map[Step]*time.Time{
		StepProfile: nil, StepTimeZone: nil, StepHello: nil, StepCalls: nil, StepPalette: nil,
		StepEncryption: at(row.EncryptionAt), StepProjects: at(row.ProjectsAt), StepCalendarApp: at(row.CalendarAppAt),
	}
	for _, step := range ReportedSteps {
		if when, ok := reported[step]; ok {
			done[step], doneAt[step] = true, &when
		}
	}
	out := Checklist{CompletedAt: db.ToTimePTR(row.CompletedAt), DismissedAt: db.ToTimePTR(row.DismissedAt)}
	for _, step := range Steps {
		if step == StepCalendarApp && !withCalendars {
			continue
		}
		s := StepState{Key: step, Status: StepTodo}
		if when, ok := skipped[step]; ok {
			s.Status, s.SkippedAt = StepSkipped, &when
		}
		if done[step] {
			s.Status, s.DoneAt = StepDone, doneAt[step]
		}
		out.Steps = append(out.Steps, s)
	}
	switch {
	case out.CompletedAt != nil:
		out.State = StateCompleted
	case out.DismissedAt != nil:
		out.State = StateDismissed
	default:
		out.State = StateActive
	}
	return out, nil
}

// finished tells every step is done or skipped.
func finished(steps []StepState) bool {
	for _, s := range steps {
		if s.Status == StepTodo {
			return false
		}
	}
	return true
}

// isStep tells a step is one of [Steps].
func isStep(step Step) bool {
	return slices.Contains(Steps, step)
}

// at is a time, nil for the epoch the checklist query gives for "not
// done".
func at(t time.Time) *time.Time {
	if t.Unix() == 0 {
		return nil
	}
	return &t
}
