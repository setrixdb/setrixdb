#!/usr/bin/env bash
# Copyright (c) 2026 SetrixDB
# SPDX-License-Identifier: Apache-2.0
#
# Reproduz o benchmark de escala 10M+ (MovieLens 25M) de
# docs/RESULTADOS-DADOS-REAIS.md §7:
#
#   1. obtém movies.csv + ratings.csv (baixa o ml-25m.zip; ou --data-dir DIR)
#   2. deriva as facetas (gênero, década, nota >= 4,0) com bench/movielens25m
#   3. constrói cada faceta com `setrixdb build`
#   4. roda as consultas facetadas com `setrixdb intersect`
#   5. confere cada resultado contra `sort | comm` (verificação independente)
#
# Uso:
#   bash bench/movielens25m.sh                 # baixa (~250 MB) e roda tudo
#   bash bench/movielens25m.sh --data-dir DIR  # usa CSVs já baixados
#   bash bench/movielens25m.sh --bench 500     # mede latência (melhor de N)
#
# Só precisa de: go (>=1.22), curl, unzip (ou python3) e o dataset.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
url="https://files.grouplens.org/datasets/movielens/ml-25m.zip"
data_dir=""
work=""
bench_n=0

while [ $# -gt 0 ]; do
  case "$1" in
    --data-dir) data_dir="$2"; shift 2 ;;
    --work)     work="$2"; shift 2 ;;
    --bench)    bench_n="$2"; shift 2 ;;
    -h|--help)  sed -n '2,20p' "$0"; exit 0 ;;
    *) echo "argumento desconhecido: $1" >&2; exit 2 ;;
  esac
done

work="${work:-$(mktemp -d "${TMPDIR:-/tmp}/setrixdb-ml25m.XXXXXX")}"
out="$work/facets"
mkdir -p "$work" "$out"

if [ -z "$data_dir" ]; then
  data_dir="$work/ml-25m"
  if [ ! -f "$data_dir/ratings.csv" ]; then
    echo "[1/5] baixando $url (~250 MB)"
    curl -fSL --retry 2 -o "$work/ml-25m.zip" "$url"
    mkdir -p "$work/unzip"
    if command -v unzip >/dev/null 2>&1; then
      unzip -q -o "$work/ml-25m.zip" -d "$work/unzip"
    else
      python3 -m zipfile -e "$work/ml-25m.zip" "$work/unzip"
    fi
    mv "$work/unzip/ml-25m" "$data_dir"
    rm -f "$work/ml-25m.zip"
  fi
fi

[ -f "$data_dir/movies.csv" ] && [ -f "$data_dir/ratings.csv" ] || {
  echo "faltam movies.csv/ratings.csv em $data_dir" >&2; exit 1; }

echo "[2/5] derivando facetas de $data_dir"
(cd "$root" && go run ./bench/movielens25m -data "$data_dir" -out "$out")

echo "[3/5] compilando a CLI"
go build -o "$work/setrixdb" ./cmd/setrixdb

echo "[4/5] construindo os conjuntos (.sxset)"
# Consultas da §7: nome | conjuntos
queries=(
  "Drama E anos 2000 E nota >= 4|genre_Drama decade_2000s rating_ge_4"
  "Drama E nota >= 4|genre_Drama rating_ge_4"
  "Comedia E nota >= 4 E anos 2000|genre_Comedy rating_ge_4 decade_2000s"
)

built=""
for q in "${queries[@]}"; do
  for s in ${q##*|}; do
    case " $built " in *" $s "*) continue ;; esac
    if [ -f "$out/$s.txt" ]; then
      "$work/setrixdb" build -o "$out/$s.sxset" -input "$out/$s.txt" >/dev/null
      built="$built $s"
    fi
  done
done

echo "[5/5] consultas (resultado x verificação independente sort/comm)"
fail=0
printf '%-34s %12s %12s %s\n' "consulta" "setrixdb" "sort/comm" "ok"
for q in "${queries[@]}"; do
  label="${q%%|*}"
  read -r -a sets <<< "${q##*|}"

  # Faceta ausente (ex.: --limit pequeno): pula a consulta em vez de falhar.
  missing=0
  for s in "${sets[@]}"; do [ -f "$out/$s.txt" ] || missing=1; done
  if [ "$missing" -eq 1 ]; then
    printf '%-34s %12s %12s %s\n' "$label" "-" "-" "SKIP (faceta ausente)"
    continue
  fi

  files=()
  for s in "${sets[@]}"; do files+=("$out/$s.sxset"); done

  if [ "$bench_n" -gt 0 ]; then
    res=$("$work/setrixdb" intersect "${files[@]}" --bench "$bench_n")
  else
    res=$("$work/setrixdb" intersect "${files[@]}")
  fi
  got=$(printf '%s\n' "$res" | sed -n 's/^.*=> resultado: \([0-9][0-9]*\) IDs.*$/\1/p')
  [ -n "$got" ] || { echo "saída inesperada do intersect: $res" >&2; exit 1; }

  # Verificação independente: interseção sucessiva de listas ordenadas (comm).
  acc="$work/comm.$$"
  LC_ALL=C sort "$out/${sets[0]}.txt" > "$acc"
  for s in "${sets[@]:1}"; do
    LC_ALL=C sort "$out/$s.txt" > "$work/cmp.$$"
    comm -12 "$acc" "$work/cmp.$$" > "$work/next.$$"
    mv "$work/next.$$" "$acc"
  done
  expect=$(wc -l < "$acc" | tr -d ' ')
  rm -f "$acc" "$work/cmp.$$"

  ok="PASS"; [ "$got" = "$expect" ] || { ok="FAIL"; fail=1; }
  printf '%-34s %12s %12s %s\n' "$label" "$got" "$expect" "$ok"
  if [ "$bench_n" -gt 0 ]; then
    printf '%s\n' "$res" | sed -n 's/^  melhor de .*/  latência: &/p'
  fi
done

echo
echo "saída em: $out"
[ "$fail" -eq 0 ] || { echo "FALHOU: resultado do setrixdb != sort/comm" >&2; exit 1; }
