SHELL := /usr/bin/env bash
# pipefail: `go test ... | tee` tidak boleh menelan kode keluar go test.
.SHELLFLAGS := -eu -o pipefail -c

GO       := scripts/go.sh
DB_PORT  ?= 9432
DB_DSN   ?= postgres://article:article@127.0.0.1:$(DB_PORT)/article?sslmode=disable

.PHONY: up down run smoke migrate seed-bench explain-suite fmt vet test test-integration

up:
	docker compose up -d --wait db

down:
	docker compose down

# Membangun image dan menjalankan db + migrasi + app (http://127.0.0.1:9080).
run:
	docker compose up -d --build --wait app

# Database bukti query plan (1.000.000 artikel) di container db; lihat scripts/seed-bench.sh dan docs/query-plans.md.
seed-bench: up
	scripts/seed-bench.sh

explain-suite:
	python3 -I scripts/explain-suite.py after-required

# Verifikasi layanan yang berjalan lewat HTTP (butuh `make run`); transkrip ke docs/evidence.
smoke:
	scripts/http-smoke.sh

# Menerapkan migrasi ke database utama (article) di Compose.
migrate:
	ARTICLE_DSN='$(DB_DSN)' $(GO) run ./cmd/migrate

# Hanya direktori kode: .cache berisi cache modul Go (read-only) dan tidak boleh disentuh gofmt.
SRC_DIRS := $(wildcard cmd internal)

fmt:
	@out="$$($(GO) gofmt -l $(SRC_DIRS))"; if [ -n "$$out" ]; then echo "belum diformat:"; echo "$$out"; exit 1; fi

vet:
	$(GO) vet ./...

# Unit test. Test yang butuh database dilewati jika ARTICLE_TEST_DSN tidak diset.
test:
	$(GO) test -count=1 ./...

# Integration test untuk validasi: database wajib ada dan tidak boleh ada test yang dilewati.
# REQUIRE_INTEGRATION=1 mengubah "skip" menjadi kegagalan (lihat internal/dbtest).
test-integration:
	@mkdir -p .cache
	ARTICLE_TEST_DSN='$(DB_DSN)' REQUIRE_INTEGRATION=1 $(GO) test -count=1 -v ./... 2>&1 | tee .cache/test-integration.log
	@if grep -E -- '--- SKIP|^SKIP' .cache/test-integration.log >/dev/null; then echo "GAGAL: ada test yang dilewati"; exit 1; fi
