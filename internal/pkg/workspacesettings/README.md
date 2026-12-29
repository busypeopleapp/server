# workspacesettings

Typed settings that each workspace's admins can change (limits, feature switches), bounded by instance settings.

## Overview

Settings are declared in code with `Register`, typically from the `init()` of the package that uses them, then read per workspace with the typed getters. Only values that differ from their default are stored, in `workspaces_settings`, so changing a default in code applies to every workspace that did not customize it. A setting registered with `KeepDefault` also stores a value equal to its default, for readers that tell a default chosen on purpose from one never set (`Customized`), such as the time zone, or the integrations an admin turned off; only a `nil` value resets it.

There are three kinds:

| Kind     | Default type | Bounds                                                                                                                                                            |
|----------|--------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `int`    | `int64`      | `Min` (registered) to the current value of an instance setting (`CapCategory`, `CapKey`), or to a fixed `Max`, or the lower of both; multiples of `Step` when set |
| `bool`   | `bool`       | none; an instance bool setting (`CapCategory`, `CapKey`) can turn it off                                                                                          |
| `string` | `string`     | `Normalize` (registered): checks a value and gives its stored form; a stored value it refuses reads as the default                                                |

A string setting may carry a `Format` telling clients how to edit it: `FormatDomains` (`domains`) is a list of domain names separated by commas, `FormatTimeZone` (`timezone`) an IANA time zone. `List` gives it on each `Setting`.

A string setting may instead take only fixed `Values` ([`settings.Choice`](../settings/README.md): a value and a label registered with `settings.SETTING_VALUE_CONTEXT`), its default among them; it then needs no `Normalize` (one given still runs first). Other values are refused with `ErrInvalidValue`. `List` gives them on each `Setting` as `Values` (`settings.Option`, labels untranslated), for clients to offer: `general.default_locale` takes the available locales, labeled with their own names.

The cap is read on every access, so lowering it applies immediately: a stored value above the cap is read as the cap, and changes above it are refused. A bool setting capped by an instance bool setting reads as `false` while the instance one is off, and turning it on is refused with `ErrOffOnInstance`; its stored value is kept, as for a plan's feature.

## Plans

The workspace's [plan](../plans/README.md) bounds settings too (SaaS instances; a workspace without a plan, as on self-hosted instances, has everything):

- A bool setting registered with a `Feature` reads as `false` when the plan does not include that feature, wherever it is read, and turning it on is refused with `ErrNotInPlan`. Its stored value is kept, so it comes back once the plan includes the feature again.
- An int setting registered with a `PlanLimit` is capped by the lower of the instance cap and the plan's limit, when the plan sets one; a value above the plan's limit is refused with `ErrNotInPlan`.

`List` tells for each setting its `Feature`, whether it is `Available` and, when not, why (`UnavailableReason`: `plan` or `instance`, `UnavailablePlan` and `UnavailableInstance`), the plan's limit (`PlanMax`), and an int's `Step`.

### Plan changes

