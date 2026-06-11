GO ?= go
PYTHON ?= python3
UPSTREAM ?= ../sqlglot

.PHONY: build test lint fmt vet check codegen golden conformance

build:
	$(GO) build ./...

test:
	$(GO) test ./...

fmt:
	gofmt -l -w .

vet:
	$(GO) vet ./...

lint:
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run ./... || echo "golangci-lint not installed; skipping"

check: vet test
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

codegen:
	PYTHONPATH=$(UPSTREAM) $(PYTHON) tools/codegen/main.py
	gofmt -w tokens exp dialect

golden:
	PYTHONPATH=$(UPSTREAM) $(PYTHON) tools/extract/extract_dialect_tests.py
	PYTHONPATH=$(UPSTREAM) $(PYTHON) tools/extract/gen_goldens.py

conformance:
	$(GO) test ./internal/conformance/ -run TestConformance -v 2>/dev/null | grep -E "PASSRATE|FAIL|ok " || $(GO) test ./internal/conformance/ -run TestConformance
