GO               ?= go
GOLANGCI_VERSION := v2.14.0
VULN_VERSION     := v1.11.0
GORELEASER_VERSION := v2.20.7
# This is built first, because it can check the code for other systems only if it runs on this one.
GOLANGCI         := bin/golangci-lint-$(GOLANGCI_VERSION)
GORELEASER       := $(GO) run github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION)
GOVULNCHECK      := $(GO) run golang.org/x/vuln/cmd/govulncheck@$(VULN_VERSION)
# Tests never connect to a real password manager, so some code for that is not covered.
MIN_COVERAGE     := 97
FUZZTIME         ?= 15s
# What "make build" uses and makes. The tests change these, so that they leave dist and bin alone.
CONFIG           ?= .goreleaser.yaml
DIST             ?= dist
OUTPUT           ?= bin/credrun
# Where our own code is. There is other code in bin.
SOURCES          := *.go cmd integration internal
# What builds for other systems. The name changes with the script, so that new versions are downloaded.
export TOOLS     := $(CURDIR)/bin/tools-$(shell cksum < installer/tools.sh | cut -d ' ' -f 1)
CROSS            := $(CURDIR)/installer/cc.sh
# The 1Password SDK without the large part that credrun does not use. GoReleaser builds with MODFILE.
SDK              := $(CURDIR)/bin/sdk-$(shell cat installer/trim-sdk.sh go.mod go.sum | cksum | cut -d ' ' -f 1)
export MODFILE   := $(SDK)/credrun.mod
# Every module that credrun needs. Most come with the 1Password SDK, and trim-sdk.sh leaves those out.
DEPENDENCIES     := \
	github.com/1password/onepassword-sdk-go \
	github.com/aws/aws-sdk-go-v2 \
	github.com/aws/smithy-go \
	github.com/dylibso/observe-sdk/go \
	github.com/extism/go-sdk \
	github.com/gobwas/glob \
	github.com/ianlancetaylor/demangle \
	github.com/keeper-security/secrets-manager-go/core \
	github.com/tetratelabs/wabin \
	github.com/tetratelabs/wazero \
	go.opentelemetry.io/proto/otlp \
	go.yaml.in/yaml/v3 \
	golang.org/x/oauth2 \
	golang.org/x/sys \
	google.golang.org/protobuf

.DEFAULT_GOAL := help

.PHONY: help
help: ## List the targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-16s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: check
check: deps-check fmt-check build-platforms release-check lint cover test-race fuzz vuln ## Run everything CI runs

.PHONY: deps-check
deps-check: ## Fail if go.mod is not tidy or credrun has gained a dependency
	$(GO) mod tidy -diff
	cd integration && $(GO) mod tidy -diff
	$(GO) mod verify
	@want="$$(printf '%s\n' $(DEPENDENCIES) | LC_ALL=C sort)"; \
	found="$$(GOOS=darwin CGO_ENABLED=1 $(GO) list -deps -test -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./... | grep . | LC_ALL=C sort -u)"; \
	if [ "$$found" != "$$want" ]; then \
		echo "the dependencies are not the ones listed in Makefile, found:"; echo "$$found"; exit 1; fi

# GoReleaser makes every copy of credrun, so that only .goreleaser.yaml says how.
.PHONY: build
build: $(SDK) ## Build bin/credrun for this computer
	$(GORELEASER) build --snapshot --clean --single-target --id "$$($(GO) env GOOS)" \
		--config '$(CONFIG)' --output '$(DIST)/credrun'
	mkdir -p "$$(dirname '$(OUTPUT)')"
	install -m 755 '$(DIST)/credrun' '$(OUTPUT)'

$(TOOLS):
	sh installer/tools.sh '$@'

$(SDK):
	sh installer/trim-sdk.sh '$@'

.PHONY: snapshot
snapshot: $(TOOLS) $(SDK) ## Build all of a release in dist, without publishing
	CROSS_CC='$(CROSS)' $(GORELEASER) release --snapshot --clean

# This makes only the installer again, with the same program.
.PHONY: next-msi
next-msi: ## Make a second Windows installer from "make snapshot", with the same version, to test replacing the first
	mkdir -p dist/next/program
	cp dist/windows_windows_amd64_v1/credrun.exe dist/next/program
	version=$$(jq -r '.tag | ltrimstr("v") | split("-")[0]' dist/metadata.json) && \
		sh installer/build-msi.sh '$(CURDIR)/dist/next/program/credrun.exe' amd64 "$$version" true

