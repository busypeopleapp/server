---
name: i18n
description: Translations in this Go server. Covers gettext catalogs in locales/, i18n.Locale calls, xgettext extraction, make i18n-update, how the BusyPeople product name is written, and completing French translations. Use when adding or changing any user-facing or translatable string (error messages, route descriptions, mails), when locales/*.po or *.pot files change, or when asked to update translations.
---

# i18n

## Static literals only

`i18n.Locale` methods (`Get`, `GetC`, `GetN`, `GetD`, ...) MUST always receive **static string literals**, never variables or constants. xgettext parses the source statically to extract translatable strings, so anything else is silently missing from the catalogs.

## Product name

The product is written **BusyPeople** (one word, two capitals) in every mail, message, error, description and translation, in every language. Never "busypeople", "Busypeople" or "Busy People". Identifiers, domains and technical names (module paths, DB names, container names) are not user-facing and keep their lowercase form.

## Catalogs

- Catalogs live in `locales/`: one `.pot` template per domain (`default`, `documentation`, `mails`, `test_domain`) and `.po` files per locale (`en_US`, `fr_FR`).
- Route `description:` tags and REST error messages are translatable too. They land in the `documentation` and `default` domains.
- Error messages are translated in the `REST_ERRORS_CONTEXT` context.

## Updating

1. Run `make i18n-update` after adding or changing translatable strings. It refreshes the `.pot` files and merges them into every `.po`.
2. Fill every new or changed `msgstr` in `locales/fr_FR/*.po`. Keep French typography: a space before `:`, `;`, `?` and `!`, and `’` for apostrophes.
3. Check that nothing is left untranslated or fuzzy:
   ```sh
   for f in locales/fr_FR/*.po; do msgfmt --statistics -o /dev/null "$f"; done
   ```
   Run `msgfmt` once per file. Passing several files at once reports false "duplicate message" errors across domains.
