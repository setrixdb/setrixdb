# Copyright (c) 2026 SetrixDB
# SPDX-License-Identifier: Apache-2.0

"""SetrixDB — ligação Python (ctypes) sobre a C ABI.

    from setrixdb import Set

    a = Set([1, 2, 3, 4])
    b = Set([3, 4, 5, 6])
    a.intersect(b).ids()   # [3, 4]
    a.has(3)               # True

A biblioteca compartilhada (``libsetrixdb.so``/``.dylib``) é procurada, nesta
ordem: ``SETRIXDB_LIB`` (caminho do arquivo), ``setrixdb/_lib/`` do pacote e o
loader do sistema. Para gerar: ``./build_lib.sh`` (precisa de Go + gcc).
"""

from __future__ import annotations

import ctypes
import ctypes.util
import os
from pathlib import Path

__all__ = ["Set", "version", "library_path", "SetrixDBError"]
__version__ = "0.1.1"

_U64_MAX = (1 << 64) - 1


class SetrixDBError(RuntimeError):
    """Erro da biblioteca nativa (handle inválido, biblioteca ausente...)."""


_lib = None
_lib_path = None


def library_path() -> str:
    """Caminho da biblioteca compartilhada que será carregada."""
    env = os.environ.get("SETRIXDB_LIB")
    if env:
        return env
    here = Path(__file__).resolve().parent / "_lib"
    for name in ("libsetrixdb.so", "libsetrixdb.dylib"):
        cand = here / name
        if cand.exists():
            return str(cand)
    found = ctypes.util.find_library("setrixdb")
    if found:
        return found
    raise SetrixDBError(
        "libsetrixdb não encontrada. Rode python/build_lib.sh "
        "(CGO_ENABLED=1 go build -buildmode=c-shared) ou defina SETRIXDB_LIB."
    )


def _load() -> ctypes.CDLL:
    global _lib, _lib_path
    if _lib is not None:
        return _lib
    path = library_path()
    lib = ctypes.CDLL(path)
    lib.sx_version.restype = ctypes.c_char_p
    lib.sx_set_new.restype = ctypes.c_longlong
    lib.sx_set_add_many.argtypes = [
        ctypes.c_longlong,
        ctypes.POINTER(ctypes.c_uint64),
        ctypes.c_longlong,
    ]
    lib.sx_set_add_many.restype = ctypes.c_int
    lib.sx_set_len.argtypes = [ctypes.c_longlong]
    lib.sx_set_len.restype = ctypes.c_longlong
    lib.sx_set_has.argtypes = [ctypes.c_longlong, ctypes.c_uint64]
    lib.sx_set_has.restype = ctypes.c_int
    lib.sx_set_ids.argtypes = [
        ctypes.c_longlong,
        ctypes.POINTER(ctypes.POINTER(ctypes.c_uint64)),
        ctypes.POINTER(ctypes.c_longlong),
    ]
    lib.sx_set_ids.restype = ctypes.c_int
    lib.sx_intersect_many.argtypes = [ctypes.c_longlong, ctypes.c_longlong]
    lib.sx_intersect_many.restype = ctypes.c_longlong
    lib.sx_intersect_ids.argtypes = [
        ctypes.c_longlong,
        ctypes.c_longlong,
        ctypes.POINTER(ctypes.POINTER(ctypes.c_uint64)),
        ctypes.POINTER(ctypes.c_longlong),
    ]
    lib.sx_intersect_ids.restype = ctypes.c_int
    lib.sx_set_free.argtypes = [ctypes.c_longlong]
    lib.sx_set_free.restype = ctypes.c_int
    lib.sx_free.argtypes = [ctypes.c_void_p]
    lib.sx_free.restype = None
    _lib, _lib_path = lib, path
    return lib


def version() -> str:
    """Versão da biblioteca nativa (``sx_version``)."""
    return _load().sx_version().decode()


def _as_ids(ids) -> tuple[ctypes.Array, int]:
    """Valida e converte um iterável de IDs em (array c_uint64, tamanho)."""
    vals = []
    for v in ids:
        if isinstance(v, bool) or not isinstance(v, int):
            raise TypeError(f"ID deve ser int, veio {type(v).__name__}: {v!r}")
        if v < 0 or v > _U64_MAX:
            raise ValueError(f"ID fora do intervalo uint64 (0..2^64-1): {v}")
        vals.append(v)
    if not vals:
        return (ctypes.c_uint64 * 1)(), 0
    return (ctypes.c_uint64 * len(vals))(*vals), len(vals)


