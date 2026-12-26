# licences

Lists the third-party packages the released binaries ship, with their licence texts, for [`GET /licences`](../../internal/pkg/rest/resources/licences/README.md).

## Usage

```bash
make licences-generate            # writes internal/pkg/licences/licences.gen.go (part of make generate)
make license-check                # fails when a licence is refused or a text is missing (part of make lint)
make swagger-ui-update            # records what the Swagger UI bundles include
```

| Flag             | Description                                                                                              |
|------------------|----------------------------------------------------------------------------------------------------------|
| `-o <file>`      | Writes the list to a Go file of [`internal/pkg/licences`](../../internal/pkg/licences/README.md)         |
| `-check`         | Only checks the list, without writing anything                                                           |
| `-swagger <dir>` | Writes `thirdparty/swagger-packages.json` from an extracted `swagger-ui-dist` release; needs the network |

It runs from the root of the repository, once the rest of the code is generated.

## What is listed

- **Go modules** compiled into `cmd/server`, `cmd/sfu` and `cmd/turn`, for every platform we release: some modules are only used on one. Their licence and `NOTICE` files are found and recognized with the library of `go-licenses`, which `make licenses` uses.
- **The Go standard library**, in the version that builds the binaries.
- **Embedded assets**: Swagger UI and the common passwords of [`thirdparty/`](../../thirdparty/README.md), and the emoji shortcodes of [`customemoji`](../../internal/pkg/customemoji/README.md#standard-shortcodes). They are declared in `assets.go`, with what we changed in them.
- **What the Swagger UI bundles include**, from `thirdparty/swagger-packages.json`: the names come from the bundle sizes published with the release, the versions from its lock file, the texts from the npm packages.

The container image's other software (goose, Node.js, mermaid-cli and Debian's packages) is not listed.

## Checks

It fails, naming every package at fault, when:

- a package has no licence text, no version or no valid SPDX licence, or is listed twice;
- a Go module is replaced by another (`replace` in `go.mod`), as what changed must be told;
- `swagger-packages.json` is not of the Swagger UI embedded;
- the reviewed list has a package no longer shipped in that version.

The text of an MPL-2.0 package always ends with where to get its source.

## Reviewed licences

A package without a licence file, or with one `go-licenses` does not recognize, goes in `reviewedLicences` (`reviewed.go`), with its text in `reviewed/`:

1. read its README and its repository, at the version shipped;
2. copy the text from there. If they only name the licence, use its standard text with the copyright holder they name;
3. add the entry, with a comment telling where the text comes from.

An entry is for one version: an update of the package must be reviewed again.
