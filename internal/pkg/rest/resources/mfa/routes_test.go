package mfa_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mfaPkg "busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resources/mfa"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGet(t *testing.T) {
	r, m := getInstance(t)
	in := mfa.GetInput{AuthenticatedUser: caller(t, time.Hour, true)}
	user := in.User.ID()
	factor := mfaPkg.Factor{ID: types.NewIDV7Random(), Kind: mfaPkg.KindTOTP, Name: "Phone", Created: time.Now()}
	browser := mfaPkg.TrustedBrowser{ID: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), UserAgent: "Firefox"}

	m.mfa.On("Enabled", mock.Anything).Return(true, nil).Once()
	m.mfa.On("EnabledKinds", mock.Anything).Return([]string{mfaPkg.KindTOTP, mfaPkg.KindWebAuthn}, nil).Once()
	m.mfa.On("Factors", mock.Anything, user).Return([]mfaPkg.Factor{factor}, nil).Once()
	m.mfa.On("RecoveryCodesLeft", mock.Anything, user).Return(int64(7), nil).Once()
	m.mfa.On("TrustedBrowsers", mock.Anything, user).Return([]mfaPkg.TrustedBrowser{browser}, nil).Once()

	resp, err := r.HandleGet(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	out, ok := resp.Response.(mfa.GetOutput)
	require.True(t, ok)
	assert.True(t, out.Enabled)
	assert.Equal(t, []string{mfaPkg.KindTOTP, mfaPkg.KindWebAuthn}, out.Kinds)
	require.Len(t, out.Factors, 1)
	assert.Equal(t, factor.ID, out.Factors[0].ID)
	assert.Equal(t, int64(7), out.RecoveryCodesLeft)
	require.Len(t, out.TrustedBrowsers, 1)
	assert.Equal(t, "Firefox", out.TrustedBrowsers[0].UserAgent)
}

func Test_Resource_HandleGet_NoFactor(t *testing.T) {
	r, m := getInstance(t)
	in := mfa.GetInput{AuthenticatedUser: caller(t, time.Hour, true)}
	user := in.User.ID()
	m.mfa.On("Enabled", mock.Anything).Return(false, nil).Once()
	m.mfa.On("EnabledKinds", mock.Anything).Return([]string{}, nil).Once()
	m.mfa.On("Factors", mock.Anything, user).Return([]mfaPkg.Factor{}, nil).Once()
	m.mfa.On("RecoveryCodesLeft", mock.Anything, user).Return(int64(0), nil).Once()
	m.mfa.On("TrustedBrowsers", mock.Anything, user).Return([]mfaPkg.TrustedBrowser{}, nil).Once()

	resp, err := r.HandleGet(t.Context(), in)
	require.NoError(t, err)
	require.NoError(t, rest.Validator.Struct(resp.Response), "a user without a factor is a valid output")
}

func Test_Resource_HandlePostTOTP(t *testing.T) {
	t.Run("starts an enrollment after a recent sign-in", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostTOTPInput{AuthenticatedUser: caller(t, time.Minute, true)}

		m.mfa.On("StartTOTP", mock.Anything, in.User.ID(), "foo@bar.com").
			Return(mfaPkg.Enrollment{Ceremony: "cer", URI: "otpauth://totp/x", Secret: "SECRET"}, nil).Once()

		resp, err := r.HandlePostTOTP(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(mfa.EnrollmentOutput)
		require.True(t, ok)
		assert.Equal(t, "cer", out.Ceremony)
		assert.Equal(t, "SECRET", out.Secret)
	})

	t.Run("an old sign-in must confirm it is the user first", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandlePostTOTP(t.Context(), mfa.PostTOTPInput{AuthenticatedUser: caller(t, time.Hour, true)})
		requireRestError(t, err, resterrors.RecentAuthRequired)
	})

	t.Run("refused when the instance turned apps off", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostTOTPInput{AuthenticatedUser: caller(t, time.Minute, true)}

		m.mfa.On("StartTOTP", mock.Anything, in.User.ID(), "foo@bar.com").
			Return(mfaPkg.Enrollment{}, mfaPkg.ErrKindDisabled).Once()

		_, err := r.HandlePostTOTP(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})
}

