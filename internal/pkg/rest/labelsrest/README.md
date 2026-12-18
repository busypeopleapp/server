# labelsrest

What REST resources share about [labels](../../labels/README.md): the outputs of label categories, values and item labels, reading labels and label filters from inputs, and the REST errors of the labels package. Used by the projects and project groups resources (task labels) and the [documents](../resources/documents/README.md) resource (page labels), so both have the same shapes, schemas and errors.

## Outputs

| Type                    | Holds                                                                                                                                                                           |
|-------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `LabelCategoryOutput`   | A category: name, short name (null when unset), description, color, priority, `multiple`, `scope` (`project` or `group` for a task category, unset for pages), and its `values` |
| `LabelValueOutput`      | A value: its category, name, short name, description, color and position                                                                                                        |
| `LabelOutput`           | An item's label: `id` (the value's), its `category` (without values) and its `value`                                                                                            |
| `LabelCategoriesOutput` | The categories of a scope, by priority then name                                                                                                                                |

`CategoryWithValues`, `Category`, `Value` and `Labels` build them; `Labels` keeps an item's display order. `FilterText` writes a stored filter back with the current names. `WithCounts` adds facet counts (`?counts=true` on the label routes): `count` on every value and `unset_count` on every category, zero included; both are omitted without counts.

## Inputs

Bodies shared by both resources' inputs, which embed them next to their auth and path fields, so the API has one schema for each:

| Body                | For                            |
|---------------------|--------------------------------|
| `CategoryBody`      | creating a category            |
| `CategoryPatchBody` | updating a category            |
| `ValueBody`         | adding a value                 |
| `ValuePatchBody`    | updating or moving a value     |

Reading labels and filters:

| Function | Reads                                                                                                                                             |
|----------|---------------------------------------------------------------------------------------------------------------------------------------------------|
| `Values` | An item's labels, each `category::value` or a value id, as value ids                                                                              |
| `Filter` | A listing's label filter: the `labels` expression, `has_label` categories and `has_label_value` labels, combined with AND; nil when none is given |

Both take the scope's categories as a function, called only when names have to be resolved.

## Errors

`RESTError` maps a labels error to a REST error (nil for another error); `Error` returns other errors as they are.

| Error                                                                              | REST                                                                                                                  |
|------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------|
| `*labels.SyntaxError`                                                              | `400`, details `reason:<end, unexpected, name, list, too_long, too_complex, too_deep>` and `offset:<n>` (code points) |
| `*labels.UnknownError`                                                             | `400`, details `category:<name>`, and `value:<name>` for a value                                                      |
| `ErrUsedName`, `ErrUsedShort`, `ErrSeveralValues`                                  | `409`                                                                                                                 |
| `ErrNoSuchCategory`, `ErrNoSuchValue`                                              | `404`                                                                                                                 |
| `ErrCategoryManagedByGroup`                                                        | `403` `LabelCategoryManagedByGroup` (the projects resource adds the group in `data.group`)                            |
| Invalid name, short name, color, priority, position, label; too many; single value | `400`                                                                                                                 |

## Dependencies

None: functions only.
