# Go Makefile - Rev 2026-12-02
# Copyright (C) 2026 pierow2K. Released under the MIT License.

# Build configuration
ifndef VERSION
VERSION			:= v0.0.2
endif

DIST_DIR		?= ./dist

# DOC_DIR holds the manual source and generated documentation.
DOC_DIR			?= ./doc

INSTALL_PATH	?= /usr/local/bin

MAN_PATH		?= /usr/local/share/man/man1

# Root Go import path and executable name.
PKGS			= $(shell go list)

MODULE			= $(shell echo "${PKGS}" | sed 's|.*/||')

# Release targets, listed as GOOS/GOARCH pairs.
PLATFORMS		:=	darwin/amd64  darwin/arm64  \
					linux/amd64   linux/arm64   \
					windows/amd64 windows/arm64

# Swagger output and the source of its annotations.
SWAGGER_DOCS	:= ./internal/server/docs
SWAGGER_SOURCE	:= ./internal/server/server.go

# Pin repository tooling independently of the application modules.
SWAG_VERSION        := v1.16.6
STATICCHECK_VERSION := v0.7.0
MODERNIZE_VERSION   := v0.53.0

# Go package that owns the metadata set by linker flags.
LD_VAR_PATH	:= ${PKGS}/cmd

ifndef BUILD_DATE
BUILD_DATE		:= $(shell date +%FT%T%z)
endif

ifndef COPYRIGHT_DATE
COPYRIGHT_DATE	:= $(shell date +%Y)
endif

# Set DEBUG_SYMBOLS=1 to keep symbols and DWARF data.
DEBUG_SYMBOLS ?= 0
ifneq ($(DEBUG_SYMBOLS),1)
STRIP_FLAGS := -s -w
endif

LDFLAGS := $(STRIP_FLAGS) \
	-X $(LD_VAR_PATH).BuildDate=$(BUILD_DATE) \
	-X $(LD_VAR_PATH).CopyrightDate=$(COPYRIGHT_DATE) \
	-X $(LD_VAR_PATH).Version=$(VERSION)

# Override OUTPUT when calling compile directly.
OUTPUT ?= bin/$(MODULE)

GOFLAGS			?= -trimpath -mod=readonly -modcacherw

MAN_DATE		:= $(shell date +%F)

# Color the build message prefix when the terminal supports it.
MESSAGE_PREFIX  := $(shell \
					if [ "$$(tput colors 2> /dev/null || echo 0)" -ge 8 ]; then \
						printf "\033[34;1m▶\033[0m" \
					else printf "▶"; \
					fi)


