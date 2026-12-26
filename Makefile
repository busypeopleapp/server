GO                 := $(shell command -v go 2> /dev/null)

# The server's releases are tagged v1.2.3; the SDKs' pkg/<sdk>/v1.2.3.
VERSION            := $(shell git describe --tags --abbrev=0 --match 'v[0-9]*' 2> /dev/null || echo "0.0.0")
BUILD              := $(shell git rev-parse HEAD 2> /dev/null)
IMAGE_BIN_DIR      ?= dist/image
# The platforms of the images, all Linux.
IMAGE_ARCHS        ?= amd64 arm64
# No 32-bit platform: rabbitmq-amqp-go-client does not build on one (it
# passes a 64-bit constant as an int).
PLATFORMS          := $(shell go tool dist list | grep -E 'linux|window|darwin' | grep -E 'amd64|arm64')
# The commands released: their binaries per platform, and their images.
RELEASED           := server sfu turn

# The Go SDKs, each a module of its own (see sdk-lint, sdk-test): the
# integrations' SDK, the SaaS client, the REST API's client, the
# end-to-end encryption client and the realtime socket's client.
SDK_DIRS           := pkg/integration pkg/saasclient pkg/api pkg/e2ee pkg/realtime
# The generated client's helpers that its own options replace (see
# api-client): unexported, so that api.New is the only way to build one.
API_CLIENT_HIDDEN  := ClientOption NewClient NewClientWithResponses WithHTTPClient WithRequestEditorFn WithBaseURL
# The generators of the //go:generate directives (see go-generate).
GENERATORS         := ./cmd/inputs github.com/abice/go-enum
LDFLAGS            := -X busypeople.tech/server/pkg/version.semver=$(VERSION) \
                      -X busypeople.tech/server/pkg/version.build=$(BUILD)

-include configs/goose.env

.PHONY: install-hooks check-generated license-check licenses clean-bin go-clean go-check go-deps go-generate \
        go-format go-lint verify-modules go-test go-doc go-cover sql-lint sql-generate sdk-lint sdk-test \
        licences-generate mocks api-client api-client-check i18n-update go-build-platforms go-build image-binaries $(PLATFORMS) \
        db-migrate db-reset db-next db-prev changelog release-notes swagger-ui-update \
        build checks clean deps generate lint prepare test ci

# Points git to the repository's hooks (.git-templates/hooks): pre-commit
# checks, the commit message format, and no push to main.
install-hooks: go-check go-deps
	@echo ">> Installing git hooks..."
	@git config core.hooksPath .git-templates/hooks

# Fails when a generated file (*.gen.go, *.sql.go, *.enum.go, *.pb.go) is
# tracked by git: they are rebuilt by `make generate`, never committed. The
# Go client of pkg/api is the exception (see api-client).
check-generated:
	@echo ">> Checking that no generated file is tracked"
	@files="$$(git ls-files '*.gen.go' '*.sql.go' '*.enum.go' '*.pb.go' ':!:pkg/api/client.gen.go')"; \
	if [ -n "$$files" ]; then \
		echo "$$files"; \
		echo ">> Generated files must not be committed, unstage them with: git rm --cached <file>"; \
		exit 1; \
	fi

# Writes the REST API's OpenAPI document (cmd/specs builds the routes
# without starting the server: nothing to connect to) in
# pkg/api/openapi.yaml, and as compact JSON in the same order in
# pkg/api/openapi.json, both with pkg/api's Version as info.version (pkg/api
# embeds and exports them), and generates the Go client of pkg/api from it.
# They are committed, unlike the other generated files: the module is
# consumed with go get, which runs no generator. Needs the server's own
# generated code (make generate runs it last).
api-client: go-check
	@echo ">> Generating the Go client of the REST API (pkg/api)"
	@$(GO) run ./cmd/specs -o pkg/api/openapi.yaml -json pkg/api/openapi.json \
		-version "$$(sed -n 's/^const Version = "\(.*\)"$$/\1/p' pkg/api/version.go)"
	@$(GO) tool oapi-codegen -config configs/oapi-codegen.yaml pkg/api/openapi.yaml
	@perl -pi -e 'for my $$n (qw($(API_CLIENT_HIDDEN))) { my $$l = lcfirst($$n); s/\b$$n\b/$$l/g }' pkg/api/client.gen.go
	@# The package's doc is doc.go's: drop the one oapi-codegen writes, and
	@# keep its "Code generated" line off the package clause.
	@perl -0pi -e 's{\A// Package api provides[^\n]*\n//\n(// Code generated[^\n]*\n)}{$$1\n}' pkg/api/client.gen.go

