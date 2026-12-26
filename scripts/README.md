# scripts

Shell scripts for development tasks.

## Scripts

| Script                             | Description                                                                                                                                                              |
|------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `add_migration`                    | Creates a new Goose SQL migration file in [`db/migrations/`](../db/migrations/README.md). Prompts for a name or accepts it as argument                                   |
| `check_sdk_imports`                | Checks that an SDK module of `pkg/` imports nothing of the server but the other SDKs, tests included (run by `make sdk-lint` on each module of `SDK_DIRS`)               |
| `bptool`                           | Runs a generator of the `//go:generate` directives: the binary `make generate` built, or `go tool` (see below)                                                           |
| `update_standard_emoji_shortcodes` | Writes the standard emoji shortcodes no custom emoji can take, from an emojibase-data version ([customemoji](../internal/pkg/customemoji/README.md#standard-shortcodes)) |
| `update_swagger_ui`                | Updates the Swagger UI embedded in [`thirdparty/swagger/`](../thirdparty/README.md) to the latest release (`make swagger-ui-update`)                                     |

### add_migration

```sh
# Interactive — prompts for a name
./scripts/add_migration

# Non-interactive
./scripts/add_migration create users table
```

The name is transliterated to ASCII, slugified, and passed to `go tool goose -dir db/migrations/ create <name> sql`, which generates a timestamped `.sql` migration file in [`db/migrations/`](../db/migrations/README.md).

### update_swagger_ui

```sh
make swagger-ui-update              # or ./scripts/update_swagger_ui
./scripts/update_swagger_ui --force # reinstall the latest release even when it is the current one
```

Reads the latest [`swagger-ui-dist`](https://www.npmjs.com/package/swagger-ui-dist) release from the npm registry and compares it with `thirdparty/swagger/VERSION`. When it is newer, the script:

1. downloads the package and checks it against its published SHA-512 integrity (`openssl`);
2. keeps only the files the documentation page loads, and the license files (the source maps, ES bundles and `swagger-ui.js` are left out);
3. rewrites `index.html` to load its assets from `/swagger/`, and `swagger-initializer.js` to point at `{{specs}}`, which the server replaces with the URL of its specification;
4. replaces `thirdparty/swagger/` and writes the new version in `VERSION`;
5. records the npm packages the bundles include, with their license texts, in `thirdparty/swagger-packages.json` ([`cmd/licences`](../cmd/licences/README.md)).

It stops without changing anything when a kept file is missing from the release or a rewrite finds nothing to rewrite. The last step comes after the files are replaced: if it fails, fix the cause and run the script again with `--force`. Needs `curl`, `tar`, `sed`, `openssl` and Go. Check `/swagger` afterwards, then commit.

### update_standard_emoji_shortcodes

```sh
./scripts/update_standard_emoji_shortcodes 18.0.0
```

Downloads `en/shortcodes/iamcal.json` of the given [`emojibase-data`](https://www.npmjs.com/package/emojibase-data) version, the one the web client uses, and writes the shortcodes a custom emoji could have (2 to 32 characters, `a-z 0-9 _ -`), sorted, to `internal/pkg/customemoji/standard_shortcodes.txt`, with the version in its header. Run it when the web client upgrades emojibase-data, then commit the file. Needs `curl` and `jq`.

### bptool

The `//go:generate` directives call their generator through `bptool`, never `go tool` directly:

```go
//go:generate bptool inputs -in $GOFILE
//go:generate bptool go-enum --output-suffix=.enum --marshal --values --no-iota
```

`bptool <tool> [args...]` runs `.bin/<tool>` when it exists, and `go tool <tool> [args...]` otherwise. Both are the tool of `go.mod`, at the same version: nothing to install.

Why: `go tool` checks at each call that the tool is up to date, and for `inputs`, a tool of this module, that means reading its sources again. That costs about 80 ms per call, and there are some 200 directives. Running a built binary instead takes `go generate` from 26 s to 12 s on a laptop, and saves more than a minute on the 2 CPUs of a CI job.

How `make generate` uses it (the `go-generate` target):

1. it builds the generators (`GENERATORS` in the Makefile: `cmd/inputs` and `go-enum`) into `.bin/`, which is gitignored. With the Go build cache, that takes about a second, and the binaries are never stale;
2. it runs `go generate` with `scripts/` at the head of `PATH`, so that the directives find `bptool`.

The same goes for CI, which runs `make generate`: no variable, nothing installed in the image.

Two limits:

- `go generate` run by hand, without `make`, does not find `bptool`: run `make generate`, or put `scripts/` in your `PATH` (`PATH="$PWD/scripts:$PATH" go generate ./...`). Without `.bin/`, `bptool` falls back on `go tool`.
- `bptool` is a POSIX shell script: on Windows, generate from WSL or Git Bash.

A new generator: add it as a `tool` in `go.mod`, to `GENERATORS` in the Makefile, then write its directives with `bptool <name>`.
