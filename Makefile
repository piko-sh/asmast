# Copyright 2026 PolitePixels Limited
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

GO ?= go
GOLANGCI_LINT ?= golangci-lint
FUZZTIME ?= 60s
DURATION ?= 5m
ARCH ?= all

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-22s\033[0m %s\n", $$1, $$2}'

.PHONY: generate
generate: ## Refresh tables and headers from GOROOT
	$(GO) run ./internal/cmd/gentables

.PHONY: generate-validate
generate-validate: ## Check generated files against GOROOT
	$(GO) run ./internal/cmd/gentables -validate

.PHONY: build
build: ## Build all packages
	$(GO) build ./...
	$(GO) -C cmd/asmast-fuzz build ./...

.PHONY: test
test: ## Run all tests using the Go source tree
	$(GO) test ./...
	$(GO) -C cmd/asmast-fuzz test ./...

.PHONY: test-short
test-short: ## Run the test suite without the corpus and oracle tests
	$(GO) test -short ./...
	$(GO) -C cmd/asmast-fuzz test -short ./...

.PHONY: test-race
test-race: ## Run the test suite with the race detector
	$(GO) test -race ./...
	$(GO) -C cmd/asmast-fuzz test -race ./...

.PHONY: test-cover
test-cover: ## Run the test suite with per-package coverage
	$(GO) test -cover ./...
	$(GO) -C cmd/asmast-fuzz test -cover ./...

.PHONY: corpus
corpus: ## Compare GOROOT files with the Go assembler
	$(GO) test -count=1 -run Corpus -v ./internal/corpus/...

.PHONY: parity
parity: ## Compare on GOROOT corpora with real go_asm.h headers and the snippet suite
	ASMAST_GO_ASM_HEADERS=1 $(GO) test -count=1 -run 'CorpusGo|Snippets' -v -timeout 60m ./internal/corpus/... ./internal/snippets/...
	ASMAST_GO_ASM_HEADERS=1 $(GO) -C cmd/asmast-fuzz test -count=1 -run 'Differential' -v -timeout 60m ./internal/fuzz/...

.PHONY: parity-projects
parity-projects: ## Compare all corpora and the modules in ASMAST_PROJECTS
	@test -n "$(ASMAST_PROJECTS)" || { echo "parity-projects: set ASMAST_PROJECTS=root=module[:testdata],..." >&2; exit 1; }
	ASMAST_PROJECTS="$(ASMAST_PROJECTS)" ASMAST_GO_ASM_HEADERS=1 $(GO) test -count=1 -run 'Corpus|Snippets' -v -timeout 60m ./internal/corpus/... ./internal/snippets/...
	ASMAST_PROJECTS="$(ASMAST_PROJECTS)" ASMAST_GO_ASM_HEADERS=1 $(GO) -C cmd/asmast-fuzz test -count=1 -run 'Differential' -v -timeout 60m ./internal/fuzz/...

.PHONY: fuzz
fuzz: ## Run every native fuzz target for FUZZTIME each
	$(GO) test -run '^$$' -fuzz '^FuzzScanner$$' -fuzztime $(FUZZTIME) ./scanner
	$(GO) test -run '^$$' -fuzz '^FuzzPreprocess$$' -fuzztime $(FUZZTIME) ./preprocess
	$(GO) test -run '^$$' -fuzz '^FuzzParse$$' -fuzztime $(FUZZTIME) .
	$(GO) test -run '^$$' -fuzz '^FuzzExpandNeverPanics$$' -fuzztime $(FUZZTIME) ./decode

.PHONY: parity-fuzz
parity-fuzz: ## Run the differential fuzzer (ARCH, DURATION)
	$(GO) -C cmd/asmast-fuzz run . -arch $(ARCH) -duration $(DURATION)

.PHONY: bench
bench: ## Run the benchmarks
	$(GO) test -run '^$$' -bench . -benchmem ./...

.PHONY: lint
lint: ## Run golangci-lint across host, Windows and the fuzzer module
	$(GOLANGCI_LINT) run ./...
	GOOS=windows $(GOLANGCI_LINT) run ./...
	cd cmd/asmast-fuzz && $(GOLANGCI_LINT) run --config ../../.golangci.yml ./...

.PHONY: vet
vet: ## Run go vet across host, Windows and the fuzzer module
	$(GO) vet ./...
	GOOS=windows $(GO) vet ./...
	$(GO) -C cmd/asmast-fuzz vet ./...

.PHONY: crossarch
crossarch: ## Cross-compile for Windows and macOS
	GOOS=windows $(GO) build ./...
	GOOS=darwin $(GO) build ./...

.PHONY: tidy
tidy: ## Tidy the module dependencies
	$(GO) mod tidy
	$(GO) -C cmd/asmast-fuzz mod tidy

.PHONY: fmt
fmt: ## Format the source tree
	$(GO) fmt ./...
	$(GO) -C cmd/asmast-fuzz fmt ./...

.PHONY: fmt-check
fmt-check: ## Fail when any file needs gofmt
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "gofmt needs to be run on:"; echo "$$files"; exit 1; fi

.PHONY: tidy-check
tidy-check: ## Fail when go.mod or go.sum is not tidy
	$(GO) mod tidy -diff
	$(GO) -C cmd/asmast-fuzz mod tidy -diff

.PHONY: check
check: fmt-check tidy-check vet lint crossarch generate-validate test-race ## Run pull request checks
