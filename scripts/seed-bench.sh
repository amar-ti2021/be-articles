#!/usr/bin/env bash
# Membuat dan memuat database bukti query plan `article_bench` (1.000.000 artikel) di container article-be-db.
#
# - Hanya database berawalan article_bench (BENCH_DB, bawaan article_bench) yang boleh di-DROP; container lain tidak disentuh.
# - Memeriksa sisa disk sebelum mulai dan selama pemuatan (berhenti bila < 1,5 GB bebas).
# - Hasil identik untuk SEED dan N yang sama (generator deterministik).
#
#   scripts/seed-bench.sh            # N=1000000, SEED=20261203
#   N=20000 BENCH_DB=article_bench_smoke scripts/seed-bench.sh   # uji cepat tanpa menyentuh article_bench
set -euo pipefail
cd "$(dirname "$0")/.."

N="${N:-1000000}"
SEED="${SEED:-20261203}"
DB="${BENCH_DB:-article_bench}"
case "$DB" in article_bench*) ;; *) echo "BENCH_DB harus diawali article_bench (dapat: $DB)" >&2; exit 1 ;; esac
CONTAINER="${CONTAINER:-article-be-db}"
PORT="${DB_HOST_PORT:-9432}"
MIN_FREE_MB="${MIN_FREE_MB:-1500}"

psql_() { docker exec -i "$CONTAINER" psql -U article -v ON_ERROR_STOP=1 -q "$@"; }
free_mb() { df --output=avail -B1M /home | tail -1 | tr -d ' '; }

mkdir -p .cache
[ "$(free_mb)" -ge $((MIN_FREE_MB * 3)) ] || { echo "sisa disk terlalu kecil: $(free_mb) MB" >&2; exit 1; }

scripts/go.sh build -o .cache/seed ./cmd/seed

psql_ -d article -c "DROP DATABASE IF EXISTS $DB" -c "CREATE DATABASE $DB"
ARTICLE_DSN="postgres://article:article@127.0.0.1:${PORT}/${DB}?sslmode=disable" scripts/go.sh run ./cmd/migrate

# Migrasi 000002 menyisipkan satu author demo (id tetap) untuk koleksi Postman. Data bukti harus berisi tepat authors dari generator
# (42.006 untuk N=1000000), jadi author demo dibuang di database bukti saja.
psql_ -d "$DB" -c "DELETE FROM authors WHERE id = '01900000-0000-7000-8000-00000000de30'"

.cache/seed -articles "$N" -seed "$SEED" -table manifest > .cache/manifest-$DB.json
.cache/seed -articles "$N" -seed "$SEED" -table authors | psql_ -d "$DB" -c "COPY authors (id, name) FROM STDIN WITH (FORMAT csv)"

(while true; do
  if [ "$(free_mb)" -lt "$MIN_FREE_MB" ]; then
    echo "DISK KRITIS ($(free_mb) MB bebas): menghentikan pemuatan" >&2
    pkill -f "psql -U article -v ON_ERROR_STOP=1 -q -d $DB" || true
    break
  fi
  sleep 5
done) &
WATCHDOG=$!
trap 'kill $WATCHDOG 2>/dev/null || true' EXIT

start=$(date +%s)
.cache/seed -articles "$N" -seed "$SEED" -table articles -workers "${WORKERS:-4}" \
  | psql_ -d "$DB" -c "COPY articles (id, author_id, title, body, created_at, updated_at) FROM STDIN WITH (FORMAT csv)"
echo "COPY selesai dalam $(( $(date +%s) - start )) dtk"

psql_ -d "$DB" -c "VACUUM (ANALYZE) articles" -c "ANALYZE authors"
psql_ -d "$DB" -At -c "SELECT 'articles=' || count(*) FROM articles" -c "SELECT 'authors=' || count(*) FROM authors" \
  -c "SELECT 'ukuran total=' || pg_size_pretty(pg_database_size('$DB'))"
