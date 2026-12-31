# Contributing

Thanks for helping with the Community Server. This guide covers setting up the project, the rules every change follows, and how a change gets merged.

By contributing, you agree that your contributions are licensed under the project's [MIT License](LICENSE.md).

Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md). To report a security vulnerability, don't open an issue: follow the [security policy](SECURITY.md).

## Set up

You need:

- Go, at the version in [`go.mod`](go.mod) (the `go` line)
- Docker, for the development services
- GNU gettext (`msginit`, `msgmerge`), only to update translations
- [`gh`](https://cli.github.com), the GitHub CLI, to open pull requests from the terminal (optional)

Fork the [project](https://github.com/busypeopleapp/server) on GitHub, then clone your fork and keep a link to the original, named `upstream`:

```sh
git clone https://github.com/<your username>/server.git
cd server
git remote add upstream https://github.com/busypeopleapp/server.git
```

Then, from that clone:

```sh
make prepare                                          # install the git hooks, fetch deps, generate code
docker compose -f deployments/dev-compose.yaml up -d  # PostgreSQL, Valkey, RabbitMQ, MinIO
cp configs/goose.env.dist configs/goose.env           # database URL for migrations
cp .env.dist .env                                     # server configuration (set SETTINGS_KEY)
make db-migrate
```

The server reads its configuration from environment variables. Each package README lists its own in a **Configuration** section; the development services' credentials are in [`deployments/dev-compose.yaml`](deployments/dev-compose.yaml).

### Generated code

Generated code (`*.gen.go`, `*.sql.go`, `*.enum.go`, `*.pb.go`, mocks included) is not in git. `make generate` rebuilds it all. Run it after cloning (`make prepare` does) and after pulling changes to SQL queries, route inputs, enums or interfaces: until then the code doesn't build and your editor reports missing symbols. Never edit or commit generated files; the hooks and CI reject them.

## Make a change

Two branches are protected, and nobody commits or pushes to them directly:

- `next`, the default branch, gathers the changes of the next release: every pull request targets it;
- `main` holds released code only. The `Release` workflow moves it to the released commit of `next`; the only pull requests into `main` are hotfixes of the last release, made by maintainers.

Every change goes through a pull request to `next`, from a branch of your fork.

```sh
git fetch upstream
git switch -c my-change --no-track upstream/next
# ... edit, then check ...
make lint && make test
git commit -m "feat: add the thing"
git push -u origin my-change
```

Then open the pull request, from the link `git push` prints or from your fork's page on GitHub, with `next` of `busypeopleapp/server` as its base (the default). Leave "Allow edits by maintainers" checked, so that a maintainer can help on your branch.

Maintainers, who can push to the project, work on a branch of the project itself, without a fork: `git push -u origin my-change`, then `gh pr create --fill`.

Before opening the pull request:

- `make lint` and `make test` pass.
- Package READMEs are up to date with the behavior they document.
- If you added or changed translatable strings: `make i18n-update`, then complete the French translations in `locales/fr_FR/`.
- If you changed an interface that has mocks: `make generate` (it regenerates the mocks too).

The code rules (tests in external packages, i18n calls with string literals only, declaration order, no `reflect`, consumer-side interfaces, pgtype helpers...) are in [`AGENTS.md`](AGENTS.md), with details per topic in [`skills/`](skills/). They apply to humans and AI agents alike.

## AI-assisted contributions

You may use AI tools (coding agents, assistants, code completion) to contribute: we use them ourselves and welcome what they help you build. We only ask that you say so.

- **Say it in the pull request.** Tick the matching box of the pull request template and name the tool and model.
- **Keep the attribution in your commits.** Keep the `Co-Authored-By:` trailer your tool adds (Claude Code, for example, adds `Co-Authored-By: Claude <noreply@anthropic.com>`), or add one yourself. The `commit-msg` hook keeps trailers.
- **You stay the author.** Read, understand and test every line before you open the pull request, and be ready to explain it in review. Only submit what you have the right to contribute under this project's MIT license: generated code must not copy code under another license.

Why: AI-written code fails in its own ways (plausible but wrong API calls, invented functions or options, missed edge cases, changes broader than asked), so knowing where it is tells the reviewer where to look harder. It also keeps the project's history honest, in the spirit of the transparency the EU AI Act asks for AI-generated content. A pull request whose AI assistance is obvious but undisclosed may be closed.

## Commit messages

Messages follow [Conventional Commits](https://www.conventionalcommits.org/): `type(scope1, scope2): description`, for example `fix(foundation): reject empty board names`.

You don't need to get the scopes right: the `commit-msg` hook sets them from the files you staged, adding missing ones and removing unneeded ones, and tells you what it changed. The allowed scopes and the path mapping are in the [`commitmsg` README](cmd/githooks/commitmsg/README.md). A message that isn't a conventional commit, or names an unknown scope, is refused.

## Git hooks

`make prepare` (or `make install-hooks`) points git at the hooks in [`.git-templates/hooks`](.git-templates/hooks). They refuse:

- commits and pushes on `main` and `next`;
- generated files;
- edits to `CHANGELOG.md`;

and lint what you staged: Go code with `make go-lint`, SQL queries with `make sql-lint`, and dependency licenses with `make license-check` when `go.mod` or `go.sum` change. Details in the [`precommit` README](cmd/githooks/precommit/README.md).

## Review and merge

Every push to a pull request runs the `Checks` workflow ([`.github/workflows/checks.yml`](.github/workflows/checks.yml)): `make generate`, then `make lint` and `make test`. Lint also fails if formatting changed a tracked file, or if a dependency's license is forbidden, restricted (GPL, AGPL) or unknown. A pull request that changes no code (only documentation, skills, CI or deployment files) skips these three jobs, and the workflow still succeeds. The first pull request of a new contributor waits for a maintainer to approve its workflow run. It also checks that the repository depends on our other repositories only through published versions ([`.github/scripts/check-dependencies.sh`](.github/scripts/check-dependencies.sh)): releases on `main`, and also versions of a commit of `next` on `next`.

A pull request is merged by a maintainer, once a maintainer approved it and its checks succeed. It lands on `next` as one squashed commit, titled after the pull request: give it a conventional commit title (`feat(foundation): ...`), it appears in the changelog.

## Changelog

Never edit [`CHANGELOG.md`](CHANGELOG.md) by hand. After each merge, the `Changelog` workflow regenerates it from the commit messages and commits it to `next` with `[skip ci]`.

## Releases

Releases are the responsibility of the BusyPeople staff. Contributors don't make them: don't create tags, change a version or write a changelog entry in a pull request. Your change ships with the next release after it's merged.

Maintainers never tag a release by hand either: the changelog at the tag would still list its changes as "Unreleased". Run the `Release` workflow with the new version instead. It releases `next`:

```sh
gh workflow run release.yml -f version=v1.2.3
```

It first checks that `pkg/api`'s committed client and OpenAPI document match the routes (`make api-client-check`), and stops otherwise. Then it writes the changelog with that version's section and the version in the Go clients of [`pkg/api`](pkg/api/README.md) and [`pkg/e2ee`](pkg/e2ee/README.md) (their `version.go`, and `pkg/api`'s OpenAPI document), commits them to `next`, fast-forwards `main` to that commit, then tags it `v1.2.3`, and once more for each Go SDK: `pkg/api/v1.2.3`, `pkg/e2ee/v1.2.3`, [`pkg/integration`](pkg/integration/README.md)`/v1.2.3`, [`pkg/realtime`](pkg/realtime/README.md)`/v1.2.3` and [`pkg/saasclient`](pkg/saasclient/README.md)`/v1.2.3`. These publish the SDKs with the server's version, even when nothing of theirs changed. The `v1.2.3` tag runs the `Publish` workflow, which builds and publishes the images (made from those the `Staging image` workflow built of the same code, when there are some: only the version changes), the binaries and the GitHub release, to which it attaches `pkg/api`'s OpenAPI document (`openapi.yaml`, `openapi.json`); the `pkg/` tags run nothing.

A hotfix of the last release starts from `main`: branch from it (`git switch -c hotfix/my-fix --no-track upstream/main`), open a pull request to `main`, merge it, then release from `main` (`gh workflow run release.yml -f version=v1.2.4 -f from=main`). The workflow then merges `main` back into `next` itself, with a merge commit, and pushes it; `next` keeps its own `CHANGELOG.md`, which the `Changelog` workflow regenerates.

If that merge conflicts, the `Release` run fails after the release is published, and lists the files in conflict. An organization admin, whom the protection of `next` lets through, then merges by hand:

```sh
git fetch upstream
git switch -c merge-main --no-track upstream/next
git merge --no-ff --no-commit upstream/main
git checkout HEAD -- CHANGELOG.md
# ... resolve the other conflicts, git add them, then ...
git commit -m "chore: merge v1.2.4 back into next"
git push --no-verify upstream HEAD:next
```

It must stay a merge commit, never squashed, or `main` can't fast-forward to `next` at the next release. A release from `next` refuses to run while `main` has commits `next` lacks.

The Go SDKs are never tagged by hand. `pkg/integration` and `pkg/saasclient` had versions of their own (`v0.x`) until server v1.19.0, and follow the server's from the next release. Since they are at v1, don't break their exported API: add to it, and deprecate what it replaces. A new SDK goes in `SDKS` in `release.yml`, next to `SDK_DIRS` in the Makefile.

The images of commits of `next` that the `Staging image` workflow builds (`staging-<first 7 characters of the commit>`) don't pile up: the `Clean images` workflow looks at them each Monday, and keeps the 20 newest of each package. It only lists the others, until the repository variable `CLEAN_IMAGES` is `true`. It never touches a release.

## Dependencies and third-party code

- New Go dependencies must pass `make license-check`: permissive (MIT, BSD, Apache-2.0...) and reciprocal (MPL-2.0) licenses are fine; GPL, AGPL and unlicensed modules are not. It also fails when a package has no license text: add the text to the reviewed list of [`cmd/licences`](cmd/licences/README.md#reviewed-licences).
- Assets embedded from [`thirdparty/`](thirdparty/README.md) keep their upstream license file next to them. When you add or update one, copy its `LICENSE` (and `NOTICE`, if any) from the same upstream version, and list it in [`cmd/licences/assets.go`](cmd/licences/README.md).
- To upgrade dependencies, follow the [`upgrade-deps` skill](skills/upgrade-deps/SKILL.md): some modules are pinned on purpose.