.PHONY: test-deb
test-deb: ## Install and remove the package from "make snapshot" in the oldest supported Ubuntu and Debian
	@set -e; for image in ubuntu:22.04 debian:12; do echo "$$image"; \
		docker run --rm --volume "$(CURDIR)/dist/credrun-linux-$$($(GO) env GOARCH).deb:/credrun.deb:ro" "$$image" sh -ec ' \
			apt-get update -qq; apt-get install -y -qq /credrun.deb >/dev/null; credrun version; \
			apt-get remove -y -qq credrun >/dev/null; test ! -e /usr/bin/credrun'; done

.PHONY: release
release: $(TOOLS) $(SDK) ## Build a tagged version, and upload it as a draft. Only the release workflow runs this
	CROSS_CC='$(CROSS)' $(GORELEASER) release --clean

.PHONY: release-check
release-check: ## Check the GoReleaser configuration
	$(GORELEASER) check

.PHONY: install
install: build ## Install credrun in GOPATH/bin
	@target="$$($(GO) list -f '{{.Target}}' ./cmd/credrun)"; \
		mkdir -p "$$(dirname "$$target")" && install -m 755 '$(OUTPUT)' "$$target"

.PHONY: fmt
fmt: ## Format the code
	gofmt -w $(SOURCES)

.PHONY: fmt-check
fmt-check: ## Fail if any file is not formatted
	@files="$$(gofmt -l $(SOURCES))"; if [ -n "$$files" ]; then \
		echo "not formatted, run 'make fmt':"; echo "$$files"; exit 1; fi

.PHONY: build-platforms
build-platforms: $(TOOLS) ## Compile the code and tests for every supported platform
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 CC='$(CROSS) aarch64-macos.13.0' $(GO) vet ./...
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=1 CC='$(CROSS) x86_64-macos.13.0' $(GO) vet ./...
	GOOS=linux GOARCH=amd64 CGO_ENABLED=1 CC='$(CROSS) x86_64-linux-gnu.2.34' $(GO) vet ./...
	GOOS=linux CGO_ENABLED=0 $(GO) vet ./...
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) vet ./...
	GOOS=windows GOARCH=arm64 CGO_ENABLED=0 $(GO) vet ./...

$(GOLANGCI):
	GOBIN='$(CURDIR)/bin' $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)
	mv bin/golangci-lint '$@'

.PHONY: lint
lint: $(GOLANGCI) ## Run golangci-lint for every supported system
	$(GOLANGCI) run ./...
	GOOS=linux CGO_ENABLED=0 $(GOLANGCI) run ./...
	GOOS=windows CGO_ENABLED=0 $(GOLANGCI) run ./...
	cd integration && ../$(GOLANGCI) run ./...

.PHONY: test
test: ## Run the tests
	$(GO) test ./...

.PHONY: test-docker
test-docker: ## Test with the real Docker: a Dockerfile and a Compose file
	CREDRUN_TEST_DOCKER=yes $(GO) test -count=1 -v -run '^TestDocker' ./cmd/credrun

.PHONY: test-integration
test-integration: build ## Test the finished program with real Vault and OpenBao servers, in containers
	cd integration && CREDRUN='$(abspath $(OUTPUT))' $(GO) test -count=1 -v ./...

.PHONY: test-race
test-race: ## Run the tests with the race detector
	$(GO) test -race ./...

.PHONY: cover
cover: $(SDK) ## Run the tests and fail if coverage of all but the stand-ins drops below MIN_COVERAGE
	$(GO) test -coverpkg=$$($(GO) list ./... | grep -v -e /sdktest -e /providertest | paste -sd, -) -coverprofile=coverage.out ./...
	# The programs are built with the smaller SDK, so test with that one too.
	$(GO) test -modfile='$(MODFILE)' ./internal/provider/onepassword/... ./cmd/credrun
	@$(GO) tool cover -func=coverage.out | awk '/^total:/ {sub("%", "", $$3); print "coverage: " $$3 "%"; \
		if ($$3 + 0 < $(MIN_COVERAGE)) {print "below the minimum of $(MIN_COVERAGE)%"; exit 1}}'

.PHONY: fuzz
fuzz: ## Run each fuzz test for FUZZTIME
	@set -e; for package in ./internal/config ./internal/dotenv; do \
		$(GO) test -run '^$$' -fuzz . -fuzztime $(FUZZTIME) $$package; done

.PHONY: vuln
vuln: ## Scan for known vulnerabilities, test code included
	$(GOVULNCHECK) -test ./...
