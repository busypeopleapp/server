# thirdparty

Embeds third-party static assets used at runtime.

## Contents

| Directory / File                                 | Embedded via        | License                                                               | Description                                                                                                                                                                                     |
|--------------------------------------------------|---------------------|-----------------------------------------------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| [`swagger/`](swagger/)                           | `Swagger embed.FS`  | Apache-2.0 ([`LICENSE`](swagger/LICENSE), [`NOTICE`](swagger/NOTICE)) | [Swagger UI](https://github.com/swagger-api/swagger-ui) static files (version in [`swagger/VERSION`](swagger/VERSION)) served by the REST server for interactive API documentation              |
| [`commonpasswords/list.txt`](commonpasswords/)   | internal `embed.FS` | MIT ([`LICENSE`](commonpasswords/LICENSE))                            | 10 000 most common passwords from [SecLists](https://github.com/danielmiessler/SecLists) used for password strength validation (commit in [`commonpasswords/VERSION`](commonpasswords/VERSION)) |
| [`swagger-packages.json`](swagger-packages.json) | not embedded        | those of each package                                                 | The npm packages the Swagger UI bundles include, with their license texts, for [`GET /licences`](../internal/pkg/licences/README.md)                                                            |

## Exports

| Symbol             | Type       | Description                                                   |
|--------------------|------------|---------------------------------------------------------------|
| `Swagger`          | `embed.FS` | Swagger UI assets, served at the documentation endpoint       |
| `IsCommonPassword` | `func`     | Checks whether a password appears in the common password list |

## Updating Swagger UI

Run `make swagger-ui-update` ([`scripts/update_swagger_ui`](../scripts/README.md#update_swagger_ui)). It installs the latest `swagger-ui-dist` release when it is newer than `swagger/VERSION`, keeping only what the page loads:

| Kept                                                      | Why                                                       |
|-----------------------------------------------------------|-----------------------------------------------------------|
| `index.html`, `swagger-initializer.js`                    | The page; rewritten (see below)                           |
| `swagger-ui-bundle.js`, `swagger-ui-standalone-preset.js` | Loaded by the page                                        |
| `swagger-ui.css`, `index.css`, `favicon-*.png`            | Loaded by the page                                        |
| `oauth2-redirect.html`, `oauth2-redirect.js`              | The OAuth2 redirect page of Swagger UI's authorize dialog |
| `LICENSE`, `NOTICE`, `*.LICENSE.txt`                      | Licenses of Swagger UI and of what its bundles include    |
| `VERSION`                                                 | The installed release                                     |

The script also writes `swagger-packages.json`, with [`cmd/licences`](../cmd/licences/README.md): the npm packages the bundles include, their versions and license texts. Never edit it by hand. `make license-check` fails when it is not of the version in `swagger/VERSION`.

Source maps, ES module bundles and `swagger-ui.js` are left out: nothing loads them, and the server answers `404` for them. Two files are rewritten: `index.html` loads its assets from `/swagger/` instead of relative paths, and `swagger-initializer.js` points at `{{specs}}`, which [rest](../internal/pkg/rest/README.md) replaces with the URL of the specification.

## Updating the common passwords list

Replace `commonpasswords/list.txt` with an updated version from [SecLists](https://github.com/danielmiessler/SecLists/blob/master/Passwords/Common-Credentials/xato-net-10-million-passwords-10000.txt). The file is loaded into a `map` at init time; one lowercased password per line. Keep `commonpasswords/LICENSE` (SecLists' MIT license), and write the SecLists commit the list comes from in `commonpasswords/VERSION`: `GET /licences` gives it.

## Adding an asset

Add it to `Assets` in [`cmd/licences/assets.go`](../cmd/licences/README.md) too, so that `GET /licences` lists it. Nothing detects an asset missing there.
