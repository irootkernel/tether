.NOTPARALLEL:

override VENV_DIR := .venv

ifneq ($(wildcard $(VENV_DIR)/bin/python),)
override PYTHON := $(VENV_DIR)/bin/python
else
override PYTHON := python3
endif

ifneq ($(wildcard $(VENV_DIR)/bin/ruff),)
override RUFF := $(VENV_DIR)/bin/ruff
else
override RUFF := ruff
endif

export MISE_AUTO_INSTALL := 0
export MISE_EXEC_AUTO_INSTALL := 0
export GOTOOLCHAIN := local
export GOPROXY := off
export GOSUMDB := off
export GOFLAGS := -mod=readonly
export GIT_TERMINAL_PROMPT := 0
export GIT_ALLOW_PROTOCOL := file
export GIT_PAGER := cat
export PAGER := cat
export PYTEST_DISABLE_PLUGIN_AUTOLOAD := 1
export TETHER_IGNORE_LOCAL_CONFIG := 1
override PYTEST_ADDOPTS :=
export PYTEST_ADDOPTS

.PHONY: test test-prepare test-unit test-int test-e2e test-deploy build fmt

test:
	@$(MAKE) --no-print-directory test-prepare
	@$(MAKE) --no-print-directory test-unit
	@$(MAKE) --no-print-directory test-int
	@$(MAKE) --no-print-directory test-e2e

test-prepare:
	@test -z "$$(gofmt -l cmd internal)" || { echo "error: unformatted Go sources:"; gofmt -l cmd internal >&2; exit 1; }
	go vet ./...
	$(PYTHON) -I -B scripts/check_markdown_links.py --repository .
	@if command -v "$(RUFF)" >/dev/null 2>&1; then "$(RUFF)" format --check scripts tests && "$(RUFF)" check scripts tests; fi
	@if command -v seachart >/dev/null 2>&1; then seachart check --repository .; fi
	git --no-pager diff --check

test-unit:
	@if command -v ginkgo >/dev/null 2>&1; then \
		ginkgo --no-color --race -- -test.count=1 -test.v ./internal/...; \
	else \
		go test -race -count=1 ./internal/...; \
	fi

test-int:
	@if [ -d tests/integration ] && find tests/integration -name '*_test.go' | grep -q .; then \
		if command -v ginkgo >/dev/null 2>&1; then \
			ginkgo --no-color --race -- -test.count=1 -test.v ./tests/integration/...; \
		else \
			go test -race -count=1 ./tests/integration/...; \
		fi; \
	else \
		go test -race -count=1 ./cmd/...; \
	fi

test-e2e:
	@if [ -x "$(VENV_DIR)/bin/python" ]; then \
		$(VENV_DIR)/bin/python -m pytest --color=no --tb=short tests/e2e; \
	elif $(PYTHON) -c "import pytest" >/dev/null 2>&1; then \
		$(PYTHON) -m pytest --color=no --tb=short tests/e2e; \
	else \
		echo "error: pytest is unavailable; prepare $(VENV_DIR) with requirements.txt before running test-e2e" >&2; exit 2; \
	fi

test-deploy:
	@echo "not applicable: tether v0.1.0 bootstrap has no system-installed tide check or live herdr/Tailscale deploy suites enrolled yet (see TESTING.md)"

build:
	mkdir -p bin
	go build -trimpath -o bin/tether ./cmd/tether

fmt:
	gofmt -w cmd internal
	@if command -v "$(RUFF)" >/dev/null 2>&1; then "$(RUFF)" format scripts tests; fi
