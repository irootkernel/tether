"""Session-scoped static release binary and preserve-on-failure fixtures for release-tier soak verification."""

from __future__ import annotations

import sys
from collections.abc import Iterator
from pathlib import Path

import pytest

TESTS_DIR = Path(__file__).resolve().parents[1]
if str(TESTS_DIR) not in sys.path:
    sys.path.insert(0, str(TESTS_DIR))

from _support import managed_short_tether_home, resolve_or_build_tether_binary


@pytest.hookimpl(hookwrapper=True)
def pytest_runtest_makereport(item: pytest.Item, call: pytest.CallInfo[object]):
    outcome = yield
    rep = outcome.get_result()
    setattr(item, f"_tether_rep_{rep.when}", rep)


@pytest.fixture(scope="session")
def tether_bin(request: pytest.FixtureRequest) -> Iterator[Path]:
    yield from resolve_or_build_tether_binary(
        request.session, "tt-relbin-", cgo_disabled=True
    )


@pytest.fixture()
def short_tether_home(request: pytest.FixtureRequest) -> Iterator[Path]:
    yield from managed_short_tether_home(request, "tt-rel-")
