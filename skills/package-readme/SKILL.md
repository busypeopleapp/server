---
name: package-readme
description: Format and required sections for package README.md files in this Go server. Covers aligned tables, a Dependencies section, resource Endpoints tables with an Auth column, a Configuration section, and excalidraw architecture diagrams. Use when creating or updating any README.md under internal/ or pkg/, or after a change that makes a package README out of date.
---

# Package READMEs

When creating or updating a package README:

- **Align all markdown tables.** Pad cells so columns line up.
- **Dependencies section:** list the local dependency interface (defined in the package's `dependencies.go`). Link it to the **provider package's** README when one exists, with a relative path (e.g. `` `Broker` `` → [`broker`](../broker/README.md)). Leave external or README-less dependencies as plain text.
- **Configuration section:** if the package has a `config.go`, add a table of env vars with type, default, validation and description (see the `config` skill for how they are read).

## Resource READMEs

For packages under `internal/pkg/rest/resources/`:

- Endpoint paths in the **Endpoints** table include the `/{ResourceID}` prefix (e.g. `/sessions`, `/monitoring/liveness`), since all routes are served at `/<ResourceID>/<path>`.
- The **Endpoints** table has an **Auth** column with the exact auth or workspace input struct embedded in the route's input type (from `inputs.go`), linked to its middleware README. For example: [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md), [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md).

## Architecture diagrams

Generate an `.excalidraw` file next to the README and embed it as a PNG, with a text version in a `<details>` block:

````markdown
![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
ASCII diagram here
```

</details>
````

Then remind the user to export the `.excalidraw` file to `architecture.png`. That cannot be done from the CLI.
