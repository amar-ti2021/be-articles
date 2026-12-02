#!/usr/bin/env bash
# Verifikasi layanan yang SEDANG BERJALAN lewat HTTP (Compose: make run). Tidak memakai kode Go.
# Author dibuat langsung di database Compose proyek ini (belum ada endpoint pembuatan author).
# Setiap eksekusi memakai penanda acak, jadi aman diulang pada database yang sudah berisi data.
# Pemakaian: scripts/http-smoke.sh [base_url]     Keluar dengan kode != 0 jika ada pemeriksaan yang gagal.
set -euo pipefail

BASE="${1:-http://127.0.0.1:${APP_HOST_PORT:-9080}}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUN="$(head -c6 /dev/urandom | od -An -tx1 | tr -d ' \n')"
NAME="Penulis ${RUN}"
FAIL=0
BODY=""; CODE=""

HDRS="$(mktemp)"; trap 'rm -f "$HDRS"' EXIT
XC=""
req() { # method path [json-body]   -> mengisi CODE, BODY, XC (header X-Cache), mencetak transkrip
  local method="$1" path="$2" data="${3:-}" out
  if [ -n "$data" ]; then
    out="$(curl -sS -D "$HDRS" -X "$method" -H 'Content-Type: application/json' --data-binary "$data" -w '\n%{http_code}' "$BASE$path")"
  else
    out="$(curl -sS -D "$HDRS" -X "$method" -w '\n%{http_code}' "$BASE$path")"
  fi
  CODE="${out##*$'\n'}"; BODY="${out%$'\n'*}"
  XC="$(grep -i '^x-cache:' "$HDRS" | tr -d '\r' | awk '{print $2}' || true)"
  printf '\n$ %s %s%s\n< %s%s\n' "$method" "$path" "${data:+   [body: ${data:0:110}]}" "$CODE" "${XC:+   [X-Cache: $XC]}"
  printf '%s\n' "$BODY" | jq -c . 2>/dev/null | cut -c1-330 || printf '%s\n' "$BODY" | cut -c1-330
}
check() { # deskripsi aktual diharapkan
  if [ "$2" = "$3" ]; then printf '  OK   %s\n' "$1"; else printf '  GAGAL %s: dapat [%s], seharusnya [%s]\n' "$1" "$2" "$3"; FAIL=1; fi
}
jqs() { printf '%s' "$BODY" | jq -r "$1"; }
sql() { (cd "$ROOT" && docker compose exec -T db psql -U article -d article -XAtq -c "$1"); }

echo "# Verifikasi HTTP terhadap $BASE   (penanda eksekusi: $RUN)   $(date -u +%Y-%m-%dT%H:%M:%SZ)"

echo; echo "## 0. Kesiapan"
req GET /healthz; check "healthz 200" "$CODE" 200

echo; echo "## 1. Menyiapkan dua author BERNAMA SAMA dan satu author lain (langsung di database)"
A1="$(sql "INSERT INTO authors (id,name) VALUES (gen_random_uuid(),'$NAME') RETURNING id")"
A2="$(sql "INSERT INTO authors (id,name) VALUES (gen_random_uuid(),'  $(echo "$NAME" | tr 'a-z' 'A-Z')  ') RETURNING id")"
B="$(sql "INSERT INTO authors (id,name) VALUES (gen_random_uuid(),'Lain $RUN') RETURNING id")"
echo "author 1 = $A1   (nama: $NAME)"
echo "author 2 = $A2   (nama sama setelah normalisasi: huruf besar + spasi tepi)"
echo "author 3 = $B"

echo; echo "## 2. POST /articles valid"
req POST /articles "{\"author_id\":\"$A1\",\"title\":\"  Laporan pajak $RUN  \",\"body\":\"Pemerintah membahas pajak${RUN} penghasilan 😀\"}"
check "status 201" "$CODE" 201
ID="$(jqs .id)"; CREATED="$(jqs .created_at)"
check "title dipangkas" "$(jqs .title)" "Laporan pajak $RUN"
check "created_at == updated_at pada artikel baru" "$(jqs .updated_at)" "$CREATED"

