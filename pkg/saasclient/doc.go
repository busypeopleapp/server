// Package saasclient is the Go client of an instance's /saas routes, for the
// SaaS that sells the instance's workspaces: it puts the plans and the
// workspaces it sold, under its own identifiers, and reads their usage.
//
// Every call is signed with the SaaS's Ed25519 private key: a short-lived
// EdDSA JWT in the X-Saas-Token header, with the instance's address as its
// audience and a fresh id, as the instance requires. Every write is
// idempotent, so a call that failed or timed out can be sent again as is.
//
//	key, err := saasclient.ParsePrivateKey(os.Getenv("SAAS_PRIVATE_KEY"))
//	if err != nil {
//		return err
//	}
//	c := saasclient.New("https://api.example.com", "https://example.com", key, nil)
//	_, created, err := c.PutPlan(ctx, "pro-2026", saasclient.Plan{
//		Name:     "Pro",
//		Features: []string{"calls"},
//	})
//
// Errors the instance answers are [*APIError], which [errors.Is] matches
// with [ErrDisabled], [ErrNotFound], [ErrConflict], [ErrPlanQuota],
// [ErrIntegrationsOff], [ErrManifest], [ErrSetupFailed], [ErrInvalid] and
// [ErrUnauthorized].
package saasclient
