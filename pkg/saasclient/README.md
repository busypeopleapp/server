# saasclient

The Go client of an instance's [`/saas` routes](../../internal/pkg/rest/resources/saas/README.md), to build a SaaS that sells workspaces of your instances (see [Building your own SaaS](../../internal/pkg/saas/README.md#building-your-own-saas)). It is a Go module of its own, `busypeople.tech/server/pkg/saasclient`, tagged `pkg/saasclient/vX.Y.Z`: it imports only the standard library, so the SaaS pulls none of the server's dependencies.

```sh
go get busypeople.tech/server/pkg/saasclient
```

## Usage

```go
key, err := saasclient.ParsePrivateKey(os.Getenv("SAAS_PRIVATE_KEY"))
if err != nil {
	return err
}
// The API's address, then the instance's: its common.app_domain setting
// with its scheme, the audience of the tokens.
c := saasclient.New("https://api.example.com", "https://example.com", key, &http.Client{Timeout: 30 * time.Second})

_, _, err = c.PutPlan(ctx, "pro-2026", saasclient.Plan{
	Name:     "Pro",
	Storage:  new(int64(100 << 30)),
	Features: []string{"calls"},
})
ws, created, err := c.PutWorkspace(ctx, "ws-42", saasclient.Workspace{
	Name:  "Acme",
	Slug:  "acme",
	Plan:  new("pro-2026"),
	State: saasclient.Active,
	Owner: saasclient.Owner{Email: "ann@acme.test", FirstName: "Ann", LastName: "Lee"},
})
// Until the owner chose a password, ws.Owner.InvitationLink is where to send them.
```

| Call              | Route                                            | Returns                                                    |
|-------------------|--------------------------------------------------|------------------------------------------------------------|
| `PutPlan`         | `PUT /saas/plans/{external_id}`                  | The plan on the instance, and whether it was created       |
| `DeletePlan`      | `DELETE /saas/plans/{external_id}`               | Nothing; an unknown plan is not an error                   |
| `PutWorkspace`    | `PUT /saas/workspaces/{external_id}`             | The workspace on the instance, and whether it was created  |
| `GetWorkspace`    | `GET /saas/workspaces/{external_id}`             | The workspace, deleted or not                              |
| `DeleteWorkspace` | `DELETE /saas/workspaces/{external_id}`          | Nothing; an unknown workspace is not an error              |
| `CheckPlan`       | `POST /saas/workspaces/{external_id}/plan-check` | What the workspace uses beyond a plan, before giving it    |
| `CheckSlug`       | `GET /saas/slugs/{slug}`                         | Whether a new workspace could take the slug                |
| `Usage`           | `GET /saas/usage`                                | What the managed workspaces use, and the instance's totals |

A put sends the whole plan or workspace: a quota left out is unlimited, a feature or limit left out is not included. Every write is idempotent: a call that failed or timed out can be sent again as is.

## Tokens

Each call carries a new token in `X-Saas-Token`: an EdDSA JWT signed with the SaaS's Ed25519 private key, with the instance's address as `aud`, `exp` `TokenLifetime` (50 seconds) ahead, below the instance's one minute, and a random `jti`, which the instance accepts once.

`ParsePrivateKey` reads the key as `openssl genpkey -algorithm ed25519` writes it (a PEM `PRIVATE KEY` block), or the base64 of its 32 bytes seed or 64 bytes key. `PublicKey` gives the base64 of its public key, a form the instance's `saas.public_keys` setting takes ([generating a key pair](../../internal/pkg/saas/README.md#generating-a-key-pair)).

## Errors

An answer of 400 or more is an `*APIError` (`Status`, `Type`, `Message`, `Details`, `Fields`), which `errors.Is` matches with:

| Error             | Answer                                                                                                             |
|-------------------|--------------------------------------------------------------------------------------------------------------------|
| `ErrDisabled`     | `403 SaaSDisabled`: the instance's `saas.enabled` setting is off, an instance admin must turn it on                |
| `ErrNotFound`     | `404`: no such workspace (an instance older than `saas.enabled` answers it without `saas.public_keys` too)         |
| `ErrConflict`     | `409`: a plan's name or a workspace's slug is taken, a plan still has workspaces, a workspace deleted too long ago |
| `ErrPlanQuota`    | `403 PlanQuota`: the plan has no room for the owner                                                                |
| `ErrInvalid`      | `422`: an invalid field (`Fields`), such as a slug, an owner's name, or a plan not put first                       |
| `ErrUnauthorized` | `401`: the instance refused the token (an unknown key, the wrong audience, a clock too far off)                    |

## Tests

`make sdk-test` runs its tests with the other SDK's; they check each token as the instance does (signature, algorithm, audience, lifetime, single use) against a fake instance.
