# version

Exposes the application version, set at build time via linker flags.

## Functions

| Function | Returns                                          |
|----------|--------------------------------------------------|
| `Semver` | Semantic version (default `"0.0.0"`)             |
| `Build`  | Build identifier (default `""`)                  |
| `Full`   | `Semver` if build is empty, `Semver-Build` otherwise |

## Build-time injection

```sh
go build -ldflags "-X busypeople.tech/server/pkg/version.semver=1.2.3 -X busypeople.tech/server/pkg/version.build=abc1234"
```