.PHONY: all
all: source license man ${PLATFORMS} # @HELP Creates source archive and binaries for all platforms
	$(info ${MESSAGE_PREFIX} Removing PDF man page build artifact from ${DIST_DIR}")
	@rm -f ${DIST_DIR}/${MODULE}.1.pdf

	$(info ${MESSAGE_PREFIX} Creating PDF man page for release)
	@echo "\t${MESSAGE_PREFIX} Copying PDF man page to ${DIST_DIR}/${MODULE}_${VERSION}.1.pdf"
	@cp "${DOC_DIR}/${MODULE}.1.pdf" "${DIST_DIR}/${MODULE}_${VERSION}.pdf"

	@echo "\t${MESSAGE_PREFIX} Adding SHA256 checksum for PDF man page in ${DIST_DIR}"
	@cd ${DIST_DIR} && gsha256sum "${MODULE}_${VERSION}.pdf" \
		>> ${MODULE}_${VERSION}_sha256_checksums.txt
	@echo "${MESSAGE_PREFIX}${MESSAGE_PREFIX} SUCCESS: Release files created in ${DIST_DIR}"
	$(info ${MESSAGE_PREFIX} Resetting ownership of generated files and dirs)
	@chown -R $$(logname) ${DOC_DIR}/ ${DIST_DIR}/ ./LICENSE .git/index

${PLATFORMS}: man
	@${MAKE} GOOS=$(firstword $(subst /, ,$@)) GOARCH=$(lastword $(subst /, ,$@)) binary
	$(info ${MESSAGE_PREFIX} Updating SHA256 checksums in ${DIST_DIR}")
	@cd ${DIST_DIR} && gsha256sum "${MODULE}_${VERSION}"*.tar.gz \
		> ${MODULE}_${VERSION}_sha256_checksums.txt

# Run vet separately so the race tests can skip their vet pass.
.PHONY: audit
audit: #@HELP Runs quality control checks
	$(info ${MESSAGE_PREFIX} Running quality control checks for ${MODULE})
	@echo "-${MESSAGE_PREFIX} Running 'go mod verify'"
	@go mod verify
	@echo "-${MESSAGE_PREFIX} Running 'go vet'"
	@go vet ./...
	@echo "-${MESSAGE_PREFIX} Running 'staticcheck'"
	@go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) -checks=all ./...
	@echo "-${MESSAGE_PREFIX} Running 'govulncheck'"
	@go run golang.org/x/vuln/cmd/govulncheck@latest -show verbose ./...
	@echo "-${MESSAGE_PREFIX} Removing test cache for ${MODULE}"
	@go clean -testcache
	@echo "-${MESSAGE_PREFIX} Running 'go test'"
	@go test -race -vet=off ./...

# Package one GOOS/GOARCH build. The platform targets generate the manual first.
.PHONY: binary
binary:
	@echo "-${MESSAGE_PREFIX} Building ${MODULE}_${VERSION}_${GOOS}-${GOARCH}"
	@${MAKE} compile OUTPUT="${DIST_DIR}/${MODULE}$(if $(findstring windows,${GOOS}),.exe,)"
	@cp ${DOC_DIR}/${MODULE}.1 ${DIST_DIR}/
	@cp ${DOC_DIR}/${MODULE}.1.pdf ${DIST_DIR}/
	@cp LICENSE ${DIST_DIR}/
	@tar \
		-czf ${DIST_DIR}/${MODULE}_${VERSION}_${GOOS}-${GOARCH}.tar.gz \
    	-C dist \
		${MODULE}$(if $(findstring windows,${GOOS}),.exe,) \
		${MODULE}.1 \
		${MODULE}.1.pdf \
		LICENSE
	@rm -f \
		${DIST_DIR}/${MODULE}$(if $(findstring windows,${GOOS}),.exe,) \
		${DIST_DIR}/${MODULE}.1 \
		${MODULE}.1.pdf \
		${DIST_DIR}/LICENSE


# Shared compiler entry point for local, release, and container builds.
.PHONY: compile
compile:
	@GOFLAGS="${GOFLAGS}" go build -ldflags="${LDFLAGS}" -o "${OUTPUT}" ${PKGS}

# Restore the login user's ownership after a build run with sudo.
.PHONY: build
build: #@HELP Builds a binary for the current architecture in ./bin
	$(info ${MESSAGE_PREFIX} Building binary as bin/${MODULE})
	@${MAKE} compile OUTPUT="bin/${MODULE}"
	@USER=$(or $(shell logname 2>/dev/null),$(shell id -un)) && \
	chown $${USER} bin/${MODULE}
	@chmod 755 bin/${MODULE}


.PHONY: clean
clean: # @HELP Removes build artifacts, clears the test cache, and tidies Go modules
	$(info ${MESSAGE_PREFIX} Removing generated files and caches)
	@echo "\t-${MESSAGE_PREFIX} Removing test cache for ${MODULE}"
	@go clean -testcache
	@echo "\t-${MESSAGE_PREFIX} Removing './bin' and '${DIST_DIR}/' directories"
	@rm -Rf \
		./bin/ \
		${DIST_DIR}/
	@echo "\t-${MESSAGE_PREFIX} Recreating './bin' and '${DIST_DIR}/'"
	@mkdir -p ./bin ${DIST_DIR}/
	@echo "\t-${MESSAGE_PREFIX} Creating '.gitkeep' in './bin' and '${DIST_DIR}/'"
	@touch \
		./bin/.gitkeep \
		${DIST_DIR}/.gitkeep
	@echo "\t-${MESSAGE_PREFIX} Removing generated man pages"
	@rm -f \
		${DOC_DIR}/${MODULE}.1          \
		${DOC_DIR}/${MODULE}.1.pdf
	@echo "\t-${MESSAGE_PREFIX} Removing 'coverage.out'"
	@rm -f coverage.out
	@echo "\t-${MESSAGE_PREFIX} Running 'go mod tidy'"
	@go mod tidy


.PHONY: coverage
coverage: # @HELP Produces an HTML coverage report in the documentation directory
	$(info ${MESSAGE_PREFIX} Producing HTML unit test coverage report)
	@echo "\t-${MESSAGE_PREFIX} Removing test cache for ${MODULE}"
	@go clean -testcache
	@echo "\t-${MESSAGE_PREFIX} Running go test"
	@go test ./... -race -cover -covermode=atomic -coverprofile=coverage.out
	@echo "\n\t-${MESSAGE_PREFIX} Generating coverage report as '${DOC_DIR}/coverage.html'"
	@go tool cover -html=coverage.out -o ${DOC_DIR}/coverage.html
	@echo "\t-${MESSAGE_PREFIX} Removing 'coverage.out'"
	@rm -f coverage.out

.PHONY: graph
graph: # @HELP Update the code review graph
	$(info ${MESSAGE_PREFIX} Running code-review-graph build)
	@code-review-graph build

# Target descriptions come from inline @HELP comments.
.PHONY: help
help: # @HELP Prints this message
	$(info ${MESSAGE_PREFIX} HELP:)
	@echo "\n${MESSAGE_PREFIX} VARIABLES:"
	@echo "\tBUILD_DATE     = ${BUILD_DATE}"
	@echo "\tCOPYRIGHT_DATE = ${COPYRIGHT_DATE}"
	@echo "\tGOARCH         = ${GOARCH}"
	@echo "\tGOFLAGS        = ${GOFLAGS}"
	@echo "\tGOOS           = ${GOOS}"
	@echo "\tLDFLAGS        = ${LDFLAGS}"
	@echo "\tMODULE         = '${MODULE}'"
	@echo "\tPKGS           = ${PKGS}"
	@echo "\tSWAGGER_DOCS   = ${SWAGGER_DOCS}"
	@echo "\tSWAGGER_SOURCE = ${SWAGGER_SOURCE}"
	@echo "\tVERSION        = ${VERSION}"
	@echo "\n${MESSAGE_PREFIX} BUILD PLATFORMS:"
	@echo "${PLATFORMS}"
	@echo "\n${MESSAGE_PREFIX} TARGETS FOR MAKE:"
	@grep -E '^.*:.*# *@HELP' ${MAKEFILE_LIST} |   \
		awk 'BEGIN {FS = ":.*# *@HELP"};           \
			 { gsub(/:.*/, "", $$1);               \
			 printf "  %-12s %s\n", $$1, $$2 } ' | \
		sort

# Remove the local binary after installing it.
.PHONY: install
install: build man # @HELP Installs binary and man page
	$(info ${MESSAGE_PREFIX} Installing to ${INSTALL_PATH}/${MODULE})
	@install -d -m 755 ${INSTALL_PATH}
	@install -m 755 bin/${MODULE} ${INSTALL_PATH}/${MODULE}
	$(info ${MESSAGE_PREFIX} Ensuring existence of ${MAN_PATH} and installing man page)
	@install -d -m 755 ${MAN_PATH}
	@install -m 644 ${DOC_DIR}/${MODULE}.1 ${MAN_PATH}/${MODULE}.1
	$(info ${MESSAGE_PREFIX} Removing binary artifact)
	@rm -f bin/${MODULE}
	$(info ${MESSAGE_PREFIX} Resetting ownership of generated files and dirs)
	@chown -R $$(logname) ${DOC_DIR}/ ${DIST_DIR}/ ./LICENSE .git/index

.PHONY: license
license: # @HELP Updates the copyright date in the license file
	$(info ${MESSAGE_PREFIX} Setting copyright date in the license file)
	@sed \
		'/Copyright (c) [0-9]\{4\}/s/[0-9]\{4\}/${COPYRIGHT_DATE}/' \
		LICENSE > LICENSE.tmp
	@mv LICENSE.tmp LICENSE


.PHONY: lint
lint: # @HELP Checks Go source with golangci-lint
	$(info ${MESSAGE_PREFIX} Running golangci-lint run ./...)
	@golangci-lint run --config .golangci.yml ./...


# Expand release metadata and reject leftover placeholders before rendering.
.PHONY: man
man: # @HELP Uses Pandoc to build the man page and PDF
	$(info ${MESSAGE_PREFIX} Creating man page from Markdown file)
	@set -eu; \
		tmp=$$(mktemp "${DOC_DIR}/${MODULE}.1-build.XXXXXX"); \
		trap 'rm -f "$$tmp"' 0; \
		sed -e 's/{{copyright_date}}/${COPYRIGHT_DATE}/g' \
			-e 's/{{date}}/${MAN_DATE}/g' \
			-e 's/{{version}}/${VERSION}/g' \
			"${DOC_DIR}/${MODULE}.1.md" > "$$tmp"; \
		if grep -nE '\{\{[^}]*\}\}' "$$tmp"; then \
			printf '%s\n' 'Unresolved placeholder in the manual template' >&2; \
			exit 1; \
		fi; \
		pandoc --standalone --from markdown --to man \
			--output "${DOC_DIR}/${MODULE}.1" "$$tmp"; \
		pandoc --standalone --from man -V geometry:margin=1in \
			--metadata title="${MODULE} ${VERSION}" \
			--to pdf --output "${DOC_DIR}/${MODULE}.1.pdf" "${DOC_DIR}/${MODULE}.1"

.PHONY: modern
modern: # @HELP Applies modernize fixes to Go source
	@echo "${MESSAGE_PREFIX} ${MODULE} Modernize\n"
	@go run golang.org/x/tools/go/analysis/passes/modernize/cmd/modernize@$(MODERNIZE_VERSION) -fix ./...

.PHONY: run
run: # @HELP Runs the application
	$(info ${MESSAGE_PREFIX} Running ${PKGS})
	@go run ${PKGS}


.PHONY: show-man
show-man: # @HELP Shows the man page (as built) using nroff
	$(info ${MESSAGE_PREFIX} Displaying ${DOC_DIR}/${MODULE}.1 man page)
	@man ${DOC_DIR}/${MODULE}.1


.PHONY: show-version
show-version: # @HELP Shows the application version
	$(info ${MESSAGE_PREFIX} ${MODULE} Version ${VERSION})
	@echo

.PHONY: source
source: # @HELP Archives tracked files outside site/
	$(info ${MESSAGE_PREFIX} Creating source archive ${DIST_DIR}/${MODULE}_${VERSION}.tar.gz)
	mkdir -p ${DIST_DIR}
	$(info ${MESSAGE_PREFIX} Archive contains the following files:)
	@git ls-files -z | grep -vz '^site/' | \
		tar --null -T - -zcvf ${DIST_DIR}/${MODULE}_${VERSION}.tar.gz

# Swag v1.16.6 omits the final newline in its JSON output.
.PHONY: swag
swag: # @HELP Update Swagger documentation using `swag init`
	$(info ${MESSAGE_PREFIX} Generating Swagger documentation in $(SWAGGER_DOCS))
	@go run github.com/swaggo/swag/cmd/swag@$(SWAG_VERSION) init -g "$(SWAGGER_SOURCE)" -o "$(SWAGGER_DOCS)" --outputTypes json,yaml
	@printf '\n' >> "$(SWAGGER_DOCS)/swagger.json"

.PHONY: test
test: # @HELP Runs tests with the race detector
	$(info ${MESSAGE_PREFIX} Removing test cache for ${MODULE})
	@go clean -testcache
	$(info ${MESSAGE_PREFIX} Running unit tests for ${MODULE})
	@go test -race ./...

.PHONY: tree
tree: # @HELP List files and directories in a tree-like format
	$(info ${MESSAGE_PREFIX} ${MODULE} Project Files)
	@tree --charset=unicode --gitignore --noreport -I '__pycache__'

.PHONY: tree-dir
tree-dir: # @HELP List only directories in a tree-like format
	$(info ${MESSAGE_PREFIX} ${MODULE} Project Directories)
	@tree -d --charset=unicode --gitignore --noreport -I '__pycache__'

.PHONY: toc
toc: # @HELP Produces a table of contents using headings in the README
	@echo "${MESSAGE_PREFIX} ${MODULE} Table of Contents\n"
	@doctoc --minlevel 2 --stdout README.md
