# setrixdb — binding Python

Ligação Python (só `ctypes`, sem dependências) sobre a **C ABI** do SetrixDB —
operações exatas de conjunto sobre IDs `uint64`.

## Instalar

```bash
# 1) compila a C ABI para dentro do pacote (precisa de Go >= 1.22 + gcc)
./build_lib.sh

# 2) instala (opcional; dá para usar direto de python/)
pip install .
```

Para apontar para uma `libsetrixdb.so` já compilada em outro lugar:
`export SETRIXDB_LIB=/caminho/libsetrixdb.so`.

## Uso

```python
from setrixdb import Set

a = Set([1, 2, 3, 4])
b = Set([3, 4, 5, 6])

a.has(3)              # True
len(a)                # 4
a.intersect(b).ids()  # [3, 4]  (ordem crescente)
a.intersect(b, Set([4, 7])).ids()  # [4]
a.union(b).ids()      # [1, 2, 3, 4, 5, 6]
list(a)               # [1, 2, 3, 4]
```

## API

| item | o que faz |
|---|---|
| `Set(ids)` | cria o conjunto (aceita qualquer iterável de `int` em `0..2^64-1`; duplicados são ignorados) |
| `s.has(id)` / `id in s` | pertencimento |
| `len(s)` | cardinalidade |
| `s.ids()` / `iter(s)` | IDs em ordem crescente (lista) |
| `s.intersect(*outros)` | interseção exata com 1+ conjuntos → novo `Set` |
| `s.union(*outros)` | união (feita no lado Python a partir dos IDs) → novo `Set` |
| `s.close()` / `with Set(...) as s:` | libera o handle nativo |
| `setrixdb.version()` | versão da biblioteca nativa |
| `setrixdb.SetrixDBError` | erro da camada nativa (handle inválido, lib ausente…) |

`s.intersect(o)` e `s.union(o)` **não** alteram os operandos. O conjunto vive na
memória do Go; o handle é liberado no `close()`/`__del__`.

## Testes

```bash
./build_lib.sh --test    # build + pytest
# ou
python3 -m pytest -q
```

Cobertura: básico (`len`/`has`/`in`), duplicados e vazio, ordem dos IDs,
interseção de 2 e de N conjuntos, disjuntos/vazio, união, IDs no limite do
`uint64`, validação de entrada (`-1`, `2^64`, `str`, `bool`), `close()` e
`repr`/`==`.
