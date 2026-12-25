---
name: docs-links
description: How this server links to the user documentation (docs.busypeople.app), whose pages live in the busypeopleapp/docs repository. Covers checking that a page exists there, in every language of the documentation, before linking to it, and where the links of the mails are. Use when adding or changing a mail, a link to docs.busypeople.app or internal/pkg/mailing/mails/docs.go, or when a page of the documentation is removed, renamed or moved.
---

# Links to the documentation

The pages are in another repository, [`busypeopleapp/docs`](https://github.com/busypeopleapp/docs). No check here fails when a link is wrong: its readers get a "not found" page.

## Where the links are

Every mail has a `Help` link to the page about what it says. They are all in [`internal/pkg/mailing/mails/docs.go`](../../internal/pkg/mailing/mails/docs.go), one function per page, which gives the page's path without the language: `start/activate-your-account`. `docsLink` adds the reader's language, or English when the documentation is not written in it: when `docs` gains a language, add it there. Never write such an address elsewhere in the mails.

Instance admins can turn these links off (`mailing.help_links`): the mail must make sense without its own.

A new mail needs a `Help` too, and a line in `Test_Help` (`docs_test.go`).

## Before adding or changing a link

1. Check that the page exists on the site, since released servers link to it, in every language of the documentation: the `locales` of `astro.config.mjs` in `docs`. With today's:

   ```sh
   for l in en fr; do curl -s -o /dev/null -w "%{http_code} $l\n" "https://docs.busypeople.app/$l/start/activate-your-account/"; done
   ```

   All must answer `200`.
2. Read the page: it must help the person who gets the mail, not the one who caused it.
3. A page that is missing, or not online yet, comes first: write it in `docs`, and link to it once it is published.
4. Don't link to a heading (`#...`): it is not the same in each language.
5. Say in the pull request which pages you checked, and tick its box only once this is done.

## When a page is removed, renamed or moved

The `write-a-page` skill of `docs` asks to look here first. Change its path in `docs.go` and in `Test_Help`, to a page already online. Mails already sent, and instances not updated yet, keep the old address: it must redirect to the new page.
