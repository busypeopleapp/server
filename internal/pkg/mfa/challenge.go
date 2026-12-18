package mfa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"busypeople.tech/server/pkg/types"
)

// KindSkip passes an optional challenge without a factor.
const KindSkip = "skip"

// Challenge limits.
const (
	// ChallengeTTL is how long a challenge waits for its factor.
	ChallengeTTL = 5 * time.Minute
	// ChallengeAttempts is how many codes a challenge takes.
	ChallengeAttempts = 5
)

var (
	// ErrChallengeExpired is returned for an unknown or expired challenge.
	ErrChallengeExpired = errors.New("unknown or expired challenge")
	// ErrTooManyAttempts is returned once a challenge took all its
	// attempts: it is over.
	ErrTooManyAttempts = errors.New("too many attempts")
	// ErrSkipNotAllowed is returned when skipping a challenge that is not
	// optional.
	ErrSkipNotAllowed = errors.New("this second factor cannot be skipped")
)

// InvalidAttemptError is a wrong code given to a challenge that still
// takes AttemptsLeft more. It wraps [ErrInvalidCode].
type InvalidAttemptError struct {
	AttemptsLeft int
}

// Error implements error.
func (e *InvalidAttemptError) Error() string {
	return fmt.Sprintf("%s: %d attempts left", ErrInvalidCode, e.AttemptsLeft)
}

// Unwrap returns [ErrInvalidCode].
func (e *InvalidAttemptError) Unwrap() error { return ErrInvalidCode }

// Pending is a sign-in waiting for its second factor: the session it
// opens once passed.
type Pending struct {
	User      types.IDV7     `json:"user"`
	Workspace types.NullIDV7 `json:"workspace"`
	Long      bool           `json:"long"`
	Method    string         `json:"method"`
	// Optional lets the user skip the second factor (a social sign-in in a
	// workspace that does not require one).
	Optional bool `json:"optional"`
	// WebAuthn is the assertion asked of the user's security keys, kept
	// with the challenge; nil for a user without one.
	WebAuthn *webauthn.SessionData `json:"webauthn,omitempty"`
}

// Challenge is a second factor asked to finish a sign-in.
type Challenge struct {
	// Token identifies the challenge when answering it.
	Token        string
	Expires      time.Time
	AttemptsLeft int
	// Factors are the kinds the user can answer with (totp, webauthn,
	// recovery_code).
	Factors  []string
	Optional bool
	// WebAuthn is the `publicKey` object of navigator.credentials.get for
	// the user's security keys, in its W3C JSON form; nil without one.
	WebAuthn json.RawMessage
}

// StartChallenge asks the user of a pending sign-in for a second factor,
// for [ChallengeTTL].
func (i *Instance) StartChallenge(ctx context.Context, pending Pending) (Challenge, error) {
	kinds, err := i.userKinds(ctx, pending.User)
	if err != nil {
		return Challenge{}, err
	}
	left, err := i.RecoveryCodesLeft(ctx, pending.User)
	if err != nil {
		return Challenge{}, err
	}
	if left > 0 {
		kinds = append(kinds, KindRecoveryCode)
	}
	var options json.RawMessage
	if slices.Contains(kinds, KindWebAuthn) {
		var session *webauthn.SessionData
		if options, session, err = i.beginAssertion(ctx, pending.User, pending.Workspace); err != nil {
			return Challenge{}, err
		}
		pending.WebAuthn = session
	}
	token, err := randomToken()
	if err != nil {
		return Challenge{}, err
	}
	if err = i.store.Set(ctx, challengeKey(token), pending, ChallengeTTL); err != nil {
		return Challenge{}, fmt.Errorf("failed to keep the challenge: %w", err)
	}
	return Challenge{
		Token:        token,
		Expires:      time.Now().Add(ChallengeTTL),
		AttemptsLeft: ChallengeAttempts,
		Factors:      kinds,
		Optional:     pending.Optional,
		WebAuthn:     options,
	}, nil
}

// PassChallenge answers a challenge with a code of a kind (for
// [KindWebAuthn], the assertion, PublicKeyCredential in its W3C JSON form;
// or skips an optional one, [KindSkip]) and returns its pending sign-in
// once passed.
// A wrong code is an [*InvalidAttemptError] while attempts are left, then
// [ErrTooManyAttempts]; the challenge is over after a pass or its last
// attempt.
func (i *Instance) PassChallenge(ctx context.Context, token, kind, code string) (Pending, error) {
	var pending Pending
	if err := i.store.Get(ctx, challengeKey(token), &pending); err != nil {
		return Pending{}, ErrChallengeExpired
	}
	if kind == KindSkip {
		if !pending.Optional {
			return Pending{}, ErrSkipNotAllowed
		}
		i.endChallenge(ctx, token)
		pending.WebAuthn = nil
		return pending, nil
	}

	attempts := i.store.Incr(ctx, attemptsKey(token), ChallengeTTL)
	if attempts > ChallengeAttempts {
		i.endChallenge(ctx, token)
		return Pending{}, ErrTooManyAttempts
	}
	err := i.verifyChallenge(ctx, pending, kind, code)
	switch {
	case errors.Is(err, ErrInvalidCode) || errors.Is(err, ErrKindDisabled):
		left := ChallengeAttempts - int(attempts)
		if left <= 0 {
			i.endChallenge(ctx, token)
			return Pending{}, ErrTooManyAttempts
		}
		return Pending{}, &InvalidAttemptError{AttemptsLeft: left}
	case err != nil:
		return Pending{}, err
	}
	i.endChallenge(ctx, token)
	pending.WebAuthn = nil
	return pending, nil
}

// verifyChallenge checks the answer of a challenge: an assertion of the
// security keys it asked for, or a code.
func (i *Instance) verifyChallenge(ctx context.Context, pending Pending, kind, code string) error {
	if kind != KindWebAuthn {
		return i.Verify(ctx, pending.User, kind, code)
	}
	if pending.WebAuthn == nil {
		return ErrInvalidCode
	}
	return i.verifyAssertion(ctx, pending.User, pending.Workspace, *pending.WebAuthn, []byte(code))
}

func (i *Instance) endChallenge(ctx context.Context, token string) {
	i.store.Delete(ctx, challengeKey(token))
	i.store.Delete(ctx, attemptsKey(token))
}

func challengeKey(token string) string {
	return "mfa_challenge:" + hashToken(token)
}

func attemptsKey(token string) string {
	return "mfa_challenge_attempts:" + hashToken(token)
}