def _take_ids(lib, out_ptr, out_n) -> list[int]:
    """Copia os IDs devolvidos em malloc e libera o buffer (``sx_free``)."""
    try:
        n = int(out_n.value)
        if n <= 0 or not out_ptr:
            return []
        return [int(out_ptr[i]) for i in range(n)]
    finally:
        if out_ptr:
            lib.sx_free(out_ptr)


class Set:
    """Conjunto de IDs uint64 guardado no motor (memória do lado Go).

    O handle nativo é liberado no ``close()``/``__del__``; usar como
    context manager (``with Set(ids) as s: ...``) também libera no fim.
    """

    __slots__ = ("_lib_ref", "_h", "_closed")

    def __init__(self, ids=()):
        lib = _load()
        self._lib_ref = lib
        h = lib.sx_set_new()
        if h <= 0:
            raise SetrixDBError("sx_set_new falhou")
        self._h = int(h)
        self._closed = False
        arr, n = _as_ids(ids)
        if n:
            if not lib.sx_set_add_many(self._h, arr, n):
                raise SetrixDBError("sx_set_add_many falhou")

    # --- handle -----------------------------------------------------------
    @property
    def _handle(self) -> int:
        if self._closed:
            raise SetrixDBError("conjunto já foi liberado (close())")
        return self._h

    def close(self) -> None:
        """Libera o handle nativo (idempotente)."""
        if not self._closed:
            self._lib_ref.sx_set_free(self._h)
            self._closed = True

    def __enter__(self) -> "Set":
        return self

    def __exit__(self, *exc) -> None:
        self.close()

    def __del__(self):
        try:
            self.close()
        except Exception:
            pass

    # --- leitura ----------------------------------------------------------
    def __len__(self) -> int:
        n = self._lib_ref.sx_set_len(self._handle)
        if n < 0:
            raise SetrixDBError("sx_set_len: handle inválido")
        return int(n)

    def has(self, id: int) -> bool:
        """True se ``id`` pertence ao conjunto."""
        if isinstance(id, bool) or not isinstance(id, int):
            raise TypeError("id deve ser int")
        if id < 0 or id > _U64_MAX:
            raise ValueError(f"ID fora do intervalo uint64: {id}")
        r = self._lib_ref.sx_set_has(self._handle, ctypes.c_uint64(id))
        if r < 0:
            raise SetrixDBError("sx_set_has: handle inválido")
        return r == 1

    def __contains__(self, id) -> bool:
        return self.has(id)

    def ids(self) -> list[int]:
        """IDs do conjunto (ordem crescente)."""
        out = ctypes.POINTER(ctypes.c_uint64)()
        n = ctypes.c_longlong(0)
        if not self._lib_ref.sx_set_ids(self._handle, ctypes.byref(out), ctypes.byref(n)):
            raise SetrixDBError("sx_set_ids: handle inválido")
        return _take_ids(self._lib_ref, out, n)

    def __iter__(self):
        return iter(self.ids())

    # --- operações --------------------------------------------------------
    def intersect(self, *others: "Set") -> "Set":
        """Interseção exata entre este conjunto e ``others`` (1 ou mais)."""
        if not others:
            raise TypeError("intersect precisa de ao menos 1 conjunto")
        acc = self
        temporarios: list[Set] = []
        try:
            for other in others:
                out = ctypes.POINTER(ctypes.c_uint64)()
                n = ctypes.c_longlong(0)
                if not self._lib_ref.sx_intersect_ids(
                    acc._handle, other._handle, ctypes.byref(out), ctypes.byref(n)
                ):
                    raise SetrixDBError("sx_intersect_ids falhou (handle inválido)")
                novo = Set(_take_ids(self._lib_ref, out, n))
                if acc is not self:
                    temporarios.append(acc)
                acc = novo
        except BaseException:
            if acc is not self:
                acc.close()
            for t in temporarios:
                t.close()
            raise
        for t in temporarios:
            t.close()
        return acc

    def union(self, *others: "Set") -> "Set":
        """União (feita no lado Python a partir dos IDs dos dois conjuntos)."""
        if not others:
            raise TypeError("union precisa de ao menos 1 conjunto")
        ids: list[int] = []
        for s in (self, *others):
            ids.extend(s.ids())
        return Set(ids)

    # --- dunder -----------------------------------------------------------
    def __eq__(self, other) -> bool:
        if not isinstance(other, Set):
            return NotImplemented
        return self.ids() == other.ids()

    def __repr__(self) -> str:
        if self._closed:
            return "Set(<liberado>)"
        ids = self.ids()
        prega = ids if len(ids) <= 8 else ids[:8] + ["…"]
        return f"Set({prega})"