func Test_Resource_HandlePostTOTPConfirm(t *testing.T) {
	factor := mfaPkg.Factor{ID: types.NewIDV7Random(), Kind: mfaPkg.KindTOTP, Name: "Phone"}

	t.Run("a restricted session is lifted by its first factor", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostTOTPConfirmInput{AuthenticatedUser: restricted(t), Ceremony: "cer", Code: "123456"}

		m.mfa.On("ConfirmTOTP", mock.Anything, in.User.ID(), "cer", "123456", "").
			Return(factor, []string{"abcde-fghij"}, nil).Once()
		m.auth.On("MFAPassed", mock.Anything, in.Session.ID).Return(testhelpers.GetTestSession(t), nil).Once()

		resp, err := r.HandlePostTOTPConfirm(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(mfa.ConfirmOutput)
		require.True(t, ok)
		assert.Equal(t, factor.ID, out.Factor.ID)
		assert.Equal(t, []string{"abcde-fghij"}, out.RecoveryCodes)
	})

	t.Run("a session that passed one is left as it is", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostTOTPConfirmInput{AuthenticatedUser: caller(t, time.Minute, true), Ceremony: "cer", Code: "123456"}

		m.mfa.On("ConfirmTOTP", mock.Anything, in.User.ID(), "cer", "123456", "").Return(factor, nil, nil).Once()

		_, err := r.HandlePostTOTPConfirm(t.Context(), in)
		require.NoError(t, err)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"a wrong code":          {err: mfaPkg.ErrInvalidCode, want: resterrors.MfaInvalid},
		"an expired enrollment": {err: mfaPkg.ErrNoSuchEnrollment, want: resterrors.NotFound},
		"apps turned off since": {err: mfaPkg.ErrKindDisabled, want: resterrors.Forbidden},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			in := mfa.PostTOTPConfirmInput{AuthenticatedUser: restricted(t), Ceremony: "cer", Code: "123456"}

			m.mfa.On("ConfirmTOTP", mock.Anything, in.User.ID(), "cer", "123456", "").
				Return(mfaPkg.Factor{}, nil, tc.err).Once()

			_, err := r.HandlePostTOTPConfirm(t.Context(), in)
			requireRestError(t, err, tc.want)
		})
	}
}

func Test_Resource_HandlePostWebAuthnOptions(t *testing.T) {
	t.Run("starts an enrollment from the session's workspace", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostWebAuthnOptionsInput{AuthenticatedUser: caller(t, time.Minute, true)}

		m.mfa.On("StartWebAuthn", mock.Anything, in.User.ID(), "foo@bar.com", in.Session.Workspace).
			Return(mfaPkg.WebAuthnEnrollment{Ceremony: "cer", Options: json.RawMessage(`{"rp":{}}`)}, nil).Once()

		resp, err := r.HandlePostWebAuthnOptions(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(mfa.WebAuthnOptionsOutput)
		require.True(t, ok)
		assert.Equal(t, "cer", out.Ceremony)
		assert.JSONEq(t, `{"rp":{}}`, string(out.Options))
	})

	t.Run("an old sign-in must confirm it is the user first", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandlePostWebAuthnOptions(t.Context(),
			mfa.PostWebAuthnOptionsInput{AuthenticatedUser: caller(t, time.Hour, true)})
		requireRestError(t, err, resterrors.RecentAuthRequired)
	})

	t.Run("refused when the instance turned security keys off", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostWebAuthnOptionsInput{AuthenticatedUser: caller(t, time.Minute, true)}

		m.mfa.On("StartWebAuthn", mock.Anything, in.User.ID(), "foo@bar.com", in.Session.Workspace).
			Return(mfaPkg.WebAuthnEnrollment{}, mfaPkg.ErrKindDisabled).Once()

		_, err := r.HandlePostWebAuthnOptions(t.Context(), in)
		requireRestError(t, err, resterrors.Forbidden)
	})
}

func Test_Resource_HandlePostWebAuthn(t *testing.T) {
	factor := mfaPkg.Factor{ID: types.NewIDV7Random(), Kind: mfaPkg.KindWebAuthn, Name: "Security key"}
	credential := json.RawMessage(`{"id":"abc"}`)

	t.Run("a restricted session is lifted by its first factor", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostWebAuthnInput{AuthenticatedUser: restricted(t), Ceremony: "cer", Credential: credential}

		m.mfa.On("ConfirmWebAuthn", mock.Anything, in.User.ID(), "cer", "", []byte(credential)).
			Return(factor, []string{"abcde-fghij"}, nil).Once()
		m.auth.On("MFAPassed", mock.Anything, in.Session.ID).Return(testhelpers.GetTestSession(t), nil).Once()

		resp, err := r.HandlePostWebAuthn(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(mfa.ConfirmOutput)
		require.True(t, ok)
		assert.Equal(t, factor.ID, out.Factor.ID)
		assert.Equal(t, []string{"abcde-fghij"}, out.RecoveryCodes)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"an invalid credential": {err: mfaPkg.ErrInvalidCode, want: resterrors.MfaInvalid},
		"an expired enrollment": {err: mfaPkg.ErrNoSuchEnrollment, want: resterrors.NotFound},
		"keys turned off since": {err: mfaPkg.ErrKindDisabled, want: resterrors.Forbidden},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			in := mfa.PostWebAuthnInput{
				AuthenticatedUser: caller(t, time.Minute, true),
				Ceremony:          "cer",
				Credential:        credential,
			}

			m.mfa.On("ConfirmWebAuthn", mock.Anything, in.User.ID(), "cer", "", []byte(credential)).
				Return(mfaPkg.Factor{}, nil, tc.err).Once()

			_, err := r.HandlePostWebAuthn(t.Context(), in)
			requireRestError(t, err, tc.want)
		})
	}
}

