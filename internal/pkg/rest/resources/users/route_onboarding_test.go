package users_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/onboarding"
	"busypeople.tech/server/internal/pkg/rest/resources/users"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_Onboarding(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	checklist := onboarding.Checklist{State: onboarding.StateActive, Steps: []onboarding.StepState{
		{Key: onboarding.StepProfile, Status: onboarding.StepDone},
		{Key: onboarding.StepHello, Status: onboarding.StepSkipped},
	}}
	patch := func(t *testing.T, set func(in *users.PatchOnboardingInput)) users.PatchOnboardingInput {
		t.Helper()
		in := users.PatchOnboardingInput{}
		in.WorkspaceID, in.User = ws, testhelpers.GetTestUser(t, me)
		set(&in)
		return in
	}

	t.Run("the checklist, step by step", func(t *testing.T) {
		r, m := getInstance(t)
		m.onboarding.On("Get", mock.Anything, ws, me).Return(checklist, nil).Once()
		in := users.GetOnboardingInput{}
		in.WorkspaceID, in.User = ws, testhelpers.GetTestUser(t, me)
		resp, err := r.HandleGetOnboarding(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(users.OnboardingOutput)
		require.True(t, ok)
		assert.Equal(t, "active", out.State)
		assert.Equal(
			t,
			[]users.OnboardingStepOutput{{Key: "profile", Status: "done"}, {Key: "hello", Status: "skipped"}},
			out.Steps,
		)
	})

	t.Run("skip, unskip and dismiss go to their method", func(t *testing.T) {
		r, m := getInstance(t)
		m.onboarding.On("Skip", mock.Anything, ws, me, onboarding.StepHello, true).Return(checklist, nil).Once()
		m.onboarding.On("Skip", mock.Anything, ws, me, onboarding.StepHello, false).Return(checklist, nil).Once()
		m.onboarding.On("Dismiss", mock.Anything, ws, me, false).Return(checklist, nil).Once()
		for _, set := range []func(in *users.PatchOnboardingInput){
			func(in *users.PatchOnboardingInput) { in.Skip = "hello" },
			func(in *users.PatchOnboardingInput) { in.Unskip = "hello" },
			func(in *users.PatchOnboardingInput) { in.Dismiss = new(false) },
		} {
			in := users.PatchOnboardingInput{}
			in.WorkspaceID, in.User = ws, testhelpers.GetTestUser(t, me)
			set(&in)
			_, err := r.HandlePatchOnboarding(t.Context(), in)
			require.NoError(t, err)
		}
	})

	t.Run("one change a call, and an unknown step, are a 422", func(t *testing.T) {
		r, m := getInstance(t)
		for _, set := range []func(in *users.PatchOnboardingInput){
			func(*users.PatchOnboardingInput) {},
			func(in *users.PatchOnboardingInput) { in.Skip, in.Dismiss = "hello", new(true) },
		} {
			in := patch(t, set)
			_, err := r.HandlePatchOnboarding(t.Context(), in)
			requireRestType(t, err, resterrors.InvalidRequest)
		}
		m.onboarding.On("Skip", mock.Anything, ws, me, onboarding.Step("nope"), true).
			Return(onboarding.Checklist{}, onboarding.ErrUnknownStep).Once()
		in := patch(t, func(in *users.PatchOnboardingInput) { in.Skip = "nope" })
		_, err := r.HandlePatchOnboarding(t.Context(), in)
		requireRestType(t, err, resterrors.InvalidRequest)
	})
}

func Test_Resource_OnboardingDoneAndReset(t *testing.T) {
	ws, me := types.NewIDV7Random(), types.NewIDV7Random()
	in := func(t *testing.T, set func(in *users.PatchOnboardingInput)) users.PatchOnboardingInput {
		t.Helper()
		out := users.PatchOnboardingInput{}
		out.WorkspaceID, out.User = ws, testhelpers.GetTestUser(t, me)
		set(&out)
		return out
	}
	active := onboarding.Checklist{State: onboarding.StateActive}

	t.Run("calls and palette reported done, and a reset, go to their method", func(t *testing.T) {
		r, m := getInstance(t)
		m.onboarding.On("Done", mock.Anything, ws, me, onboarding.StepCalls).Return(active, nil).Once()
		m.onboarding.On("Done", mock.Anything, ws, me, onboarding.StepPalette).Return(active, nil).Once()
		m.onboarding.On("Reset", mock.Anything, ws, me).Return(active, nil).Once()
		for _, step := range []string{"calls", "palette"} {
			_, err := r.HandlePatchOnboarding(
				t.Context(),
				in(t, func(in *users.PatchOnboardingInput) { in.Done = step }),
			)
			require.NoError(t, err, step)
		}
		_, err := r.HandlePatchOnboarding(
			t.Context(),
			in(t, func(in *users.PatchOnboardingInput) { in.Reset = new(true) }),
		)
		require.NoError(t, err)
	})

	t.Run("another step reported done, reset false, or reset with another change are a 422", func(t *testing.T) {
		r, m := getInstance(t)
		m.onboarding.On("Done", mock.Anything, ws, me, onboarding.StepHello).
			Return(onboarding.Checklist{}, onboarding.ErrNotReported).Once()
		for _, set := range []func(in *users.PatchOnboardingInput){
			func(in *users.PatchOnboardingInput) { in.Done = "hello" },
			func(in *users.PatchOnboardingInput) { in.Reset = new(false) },
			func(in *users.PatchOnboardingInput) { in.Reset, in.Skip = new(true), "hello" },
			func(in *users.PatchOnboardingInput) { in.Done, in.Dismiss = "calls", new(true) },
		} {
			_, err := r.HandlePatchOnboarding(t.Context(), in(t, set))
			requireRestType(t, err, resterrors.InvalidRequest)
		}
	})
}

// requireRestType requires a REST error of a type.
func requireRestType(t *testing.T, err error, typ resterrors.ErrorType) {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "not a REST error: %v", err)
	assert.Equal(t, typ, restErr.Type)
}
