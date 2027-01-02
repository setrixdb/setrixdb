# Copyright (c) 2026 SetrixDB
# SPDX-License-Identifier: Apache-2.0

"""Testes do binding Python (pytest).

A biblioteca precisa existir: rode `python/build_lib.sh` antes (o conftest
também tenta compilar se a lib não estiver no pacote).
"""

import pytest

import setrixdb
from setrixdb import Set, SetrixDBError


def test_version():
    assert isinstance(setrixdb.version(), str)
    assert setrixdb.version()


def test_basic_len_has():
    s = Set([1, 2, 3])
    assert len(s) == 3
    assert s.has(2) is True
    assert s.has(9) is False
    assert 3 in s
    assert 9 not in s


def test_duplicates_and_empty():
    assert len(Set([1, 1, 2, 2, 2])) == 2
    assert len(Set()) == 0
    assert Set().ids() == []


def test_ids_sorted():
    s = Set([5, 1, 3, 2, 4])
    assert s.ids() == [1, 2, 3, 4, 5]
    assert list(s) == [1, 2, 3, 4, 5]


def test_intersect_pair():
    a = Set([1, 2, 3, 4])
    b = Set([3, 4, 5, 6])
    inter = a.intersect(b)
    assert isinstance(inter, Set)
    assert inter.ids() == [3, 4]
    assert len(inter) == 2
    # Os operandos continuam válidos e intactos.
    assert len(a) == 4 and len(b) == 4


def test_intersect_disjoint_and_empty():
    assert len(Set([1, 2]).intersect(Set([3, 4]))) == 0
    assert len(Set().intersect(Set([1]))) == 0


def test_intersect_many():
    a = Set([1, 2, 3, 4, 5])
    b = Set([2, 3, 4, 5])
    c = Set([4, 5, 9])
    inter = a.intersect(b, c)
    assert inter.ids() == [4, 5]


def test_intersect_requires_other():
    with pytest.raises(TypeError):
        Set([1]).intersect()


def test_union():
    a = Set([1, 2, 3])
    b = Set([3, 4])
    assert a.union(b).ids() == [1, 2, 3, 4]
    assert a.union(b, Set([9])).ids() == [1, 2, 3, 4, 9]
    assert len(a) == 3  # não muta


def test_large_ids():
    s = Set([0, (1 << 64) - 1, 1 << 63])
    assert len(s) == 3
    assert s.has((1 << 64) - 1)
    a = Set([(1 << 64) - 1, 1 << 63])
    assert a.intersect(s).ids() == [1 << 63, (1 << 64) - 1]


def test_invalid_ids():
    with pytest.raises(ValueError):
        Set([-1])
    with pytest.raises(ValueError):
        Set([1 << 64])
    with pytest.raises(TypeError):
        Set(["1"])
    with pytest.raises(TypeError):
        Set([True])
    with pytest.raises(ValueError):
        Set([1]).has(-5)


def test_context_manager_close():
    with Set([1, 2]) as s:
        assert len(s) == 2
    with pytest.raises(SetrixDBError):
        len(s)
    s.close()  # idempotente


def test_equality_and_repr():
    assert Set([1, 2, 3]) == Set([3, 2, 1])
    assert Set([1]) != Set([1, 2])
    r = repr(Set([7, 8]))
    assert r.startswith("Set(") and "7" in r