echo; echo "## 3. Validasi"
req POST /articles "{\"author_id\":\"$A1\",\"title\":\"   \",\"body\":\"x\"}";                       check "title kosong -> 400"          "$CODE" 400
req POST /articles "{\"author_id\":\"$A1\",\"title\":\"$(printf 'a%.0s' $(seq 256))\",\"body\":\"x\"}"; check "title 256 karakter -> 400"  "$CODE" 400
req POST /articles "{\"author_id\":\"00000000-0000-7000-8000-000000000001\",\"title\":\"t\",\"body\":\"x\"}"; check "author tidak ada -> 422" "$CODE" 422
req POST /articles '{"author_id":"bukan-uuid","title":"t","body":"x"}';                                check "author_id bukan UUID -> 400"  "$CODE" 400
req POST /articles '{"title":'; check "JSON rusak -> 400" "$CODE" 400
req POST /articles '{"author_id":"'"$A1"'","title":"t","body":"x","judul":"y"}'; check "field tak dikenal -> 400" "$CODE" 400
CODE="$(curl -sS -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: text/plain' --data '{}' "$BASE/articles")"; printf '\n$ POST /articles  [Content-Type: text/plain]\n< %s\n' "$CODE"; check "bukan JSON -> 415" "$CODE" 415
req GET '/articles?limit=0';   check "limit=0 -> 400"  "$CODE" 400
req GET '/articles?limit=51';  check "limit=51 -> 400" "$CODE" 400
req GET '/articles?limit=abc'; check "limit=abc -> 400" "$CODE" 400
req GET '/articles?cursor=palsu'; check "cursor palsu -> 400" "$CODE" 400
req DELETE /articles; check "DELETE -> 405" "$CODE" 405
req PATCH /articles/00000000-0000-7000-8000-000000000001 '{"title":"x"}'; check "PATCH artikel tak ada -> 404" "$CODE" 404
req PATCH "/articles/$ID" '{}'; check "PATCH tanpa field -> 400" "$CODE" 400
req PATCH "/articles/$ID" '{"title":null}'; check "PATCH title:null -> 400" "$CODE" 400

echo; echo "## 4. Pagination: 6 artikel tambahan, semua memuat kata penanda 'halaman$RUN' (total 6)"
for i in 1 2 3 4 5 6; do
  curl -sS -o /dev/null -X POST -H 'Content-Type: application/json' \
    --data "{\"author_id\":\"$A2\",\"title\":\"Berita $i\",\"body\":\"isi halaman$RUN nomor $i\"}" "$BASE/articles"
  sleep 0.01
done
SEEN=""; CUR=""; PAGES=0   # SEEN: satu judul per baris, urut seperti diterima
while :; do
  req GET "/articles?query=halaman$RUN&limit=4${CUR:+&cursor=$CUR}"
  check "halaman $((PAGES+1)) status 200" "$CODE" 200
  SEEN="$SEEN$(printf '%s' "$BODY" | jq -r '.items[].title')"$'\n'
  PAGES=$((PAGES+1)); CUR="$(jqs '.next_cursor // empty')"
  [ -z "$CUR" ] && break
  [ "$PAGES" -gt 5 ] && break
done
check "jumlah halaman (6 artikel, limit 4)" "$PAGES" 2
check "urutan terbaru dulu, tanpa duplikat/terlewat" "$(printf '%s' "$SEEN" | paste -sd, -)" "Berita 6,Berita 5,Berita 4,Berita 3,Berita 2,Berita 1"

echo; echo "## 5. Filter author (dua author bernama sama) dan kombinasi dengan query"
req GET "/articles?author=$(printf '%s' "$NAME" | jq -sRr @uri)&limit=50"
check "author = $NAME -> 7 artikel dari DUA author" "$(jqs '.items|length')" 7
check "kedua author.id muncul" "$(jqs '[.items[].author.id]|unique|length')" 2
req GET "/articles?author=$(printf '  %s ' "$(echo "$NAME" | tr 'a-z' 'A-Z')" | jq -sRr @uri)&query=pajak$RUN"
check "huruf besar + spasi tepi + query -> 1 artikel" "$(jqs '.items|length')" 1
req GET "/articles?author=Lain%20$RUN"; check "author lain tanpa artikel -> kosong" "$(jqs '.items|length')" 0

echo; echo "## 6. Edit + cache (TTL 5 dtk, tanpa invalidasi): basi di dalam jendela, segar setelah kedaluwarsa"
AUTH_Q="author=$(printf '%s' "$NAME" | jq -sRr @uri)&limit=50"
req GET "/articles?query=pajak$RUN"; check "t=0: kata lama ditemukan" "$(jqs '.items|length')" 1
check "t=0: dimuat dari database (MISS)" "$XC" MISS
OLD_UPDATED="$(jqs '.items[0].updated_at')"
check "artikel belum diedit: updated_at == created_at" "$OLD_UPDATED" "$CREATED"
req GET "/articles?$AUTH_Q"
# Daftar ini sudah diminta di bagian 5 (beberapa detik lalu, masih dalam TTL), jadi HIT sama sahnya dengan MISS.
check "t=0: daftar author tersedia (MISS, atau HIT dari bagian 5)" "$([ "$XC" = MISS ] || [ "$XC" = HIT ] && echo ya || echo tidak)" ya
POS_BEFORE="$(printf '%s' "$BODY" | jq -r --arg id "$ID" '[.items[].id]|index($id)')"
LIST_BEFORE="$BODY"

req PATCH "/articles/$ID" "{\"body\":\"Sekarang membahas beras${RUN} dan kebijakan pangan\"}"
check "PATCH 200 (respons PATCH selalu segar, tanpa X-Cache)" "$CODE" 200; check "PATCH tanpa header X-Cache" "$XC" ""
check "created_at TIDAK berubah" "$(jqs .created_at)" "$CREATED"
NEW_UPDATED="$(jqs .updated_at)"
check "updated_at berubah dan lebih baru dari created_at" "$([ "$NEW_UPDATED" \> "$CREATED" ] && echo ya || echo tidak)" ya
check "title tidak berubah" "$(jqs .title)" "Laporan pajak $RUN"