`Cuts(ctx, workspace, before, after)` lists the settings a plan or limit change turns off (a bool from `true` to `false`) or lowers (an int), comparing the effective values under two entitlements. Each `Cut` names the feature or limit it needs, and whether the workspace set its value (`Customized`). The [saas](../saas/README.md#plan-check) package uses it to check a plan before giving it. The module handles the broker messages `PlanUpdated` (for each workspace on the plan) and `WorkspacePlanChanged`: for each setting cut, it writes an admin log entry (`update` on subject `workspace`, no admin, metadata `setting`, `value`, `before` and `reason` `plan`), then publishes `WorkspaceSettingsCut` with the workspace admins, who are emailed by [mailing handlers](../mailing/handlers/README.md). Only settings that were actually on, or above the new limit, are reported; nothing stored changes.

## Registration

```go
const ChatsGroupMaxMembers workspacesettings.Key = "chats.group.max_members"

func init() {
    if err := workspacesettings.Register(workspacesettings.RegisterParams{
        Key:         ChatsGroupMaxMembers,
        Default:     int64(10),
        Min:         3,
        CapCategory: chatsCategory,             // an int64 instance setting
        CapKey:      chatsGroupMaxMembersCap,
        Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Group size"),
        Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "Maximum number of people in a group chat"),
        PlanLimit:   PlanLimitGroupMembers,     // optional: a registered plans.LimitKey
    }); err != nil {
        panic(err)
    }
}
```

A bool setting may name the `Feature` it needs instead (a registered `plans.Feature`). The feature or limit must be registered with the `plans` package before the setting.

Titles and descriptions use the instance settings' translation contexts, so they are extracted with them and translated when listed.

## Categories

Settings are grouped by category: the start of their key, up to the first dot (`chats.group.max_members` is in `chats`). A package declares its categories with `RegisterCategory` (key, title and description, translated with the `SETTING_CATEGORY_TITLE_CONTEXT` and `SETTING_CATEGORY_DESCRIPTION_CONTEXT` contexts) before its settings: registering a setting whose category is not registered fails. `Categories()` lists them in registration order, and each listed `Setting` carries its `Category`.

| Category    | Registered by                                                                                                                                         |
|-------------|-------------------------------------------------------------------------------------------------------------------------------------------------------|
| `workspace` | this package (`GeneralCategory`), with `workspace.default_locale`, `workspace.civility` and `workspace.nicknames`                                     |
| `workhours` | [workhours](../workhours/README.md)                                                                                                                   |
| `chats`     | [chats](../chats/README.md)                                                                                                                           |
| `calendars` | [calendars](../calendars/README.md)                                                                                                                   |
| `documents` | [documents](../documents/README.md)                                                                                                                   |
| `auth`      | this package (`AuthCategory`), with `auth.allowed_email_domains`; [mfa](../mfa/README.md#settings) adds `auth.mfa_required` and `auth.mfa_trust_days` |

## General settings

The package registers the general category, `workspace` (`GeneralCategory`), which other packages register settings in too (the time zone, by [workhours](../workhours/README.md); `workspace.custom_emoji_members`, by [customemoji](../customemoji/README.md)), and settings of its own:

| Key                                               | Kind   | Default | Description                                                                                                                                                                                                 |
|---------------------------------------------------|--------|---------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `workspace.default_locale` (`DefaultLocale`)      | string | `en_US` | Language of the accounts created when inviting people to the workspace; the inviting admin can pick another. An available locale code                                                                       |
| `workspace.civility` (`UseCivility`)              | bool   | `true`  | Members have a civility (`title`). Off, none can be set (`DisabledNameField`); the ones set are kept                                                                                                        |
| `workspace.nicknames` (`UseNicknames`)            | bool   | `true`  | Members have a nickname. Off, none can be set (`DisabledNameField`), and what the server writes (mails, digests, Pulse, calendar feeds, the onboarding profile step) leaves them out; the ones set are kept |
| `workspace.member_pictures` (`UseMemberPictures`) | bool   | `true`  | Members have a profile picture. Off, none can be set and none is shown (`MemberPicturesUsed`); the ones set are kept                                                                                        |

## Sign-in settings

The package registers the `auth` category (`AuthCategory`), for how members sign in and who can be a member:

| Key                                                  | Kind                     | Default | Description                                                                                                                                                                                                                                                |
|------------------------------------------------------|--------------------------|---------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `auth.allowed_email_domains` (`AllowedEmailDomains`) | string, format `domains` | empty   | The only email domains members may have; empty allows all. At most 100, stored lowercase, in ASCII (IDN as punycode), sorted and without duplicates; an invalid domain is refused. A domain matches exactly: `example.com` does not allow `eu.example.com` |

The domains restrict and need no proof (unlike [verified domains](../domains/README.md), which grant trust to an identity provider). They are checked by [workspaces](../workspaces/README.md) when adding a member, by `POST /sessions` once the credentials are valid, and by the [workspace middleware](../rest/middlewares/workspace/README.md) on every request of a session. Bots have no email and are never checked. Helpers:

| Function                | Description                                                                     |
|-------------------------|---------------------------------------------------------------------------------|
| `Instance.EmailDomains` | The domains a workspace allows, in their stored form; `nil` allows all          |
| `Instance.EmailAllowed` | Whether a workspace allows an email address                                     |
| `EmailDomainAllowed`    | Whether an email address is in a list of stored domains (no domains allows all) |
| `SplitDomains`          | Splits a stored `domains` value; `nil` when empty                               |
| `NormalizeDomain`       | A domain name lowercase, in ASCII (IDN as punycode); refuses what is not one    |
| `EmailDomain`           | The normalized domain of an email address                                       |

The sign-in methods a workspace allows (`auth.methods.*`) are registered by [signin](../signin/README.md#settings), the second factor's by [mfa](../mfa/README.md#settings).

## Handler

| Method         | Description                                                                                                                     |
|----------------|---------------------------------------------------------------------------------------------------------------------------------|
| `Int`          | Effective value of an int setting: stored or default, clamped between its minimum and the instance cap (and plan limit)         |
| `Bool`         | Effective value of a bool setting (`false` when the plan does not include its feature, or the instance turned its cap off)      |
| `MemberLocale` | The language to write to a member in: theirs, else the workspace's default, else `en_US`                                        |
| `String`       | Effective value of a string setting                                                                                             |
| `Customized`   | Whether the workspace set the setting, rather than reading its default                                                          |
| `List`         | Every registered setting with its effective value, default, bounds and last change, in registration order                       |
| `Set`          | Applies changes in one transaction after validating all of them; a value equal to the default, or `nil`, resets the setting     |
| `SetTx`        | `Set` in the caller's transaction, returning no settings; call `Forget` once it is committed                                    |
| `SetIfUnset`   | Sets a setting nobody ever set, in the caller's transaction, and answers its stored value, another one when it was set already  |
| `Preview`      | Validates changes as `Set` does and returns them in their stored form (a value equal to the default as a reset), saving nothing |
| `Forget`       | Drops the cached settings of a workspace                                                                                        |

Each change made by `Set`, `SetTx` or `SetIfUnset` (no actor) is written to the admin log (`update` on subject `workspace`, metadata `setting` and `value`, empty for a reset). The stored values of a workspace are cached for one minute; `Set` drops the cache entry. `SetTx` reads the plan only for a setting that depends on it, so it can set the others on a workspace created in the same transaction.

## Errors

| Error                    | Condition                                                                                                                                                                                                                                                                  |
|--------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `ErrUnknownSetting`      | The key is not registered                                                                                                                                                                                                                                                  |
| `ErrWrongKind`           | A getter of another kind than the setting's                                                                                                                                                                                                                                |
| `ErrInvalidValue`        | A value does not parse, an int is outside its bounds, or `Normalize` refuses a string                                                                                                                                                                                      |
| `ErrNotInPlan`           | `Set` turns on a setting whose feature the plan does not include, or goes above the plan's limit                                                                                                                                                                           |
| `ErrOffOnInstance`       | `Set` turns on a bool setting whose instance cap is off                                                                                                                                                                                                                    |
| `SettingError`           | Wraps the errors above in `Set` and `Preview`, with the key of the refused change                                                                                                                                                                                          |
| `ErrInvalidRegistration` | `Register` with a missing key or title, a wrong default type, an int without a cap or `Max`, an int default out of its bounds or off its `Step`, a string without `Normalize` or `Values` or with a default they refuse, `Values` that are not strings or on another kind, or a `Feature`/`PlanLimit` on the wrong kind or not registered |

## Dependencies

| Dependency                                     | Description                                            |
|------------------------------------------------|--------------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)          | Records each change                                    |
| [`Broker`](../broker/README.md)                | Receives plan changes, publishes the settings they cut |
| [`Plans`](../plans/README.md)                  | Reads the workspace's plan                             |
| [`Settings`](../settings/README.md)            | Reads the instance caps (int and bool)                 |
| [`cachestore.Storer`](../cachestore/README.md) | Caches each workspace's values                         |
| [`db.Handler`](../db/README.md)                | Database access                                        |
| `*zap.Logger`                                  | Structured logging                                     |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_workspacesettings_changes_...`).

| Metric  | Type    | Labels | Description                                         |
|---------|---------|--------|-----------------------------------------------------|
| `total` | counter | `key`  | Workspace settings changed or reset, by setting key |

## fx integration

```go
fx.New(
    workspacesettings.Module,
    // ...
)
```
