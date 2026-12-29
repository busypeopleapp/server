# saas

Lets a SaaS sell the workspaces of an instance and manage them. Use it to build your own SaaS on BusyPeople: your website handles the customers, the prices and the payments, and drives your instances through an API.

## Overview

"The SaaS" here is any application that holds the private key an instance trusts: BusyPeople itself has no special role in it. It sells workspaces hosted on one or more BusyPeople instances. It never touches an instance's database: it calls the instance's [`/saas` routes](../rest/resources/saas/README.md), and this package does the work behind them. For each instance it manages, the SaaS:

- puts its **plans**, under its own identifiers (`plans.external_id`);
- puts the **workspaces** it sold, under its own identifiers (`workspaces.external_id`), with their plan, state and owner;
- puts **integrations** in these workspaces, without an admin having to add them;
- reads their **usage**, to bill and to enforce what it sold.

Plans and workspaces the SaaS manages are locked for instance admins (`403 SaaSManaged`): the SaaS is their only source. Local plans and workspaces, without an external id, are left alone. The `/saas` routes are disabled by default, as on every self-hosted instance: they answer `403 SaaSDisabled` until an instance admin sets the SaaS public keys and turns `saas.enabled` on. Turning it off again leaves what the SaaS manages in place, still locked for instance admins.

## Building your own SaaS

