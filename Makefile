RELEASE_DIR ?= release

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

export PATH := $(PATH):$(HOME)/go/bin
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
export PIP_NO_INDEX := 1
export PYTEST_DISABLE_PLUGIN_AUTOLOAD := 1
export PYTHONDONTWRITEBYTECODE := 1
export TETHER_IGNORE_LOCAL_CONFIG := 1
override PYTEST_ADDOPTS :=
export PYTEST_ADDOPTS

.PHONY: test test-prepare test-unit test-int test-e2e test-deploy test-release release-preflight release-package release build fmt

test:
	@$(MAKE) --no-print-directory test-prepare
	@$(MAKE) --no-print-directory test-unit
	@$(MAKE) --no-print-directory test-int
	@$(MAKE) --no-print-directory test-e2e

test-prepare:
	@test -z "$$(/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- gofmt -l cmd internal skills tests)" || { echo "error: unformatted Go sources:" >&2; /usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- gofmt -l cmd internal skills tests >&2; exit 1; }
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- go vet ./cmd/... ./internal/... ./tests/...
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(RUFF) format --check scripts tests
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(RUFF) check --no-cache scripts tests
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(PYTHON) -I -B scripts/check_markdown_links.py --repository .
	@if command -v seachart >/dev/null 2>&1; then /usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- seachart check --repository .; fi
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- git --no-pager diff --check

test-unit:
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- ginkgo --no-color --race -r ./internal

test-int:
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- ginkgo --no-color --race ./tests/integration

test-e2e:
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(PYTHON) -m pytest --color=no --tb=short tests/e2e

test-deploy:
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(PYTHON) -m pytest --color=no --tb=short tests/deploy

test-release:
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(PYTHON) -m pytest --color=no --tb=short tests/release

release-preflight:
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(PYTHON) -I -B scripts/release_preflight.py --repository .

release-package:
	@/usr/bin/python3 -I -B scripts/run_prepared.py --repository . -- $(PYTHON) -I -B scripts/package_release.py --repository . --release-dir "$(RELEASE_DIR)"

release:
	@$(MAKE) --no-print-directory release-preflight
	@$(MAKE) --no-print-directory test
	@$(MAKE) --no-print-directory test-deploy
	@$(MAKE) --no-print-directory test-release
	@$(MAKE) --no-print-directory release-package

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -o bin/tether ./cmd/tether

fmt:
	gofmt -w cmd internal skills tests
	$(RUFF) format scripts tests
