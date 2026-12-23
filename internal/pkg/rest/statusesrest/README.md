# statusesrest

What REST resources share about task statuses ([projects](../../projects/README.md#group-task-statuses)): the bodies creating and updating a status, the status output and the REST errors of the statuses. Used by the projects resource (a project's statuses) and the [project groups](../resources/projectgroups/README.md) resource (a group's), so both have the same shapes, schemas and errors.

## Outputs

| Type                 | Holds                                                                                                                                                                                                                                                      |
|----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `TaskStatusOutput`   | A status: name, color, `from_todo`, `after_statuses`, visual editor coordinates, `completes` (and `open_tasks` once turned on), `scope` (`project` for a project's own status, `group` for its group's), and `project` or `group`, whichever it belongs to |
| `TaskStatusesOutput` | A list of statuses, in creation order                                                                                                                                                                                                                      |

`TaskStatus` and `TaskStatuses` build them.

## Inputs

Bodies the resources' inputs embed next to their auth and path fields, so the API has one schema for each:

| Body              | For               |
|-------------------|-------------------|
| `StatusBody`      | creating a status |
| `StatusPatchBody` | updating a status |

## Errors

`Error` maps a task status error of the projects package to a REST error, and returns other errors as they are.

| Error                                                                       | REST                                                        |
|-----------------------------------------------------------------------------|-------------------------------------------------------------|
| `ErrTaskStatusManagedByGroup` (an `*InheritedError`)                        | `403` `TaskStatusManagedByGroup`, the group in `data.group` |
| `ErrNoSuchTaskStatus`                                                       | `404`                                                       |
| `ErrUsedStatusName`, `ErrTaskStatusInUse`, `ErrTaskStatusReferenced`        | `409`                                                       |
| `ErrInvalidStatusName`, `ErrUnreachableStatus`, `ErrInvalidStatusReference` | `400`                                                       |

## Dependencies

None: functions only.
