#!/usr/bin/env bash
# Membuat database turunan article_bench_old: salinan article_bench ditambah tiga kata UMUM yang hanya muncul di artikel LAMA.
# article_bench sendiri tidak diubah (bukti langkah 6 tetap valid). Hanya nama article_bench_old yang boleh di-DROP.
#
#   xlamaran    sekitar 10% artikel, seluruhnya di 50% waktu tertua
#   xlamasangat sekitar 20% artikel, seluruhnya di 40% waktu tertua
#   qlamasedang sekitar 1% artikel, seluruhnya di 30% waktu tertua
#
# Pemilihan baris deterministik (hash id + nama kata). Jumlah dokumen yang sebenarnya diukur setelahnya, bukan diasumsikan.
set -euo pipefail
cd "$(dirname "$0")/.."
CONTAINER="${CONTAINER:-article-be-db}"
DB=article_bench_old
psql_() { docker exec -i "$CONTAINER" psql -U article -v ON_ERROR_STOP=1 -q "$@"; }
free_mb() { df --output=avail -B1M /home | tail -1 | tr -d ' '; }

[ "$(free_mb)" -ge 9000 ] || { echo "sisa disk $(free_mb) MB < 9000 MB; salinan 4 GB + pembengkakan tidak aman" >&2; exit 1; }
psql_ -d article -c "DROP DATABASE IF EXISTS $DB" -c "CREATE DATABASE $DB TEMPLATE article_bench"
psql_ -d $DB <<'SQL'
WITH cut AS (
  SELECT (SELECT created_at FROM articles ORDER BY created_at OFFSET 500000 LIMIT 1) AS c50,
         (SELECT created_at FROM articles ORDER BY created_at OFFSET 400000 LIMIT 1) AS c40,
         (SELECT created_at FROM articles ORDER BY created_at OFFSET 300000 LIMIT 1) AS c30
), pick AS (
  SELECT a.id,
         (a.created_at < c.c50 AND abs(hashtext(a.id::text || 'xlamaran'))    % 10000 < 2000) AS t1,
         (a.created_at < c.c40 AND abs(hashtext(a.id::text || 'xlamasangat')) % 10000 < 5000) AS t2,
         (a.created_at < c.c30 AND abs(hashtext(a.id::text || 'qlamasedang')) % 10000 < 333)  AS t3
  FROM articles a, cut c
)
UPDATE articles a SET body = a.body || E'\n\n' || concat_ws(' ',
    CASE WHEN p.t1 THEN 'Istilah xlamaran muncul pada arsip lama ini.' END,
    CASE WHEN p.t2 THEN 'Catatan arsip: xlamasangat disebut berulang di masa itu.' END,
    CASE WHEN p.t3 THEN 'Sebutan qlamasedang tercatat sekali.' END)
FROM pick p WHERE p.id = a.id AND (p.t1 OR p.t2 OR p.t3);
SQL
psql_ -d $DB -c "VACUUM (ANALYZE) articles"
