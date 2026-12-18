# labels

Labels of tasks and pages: a **category** and one of its **values**, written `category::value` (as GitLab's scoped labels), and the **filter language** selecting items by their labels.

## Scopes

| Scope               | Built with              | Labels                    |
|---------------------|-------------------------|---------------------------|
| A project           | `ProjectScope(project)` | its tasks                 |
| A project group     | `GroupScope(group)`     | the tasks of its projects |
| A workspace's pages | `PagesScope(workspace)` | its pages                 |

A project's and a group's categories are found by the project or the group alone; they take its workspace when created. A category belongs to one scope only (`labels_keys.project` or `labels_keys.project_group`, never both; neither for pages). `Category.Scope` says which.

A project's scope **reads** its own categories and its group's: `Categories`, `Category`, `Filter`, `SetTaskLabels` and `ProjectCounts` see both, the group found in SQL from the project at the time of the read. It **changes** only its own: changing a category of its group, or adding, changing or deleting one of its values, through the project's scope is a `*ManagedByGroupError` (`ErrCategoryManagedByGroup`, with the group); the group's categories change in `GroupScope`. A group's categories are deleted with it.

Callers check who may manage categories and set labels; this package checks that everything belongs to the scope it is given (`ErrNoSuchCategory`, `ErrNoSuchValue` otherwise).

## Model

| Field (category) | Rules                                                                                      |
|------------------|--------------------------------------------------------------------------------------------|
| `Name`           | Required, unique in the scope whatever its case (see [Names](#names))                      |
| `Short`          | Optional short name for tight places, 1 to 5 characters, unique in the scope; display only |
| `Description`    | Optional, up to 1024 characters                                                            |
| `Color`          | `#rrggbb`, grey (`#6b7280`) by default                                                     |
| `Priority`       | 0 (shown first) to 5 (last), 3 by default; ties ordered by name                            |
| `Multiple`       | Whether an item may have several of its values; off by default                             |

Values have the same `Name`, `Short`, `Description` and `Color` fields (names and short names unique in their category), and a `Position`: their order in the category, from 0. Moving a value shifts the values in between; deleting one closes the gap.

Categories come by priority then name, values by position, and an item's labels in that same order.

Turning `Multiple` off while an item has several values of the category is `ErrSeveralValues`. Setting two values of a single-value category on an item is `ErrSingleValue`, checked in Go and by a database trigger (`labels_single_value`) that reads the category `FOR SHARE`, so it cannot race with turning `Multiple` off. An item has at most 50 labels.

## Names

Categories and values alike: 1 to 16 characters, trimmed and NFC-normalized. Characters are Unicode code points (Go runes) counted after normalization, so a combining mark counts as one (`हिंदी` is 5) and a decomposed `é` as one:

- letters of any language, digits, `-`, `_`, `.`;
- combining marks after the first character (`हिंदी`, `น้ำ`);
- starting with a letter or a digit;
- no spaces, colons, quotes, brackets, parentheses, commas, `*` or `!`.

`NormalizeName` and `NormalizeShort` (5 characters) apply them. Filters and labels are therefore never quoted.

The database keeps category names and short names unique in each scope (`labels_keys_name_unique`, `labels_keys_short_unique`). A project's and its group's are unique together too, so that `category::value` stays unambiguous in the project: creating a category, or renaming one (name or short name), in a project checks its group's, and in a group checks each of its projects'. The check is in Go, under locks taken before the category's own: the project `FOR KEY SHARE` (a move locks it `FOR UPDATE`), then the group row `FOR NO KEY UPDATE`. Both sides answer `ErrUsedName` or `ErrUsedShort`, as within a scope.

## Filter language

```
expr   := or
or     := and ("or" and)*
and    := not ("and" not)*
not    := "not" not | atom
atom   := "(" expr ")" | term
term   := category "::" value
        | category "::" "*"
        | category "::" "!*"
        | category "::" "[" values "]"
        | category "::" "![" values "]"
values := value ("," value)*
```

| Term                  | Matches items where...                     |
|-----------------------|------------------------------------------|
| `category::v1`        | the category has value v1                |
| `category::*`         | the category has any value               |
| `category::!*`        | the category has no value                |
| `category::[v1, v2]`  | the category has v1 or v2                |
| `category::![v1, v2]` | the category is set, with none of v1, v2 |

- `not` binds tightest, then `and`, then `or`. Keywords and names are case-insensitive.
- `and`, `or` and `not` are operators only between terms; followed by `::` they are category names.
- Only names are accepted, never short names.
- Limits: 1000 characters, 50 terms (each listed value counts), 10 levels of parentheses, 1 to 50 values per list.

`Parse` returns an `Expr` (names) or a `*SyntaxError` with the rune offset and the reason (`ErrFilterEnd`, `ErrFilterUnexpected`, `ErrFilterName`, `ErrFilterList`, `ErrFilterTooLong`, `ErrFilterTooComplex`, `ErrFilterTooDeep`), all `ErrInvalidFilter`. `Expr.String` prints it back canonically.

`Resolve` turns an `Expr` into a `Filter` (ids) against a scope's categories; unknown names are `*UnknownError` (`ErrUnknownCategory`, `ErrUnknownValue`). `Instance.Filter` parses and resolves against a scope in one call. `ResolveLabels` does the same for `category::value` strings, and `Labels` checks value ids and orders them.

A `Filter`:

- `Match`es an item's labels in Go;
- marshals to the JSON the `labels_match(categories UUID[], values UUID[], filter JSONB)` SQL function evaluates, which is also how filters are stored (ids, so renames need no rewrite);
- loses a deleted category or value with `Without`: terms on the category go, the value leaves lists, `category::[...]` with an empty list goes and `category::![...]` becomes `category::*`;
- shows with the current names through `Names`;
- lists the categories and values it names with `IDs`, and follows a move to other ids with `Remap` (the filter itself when nothing changes).

```json
{"op": "and" | "or", "args": [filter, ...]}
{"op": "not", "arg": filter}
{"op": "set" | "unset", "category": id}
{"op": "any" | "none", "category": id, "values": [id, ...]}
```

### Prefilter

`labels_match` evaluates a filter item by item. List queries first narrow the items through the label indexes with `Filter.Prefilter`, a condition every matching item meets: it has one of `Values`, or a value of one of `Categories`. `PrefilterArgs` gives it as query arguments, nil when the filter cannot narrow.

| Filter                | Prefilter                                                    |
|-----------------------|--------------------------------------------------------------|
| `a::v`, `a::[v1, v2]` | those values                                                 |
| `a::*`, `a::![...]`     | the category                                                 |
| `a::!*`, `not ...`      | none: items without labels can match                         |
| `x and y`             | one argument's (values preferred over categories)            |
| `x or y`              | all arguments', together; none if one argument cannot narrow |

On 100,000 tasks with 10 categories, a value filter went from about 0.9–1.3 s to 0.13–0.17 s (the unfiltered list's time); a category filter matching 60% of the tasks gains about a third.

## Instance

| Method                                               | Does                                                                                                                                            |
|------------------------------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------|
| `Categories`, `Category`                             | A scope's categories with their values, or one                                                                                                  |
| `ProjectsCategories`                                 | The categories of several projects (their groups' included) with their values, by project                                                       |
| `CreateCategory`, `UpdateCategory`, `DeleteCategory` | Manage categories; deleting removes its values and labels                                                                                       |
| `CreateValue`, `UpdateValue`, `DeleteValue`          | Manage values (added last; `Position` moves one)                                                                                                |
| `TasksLabels`, `DocumentsLabels`                     | Items' labels, in display order                                                                                                                 |
| `SetTaskLabels`, `SetDocumentLabels`                 | Replace an item's labels with value ids of the scope                                                                                            |
| `ProjectCounts`                                      | Facet counts of a project's tasks that are not archived: per value, per category unset (`Counts`)                                               |
| `GroupCounts`                                        | The same for a group's categories, over the tasks of some of its projects (those a reader sees)                                                 |
| `Filter`                                             | Parse and resolve a filter for a scope; nil for a blank one                                                                                     |
| `PlanGroupMove`, `ApplyGroupMove`                    | What a project's move between groups does to its labels, then doing it; see [Moving a project between groups](#moving-a-project-between-groups) |

Writes take an optional transaction, as elsewhere in the server.

## Moving a project between groups

`PlanGroupMove(ctx, project, from, to, boards)` reads, in the caller's transaction (the project and both groups locked), what moving a project from a group (`from`, nil for none) to another (`to`, nil for none) does to its labels. `boards` are the ids each of the project's board filters names (`Filter.IDs`). Each category of `from` that the project's tasks (archived and completed included, `SelectProjectLabelsUsageInGroup`) or boards use becomes a `CategoryMove`, with the tasks and boards using it:

- it **matches** the category of `to` of the same name, whatever its case (`Target` set), when that category has every value used (by name, whatever its case) and, if a task has several values of it, takes several;
- otherwise, with no category of that name in `to`, it is **copied** into the project (`Target` nil), with all its values.

Anything else is a `Conflict{Code, Names}`, grouped by code:

| Code                 | Names                    | When                                                                         |
|----------------------|--------------------------|------------------------------------------------------------------------------|
| `category_name_used` | the project's categories | a category of the project has the name of one of `to`                        |
| `short_name_used`    | the categories           | a category of the project, or one to copy, has the short name of one of `to` |
| `value_missing`      | `category::value`        | a used value lacks in the matched category                                   |
| `single_value`       | the categories           | a task has several values of a category whose match takes one                |

Leaving every group (`to` nil, also when a group is deleted) copies whatever the project uses and cannot conflict.

`ApplyGroupMove(ctx, move, tx)` does a plan without conflicts: it copies the categories to copy (`InsertLabelKey`, `InsertLabelValue`), moves the tasks' labels to the matched or copied values (`RemapProjectTasksLabels`; `ErrSingleValue` if a task got a second value meanwhile), then drops what labels of `from` the tasks still have (`DeleteProjectTasksLabelsOfGroup`). It returns the ids replaced (category and value of `from` to their match or copy), for the caller to rewrite board filters (`Filter.Remap`) and activities.

## Dependencies

None beyond the database handler.