echo "--- di dalam jendela TTL (beberapa ms setelah t=0): snapshot lama utuh"
req GET "/articles?query=pajak$RUN"
check "di dalam TTL: dilayani dari cache (HIT)" "$XC" HIT
check "di dalam TTL: kata lama MASIH ditemukan (basi, sesuai keputusan 10)" "$(jqs '.items|length')" 1
check "di dalam TTL: updated_at LAMA tampil bersama body lama (snapshot konsisten)" "$(jqs '.items[0].updated_at')" "$OLD_UPDATED"
req GET "/articles?$AUTH_Q"; check "di dalam TTL: daftar author identik dengan sebelum edit" "$([ "$BODY" = "$LIST_BEFORE" ] && echo identik || echo berbeda)" identik
req GET "/articles?query=beras$RUN"
check "kunci yang belum pernah di-cache langsung segar (MISS)" "$XC" MISS
check "kunci baru menampilkan hasil edit" "$(jqs '.items[0].updated_at')" "$NEW_UPDATED"

echo "--- menunggu TTL habis (5,3 dtk sejak t=0)"; sleep 5.3
req GET "/articles?query=pajak$RUN"
check "setelah TTL: dimuat ulang (MISS)" "$XC" MISS
check "setelah TTL: kata lama TIDAK ditemukan lagi" "$(jqs '.items|length')" 0
req GET "/articles?$AUTH_Q"
check "setelah TTL: daftar author dimuat ulang (MISS)" "$XC" MISS
check "setelah TTL: created_at TETAP" "$(printf '%s' "$BODY" | jq -r --arg id "$ID" '.items[]|select(.id==$id)|.created_at')" "$CREATED"
check "setelah TTL: updated_at = hasil PATCH" "$(printf '%s' "$BODY" | jq -r --arg id "$ID" '.items[]|select(.id==$id)|.updated_at')" "$NEW_UPDATED"
check "setelah TTL: body baru tampil" "$(printf '%s' "$BODY" | jq -r --arg id "$ID" '.items[]|select(.id==$id)|.body')" "Sekarang membahas beras${RUN} dan kebijakan pangan"
check "setelah TTL: posisi dalam daftar tidak berubah (indeks $POS_BEFORE)" "$(printf '%s' "$BODY" | jq -r --arg id "$ID" '[.items[].id]|index($id)')" "$POS_BEFORE"
req PATCH "/articles/$ID" '{"title":"Panen raya '"$RUN"'"}'; check "edit title 200" "$CODE" 200
check "edit kedua: updated_at maju lagi" "$([ "$(jqs .updated_at)" \> "$NEW_UPDATED" ] && echo ya || echo tidak)" ya
check "edit kedua: created_at tetap" "$(jqs .created_at)" "$CREATED"

echo; echo "## 7. Singleflight: 30 permintaan SERENTAK untuk kunci yang belum di-cache"
SF="$(for i in $(seq 30); do echo "$BASE/articles?query=serentak$RUN&limit=7"; done | xargs -P 30 -I{} sh -c 'curl -s -o /dev/null -D - "{}" | tr -d "\r" | grep -i "^x-cache:" | awk "{print \$2}"' | sort | uniq -c | tr -s ' ' | paste -sd';' -)"
echo "distribusi X-Cache: $SF"
# SHARED hanya muncul bila pemuatan cukup lama untuk ditunggu; query ~1 ms membuat pengikut tiba setelah hasil tersimpan (HIT).
# SHARED dibuktikan di test dengan gerbang (TestHTTPCacheSingleflightWithRealDatabase). Yang dijamin di sini: satu pemuatan.
check "tepat satu permintaan yang memuat (MISS); sisanya SHARED atau HIT" "$(printf '%s' "$SF" | grep -o '[0-9]* MISS' | cut -d' ' -f1)" 1
check "30 respons seluruhnya berlabel" "$(printf '%s' "$SF" | tr ';' '\n' | awk '{s+=$1} END{print s}')" 30

echo; echo "## 8. Kapasitas 512 entri (LRU): 600 kunci berbeda dalam jendela TTL yang sama"
seq 0 599 | xargs -P 16 -I{} curl -s -o /dev/null "$BASE/articles?query=kap${RUN}x{}"
req GET "/articles?query=kap${RUN}x599"; check "kunci terakhir masih di cache (HIT)" "$XC" HIT
req GET "/articles?query=kap${RUN}x0";   check "kunci paling awal sudah diusir LRU (MISS)" "$XC" MISS

echo
if [ "$FAIL" = 0 ]; then echo "# HASIL: SEMUA PEMERIKSAAN LOLOS"; else echo "# HASIL: ADA PEMERIKSAAN YANG GAGAL"; exit 1; fi
