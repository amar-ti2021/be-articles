#!/usr/bin/env bash
# Membuat dan memuat database bukti query plan `article_bench` (1.000.000 artikel) di container article-be-db.
#
# - Hanya database berawalan article_bench (BENCH_DB, bawaan article_bench) yang boleh di-DROP; container lain tidak disentuh.
# - Memeriksa sisa disk sebelum mulai dan selama pemuatan (berhenti bila < 1,5 GB bebas).
# - Hasil identik untuk SEED dan N yang sama (generator deterministik).
#
# - Author demo (migrasi 000002, dipakai koleksi Postman) TIDAK dihapus: migrasi membuatnya, dan langkah terakhir memastikannya ada
#   lagi dengan SQL migrasi yang sama (idempoten), seandainya tabel dikosongkan. Jumlah author = hasil generator + 1.
#
#   scripts/seed-bench.sh            # N=1000000, SEED=20261203
#   scripts/seed-bench.sh ensure-demo   # hanya migrasi + pastikan author demo ada, pada database yang sudah ada (tanpa menghapus apa pun)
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

DEMO_SQL="internal/article/postgres/migrations/000002_demo_author.up.sql"
DEMO_ID="$(grep -oE "'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}'" "$DEMO_SQL" | head -1 | tr -d "'")"
[ -n "$DEMO_ID" ] || { echo "id author demo tidak ditemukan di $DEMO_SQL" >&2; exit 1; }

# Memastikan author demo ada di $DB: SQL yang sama dengan migrasi 000002 (ON CONFLICT DO NOTHING), lalu diperiksa.
ensure_demo_author() {
  psql_ -d "$DB" < "$DEMO_SQL"
  [ "$(psql_ -d "$DB" -At -c "SELECT count(*) FROM authors WHERE id = '$DEMO_ID'")" = "1" ] \
    || { echo "author demo $DEMO_ID tidak ada di $DB setelah dipastikan" >&2; exit 1; }
  echo "author demo ada: $DEMO_ID"
}

if [ "${1:-}" = "ensure-demo" ]; then
  [ "$(psql_ -d article -At -c "SELECT count(*) FROM pg_database WHERE datname = '$DB'")" = "1" ] \
    || { echo "database $DB belum ada: jalankan scripts/seed-bench.sh dulu" >&2; exit 1; }
  ARTICLE_DSN="postgres://article:article@127.0.0.1:${PORT}/${DB}?sslmode=disable" scripts/go.sh run ./cmd/migrate
  ensure_demo_author
  exit 0
fi

mkdir -p .cache
[ "$(free_mb)" -ge $((MIN_FREE_MB * 3)) ] || { echo "sisa disk terlalu kecil: $(free_mb) MB" >&2; exit 1; }

scripts/go.sh build -o .cache/seed ./cmd/seed

psql_ -d article -c "DROP DATABASE IF EXISTS $DB" -c "CREATE DATABASE $DB"
ARTICLE_DSN="postgres://article:article@127.0.0.1:${PORT}/${DB}?sslmode=disable" scripts/go.sh run ./cmd/migrate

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
ensure_demo_author   # bagian akhir setup: author demo selalu ada, termasuk bila tabel sempat dikosongkan
psql_ -d "$DB" -At -c "SELECT 'articles=' || count(*) FROM articles" -c "SELECT 'authors=' || count(*) FROM authors" \
  -c "SELECT 'ukuran total=' || pg_size_pretty(pg_database_size('$DB'))"
