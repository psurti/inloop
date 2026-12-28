# Run `make help` to list the targets.

GO     ?= go
PYTHON ?= python3
# The repository that `run` and `screens` look at.
REPO   ?= .

GOVULNCHECK_VERSION ?= latest

# Go always optimises. These flags drop the symbol table, debugging data and
# local paths, which makes the program smaller. Crash traces still work.
PROD_FLAGS := -trimpath -ldflags "-s -w"

.DEFAULT_GOAL := build
.PHONY: help build prod dist run install fmt fmt-check tidy tidy-check vet test race screens vuln check

help: ## List the targets
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "  %-12s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: ## Compile ./zm (the default)
	$(GO) build -o zm .

prod: ## Compile a smaller ./zm for everyday use, without debugging data
	$(GO) build $(PROD_FLAGS) -o zm .

dist: ## Compile zm for Apple and Intel Macs into dist/, as in a release
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build $(PROD_FLAGS) -o dist/arm64/zm .
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build $(PROD_FLAGS) -o dist/x86_64/zm .
	tar -czf dist/zm-macos-arm64.tar.gz -C dist/arm64 zm
	tar -czf dist/zm-macos-x86_64.tar.gz -C dist/x86_64 zm
	cd dist && shasum -a 256 zm-macos-arm64.tar.gz zm-macos-x86_64.tar.gz > checksums.txt

run: build ## Compile and open zm on REPO (default: this one)
	cd "$(REPO)" && "$(CURDIR)/zm"

install: ## Install the smaller zm where go install puts programs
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
	$(GO) vet -tags zmdebug ./...

test: ## Run the tests, with the speed checks that race leaves out
	$(GO) run ./test/all

race: ## Run the tests with the race detector, some of them shortened
	$(GO) run ./test/all -race

screens: ## Compare zm's screens on REPO in a simulated terminal
	$(GO) build -tags zmdebug -o zm-debug .
	$(PYTHON) test/terminal/screens.py "$(REPO)"
	$(PYTHON) test/terminal/pictures.py
	$(PYTHON) test/terminal/conflicts.py

vuln: ## Check the code and its modules for known vulnerabilities (needs the network)
	$(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

check: fmt-check tidy-check vet race vuln build ## Everything to run before pushing
