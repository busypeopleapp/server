# settings

Typed, encrypted, cached application settings backed by PostgreSQL.

## Overview

The `settings` package provides a centralized registry for application settings. Settings are declared in code with a typed default value and retrieved at runtime from the database (falling back to the default). Sensitive values are encrypted at rest with AES-256-GCM.

## Architecture

![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
RegisterCategory() ──► in-memory registry (map[Key]*Category)
Register() ──────────► Category.settings (map[Key]*Specs)
                              │
Typed getters ──────► getCached (cachestore) ──► PostgreSQL
Inspect/InspectAll/Search ► fetchRows (direct DB) ► PostgreSQL
                              │
                         AES-GCM encrypt/decrypt (sensitive only)
                              │
Set() ─tx─► UpsertSetting + broker.Publish (outbox) + adminlogs.Create ─commit─► cache invalidate
```

</details>

**Dependencies** (injected via `fx.Module`):
- [`db.Handler`](../db/README.md) — read/write database access
- [`cachestore.Storer`](../cachestore/README.md) — per-key TTL cache (1 min)
- [`broker.Handler`](../broker/README.md) — publishes `SettingUpdated` messages on changes
- [`adminlogs.Handler`](../adminlogs/README.md) — records an audit log entry on every change
- `SETTINGS_KEY` env var — base64-encoded 32-byte AES key for sensitive value encryption

## Registration

Settings are organized into **categories**. Both the category and the settings it contains must be registered before use, typically in an `init()` function.

### Category registration

Register a category first using `RegisterCategory`. Each category has a unique key, a title, and an optional description:

```go
const MyModuleCategory settings.Key = "mymodule"

func init() {
    if err := settings.RegisterCategory(settings.CategoryRegisterParams{
        Key:         MyModuleCategory,
        Title:       i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "My Module"),
        Description: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT, "Settings for my module"),
    }); err != nil {
        panic(err)
    }
}
```

**`CategoryRegisterParams` fields:**

| Field         | Type     | Required | Validation                    | Description                                                         |
|---------------|----------|----------|-------------------------------|---------------------------------------------------------------------|
| `Key`         | `Key`    | yes      | custom `setting_category_key` | The category key (no dots, see [Key format](#key-format)).          |
| `Title`       | `string` | yes      | required, 3–64 chars          | Short, human-readable and translatable title shown in the admin UI. |
| `Description` | `string` | no       | not only whitespace           | Human-readable and translatable description shown in the admin UI.  |

### Setting registration

Define keys as typed constants with a comment indicating the setting type, and register them under a category:

```go
const (
    // MyModuleFeatureEnabled enables the feature.
    // Setting type: bool.
    MyModuleFeatureEnabled settings.Key = "feature_enabled"
    // MyModuleAPIToken is the API token for the external service.
    // Setting type: string.
    MyModuleAPIToken settings.Key = "api_token"
)

func init() {
    // ... RegisterCategory above ...

    if err := settings.Register(
        settings.RegisterParams{
            Key:         MyModuleFeatureEnabled,
            Category:    MyModuleCategory,
            Default:     false,
            Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Feature toggle"),
            Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "Enable the feature"),
        },
        settings.RegisterParams{
            Key:         MyModuleAPIToken,
            Category:    MyModuleCategory,
            Default:     "",
            Sensitive:   true,
            Title:       i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "API token"),
            Description: i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "API token for external service"),
            Warning:     i18n.DefaultLocale.GetC(settings.SETTING_WARNING_CONTEXT, "Changing this will disconnect integrations"),
        },
    ); err != nil {
        panic(err)
    }
}
```

**Key constant conventions:**
- Use `const` (not `var`) with the explicit type `settings.Key`
- Add a `// Setting type: <type>.` comment to each constant
- Use the constant everywhere (registration, typed getters, validators) — never use string literals as keys
- Export the constant if it is used outside the package

**`RegisterParams` fields:**

