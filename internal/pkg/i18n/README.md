# i18n

Internationalization using gettext PO files with database overrides, pluralization, and Accept-Language matching.

## Overview

The `i18n` package provides locale-aware message translation following the gettext convention. Translations are loaded from embedded `.po` files at startup and can be overridden per-instance from the database. The package supports plural forms, translation contexts, and domains.

## Architecture

![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
I (fx module)
└── load() on start
    └── for each Locale
        └── locale.Load(ctx, querier)
            ├── Embedded PO files (locales/<code>/*.po)
            │   └── ParsePOFile() → Message{hash → translations}
            └── Database (i18n_messages table)
                └── InstanceTranslations override defaults

Locale (interface)
├── Accessors: Code, Language, Country, Flag, Name, ...
├── Get / GetC / GetN / GetD / GetCN / GetDC / GetDN / GetDCN
├── Errorf / ErrorfC / ErrorfN / ErrorfD / ...
└── getMessage(domain, context, msgID, plural)
    └── pickTranslation(instance > default > fallback msgID)

GetFromAcceptLanguage(header)
└── ParseAcceptLanguage → sorted []AcceptedLanguage
    └── match against available locales
```

</details>

## Translation resolution

When a translation is requested, the package resolves it in this order:

1. **Instance translations** (from database) — highest priority
2. **Default translations** (from embedded PO files)
3. **Fallback** — the original `msgid` (or `msgid_plural` when `n > 0`)

## Locale interface

| Method group        | Description                                                    |
|---------------------|----------------------------------------------------------------|
| `Get` / `GetC`      | Single message, optionally with context                        |
| `GetN` / `GetCN`    | Pluralized message, optionally with context                    |
| `GetD` / `GetDC`    | Single message with domain, optionally with context            |
| `GetDN` / `GetDCN`  | Pluralized message with domain, optionally with context        |
| `Errorf*`           | Same variants as `Get*`, returning `error` instead of `string` |
| `GeneralError`      | Standard "An error occurred" error                             |

All `Get*` / `Errorf*` methods accept variadic `vars ...any` for `fmt.Sprintf` / `fmt.Errorf` formatting.

### Examples

**Important:** All `msgid` arguments must be **static string literals** (never variables or constants) so that `xgettext` can extract them at build time.

```go
loc, _ := i18n.Get(repository.LocaleEnUS)

// Simple message
// @gettext: Welcome message shown on login
loc.Get("Welcome back!")

// Message with printf formatting
loc.Get("Hello %s, you have %d notifications", userName, count)

// Pluralized message — n selects the plural form
loc.GetN("You have %d item", "You have %d items", count, count)

// Message with context — disambiguates identical msgid strings
// (e.g. "Save" as a verb vs "Save" as a noun)
loc.GetC("menu action", "Save")

// Pluralized message with context
loc.GetCN("cart", "%d product selected", "%d products selected", count, count)

// Message in a specific domain (separate PO file)
loc.GetD("emails", "Your order has shipped")

// Domain + context
loc.GetDC("emails", "subject line", "Order confirmation")

// Domain + plural
loc.GetDN("emails", "%d new message", "%d new messages", count, count)

// Domain + context + plural (full variant)
loc.GetDCN("emails", "inbox", "%d unread", "%d unread", count, count)

// Error variants — same signatures, return error instead of string
err := loc.Errorf("invalid input: %s", field)
err = loc.ErrorfN("deleted %d record", "deleted %d records", count, count)

// Error wrapping with %w — works because Errorf uses fmt.Errorf
err = loc.Errorf("read failed: %w", cause)
errors.Is(err, cause) // true

// General error — standard "An error occurred" message
err = loc.GeneralError()
```

## PO file parsing

The `ParsePOFile` function parses standard gettext `.po` files and returns a `POFile` containing:

| Type            | Description                                                       |
|-----------------|-------------------------------------------------------------------|
| `POFile`        | Parsed file with `Header` and `Messages`                          |
| `POHeader`      | Map of header entries with canonical key lookup                   |
| `POHeaderEntry` | Raw value, simple values, and meta entries (e.g. `nplurals`)      |
| `POMessage`     | `MsgContext`, `MsgID`, `MsgIDPlural`, `MsgStr[]`                  |

Each PO file must contain a header with a `Plural-Forms` entry and an `X-BusyPeople-Domain` custom header.

## Accept-Language matching

| Function                        | Description                                                    |
|---------------------------------|----------------------------------------------------------------|
| `GetFromAcceptLanguage(header)` | Returns the best matching `Locale` for an HTTP header value    |
| `ParseAcceptLanguage(header)`   | Parses the header into sorted `[]AcceptedLanguage` by score    |

## Helpers

| Function                      | Description                                          |
|-------------------------------|------------------------------------------------------|
| `Get(code)`                   | Retrieve a locale by its `repository.Locale` code    |
| `All()`                       | List all available locales                           |
| `NewLocale(...)`              | Create a new locale (used in `locale.*.go` init)     |
| `GetPOFileForDomain(domain)`  | Returns the PO file name for a given domain          |

## fx integration

```go
fx.New(
    i18n.Module,
    // ...
)
```

The module loads all locale translations from embedded PO files and the database on `fx.Lifecycle` start.
