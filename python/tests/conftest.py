# Copyright (c) 2026 SetrixDB
# SPDX-License-Identifier: Apache-2.0

"""Garante a biblioteca nativa antes dos testes: se `setrixdb/_lib/` estiver
vazio, compila via `python/build_lib.sh` (precisa de Go + gcc)."""

import subprocess
from pathlib import Path

import pytest

HERE = Path(__file__).resolve().parent
PKG = HERE.parent


@pytest.fixture(scope="session", autouse=True)
def _ensure_lib():
    libs = list((PKG / "setrixdb" / "_lib").glob("libsetrixdb.*"))
    if libs:
        return
    script = PKG / "build_lib.sh"
    res = subprocess.run(["bash", str(script)], capture_output=True, text=True)
    if res.returncode != 0:
        pytest.exit(
            "libsetrixdb ausente e o build falhou:\n" + res.stdout + res.stderr,
            returncode=1,
        )