# Fails when the committed client of pkg/api, or its OpenAPI document in
# either form, does not match the routes: a route, an input or an output
# changed without make api-client, or a file was edited by hand. make lint
# and the release workflow run it.
API_CLIENT_FILES = pkg/api/openapi.yaml pkg/api/openapi.json pkg/api/client.gen.go
api-client-check: api-client
	@echo ">> Checking that the committed Go client matches the routes"
	@if ! git diff --quiet -- $(API_CLIENT_FILES) || [ -n "$$(git ls-files --others --exclude-standard -- $(API_CLIENT_FILES))" ]; then \
		git diff --stat -- $(API_CLIENT_FILES); \
		git ls-files --others --exclude-standard -- $(API_CLIENT_FILES); \
		echo ">> The Go client of pkg/api is out of date: run make api-client and commit it"; \
		exit 1; \
	fi

# Lists the third-party packages the released binaries ship, with their
# license texts (cmd/licences), in internal/pkg/licences/licences.gen.go,
# which GET /licences serves. Needs the code go-generate and sql-generate
# write: it lists what the binaries import.
licences-generate: go-check
	@echo ">> Listing the third-party licences"
	@$(GO) run ./cmd/licences -o internal/pkg/licences/licences.gen.go

# Licenses of the modules compiled into the server and the SFU. Forbidden, restricted
# (GPL, AGPL) and unknown licenses fail; reciprocal ones (MPL) are allowed.
# github.com/segmentio/asm (through the MCP SDK) is under MIT No Attribution, which
# go-licenses does not recognize: checked by hand, ignored here and its license copied
# by hand in licenses. Then cmd/licences fails when a package shipped, embedded assets
# included, has no license text. Both also check goose, which the server image ships.
license-check: go-check
	@echo ">> Checking third-party licenses"
	@go tool go-licenses check ./cmd/server ./cmd/sfu ./cmd/turn github.com/pressly/goose/v3/cmd/goose \
		--disallowed_types=forbidden,restricted,unknown \
		--ignore github.com/segmentio/asm --logtostderr=false --stderrthreshold=ERROR
	@echo ">> Checking that no third-party license text is missing"
	@$(GO) run ./cmd/licences -check

# License texts, NOTICE files and reciprocal sources of the modules
# compiled into the server, the SFU and the TURN server, shipped next to the binaries.
licenses: go-check generate
	@echo ">> Saving third-party licenses into dist/third_party_licenses"
	@go tool go-licenses save ./cmd/server ./cmd/sfu ./cmd/turn --save_path dist/third_party_licenses --force \
		--ignore github.com/segmentio/asm --logtostderr=false --stderrthreshold=ERROR
	@mkdir -p dist/third_party_licenses/github.com/segmentio/asm
	@cp "$$(go list -m -f '{{.Dir}}' github.com/segmentio/asm)/LICENSE" dist/third_party_licenses/github.com/segmentio/asm/
	@chmod u+w dist/third_party_licenses/github.com/segmentio/asm/LICENSE