1. [Generate a key pair](#generating-a-key-pair). Keep the private key in your SaaS.
2. On the instance, set `saas.public_keys` to the public key, then turn on `saas.enabled`: in the instance settings, or in `INIT_SETTINGS` for an [unattended setup](../initialization/README.md#unattended).
3. Put your plans, with `PUT /saas/plans/{external_id}`.
4. When a customer buys a workspace, check its slug, put the workspace with its plan and owner, then send the owner to the invitation link of the answer.
5. Read the usage to bill it. When a customer stops paying, put the workspace again as `read_only` or `locked`, or delete it.

In Go, use the [`saasclient`](../../../pkg/saasclient/README.md) module. In another language, sign the tokens as described below and call the [routes](../rest/resources/saas/README.md), which the instance's OpenAPI document describes too.

## Authentication

The SaaS signs every call with an Ed25519 private key; the instance knows the public keys from the `saas.public_keys` instance setting. `Verify(ctx, token)` accepts an EdDSA JWT:

| Claim | Rule                                                                                                             |
|-------|------------------------------------------------------------------------------------------------------------------|
| `aud` | The instance: `<scheme>://<domain>` from the `common.app_domain` and insecure mode settings (a trailing `/` too) |
| `exp` | Required, at most `MaxTokenLifetime` (1 minute) ahead, with `TokenLeeway` (5 seconds) for clock drift            |
| `jti` | Required, at most 255 characters, used once                                                                      |

Used ids are recorded in the `saas_tokens` table until they expire (an insert removes the expired ones first), so a token cannot be replayed, even across replicas, and without Redis. `Enabled` tells whether `saas.enabled` is on and keys are set; `Verify` returns `ErrDisabled` otherwise, without looking at the token, and `ErrInvalidToken` (wrapping the reason) for any token it refuses.

## Settings

| Setting            | Type     | Description                                                                                                                                             |
|--------------------|----------|---------------------------------------------------------------------------------------------------------------------------------------------------------|
| `saas.enabled`     | `bool`   | Opens the `/saas` routes to the SaaS; refused while there is no public key. Off by default: an instance admin turns it on                               |
| `saas.public_keys` | `string` | Ed25519 public keys, as PEM blocks or the base64 of each 32 bytes key, separated by whitespace. Several keys allow a rotation. Empty: no SaaS (default) |

`ParsePublicKeys` reads the value; the setting's validator refuses anything it cannot parse (`ErrInvalidPublicKeys`).

### Generating a key pair

With OpenSSL 1.1.1 or later (macOS ships LibreSSL, which has no Ed25519: use Homebrew's `openssl`):

```sh
# The private key: it stays with the SaaS, which signs its tokens with it.
openssl genpkey -algorithm ed25519 -out saas_private.pem

# The public key, as a PEM block...
openssl pkey -in saas_private.pem -pubout -out saas_public.pem

# ...or as the base64 of its 32 bytes (the last 32 bytes of its DER form),
# easier to fit on one line in INIT_SETTINGS.
openssl pkey -in saas_private.pem -pubout -outform DER | tail -c 32 | base64
```

Either goes in `saas.public_keys`. The base64 of the whole DER form (it starts with `MCowBQYDK2VwAyEA`) is neither, and is refused. To rotate, set the old and new public keys together, switch the SaaS to the new private key, then remove the old public key.

## Plans

`PutPlan(ctx, externalID, spec)` creates the plan, or brings it to `spec`: a limit left out is unlimited, a feature or settings limit left out is not included, an empty description removes it. A plan already as `spec` is not written (no `PlanUpdated` event). It returns whether the plan was created. `DeletePlan` deletes it, `ErrPlanInUse` while workspaces have it; an unknown plan is not an error, so a call can be retried.

## Workspaces

`PutWorkspace(ctx, externalID, spec)` runs in one transaction:

1. resolves `spec.Plan`, an external id (`ErrUnknownPlan` when the SaaS did not put it first);
2. creates the workspace, or restores it if it was deleted and not purged yet (`workspaces.ErrRestoreTooLate` otherwise), then updates its name, slug, plan and state where they differ;
3. ensures its owner (see below).

It returns a `Managed` (the workspace, its plan's external id, its owner) and whether the workspace was created. `GetWorkspace` returns the same, deleted workspaces included. `DeleteWorkspace` deletes the workspace like an instance admin would: its members lose it at once, and it is purged after the `workspaces.purge_days` delay; an unknown workspace is not an error.

### Owner

`spec.Owner` is the buyer. The owner's account is found by email (trimmed, lowercased) or created without a password, with their names and locale, and made an admin of the workspace (`workspaces.owner` records it). Until the owner chooses a password, `Owner.InvitationLink` is the activation link (the same one-time token and path as the invitation mail, valid for the activation duration setting), and `Owner.InvitationExpiresAt` its expiry: the SaaS redirects the buyer to it right after the purchase. Naming another owner removes the previous one from the workspace if they never chose a password; one who did stays a member. An owner who [erases their data](../erasures/README.md) from the workspace is no longer its owner: `GetWorkspace` then gives none. A put naming them again adds them back as its admin, empty: the SaaS names another owner instead, unless they asked to come back.

### Integrations

`PutIntegration(ctx, externalID, manifestURL)` has an integration in place and set up in a workspace, without an admin's browser, and tells whether it was added; the work is in [integrations](../integrations/README.md#without-a-browser). It can be sent again safely: an integration that waits for its setup is set up, one that is active does not change, and one that an admin removed stays removed. An unknown or deleted workspace is `workspaces.ErrNoSuchWorkspace`. The manifest is approved as it is, with the scopes it asks for: only put integrations you trust, and that accept a setup by `POST` (the [Go SDK](../../../pkg/integration/README.md#setup) does).

### Plan check

`CheckPlan(ctx, externalID, plan)` tells what a workspace uses beyond a managed plan, before the SaaS gives it that plan; it changes nothing. A deleted workspace is `workspaces.ErrNoSuchWorkspace`, a plan not managed `ErrUnknownPlan`. It returns:

- `Excesses`, to reduce before the workspace fits: the quotas of users, storage, messages, projects and documents (counted as [`Usage`](#usage) counts them), the sign-in connections turned on when the plan leaves out `sso`, and the integrations in place when it leaves out `integrations` or has a lower limit;
- `Settings`, those the plan would turn off or lower, from [`workspacesettings.Cuts`](../workspacesettings/README.md#plan-changes). Nothing is lost: their values are kept. `Customized` tells those the workspace set from those at their default.

The hours of calls are left out: nobody can remove some, and they start again each month.

## Slugs

`CheckSlug(ctx, slug)` tells whether a new workspace could take a slug: `SlugFree`, `SlugTaken`, `SlugReserved` or `SlugInvalid` (see [`workspaces`](../workspaces/README.md#slug-rules)). It does not hold it: `PutWorkspace` can still return `workspaces.ErrUsedSlug`.

## Usage

`Usage(ctx)` reads, in two queries:

- for each managed workspace in use: its state, plan, seats (active members), storage bytes, messages, projects, documents (pages, the trash included) and call time in the current calendar month (UTC), counted as the plan quotas count them;
- for the instance: storage bytes, accounts, active accounts (a session used in the last `ActiveUserWindow`, 30 days), call time this month, and workspaces by state, plus the deleted ones waiting for the purge.

## Errors

| Error                  | Description                                                     |
|------------------------|-----------------------------------------------------------------|
| `ErrDisabled`          | `saas.enabled` is off, or no public key is set                  |
| `ErrInvalidToken`      | The token is missing, badly signed, expired, too long or reused |
| `ErrInvalidPublicKeys` | The `saas.public_keys` value cannot be parsed                   |
| `ErrPlanInUse`         | `DeletePlan` of a plan workspaces still have                    |
| `ErrUnknownPlan`       | `PutWorkspace`, `CheckPlan`: a plan the SaaS did not put        |

Errors of [plans](../plans/README.md), [workspaces](../workspaces/README.md) (`ErrUsedSlug`, `ErrUsedExternalID`, `ErrQuota`, ...) and [integrations](../integrations/README.md) (`ErrUnavailable`, `ErrLimit`, `ErrSetupFailed`, ...) are returned as they are.

## Dependencies

| Dependency                                            | Description                                                 |
|-------------------------------------------------------|-------------------------------------------------------------|
| [`Auth`](../auth/README.md)                           | Reads the owner's activation token                          |
| [`Integrations`](../integrations/README.md)           | Adds and sets up the integrations                           |
| [`Plans`](../plans/README.md)                         | Creates, updates and deletes the managed plans              |
| [`Settings`](../settings/README.md)                   | Reads the switch, public keys, app domain and insecure mode |
| [`Users`](../users/README.md)                         | Finds or creates the owners' accounts                       |
| [`Workspaces`](../workspaces/README.md)               | Creates, updates, deletes and restores managed workspaces   |
| [`WorkspaceSettings`](../workspacesettings/README.md) | Lists the settings a plan would cut                         |
| [`db.Handler`](../db/README.md)                       | Transactions, used tokens and usage queries                 |
| `*zap.Logger`                                         | Structured logging                                          |

## fx integration

```go
fx.New(
    saas.Module,
    // ...
)
```
