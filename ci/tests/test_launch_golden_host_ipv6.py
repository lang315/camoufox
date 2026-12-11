"""The launch goldens do not depend on the recording host's public IPv6 (#625).

A geoip launch without a proxy asks `public_ipv6()` whether the host has an
IPv6 address that geolocates like its IPv4 one. The golden pins every host
probe, so the answer must come from `HOST`, not from the network: recorded on a
dual-stack machine, `geoip_true_no_proxy` would differ from the record CI makes.
"""

import json
import subprocess
import sys

from ci._util import REPO_ROOT

# One process per network, because public_ipv6 caches its answer.
RECORD = """
import runpy, sys
import requests
answer = sys.argv[1]

class Resp:
    text = answer
    def raise_for_status(self):
        pass

def get(url, **kwargs):
    if not answer or 'ipify' not in url and 'ident.me' not in url:
        raise requests.ConnectionError(url)
    return Resp()

requests.get = get
g = runpy.run_path('ci/golden/launch_golden.py', run_name='golden')
print(json.dumps(g['run']('geoip_true_no_proxy', g['S']['geoip_true_no_proxy']), sort_keys=True))
"""


def _record(answer: str) -> dict:
    out = subprocess.run(
        [sys.executable, "-c", "import json\n" + RECORD, answer],
        cwd=REPO_ROOT, capture_output=True, text=True, timeout=300, check=True,
    )
    return json.loads(out.stdout.splitlines()[-1])


def test_golden_ignores_the_hosts_ipv6_network():
    # A documentation-range address the golden's GeoIP table does not know.
    assert _record("") == _record("2001:db8::1")
