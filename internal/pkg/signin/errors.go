package signin

import "errors"

// The errors a sign-in's redirect hands the web app, as its error
// parameter.
const (
	// ErrorAccessDenied: the user refused at the provider.
	ErrorAccessDenied = "access_denied"
	// ErrorUnknownAccount: no account matches the identity; with a verified
	// email, the user proved it, so saying so leaks nothing.
	ErrorUnknownAccount = "unknown_account"
	// ErrorAccountNotActivated: the account exists but its invitation is
	// not accepted yet; the identity proved the email, so saying so leaks
	// nothing, like [ErrorUnknownAccount]. Signing in never activates it:
	// the invitation's link does.
	ErrorAccountNotActivated = "account_not_activated"
	// ErrorMethodNotAllowed: the workspace or the instance does not offer
	// the provider.
	ErrorMethodNotAllowed = "method_not_allowed"
	// ErrorEmailNotVerified: the identity is not linked yet, and the
	// provider does not vouch for its email.
	ErrorEmailNotVerified = "email_not_verified"
	// ErrorEmailDomainNotAllowed: the account's email is outside the
	// workspace's allowed email domains.
	ErrorEmailDomainNotAllowed = "email_domain_not_allowed"
	// ErrorStateExpired: the sign-in took too long, was already used, or
	// started in another browser.
	ErrorStateExpired = "state_expired"
	// ErrorProviderError: the provider's answer could not be checked.
	ErrorProviderError = "provider_error"
	// ErrorIdentityTaken: linking an identity already linked to another
	// account.
	ErrorIdentityTaken = "identity_taken"
	// ErrorWrongAccount: the identity is not the one of the account
	// expected (re-authentication, activation).
	ErrorWrongAccount = "wrong_account"
	// ErrorDomainNotVerified: a workspace's identity provider signs in
	// only the accounts whose email is on a domain the workspace
	// verified.
	ErrorDomainNotVerified = "domain_not_verified"
)

var (
	// ErrInvalidCode is returned for an unknown, expired or used one-time
	// code, or one of another workspace or intent.
	ErrInvalidCode = errors.New("invalid sign-in code")
	// ErrNoSuchIdentity is returned for an identity the user does not
	// have.
	ErrNoSuchIdentity = errors.New("no such identity")
	// ErrLastMethod is returned when removing the user's last sign-in
	// method.
	ErrLastMethod = errors.New("the last sign-in method of the account")
	// ErrNotAllowed is returned when starting a sign-in with a provider the
	// workspace does not offer.
	ErrNotAllowed = errors.New("sign-in method not allowed")
)

// FlowError ends a sign-in at the provider with one of the Error* codes.
type FlowError struct {
	Code     string
	Provider string
	// redirect is the web app's callback of the sign-in's workspace, empty
	// when it is not known.
	redirect string
}

// Error implements error.
func (e *FlowError) Error() string {
	return "sign-in with " + e.Provider + ": " + e.Code
}

// Redirect is where the browser goes to show the error: the web app's
// callback in the sign-in's workspace, empty when it is not known.
func (e *FlowError) Redirect() string {
	return e.redirect
}
