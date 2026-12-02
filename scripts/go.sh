#!/usr/bin/env bash
# Menjalankan toolchain Go di dalam container dengan image yang dipin lewat digest.
# Host tidak memiliki Go. Pemakaian: scripts/go.sh test ./...   atau   scripts/go.sh gofmt -l .
set -euo pipefail

# = golang:1.26-bookworm, go1.26.11 linux/amd64 (ditarik 2026-12-02)
GO_IMAGE="golang@sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
mkdir -p "$ROOT/.cache/go"

tool=go
if [ "${1:-}" = "gofmt" ]; then
  tool=gofmt
  shift
fi

# --network host: test integrasi menjangkau Postgres di 127.0.0.1:9432 (Compose proyek ini).
exec docker run --rm \
  --user "$(id -u):$(id -g)" \
  --network host \
  -e HOME=/tmp \
  -e GOCACHE=/gocache/build \
  -e GOMODCACHE=/gocache/mod \
  -e GOFLAGS=-buildvcs=false \
  -e ARTICLE_DSN \
  -e ARTICLE_TEST_DSN \
  -e REQUIRE_INTEGRATION \
  -v "$ROOT":/src \
  -v "$ROOT/.cache/go":/gocache \
  -w /src \
  "$GO_IMAGE" "$tool" "$@"
