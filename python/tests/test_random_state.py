"""
#892: a test that seeded the global random left it seeded, so every later test that
looks unseeded drew the same identity in every run. conftest.py seeds afresh after each test.
"""
import random

import numpy as np
import pytest


def states():
    return random.getstate(), np.random.get_state()[1].tolist()


@pytest.mark.parametrize("run", [1, 2])
def test_a_seed_ends_with_the_test_that_set_it(run):
    # The second run sees what the first one left.
    before = states()
    random.seed(892)
    np.random.seed(892)
    seeded = states()
    assert before[0] != seeded[0]
    assert before[1] != seeded[1]
