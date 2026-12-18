# slugs

Generation and validation of the URL-friendly identifiers (slugs) of workspaces, projects and boards, so all three follow the same rules.

## Rules

- A slug is lowercase letters and digits, in words joined by single hyphens: `^[a-z0-9]+(-[a-z0-9]+)*$`.
- At most `MaxLength` (128) characters.
- Generated from a name: transliterated to ASCII (`Été` → `ete`), lowercased, words joined by hyphens, truncated to leave room for a `-N` suffix. A name with no usable character (only emoji, for instance) gives the caller's fallback (`workspace`, `project`, `board`).
- On collision, the first free `base-2`, `base-3`, ... is used.

## API

| Identifier                                      | Description                                                |
|-------------------------------------------------|------------------------------------------------------------|
| `MaxLength`                                     | Maximum slug length (128)                                  |
| `Valid(s string) bool`                          | Reports whether `s` is a valid slug                        |
| `Base(name, fallback string) string`            | Slug of a name, or `fallback` when the name yields nothing |
| `FirstFree(base string, taken []string) string` | `base`, or its first `-N` variant not in `taken`           |

`FirstFree` only needs the taken slugs equal to `base` or starting with `base-`: callers fetch them with one `slug = base OR slug LIKE base || '-%'` query, scoped as their uniqueness is (globally for workspaces, per workspace for projects, per project for boards). Slugs only hold `[a-z0-9-]`, so the `LIKE` needs no escaping.

Uniqueness itself is enforced by a unique index in each table; callers lock the parent row while picking a slug so two concurrent creations don't take the same one.

## Usage

```go
base := slugs.Base(params.Name, "project")
taken, err := q.SelectProjectSlugsLike(ctx, &repository.SelectProjectSlugsLikeParams{Workspace: ws, Base: base})
// ...
slug := slugs.FirstFree(base, taken)
```
