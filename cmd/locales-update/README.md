# locales-update

Merges updated `.pot` template files into existing `.po` translation files for all supported locales.

## What it does

1. Reads all `.pot` files from the locales directory.
2. Extracts the `X-BusyPeople-Domain` header to identify each translation domain.
3. For each supported locale:
   - **New translations**: runs `msginit` to initialize the `.po` file from the `.pot` template.
   - **Existing translations**: runs `msgmerge` to merge new/changed strings into the `.po` file.
   - **Cleanup**, after either: `msgattrib --clear-fuzzy --empty` empties the entries `msgmerge` still marks fuzzy (a text turned plural, for example), which gettext would otherwise serve as translations; they are then translated for real. In the source locale's catalog (`en_US`, the default locale), `msgfilter --keep-header` empties the translations identical to their source text (`msgid`, or `msgid_plural` for plural forms): `msginit` fills it with the source texts, which would hide later source changes. Translations that differ are kept as deliberate overrides. An emptied plural form falls back to its source text, so a plural entry may keep only the forms it overrides. Running the tool again changes nothing.

## Prerequisites

Requires GNU gettext tools (`msginit`, `msgmerge`, `msgattrib`, `msgfilter`) on the system PATH.

**macOS** (via Homebrew):

```bash
brew install gettext
```

**Debian / Ubuntu**:

```bash
sudo apt-get install gettext
```

**Fedora / RHEL**:

```bash
sudo dnf install gettext
```

## Usage

```bash
go tool locales-update locales
```

Or via the Makefile (which also runs `xgettext` first):

```bash
make i18n-update
```
