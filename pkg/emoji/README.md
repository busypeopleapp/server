# emoji

Validation of the emoji of reactions, and the form of custom emoji shortcodes, shared by chat messages (`internal/pkg/chats`) and comments (`internal/pkg/documents`), so both accept the same ones.

## Rules

- A reaction is one Unicode emoji: a pictograph, a flag (regional indicators or tag sequences) or a keycap, with its skin tones, variation selectors and zero-width joiners (`👍`, `👍🏽`, `🇫🇷`, `1️⃣`, `👨‍👩‍👧`).
- Exactly one: emoji joined by zero-width joiners are one (`👨‍👩‍👧`), emoji side by side are not (`👍👍`, `🇫🇷🇫🇷`, `1️⃣2️⃣`).
- At most 16 runes. Text and standard shortcodes (`:smile:`) are refused.
- A custom emoji is a reaction as `:shortcode:`, its shortcode 2 to 32 lowercase letters, digits, `_` or `-` (`Custom`). Whether the workspace has it is for the caller to check ([customemoji](../../internal/pkg/customemoji/README.md)).
- An item takes at most `MaxReactions` (50) distinct emoji.

## API

| Identifier                                | Description                                                                  |
|-------------------------------------------|------------------------------------------------------------------------------|
| `MaxReactions`                            | Distinct emoji an item can have as reactions (50)                            |
| `Valid(s string) bool`                    | Reports whether `s` is one emoji                                             |
| `ValidShortcode(s string) bool`           | Reports whether `s` has the form of a custom emoji shortcode, without colons |
| `Custom(s string) (string, bool)`         | The shortcode of a `:shortcode:` reaction                                    |
| `CustomReaction(shortcode string) string` | The reaction of a custom emoji, `:shortcode:`                                |
