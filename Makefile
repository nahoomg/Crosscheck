GOLANGCI_LINT_VERSION := v2.15.0
# Relative, because make splits words on spaces and a checkout path can contain them.
TOOLS := bin/tools
GOLANGCI_LINT := $(TOOLS)/golangci-lint

.PHONY: tools build test vet lint fmt check e2e

# Always reinstalls, so a version bump takes effect.
tools:
	GOBIN="$(CURDIR)/$(TOOLS)" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# Installs on first use.
$(GOLANGCI_LINT):
	$(MAKE) tools

build:
	go build -o bin/crosscheck ./cmd/crosscheck

test:
	go test -race ./...

vet:
	go vet ./...

lint: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run

fmt: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) fmt

check: vet lint test

e2e:
	go test ./internal/e2e -count=1 -v
