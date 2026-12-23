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
	@DEPLOY_DIR="$$(mktemp -d /tmp/tt-deploy-XXXXXX)"; \
	trap 'rm -rf "$$DEPLOY_DIR"' EXIT; \
	CGO_ENABLED=0 go build -trimpath -o "$$DEPLOY_DIR/tether" ./cmd/tether; \
	(cd /tmp && HOME="$$DEPLOY_DIR/nohome" TETHER_HOME="$$DEPLOY_DIR/noth" "$$DEPLOY_DIR/tether" version --contract --json >/dev/null); \
	(cd /tmp && TETHER_HOME="$$DEPLOY_DIR/docth" "$$DEPLOY_DIR/tether" doctor --contract --json >/dev/null); \
	if command -v tide >/dev/null 2>&1; then \
		TMPDIR=/tmp tide check "$$DEPLOY_DIR/tether" --cli --source-root "$$(pwd -P)"; \
	fi; \
	go test -race -count=1 -run TestConcurrentMCPUDSRoomDebateStress ./tests/integration/...; \
	TETHER_TEST_INSTALLED_BINARY="$$DEPLOY_DIR/tether" $(MAKE) --no-print-directory test-e2e

build:
	mkdir -p bin
	go build -trimpath -o bin/tether ./cmd/tether

fmt:
	gofmt -w cmd internal
	@if command -v "$(RUFF)" >/dev/null 2>&1; then "$(RUFF)" format scripts tests; fi