func Test_Resource_HandleDeleteFactor(t *testing.T) {
	t.Run("removes a factor after a recent sign-in", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.DeleteFactorInput{AuthenticatedUser: caller(t, time.Minute, true), ID: types.NewIDV7Random()}

		m.mfa.On("DeleteFactor", mock.Anything, in.User.ID(), in.ID).Return(nil).Once()
		_, err := r.HandleDeleteFactor(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("an old sign-in must confirm it is the user first", func(t *testing.T) {
		r, _ := getInstance(t)
		in := mfa.DeleteFactorInput{AuthenticatedUser: caller(t, time.Hour, true), ID: types.NewIDV7Random()}

		_, err := r.HandleDeleteFactor(t.Context(), in)
		requireRestError(t, err, resterrors.RecentAuthRequired)
	})

	t.Run("a factor of someone else is not found", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.DeleteFactorInput{AuthenticatedUser: caller(t, time.Minute, true), ID: types.NewIDV7Random()}

		m.mfa.On("DeleteFactor", mock.Anything, in.User.ID(), in.ID).Return(mfaPkg.ErrNoSuchFactor).Once()
		_, err := r.HandleDeleteFactor(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})
}

func Test_Resource_HandlePostRecoveryCodes(t *testing.T) {
	t.Run("gives new codes after a recent sign-in", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostRecoveryCodesInput{AuthenticatedUser: caller(t, time.Minute, true)}

		m.mfa.On("NewRecoveryCodes", mock.Anything, in.User.ID()).Return([]string{"abcde-fghij"}, nil).Once()
		resp, err := r.HandlePostRecoveryCodes(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, mfa.RecoveryCodesOutput{RecoveryCodes: []string{"abcde-fghij"}}, resp.Response)
	})

	t.Run("a user without a factor gets none", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.PostRecoveryCodesInput{AuthenticatedUser: caller(t, time.Minute, true)}

		m.mfa.On("NewRecoveryCodes", mock.Anything, in.User.ID()).Return(nil, mfaPkg.ErrNoFactor).Once()
		_, err := r.HandlePostRecoveryCodes(t.Context(), in)
		requireRestError(t, err, resterrors.MfaNotSetUp)
	})

	t.Run("an old sign-in must confirm it is the user first", func(t *testing.T) {
		r, _ := getInstance(t)

		_, err := r.HandlePostRecoveryCodes(t.Context(),
			mfa.PostRecoveryCodesInput{AuthenticatedUser: caller(t, time.Hour, true)})
		requireRestError(t, err, resterrors.RecentAuthRequired)
	})
}

func Test_Resource_HandleDeleteTrustedBrowser(t *testing.T) {
	t.Run("forgets a browser without a recent sign-in", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.DeleteTrustedBrowserInput{AuthenticatedUser: caller(t, time.Hour, true), ID: types.NewIDV7Random()}

		m.mfa.On("DeleteTrustedBrowser", mock.Anything, in.User.ID(), in.ID).Return(nil).Once()
		_, err := r.HandleDeleteTrustedBrowser(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("a browser of someone else is not found", func(t *testing.T) {
		r, m := getInstance(t)
		in := mfa.DeleteTrustedBrowserInput{AuthenticatedUser: caller(t, time.Hour, true), ID: types.NewIDV7Random()}

		m.mfa.On("DeleteTrustedBrowser", mock.Anything, in.User.ID(), in.ID).Return(mfaPkg.ErrNoSuchBrowser).Once()
		_, err := r.HandleDeleteTrustedBrowser(t.Context(), in)
		requireRestError(t, err, resterrors.NotFound)
	})
}

func Test_Resource_HandleDeleteReset(t *testing.T) {
	t.Run("resets the user's factors as the admin", func(t *testing.T) {
		r, m := getInstance(t)
		var in mfa.DeleteResetInput
		in.AuthenticatedUser = caller(t, time.Hour, true)
		in.UserID = types.NewIDV7Random()

		m.mfa.On("Reset", mock.Anything, in.UserID, in.User.ID()).Return(nil).Once()
		_, err := r.HandleDeleteReset(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("fails when the reset fails", func(t *testing.T) {
		r, m := getInstance(t)
		var in mfa.DeleteResetInput
		in.AuthenticatedUser = caller(t, time.Hour, true)
		in.UserID = types.NewIDV7Random()

		m.mfa.On("Reset", mock.Anything, in.UserID, in.User.ID()).Return(errors.New("boom")).Once()
		_, err := r.HandleDeleteReset(t.Context(), in)
		require.Error(t, err)
	})
}

func requireRestError(t *testing.T, err error, want resterrors.ErrorType) {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "want a REST error, got %v", err)
	assert.Equal(t, want, restErr.Type)
}
