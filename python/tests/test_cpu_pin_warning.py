"""A CPU pin the system refuses is a warning, not silence (#796).

The identity keeps its drawn core count because the browser will be pinned to
that many cores, so an unpinned browser lets a page measure more.

Run with:
    cd python && python -m pytest tests/test_cpu_pin_warning.py -v
"""

import asyncio
import json
import os
import warnings
from unittest import mock

import pytest

from camoufox import async_api, cpu_affinity, sync_api
from camoufox._warnings import LeakWarning

HOST = {0, 1, 2, 3, 4, 5, 6, 7}
OPTIONS = {"env": {"CAMOU_CONFIG_1": json.dumps({"navigator.hardwareConcurrency": 4})}}


def _refuse(*args):
    raise PermissionError(1, "Operation not permitted")


@pytest.fixture
def linux(monkeypatch):
    """A Linux host of 8 cores, on whatever this test runs on."""
    monkeypatch.setattr(cpu_affinity.platform, "system", lambda: "Linux")
    monkeypatch.setattr(os, "sched_getaffinity", lambda pid: HOST, raising=False)
    monkeypatch.setattr(os, "sched_setaffinity", lambda pid, cores: None, raising=False)


def _playwright(pid):
    playwright = mock.MagicMock()
    playwright._impl_obj._connection._transport._proc.pid = pid
    return playwright


def _launch_sync(playwright):
    sync_api.NewBrowser(playwright, from_options=dict(OPTIONS), persistent_context=True)


def _launch_async(playwright):
    async def launched(*args):
        return mock.MagicMock()

    with mock.patch.object(async_api, "_launch", launched):
        asyncio.run(async_api.AsyncNewBrowser(playwright, from_options=dict(OPTIONS)))


def _pin_warnings(launch, playwright):
    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter("always")
        launch(playwright)
    return [str(w.message) for w in caught if w.category is LeakWarning]


@pytest.fixture(params=[_launch_sync, _launch_async], ids=["sync", "async"])
def launch(request):
    return request.param


@pytest.mark.parametrize("refused", ["sched_setaffinity", "sched_getaffinity"])
def test_a_refused_pin_warns_once(linux, launch, monkeypatch, refused):
    if refused == "sched_getaffinity":
        # The host's cores read (pid 0), the driver's do not
        monkeypatch.setattr(os, "sched_getaffinity", lambda pid: HOST if pid == 0 else _refuse())
    else:
        monkeypatch.setattr(os, "sched_setaffinity", _refuse)
    [message] = _pin_warnings(launch, _playwright(4242))
    assert "Operation not permitted" in message
    assert "measure more cores than navigator.hardwareConcurrency claims" in message


def test_a_driver_that_cannot_be_found_warns(linux, launch):
    [message] = _pin_warnings(launch, _playwright(None))
    assert "Playwright driver could not be found" in message


def test_a_pin_that_takes_is_silent(linux, launch):
    assert _pin_warnings(launch, _playwright(4242)) == []


def test_a_host_that_cannot_pin_is_silent(monkeypatch, launch):
    monkeypatch.setattr(cpu_affinity.platform, "system", lambda: "Darwin")
    assert _pin_warnings(launch, _playwright(None)) == []


@pytest.mark.parametrize(
    "mask, set_ok, reason",
    [(0, True, "could not be read"), (0b11111111, False, "refused the affinity mask")],
    ids=["unread", "refused"],
)
def test_a_windows_mask_that_cannot_be_read_or_set_warns(monkeypatch, mask, set_ok, reason):
    monkeypatch.setattr(cpu_affinity.platform, "system", lambda: "Windows")
    monkeypatch.setattr(os, "sched_getaffinity", lambda pid: HOST, raising=False)
    monkeypatch.setattr(cpu_affinity, "_win_get_mask", lambda pid: mask)
    monkeypatch.setattr(cpu_affinity, "_win_set_mask", lambda pid, new: set_ok)
    [message] = _pin_warnings(_launch_sync, _playwright(4242))
    assert reason in message