# Removes the built binaries and saved licenses from dist/.
clean-bin:
	@echo ">> Cleaning old distributables"
	@rm -rf dist/third_party_licenses
	@rm -f dist/*

# Deletes every generated Go file and the built generators; `make generate`
# rebuilds them.
go-clean:
	@echo ">> Cleaning go generated code"
	@rm -rf .bin
	@find . -type f -name '*.gen.go' -delete
	@find . -type f -name '*.sql.go' -delete
	@find . -type f -name '*.enum.go' -delete
	@find . -type f -name '*.pb.go' -delete

# Fails when Go is not installed; the other Go targets depend on it.
go-check:
	@[ "${GO}" ] || ( echo ">> Go is not installed"; exit 1 )

# Downloads the Go modules, tools included.
go-deps: go-check
	@echo ">> Installing go dependencies..."
	@go mod download

# Runs the //go:generate directives: input parsers (inputs) and enums
# (go-enum). The directives call scripts/bptool, which runs the generators
# built here into .bin/ rather than `go tool` (see scripts/README.md).
go-generate: go-check
	@echo ">> Building the generators into .bin/"
	@go build -o .bin/ $(GENERATORS)
	@echo ">> Generating go code.."
	@PATH="$(CURDIR)/scripts:$$PATH" go generate busypeople.tech/server/...

# Formats the Go code with go fmt, then with golangci-lint's formatters.
go-format: go-check
	@echo ">> Formatting go code (go fmt)"
	@go fmt ./...
	@echo ">> Formatting go code (golangci-lint)"
	@go tool golangci-lint fmt -c configs/golangci.yaml ./...

# Formats, checks that go.mod and go.sum are tidy, runs golangci-lint, then
# the custom vet tools (funclayout: exported declarations before unexported
# ones). The module cache is checked by verify-modules, not here: go already
# checks what it downloads against go.sum, and go mod verify hashes the
# whole cache again on every run (tens of minutes on the CI runner).
go-lint: go-format
	@echo ">> Checking go modules (tidy)"
	@go mod tidy -diff
	@echo ">> Linting go code"
	@go tool golangci-lint run --path-mode=abs -c configs/golangci.yaml ./...
	@echo ">> Running custom vet tools"
	@go vet -vettool=$$(go tool -n busypeople.tech/server/cmd/analysis/funclayout) ./...

# Checks that the module cache still holds what go.sum lists, the root's
# modules and the SDKs' (go mod verify; slow: run by hand).
verify-modules: go-check
	@echo ">> Verifying the module cache"
	@go mod verify
	@for dir in $(SDK_DIRS); do (cd $$dir && go mod verify) || exit 1; done

# Runs the tests; JUNIT_FILE, when set, receives a JUnit report (CI).
go-test: go-check
	@echo ">> Running go tests"
	@go tool gotestsum --junitfile "$${JUNIT_FILE:-/dev/null}" --format pkgname -- -vet off -timeout 1m ./...

# The SDKs (SDK_DIRS) are modules of their own, which the root's ./...
# leaves out: these run the root's tools on each. sdk-lint checks that its
# modules are tidy and import nothing of the server but each other
# (scripts/check_sdk_imports), formats and lints it with the root's
# golangci-lint configuration, runs funclayout, and checks the licenses of
# what it compiles (the integrations SDK's examples included).
sdk-lint: go-check
	@lint="$$(go tool -n github.com/golangci/golangci-lint/v2/cmd/golangci-lint)" && \
	vet="$$(go tool -n busypeople.tech/server/cmd/analysis/funclayout)" && \
	licenses="$$(go tool -n github.com/google/go-licenses/v2)" && \
	for dir in $(SDK_DIRS); do \
		echo ">> Linting the SDK $$dir" && \
		(cd $$dir && go mod tidy -diff && \
		$(CURDIR)/scripts/check_sdk_imports $(addprefix busypeople.tech/server/,$(SDK_DIRS)) && \
		"$$lint" fmt -c $(CURDIR)/configs/golangci.yaml ./... && \
		"$$lint" run --path-mode=abs -c $(CURDIR)/configs/golangci.yaml ./... && \
		go vet -vettool="$$vet" ./... && \
		"$$licenses" check ./... --disallowed_types=forbidden,restricted,unknown --logtostderr=false \
			--stderrthreshold=ERROR) || exit 1; \
	done

# Runs each SDK's tests, with the race detector; SDK_JUNIT_FILE, when set,
# receives the JUnit reports, one per SDK: report-sdk.xml gives
# report-sdk-integration.xml, report-sdk-saasclient.xml (CI).
sdk-test: go-check
	@gotestsum="$$(go tool -n gotest.tools/gotestsum)" && \
	for dir in $(SDK_DIRS); do \
		echo ">> Running the tests of the SDK $$dir" && \
		junit="$${SDK_JUNIT_FILE:+$(CURDIR)/$${SDK_JUNIT_FILE%.xml}-$$(basename $$dir).xml}" && \
		(cd $$dir && "$$gotestsum" --junitfile "$${junit:-/dev/null}" --format pkgname -- -race -timeout 2m ./...) || exit 1; \
	done

# Serves the Go documentation of the code on http://localhost:6060.
go-doc: go-check
	@echo ">> Launching go doc server"
	@go tool pkgsite -http=localhost:6060

# Writes coverage.out and prints the coverage per function, generated code,
# test helpers and third-party code excluded.
go-cover: go-check
	@echo ">> Generating test coverage file"
	@go test $$(go list ./... | grep -v -E '/testhelpers|/thirdparty|cmd/githooks') -coverprofile=coverage.out
	@grep -v -E '\.gen\.go|\.sql\.go|\.enum\.go|\.pb\.go' coverage.out > coverage.filtered.out
	@go tool cover -func=coverage.filtered.out
	@rm -f coverage.filtered.out

# Checks the SQL: queries compile against the schema, sqlc's vet rules pass,
# and the migrations follow the style rules (cmd/sqlcheck).
sql-lint:
	@echo ">> Statically checking SQL for syntax and type errors"
	@go tool sqlc -f configs/sqlc.yaml compile
	@echo ">> Examining queries"
	@go tool sqlc -f configs/sqlc.yaml vet
	@echo ">> Checking SQL migration style"
	@go run ./cmd/sqlcheck db/migrations

# Generates the repository code (*.sql.go, models) from the SQL queries.
sql-generate:
	@echo ">> Generating SQL code"
	@go tool sqlc -f configs/sqlc.yaml generate

# Generates the mocks of the interfaces into testhelpers/ (mockery).
mocks:
	@echo ">> Generating mocks"
	@go tool mockery --config configs/mockery.yaml

# Extracts the translatable strings into the .pot files, then merges them
# into the .po files of locales/.
i18n-update:
	@echo ">> Updating pot files for sources ..."
	@go tool xgettext .
	@echo ">> Updating po files ..."
	@go tool locales-update locales

temp 	= $(subst /, ,$@)
os 		= $(word 1, $(temp))
arch 	= $(word 2, $(temp))
ext     = $(shell if [ "$(os)" = "windows" ]; then echo ".exe"; fi)

# One target per platform (linux/amd64, darwin/arm64, ...): generates the
# code, then builds dist/<command>-<os>-<arch> of each RELEASED command with
# the version, stripped (no symbols nor debug information, no local paths).
$(PLATFORMS): go-check generate
	@for cmd in $(RELEASED); do \
		echo ">> Building $$cmd for $(os)/$(arch) ..."; \
		GOOS=$(os) GOARCH=$(arch) go build -trimpath -ldflags "-s -w $(LDFLAGS)" \
			-o "dist/$$cmd-$(os)-$(arch)$(ext)" "./cmd/$$cmd" || exit 1; \
	done

# Builds the RELEASED commands for every platform.
go-build-platforms: $(PLATFORMS)
# Same as go-build-platforms.
go-build: go-build-platforms $(PLATFORMS)

# Static Linux binaries of the images, into IMAGE_BIN_DIR/<arch> for each of
# IMAGE_ARCHS: the RELEASED commands and goose, and the license texts the images carry into
# IMAGE_BIN_DIR/licenses. The generated code must already be there (no generate step).
# Without git (the image's build context), pass the version on the command
# line: make image-binaries VERSION=v1.2.3 BUILD=<commit sha>
image-binaries: go-check
	@echo ">> Building the image binaries ($(VERSION)) into $(IMAGE_BIN_DIR)"
	@export CGO_ENABLED=0 GOOS=linux; for arch in $(IMAGE_ARCHS); do \
		for cmd in $(RELEASED); do \
			GOARCH=$$arch go build -trimpath -ldflags "-s -w $(LDFLAGS)" -o "$(IMAGE_BIN_DIR)/$$arch/$$cmd" "./cmd/$$cmd" || exit 1; \
		done; \
		GOARCH=$$arch go build -trimpath -ldflags "-s -w" -o "$(IMAGE_BIN_DIR)/$$arch/goose" github.com/pressly/goose/v3/cmd/goose || exit 1; \
	done
	@GOOS= GOARCH= $(GO) run ./cmd/licences -image '$(IMAGE_BIN_DIR)/licenses'

# Applies the pending migrations to GOOSE_DBSTRING (configs/goose.env).
db-migrate:
	@go tool goose -v -dir db/migrations postgres "${GOOSE_DBSTRING}" up

# Rolls back every migration: the database ends up empty.
db-reset:
	@go tool goose -v -dir db/migrations postgres "${GOOSE_DBSTRING}" down-to 0

# Applies the next pending migration only.
db-next:
	@go tool goose -v -dir db/migrations postgres "${GOOSE_DBSTRING}" up-by-one

# Rolls back the last applied migration.
db-prev:
	@go tool goose -v -dir db/migrations postgres "${GOOSE_DBSTRING}" down

# Regenerates CHANGELOG.md from the commits; the main pipeline runs it after
# each merge, never by hand. With NEXT_TAG (v1.2.3), the unreleased commits
# go under that version: the release job's changelog, before it tags.
changelog:
	@echo ">> Updating changelog ..."
	@go tool git-chglog -c configs/git-chglog.yml $(if $(NEXT_TAG),--next-tag $(NEXT_TAG)) -o CHANGELOG.md

# Prints the changelog section of one release (TAG, the latest tag by
# default), without its heading: the notes of its GitHub release. Needs
# the tags and the history up to the previous one.
release-notes:
	@go tool git-chglog -c configs/git-chglog.yml $(or $(TAG),$(VERSION)) | \
		awk -v tag='$(or $(TAG),$(VERSION))' ' \
			/^## / { if (index($$0, "[" tag "]") || index($$0, "## " tag " ")) { on = 1; next } else if (on) exit } \
			/^\[/ { if (on) exit } \
			on' | sed -e '/./,$$!d'

# Updates the Swagger UI embedded in thirdparty/swagger/ to the latest release.
swagger-ui-update:
	@./scripts/update_swagger_ui

# Saves the third-party licenses, then builds the RELEASED commands for every
# platform.
build: licenses go-build
# Checks that the toolchain is installed.
checks: go-check
# Removes the built binaries and the generated code.
clean: clean-bin go-clean
# Downloads the Go modules.
deps: go-deps
# Generates all the code: go generate, sqlc, licences, formatting, mocks.
generate: go-generate sql-generate licences-generate go-format mocks api-client
# All the checks of CI's lint job: generated files, the committed API
# client, SQL, Go, the SDK, licenses.
lint: check-generated api-client-check sql-lint go-lint sdk-lint license-check
# Sets up a fresh clone: hooks, clean, modules, generated code.
prepare: install-hooks clean go-deps generate
# Runs the tests, the SDK's included.
test: go-test sdk-test
# What CI runs: prepare, lint, test.
ci: prepare lint test
