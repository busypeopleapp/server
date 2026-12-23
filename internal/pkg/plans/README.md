# plans

Domain package for plan management.

## Overview

Instance admins assign a plan to a workspace (SaaS); a workspace without one has no limit, as in self-hosted instances. Plans were called quotas until they were renamed: their usage limits are still the workspace's quotas, refused with `403 PlanQuota`.

The `plans` package provides CRUD operations for plans. Plans define limits on users, storage, messages, projects, documents, people in a call (`call_participants`) and hours of calls per calendar month, UTC (`call_hours`: the duration of a workspace's voice and video calls, whoever is in them), both enforced by chats and the SFU. A `null` limit means unlimited.

## Features and limits on settings

Plans also decide which workspace settings a workspace may use (see [`workspacesettings`](../workspacesettings/README.md)):

- **Features** gate bool settings. A package registers its features with `RegisterFeature` in its `init()` (`calendars` gates `calendars.enabled`, `calendars_sync` gates `calendars.sync`, `chats` gates the chat settings), and a setting names the feature it needs. A plan lists the features it includes (`plans_features`); a feature it leaves out turns its settings off at once, everywhere, keeping their stored values.
- **Limits** cap int settings. A package registers them with `RegisterLimit` (`group_members`, `message_length`, `message_files`, `sync_months` for chats). A plan sets a value for some of them (`plans_limits`); a limit it leaves out does not cap. `call_participants` is a limit too, read from the plan's own column (it is not a row of `plans_limits` and `Limits()` leaves it out).

A workspace without a plan, or whose plan was deleted, has every feature and no limit: self-hosted instances never assign plans. `Entitlements(ctx, workspace)` returns what a workspace's plan allows; the plan of a workspace is cached one minute (`workspace_plan:<id>`), and `ForgetWorkspace` drops it when another is assigned.

Instance admins delete a local plan with [`workspaces.DeletePlan`](../workspaces/README.md), which takes it off its workspaces first. The SaaS deletes its own with `Delete`, refused while workspaces have the plan.

When `Update` changes the features, limits or `call_participants` of a plan, it publishes `PlanUpdated` in its transaction, with what the plan allowed before and allows now (`Entitlements.Snapshot`, read back with `EntitlementsFromSnapshot`). Assigning another plan to a workspace publishes `WorkspacePlanChanged` likewise (see [workspaces](../workspaces/README.md)). The [workspace settings](../workspacesettings/README.md) module reports the settings these changes turn off or lower.

Titles and descriptions of features and limits are registered in English with `i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "...")` (and `SETTING_DESCRIPTION_CONTEXT`) so they are extracted for translation.

## SaaS management

A plan the [saas](../saas/README.md) package creates carries the identifier the SaaS manages it under (`plans.external_id`, unique, set with `CreateParams.ExternalID`, read with `ExternalID()`). Instance admins cannot change nor delete such a plan: the REST resource refuses it with `403 SaaSManaged`. They may still assign it to a local workspace.

## Handler Interface

| Method            | Description                                                                                                                           |
|-------------------|---------------------------------------------------------------------------------------------------------------------------------------|
| `Create`          | Creates a new plan, with its features, limits on settings and optional description                                                    |
| `Delete`          | Deletes a plan no workspace has, `ErrPlanInUse` otherwise                                                                             |
| `Forget`          | Drops a cached plan, once deleted in a caller's transaction                                                                           |
| `Entitlements`    | What a workspace's plan allows (everything without a plan)                                                                            |
| `GetByExternalID` | Retrieves the plan a SaaS manages under an external id, with its features and limits (not cached); `ErrNoSuchPlan` when there is none |
| `ForgetWorkspace` | Drops the cached plan of a workspace                                                                                                  |
| `Get`             | Retrieves a plan by ID, with its features and limits (cached, 10 min TTL)                                                             |
| `List`            | Returns a paginated list of plans with name filter, each with its count of workspaces (`Workspaces()`)                                |
| `WorkspacesCount` | How many workspaces a plan is assigned to, read live (not cached)                                                                     |
| `Update`          | Partially updates a plan (negative = remove limit; features replaced if given; empty description removes it)                          |

## Errors

| Error                    | Condition                                                                             |
|--------------------------|---------------------------------------------------------------------------------------|
| `ErrNoSuchPlan`          | Plan not found by ID                                                                  |
| `ErrNameAlreadyExists`   | Unique name constraint violated                                                       |
| `ErrPlanInUse`           | `Delete` of a plan workspaces have, deleted ones not purged yet included              |
| `ErrUsedExternalID`      | `CreateParams.ExternalID` is already another plan's (it was created at the same time) |
| `ErrUnknownFeature`      | A plan is given a feature no package registered                                       |
| `ErrUnknownLimit`        | A plan is given an unregistered limit, `call_participants`, or a negative value       |
| `ErrInvalidRegistration` | A feature or limit is registered twice, with a bad key or without a title             |

## Dependencies

| Dependency                                     | Description            |
|------------------------------------------------|------------------------|
| [`Broker`](../broker/README.md)                | Publishes plan changes |
| [`cachestore.Storer`](../cachestore/README.md) | Redis cache layer      |
| [`db.Handler`](../db/README.md)                | Database access        |
| `*zap.Logger`                                  | Structured logging     |

## fx integration

```go
fx.New(
    plans.Module,
    // ...
)
```
