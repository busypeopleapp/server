# version

Exposes the application version, set at build time via linker flags, or by the environment.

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

## Environment

A binary built before its release is given its version when it runs. The image of a release sets these when it is made from an image of `next` already built (`deployments/Dockerfile.release`); there is no reason to set them otherwise.

| Variable             | Replaces | Default              |
|----------------------|----------|----------------------|
| `BUSYPEOPLE_VERSION` | `Semver` | The version built in |
| `BUSYPEOPLE_BUILD`   | `Build`  | The build built in   |
