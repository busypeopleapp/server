# xgettext

Extracts translatable strings from Go source code and generates `.pot` (Portable Object Template) files.

## What it does

Scans all Go files in the project and extracts strings passed to `i18n.Locale` methods (`Get`, `GetC`, `GetN`, `GetD`, `GetDC`, `GetDN`, `GetCN`, `GetDCN`, `Errorf`, `ErrorfC`, etc.). Also extracts `description` struct tags from REST input types.

Strings are grouped by translation domain and written to `locales/<domain>.pot`.

## Usage

```bash
go tool xgettext .
```

Or via the Makefile (which also runs `locales-update` afterward):

```bash
make i18n-update
```

## Special comments

| Comment                        | Description                                               |
|--------------------------------|-----------------------------------------------------------|
| `// @gettext: <text>`          | Adds a translator comment to the next extracted string    |
| `// @gettext-flags: <flags>`   | Adds flags (e.g. `c-format`) to the next extracted string |

## Static string literals requirement

All string arguments to `i18n.Locale` methods **must be static string literals** — never variables, constants, or expressions. xgettext parses source code statically (it reads the AST, not runtime values), so it can only extract strings that appear directly in the call.

Valid:

```go
// String literals — xgettext can extract these.
loc.Get("Welcome to the platform")
loc.GetC("settings", "Enable notifications")
loc.GetN("1 item", "%d items", count)
loc.GetD("emails", "Password reset")
```

Invalid:

```go
// Variable — xgettext cannot see the value at parse time.
msg := "Welcome to the platform"
loc.Get(msg)

// Constant — same problem, xgettext does not resolve const values.
const greeting = "Welcome to the platform"
loc.Get(greeting)

// Concatenation — not a single string literal.
loc.Get("Welcome to " + appName)

// fmt.Sprintf — the result is dynamic.
loc.Get(fmt.Sprintf("Welcome, %s", name))
```

If xgettext cannot extract a string, it will silently be missing from the `.pot` file and will never be sent to translators.
