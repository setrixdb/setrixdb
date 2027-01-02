#!/usr/bin/env bash
# Copyright (c) 2026 SetrixDB
# SPDX-License-Identifier: Apache-2.0
#
# Compila a C ABI do SetrixDB e coloca a biblioteca dentro do pacote Python
# (python/setrixdb/_lib/libsetrixdb.so). Precisa de Go (>=1.22) e de um
# compilador C (gcc/clang) porque a ABI é c-shared (cgo).
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/.." && pwd)"
out="$here/setrixdb/_lib"
mkdir -p "$out"

echo "[build] libsetrixdb.so → $out"
(cd "$root" && CGO_ENABLED=1 go build -buildmode=c-shared -o "$out/libsetrixdb.so" ./cmd/setrixdb-capi)
echo "[ok] $(ls -la "$out/libsetrixdb.so" | awk '{print $5}') bytes"

if [ "${1:-}" = "--test" ]; then
  echo "[test] pytest"
  (cd "$here" && python3 -m pytest -q)
fi
