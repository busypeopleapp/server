# licences

Third-party packages the released binaries ship, with their licence texts.

## Overview

The list is embedded in the binary by `licences.gen.go`, which [`cmd/licences`](../../../cmd/licences/README.md) writes (`make licences-generate`, run by `make generate`). Like any generated file, it is never edited nor committed. [`GET /licences`](../rest/resources/licences/README.md) serves it.

Without that file the package still compiles and `All` returns `ErrNotGenerated`: the generator lists what the server imports, this package included, before the file exists.

## Exports

| Symbol            | Description                                                           |
|-------------------|-----------------------------------------------------------------------|
| `Licence`         | A package: name, version, SPDX licence, source, modification and text |
| `All`             | The packages shipped, sorted; decoded at each call                    |
| `ErrNotGenerated` | Returned by `All` when the list was not generated                     |
| `Sort`            | Sorts by name, whatever its case, then by version                     |
| `Encode`          | Turns a list into the form embedded: JSON, compressed, in base64      |
| `Decode`          | Reads a list written by `Encode`                                      |

## Dependencies

None: standard library only.