| Field         | Type       | Required | Validation                                                         | Description                                                                                                                  |
|---------------|------------|----------|--------------------------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------|
| `Key`         | `Key`      | yes      | custom `setting_key` (Valid())                                     | The setting key (see [Key format](#key-format)).                                                                             |
| `Category`    | `Key`      | yes      | custom `setting_key` (Valid())                                     | The category key this setting belongs to (must be registered first).                                                         |
| `Default`     | `any`      | yes      | —                                                                  | Default value. Its concrete type determines the setting type (bool, string, int, duration, etc.).                            |
| `Title`       | `string`   | yes      | required, 3–64 chars                                               | Short, human-readable and translatable title shown in the admin UI.                                                          |
| `Description` | `string`   | no       | not only whitespace                                                | Human-readable and translatable description shown in the admin UI.                                                           |
| `Warning`     | `string`   | no       | not only whitespace                                                | Human-readable and translatable warning message shown in the admin UI to caution about side-effects of changing the setting. |
| `Sensitive`   | `bool`     | no       | exclusive with `Public`                                            | Marks the value as sensitive (passwords, tokens). Encrypted at rest, only revealed to instance admins and in code.           |
| `Public`      | `bool`     | no       | exclusive with `Sensitive`                                         | Marks the setting as publicly readable (no authentication required).                                                         |
| `Multiline`   | `bool`     | no       | —                                                                  | Tells the admin UI to edit a string value in a multi-line field (a PEM key, for example).                                    |
| `Min`         | `any`      | no       | of `Default`'s type, a number, duration or time; at most `Default` | Lowest value `Set` accepts; given to clients.                                                                                |
| `Max`         | `any`      | no       | as `Min`, at least `Default` and `Min`                             | Highest value `Set` accepts; given to clients.                                                                               |
| `Values`      | `[]Choice` | no       | of `Default`'s type, `Default` among them                          | The only values `Set` accepts, each with a translatable `Label`; given to clients to offer.                                  |
| `Validator`   | `func`     | no       | —                                                                  | Called before persisting a new value. Receives `(ctx, Handler, value)` and returns an error to reject the change.            |

`Title` must use `i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "<static literal>")`, `Description` must use `i18n.DefaultLocale.GetC(settings.SETTING_DESCRIPTION_CONTEXT, "<static literal>")`, `Warning` must use `i18n.DefaultLocale.GetC(settings.SETTING_WARNING_CONTEXT, "<static literal>")`, and a `Choice` label `i18n.DefaultLocale.GetC(settings.SETTING_VALUE_CONTEXT, "<static literal>")` (a label that is a name, such as a language's own, may stay untranslated) so that xgettext can extract the strings for translation. Category titles and descriptions similarly use `SETTING_CATEGORY_TITLE_CONTEXT` and `SETTING_CATEGORY_DESCRIPTION_CONTEXT`. All five constants are registered in xgettext's `allowedConstants` so it resolves their values at extraction time.

Validation is performed by `go-playground/validator/v10` with three custom validators: `setting_key` (delegates to `Key.Valid()`), `setting_category_key` (delegates to `Key.Valid()` and rejects dots), and `not_only_spaces` (rejects whitespace-only strings). Invalid specs return `ErrInvalidSpec`, as do a `Min`, `Max` or `Values` that do not fit `Default`.

Prefer `Min`, `Max` and `Values` to a `Validator` for bounds and fixed choices: clients learn them (completion, pickers, inline checks) where a `Validator` stays opaque. `Specs.Lowest()` and `Specs.Highest()` give the bounds and `Specs.Options()` the values, in the string form of `Setting.Value` (a duration in nanoseconds), for outputs.

## Common settings

The `common` category (`CommonCategory`) holds the instance-wide settings this package declares:

| Key                                           | Type   | Default                  | Public | Description                                                                                                                                                                                                                                                        |
|-----------------------------------------------|--------|--------------------------|--------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `common.insecure_mode` (`CommonInsecureMode`) | bool   | `false`                  | yes    | Use insecure protocols (HTTP, no TLS) in the links the server builds                                                                                                                                                                                               |
| `common.app_domain` (`CommonAppDomain`)       | string | `busypeople.app`         | yes    | Domain of the application; workspaces are served at `<slug>.<domain>`, the instance admin UI at `admin.<domain>`                                                                                                                                                   |
| `admin_contact` (`CommonAdminContact`)        | string | empty                    | no     | How workspace admins reach the instance administrators (email, phone, anything; at most 500 characters). Empty, no contact is given. Shown to workspace admins only, by `GET /workspaces/settings` ([workspaces resource](../rest/resources/workspaces/README.md)) |
| `root_redirect` (`CommonRootRedirect`)        | string | `https://busypeople.app` | yes    | Where the web app sends the visitors of the bare domain `<domain>` (an absolute http or https URL)                                                                                                                                                                 |

The first two keys predate relative keys and are written in full, so they are stored as `common.common.<key>`; new keys are relative to their category, stored as `common.<key>`. Other packages add settings to the category too, such as the API documentation switches of [rest](../rest/README.md).

## Key format

Keys are lowercase identifiers: `a-z`, `0-9`, `_`, and `.` (no consecutive dots). Length: 3-255 characters. Setting keys follow this format. **Category keys additionally must not contain dots**, so that the composite key `<category>.<key>` can be reliably split on the first dot. The composite key is used internally for database and cache storage.

```
app_domain              ✓
smtp.address            ✓
myModule.Key            ✗ (uppercase)
a..b                    ✗ (consecutive dots)
```

## Typed getters (recommended)

**Use typed getters for reading settings in application code.** They are cached, type-safe, and return parsed Go values directly. All typed getters take `(ctx, category, key Key, forceRefresh ...bool)` as parameters.

| Method              | Return type      |
|---------------------|------------------|
| `GetBool`           | `bool`           |
| `GetString`         | `string`         |
| `GetInt8/16/32/64`  | `intN`           |
| `GetUint8/16/32/64` | `uintN`          |
| `GetFloat32/64`     | `floatN`         |
| `GetDuration`       | `time.Duration`  |
| `GetTime`           | `time.Time`      |
| `GetIDV7`           | `types.IDV7`     |
| `GetNullIDV7`       | `types.NullIDV7` |

## Inspect / InspectAll / Search (settings REST API)

These methods are intended for the settings REST routes. They return full `Setting` structs with metadata (last edited) and hit the database directly (no cache). **Do not use them to read setting values in application code — use typed getters instead.**

Results from `InspectAll`, `Search`, and `Public` are grouped by category key (`map[Key][]*Setting`).

- **`Inspect(ctx, category, key, forceGetValue...)`** — returns a single `*Setting` (nil if unknown). Sensitive values are omitted unless `forceGetValue` is true.
- **`InspectAll(ctx, onlyModified, forceGetValue...)`** — returns all settings grouped by category in a single bulk DB query. When `onlyModified` is true, only settings that have a row in the `settings` table are returned. A row only exists when `Set` was explicitly called, so presence in the table is the "this setting was modified" signal.
- **`Search(ctx, loc, categories, text, onlyModified, offset, limit)`** — paginated, filtered list grouped by category. Filters by category list, text substring (matched case-insensitively against key, localized/english title, localized/english description), and modification status. Also returns a `map[Key]int64` with the total count of matching settings per category (before pagination).
- **`Public(ctx)`** — get all public settings grouped by category.
- **`SplitKey(composite)`** — splits a composite `"category.key"` into its category and key parts. Returns `ErrInvalidKey` if the format is invalid.

All methods populate `LastEdited` (`*time.Time`) from the database row when present. `LastEdited` maps to the `updated_at` column (nil when NULL). Both fields are zero/nil when the setting has never been explicitly set.

## Set

```go
err := handler.Set(ctx, MyModuleCategory, MyModuleFeatureEnabled, true)
```

- Validates the value type matches the registered type.
- Refuses a value below `Min` or above `Max` (`ErrOutOfRange`), or none of `Values` (`ErrNotAChoice`), both wrapped in `ErrInvalidValue`.
- Runs the optional `Validator` function.
- If the value equals the default, the database row's `value` is set to **NULL**.
- Otherwise, encrypts (if sensitive) and upserts with the new value.
- The upsert, the `SettingUpdated` broker publish (outbox-backed) and the
  `adminlogs.Create` audit entry all run inside a **single database
  transaction** — any failure rolls the whole change back so observers and the
  audit log can never drift from the persisted setting. Both name the setting by
  its full key, `<category>.<key>` (e.g. `metrics.enabled`): consumers on
  `ChannelSettings` filter on their category's prefix. The audit entry's
  metadata gives the new `value`; a sensitive setting's never appears, only
  `sensitive: true`.
- After a successful commit, the per-setting and `publics` cache entries are
  invalidated.

## Sensitive values

Settings marked `Sensitive: true` are encrypted with AES-256-GCM before storage. The encryption key is provided via the `SETTINGS_KEY` environment variable (base64-encoded, 32 bytes).

Storage format: `base64(nonce || ciphertext || tag)`.

Sensitive values are hidden from `Inspect` and `InspectAll` unless explicitly requested with `forceGetValue: true`.

## Validators

Built-in validators:

- `ValidatorStringNotEmpty` — rejects empty strings.
- `ValidatorStringNotOnlySpaces` — rejects strings that are empty or whitespace-only.

Custom validators receive `(ctx, Handler, value)` and return an error to reject.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_settings_changes_...`).

| Metric  | Type    | Labels     | Description                            |
|---------|---------|------------|----------------------------------------|
| `total` | counter | `category` | Settings changed, by settings category |

## fx integration

```go
fx.New(
    settings.Module,
    // ...
)
```

The module provides a `Handler` interface and requires `SETTINGS_KEY` to be set.
