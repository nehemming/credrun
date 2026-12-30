GO               ?= go
GOLANGCI_VERSION := v2.14.0
VULN_VERSION     := v1.11.0
GORELEASER_VERSION := v2.20.7
NFPM_VERSION     := v2.49.2
# This is built first, because it can check the code for other systems only if it runs on this one.
GOLANGCI         := bin/golangci-lint-$(GOLANGCI_VERSION)
GORELEASER       := $(GO) run github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION)
NFPM             := $(GO) run github.com/goreleaser/nfpm/v2/cmd/nfpm@$(NFPM_VERSION)
GOVULNCHECK      := $(GO) run golang.org/x/vuln/cmd/govulncheck@$(VULN_VERSION)
# Tests never connect to a real password manager, so some code for that is not covered.
MIN_COVERAGE     := 97
FUZZTIME         ?= 15s
# What "make build" uses and makes. The tests change these, so that they leave dist and bin alone.
CONFIG           ?= .goreleaser.yaml
DIST             ?= dist
OUTPUT           ?= bin/credrun
# What "make deb" packages. It adds .deb to the name.
ARCH             ?= $(shell $(GO) env GOARCH)
PROGRAM          ?= bin/linux/credrun-linux-$(ARCH)
# Every module that is built into credrun. Most of them come with the 1Password SDK.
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
	found="$$($(GO) list -deps -test -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./... | grep . | LC_ALL=C sort -u)"; \
	if [ "$$found" != "$$want" ]; then \
		echo "the dependencies are not the ones listed in Makefile, found:"; echo "$$found"; exit 1; fi

# GoReleaser makes every copy of credrun, so that only .goreleaser.yaml says how.
.PHONY: build
build: ## Build bin/credrun for this computer
	$(GORELEASER) build --snapshot --clean --single-target --id "$$($(GO) env GOOS)" \
		--config '$(CONFIG)' --output '$(DIST)/credrun'
	mkdir -p "$$(dirname '$(OUTPUT)')"
	install -m 755 '$(DIST)/credrun' '$(OUTPUT)'

.PHONY: snapshot
snapshot: ## Build the macOS and Windows parts of a release in dist, without publishing
	$(GORELEASER) release --snapshot --clean

.PHONY: release-linux
release-linux: ## Build a tagged version for this Linux computer. Only the release workflow runs this
	mkdir -p bin/linux
	$(GORELEASER) build --clean --single-target --id linux --output '$(PROGRAM)'
	$(MAKE) deb

.PHONY: deb
deb: ## Package a Linux program that GoReleaser has just built, for Ubuntu and Debian
	PROGRAM='$(PROGRAM)' ARCH='$(ARCH)' VERSION="$$(sed 's/.*"version":"\([^"]*\)".*/\1/' dist/metadata.json)" \
		$(NFPM) package --config installer/nfpm.yaml --packager deb --target '$(PROGRAM).deb'

.PHONY: test-deb
test-deb: ## Install and remove the package in containers with the oldest supported Ubuntu and Debian
	@set -e; for image in ubuntu:22.04 debian:12; do echo "$$image"; \
		docker run --rm --volume '$(abspath $(PROGRAM)).deb:/credrun.deb:ro' "$$image" sh -ec ' \
			apt-get update -qq; apt-get install -y -qq /credrun.deb >/dev/null; credrun version; \
			apt-get remove -y -qq credrun >/dev/null; test ! -e /usr/bin/credrun'; done

.PHONY: release
release: ## Build a tagged version, and upload it as a draft. Only the release workflow runs this
	$(GORELEASER) release --clean

.PHONY: release-check
release-check: ## Check the GoReleaser configuration
	$(GORELEASER) check

.PHONY: install
install: build ## Install credrun in GOPATH/bin
	@target="$$($(GO) list -f '{{.Target}}' ./cmd/credrun)"; \
		mkdir -p "$$(dirname "$$target")" && install -m 755 '$(OUTPUT)' "$$target"

.PHONY: fmt
fmt: ## Format the code
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if any file is not formatted
	@files="$$(gofmt -l .)"; if [ -n "$$files" ]; then \
		echo "not formatted, run 'make fmt':"; echo "$$files"; exit 1; fi

.PHONY: build-platforms
build-platforms: ## Compile the code and tests for every supported platform
	CGO_ENABLED=1 GOARCH=arm64 $(GO) vet ./...
	CGO_ENABLED=1 GOARCH=amd64 $(GO) vet ./...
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
cover: ## Run the tests and fail if coverage of all but the stand-ins drops below MIN_COVERAGE
	$(GO) test -coverpkg=$$($(GO) list ./... | grep -v -e /sdktest -e /providertest | paste -sd, -) -coverprofile=coverage.out ./...
	@$(GO) tool cover -func=coverage.out | awk '/^total:/ {sub("%", "", $$3); print "coverage: " $$3 "%"; \
		if ($$3 + 0 < $(MIN_COVERAGE)) {print "below the minimum of $(MIN_COVERAGE)%"; exit 1}}'

.PHONY: fuzz
fuzz: ## Run each fuzz test for FUZZTIME
	@set -e; for package in ./internal/config ./internal/dotenv; do \
		$(GO) test -run '^$$' -fuzz . -fuzztime $(FUZZTIME) $$package; done

.PHONY: vuln
vuln: ## Scan for known vulnerabilities, test code included
	$(GOVULNCHECK) -test ./...
