# Run `make help` to list the targets.

GO     ?= go
PYTHON ?= python3
# The repository that `run` and `screens` look at.
REPO   ?= .

GOVULNCHECK_VERSION ?= latest

# Go always optimises. These flags drop the symbol table, debugging data and
# local paths, which makes the program smaller. Crash traces still work.
PROD_FLAGS := -trimpath -ldflags "-s -w"

# The syntax colours come from grammars with licenses of their own. These four are under
# the GPL and the MPL, so inloop, which is under the Apache License, leaves them out. The
# library has a tag for each grammar to put in, and this makes the list of all others.
NO_GRAMMARS := caddy disassembly jq nim
GRAMMAR_DIR := $(shell $(GO) list -f '{{.Dir}}' github.com/odvcencio/gotreesitter/grammars)
GRAMMARS    := $(filter-out $(NO_GRAMMARS),$(patsubst z_subset_blob_embed_%.go,%,$(notdir $(wildcard $(GRAMMAR_DIR)/z_subset_blob_embed_*.go))))
ifeq ($(GRAMMARS),)
$(error No grammars found. Is Go installed, and can it download modules?)
endif
comma := ,
empty :=
TAGS  := grammar_subset,gotreesitter_no_copyleft,$(subst $(empty) $(empty),$(comma),$(GRAMMARS:%=grammar_subset_%))
# Every go command below gets the tags from here, unless it has -tags itself.
export GOFLAGS := $(GOFLAGS) -tags=$(TAGS)

# The systems of a release, each with the processor as `uname -m` names it there.
DIST := macos-arm64 macos-x86_64 linux-aarch64 linux-x86_64

.DEFAULT_GOAL := build
.PHONY: help build prod dist run install fmt fmt-check tidy tidy-check vet test race screens vuln check

help: ## List the targets
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "  %-12s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: ## Compile ./inloop (the default)
	$(GO) build -o inloop .

prod: ## Compile a smaller ./inloop for everyday use, without debugging data
	$(GO) build $(PROD_FLAGS) -o inloop .

dist: ## Compile inloop for macOS and Linux into dist/, as in a release
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build $(PROD_FLAGS) -o dist/macos-arm64/inloop .
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build $(PROD_FLAGS) -o dist/macos-x86_64/inloop .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build $(PROD_FLAGS) -o dist/linux-aarch64/inloop .
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build $(PROD_FLAGS) -o dist/linux-x86_64/inloop .
	$(GO) run ./tools/notices > dist/THIRD_PARTY_NOTICES
	cp LICENSE dist/LICENSE
	cd dist && for n in $(DIST); do COPYFILE_DISABLE=1 tar -czf inloop-$$n.tar.gz -C $$n inloop -C .. LICENSE THIRD_PARTY_NOTICES || exit 1; done
	cd dist && shasum -a 256 $(DIST:%=inloop-%.tar.gz) > checksums.txt

run: build ## Compile and open inloop on REPO (default: this one)
	cd "$(REPO)" && "$(CURDIR)/inloop"

install: ## Install the smaller inloop where go install puts programs
	$(GO) install $(PROD_FLAGS) .

fmt: ## Format the Go code
	$(GO) fmt ./...

fmt-check: ## Fail if any Go code is not formatted
	@files=$$(gofmt -l .) || exit 1; \
	if [ -n "$$files" ]; then echo "Not formatted (run make fmt):"; echo "$$files"; exit 1; fi

tidy: ## Update go.mod and go.sum to match the code
	$(GO) mod tidy

tidy-check: ## Fail if go.mod or go.sum is out of date, or a module was altered
	$(GO) mod tidy -diff
	$(GO) mod verify

vet: ## Look for likely mistakes, in the normal and debug builds
	$(GO) vet ./...
	@echo "$(GO) vet -tags inloopdebug,... ./..."; $(GO) vet -tags inloopdebug,$(TAGS) ./...

test: ## Run the tests, with the speed checks that race leaves out
	$(GO) run ./test/all

race: ## Run the tests with the race detector, some of them shortened
	$(GO) run ./test/all -race

screens: ## Compare inloop's screens on REPO in a simulated terminal
	@echo "$(GO) build -tags inloopdebug,... -o inloop-debug ."; $(GO) build -tags inloopdebug,$(TAGS) -o inloop-debug .
	$(PYTHON) test/terminal/screens.py "$(REPO)"
	$(PYTHON) test/terminal/pictures.py
	$(PYTHON) test/terminal/conflicts.py

vuln: ## Check the code and its modules for known vulnerabilities (needs the network)
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

check: fmt-check tidy-check vet race vuln build ## Everything to run before pushing
