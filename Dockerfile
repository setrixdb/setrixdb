# Copyright (c) 2026 SetrixDB
# SPDX-License-Identifier: Apache-2.0
#
# Imagem do setrixdb-server (API HTTP/JSON) — multi-stage, binário estático.
#
#   docker build -t setrixdb .
#   docker run --rm -p 8080:8080 setrixdb
#
# A imagem final é distroless/static (sem shell, sem libc): o binário é
# compilado com CGO_ENABLED=0, então o kernel SIMD cai no fallback escalar
# portátil (o mesmo do arm64). Para o tier AVX-512 é preciso rodar no host
# com build local (go build ./cmd/setrixdb-server).

FROM golang:1.22-alpine AS build
WORKDIR /src

# Cache de módulos separado do código.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build \
        -trimpath \
        -ldflags="-s -w" \
        -o /out/setrixdb-server ./cmd/setrixdb-server \
    && CGO_ENABLED=0 GOOS=linux go build \
        -trimpath \
        -ldflags="-s -w" \
        -o /out/setrixdb ./cmd/setrixdb \
    && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/setrixdb-server /usr/local/bin/setrixdb-server
COPY --from=build /out/setrixdb /usr/local/bin/setrixdb
# O usuário nonroot (uid 65532) precisa escrever em /data para a persistência.
COPY --from=build --chown=nonroot:nonroot /out/data /data
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/setrixdb-server"]
CMD ["-addr", ":8080", "-data", "/data"]
