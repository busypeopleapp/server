# licenses

Licence texts of what the [container images](../Dockerfile) add to our binaries.

| In the images                                    | Covers                                                                                                               | Images |
|--------------------------------------------------|----------------------------------------------------------------------------------------------------------------------|--------|
| `/usr/share/licenses/busypeople/third-party.txt` | The packages of the server, the SFU and the TURN server, the list of [`GET /licences`](../../cmd/licences/README.md) | All    |
| `/usr/share/licenses/busypeople/goose.txt`       | goose and the Go modules compiled into it                                                                            | Server |
| `/usr/share/licenses/busypeople/node.txt`        | Node.js and what it includes                                                                                         | Server |
| `/opt/mermaid/**/LICENSE*`                       | mermaid-cli and its npm packages, each in its own directory                                                          | Server |
| `/usr/share/doc/*/copyright`                     | Debian's packages                                                                                                    | All    |

`make image-binaries` writes the first two in `dist/image/licenses/`, with [`cmd/licences`](../../cmd/licences/README.md).

## npm packages without a licence

A few npm packages are published without their licence. [`add_npm_licenses`](add_npm_licenses), run by the build of the image, copies it from `npm/<package>.txt`, and fails when a package still has none. The packages mermaid-cli depends on can change without a change here: when the build fails for that reason, copy the licence from the package's repository, at the version installed, into `npm/`.

| Text                          | From                                                     |
|-------------------------------|----------------------------------------------------------|
| `npm/puppeteer.txt`           | `LICENSE` of `puppeteer/puppeteer`, `puppeteer-v25.19.0` |
| `npm/puppeteer-core.txt`      | The same                                                 |
| `npm/@puppeteer/browsers.txt` | The same                                                 |
| `npm/antlr4.txt`              | `LICENSE.txt` of `antlr/antlr4`, `4.11.0`                |
