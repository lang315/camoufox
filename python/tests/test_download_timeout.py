"""A download that stops arriving fails instead of holding the launch (#797).

Run with:
    cd python && python -m pytest tests/test_download_timeout.py -v
"""

import socket
import threading

import pytest
import requests

from camoufox import pkgman

# Taken at import: conftest refuses both in every test, and these download
# from a server of their own on loopback.
_GET, _WEBDL = requests.get, pkgman.webdl


@pytest.fixture(autouse=True)
def real_download(monkeypatch):
    monkeypatch.setattr(requests, "get", _GET)


@pytest.fixture
def server():
    """Answers one request with `parts`, pausing before each, and then keeps the
    connection open and sends nothing."""
    listener = socket.socket()
    listener.bind(("127.0.0.1", 0))
    listener.listen(1)
    done = threading.Event()

    def start(*parts, pause=0.0):
        def serve():
            connection, _ = listener.accept()
            listener.close()  # a retry is refused, not left waiting
            connection.recv(65536)
            for part in parts:
                done.wait(pause)
                connection.sendall(part)
            # Bounded, so a download with no timeout fails the test instead of hanging it.
            done.wait(20)
            connection.close()

        threading.Thread(target=serve, daemon=True).start()
        return f"http://127.0.0.1:{listener.getsockname()[1]}/geoip.mmdb"

    yield start
    done.set()
    listener.close()


def _headers(length):
    return f"HTTP/1.1 200 OK\r\nContent-Length: {length}\r\n\r\n".encode()


@pytest.mark.parametrize(
    "parts", [(), (_headers(1000), b"x" * 10)], ids=["no response", "a body that stops"]
)
def test_a_stalled_download_fails(server, monkeypatch, parts):
    monkeypatch.setattr(pkgman, "READ_TIMEOUT_S", 0.5, raising=False)
    with pytest.raises(requests.RequestException, match="Read timed out"):
        _WEBDL(server(*parts), bar=False)


def test_a_slow_download_that_keeps_arriving_is_not_cut(server, monkeypatch):
    monkeypatch.setattr(pkgman, "READ_TIMEOUT_S", 2.0, raising=False)
    # Thirteen parts 0.2 s apart take longer than the bound, which is per wait.
    url = server(_headers(12), *[b"x"] * 12, pause=0.2)
    assert _WEBDL(url, bar=False).getvalue() == b"x" * 12
