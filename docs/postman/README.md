# Koleksi Postman

Berkas:

| Berkas | Isi |
|---|---|
| `article-service.postman_collection.json` | Koleksi (Postman v2.1), 48 request dalam dua folder: **A** jelajah dataset benchmark `article_bench` (16 request, hanya membaca) dan **B** alur tulis POST/PATCH, cache, dan validasi pada database `article` (32 request) |
| `article-service.demo.postman_environment.json` | Environment "Article Service - Demo Assesor" (16 variabel awal; semuanya sudah terisi, termasuk `author_id`) |
| `collection-description.md` | Teks yang sama dengan deskripsi di dalam koleksi (ringkasan prasyarat) |

Sumber kebenaran adalah JSON ini. Bila diubah lewat aplikasi Postman, ekspor ulang ke berkas yang sama.

## Dua API, dua database

| | Folder A (demo utama) | Folder B (alur tulis) |
|---|---|---|
| Variabel alamat | `bench_url` = `http://127.0.0.1:9082` | `base_url` = `http://127.0.0.1:9080` |
| Dijalankan oleh | `make run-bench` (service `app-bench`, profil Compose `bench`) | `make run` (service `app`) |
| Database | `article_bench`: 1.000.000 artikel, 42.007 author (42.006 dari generator + author demo) | `article`: data pengembangan, bertambah tiap eksekusi |
| Efek | **hanya membaca** | **menulis** (3 artikel per eksekusi) |

Folder B sengaja tidak diarahkan ke `article_bench`: menulis ke sana mengubah jumlah artikel dataset bukti (1.000.000) dan membuat pemeriksaan dataset di README tidak cocok.

## Mulai cepat (demo assesor)

Dari akar repositori. Urutannya sekali di awal; `make seed-bench` hanya perlu bila `article_bench` belum ada.

```bash
make up              # container db (article-be-db), aman diulang
make seed-bench      # MENGHAPUS DAN MEMBUAT ULANG article_bench (1.000.000 artikel; COPY saja 440 detik). Lewati bila datanya sudah ada.
make migrate-bench   # hanya bila article_bench sudah ada dan dibuat SEBELUM migrasi 000002: menambah author demo tanpa menghapus data (aman diulang)
make run-bench       # API benchmark di http://127.0.0.1:9082 (butuh article_bench; menolak dengan pesan jelas bila belum ada)
make run             # API database article di http://127.0.0.1:9080, untuk folder B (migrasi 000002 diterapkan otomatis)
```

1. Postman: **Import** kedua berkas JSON dan pilih environment **Article Service - Demo Assesor** di pojok kanan atas. Tidak ada variabel yang perlu diisi.
2. Klik kanan koleksi, **Run collection**, urutan bawaan: folder **A** dulu, lalu **B**. Seluruh koleksi terukur sekitar 7 detik dengan harness (langkah 4.5 di folder B menunggu 6 detik).

`make seed-bench` sudah menyertakan migrasi dan author demo, jadi `make migrate-bench` tidak perlu dijalankan sesudahnya. Seed ulang memutus koneksi `app-bench` lebih dulu; jalankan `make run-bench` lagi sesudahnya.

> **Kompatibilitas dengan aplikasi Postman dan newman: terverifikasi oleh pemilik repositori** (dilaporkan berhasil pada 2026-12-03). Versi Postman dan newman, serta keluaran eksekusinya, **tidak dicatat**, dan tidak ada berkas buktinya di `docs/evidence/`; lihat "Status verifikasi" di bawah. Sebelumnya koleksi hanya dijalankan dengan harness Node buatan sendiri.

### Dengan newman

Prasyarat: Node.js dan npm (versi minimum yang didukung newman 6.2.3 tidak saya periksa; harness di mesin ini berjalan di Node v22.19.0), `make run-bench` untuk folder A, dan `make run` untuk folder B. Semua variabel sudah terisi di berkas environment (`author_id` adalah author demo), jadi `--env-var` hanya perlu bila Anda mengubah nilainya. Jalankan dari akar repositori.

```bash
# pasang sekali, versi dipin (atau pakai npx --yes newman@6.2.3 sebagai pengganti `newman` di bawah)
npm install -g newman@6.2.3

# jalankan seluruh koleksi (folder A lalu B)
newman run docs/postman/article-service.postman_collection.json \
  -e docs/postman/article-service.demo.postman_environment.json

# hanya folder A (jelajah benchmark, hanya membaca; cukup make run-bench) atau hanya folder B (alur tulis; cukup make run)
newman run docs/postman/article-service.postman_collection.json \
  -e docs/postman/article-service.demo.postman_environment.json --folder "A. Demo benchmark: jelajah dataset article_bench (1.000.000 artikel)"
newman run docs/postman/article-service.postman_collection.json \
  -e docs/postman/article-service.demo.postman_environment.json --folder "B. Alur tulis dan cache (POST/PATCH, database article)"

# lengkap: alamat kedua API, log tanpa warna, laporan JSON, variabel akhir diekspor, batas waktu skrip untuk jeda 4.5 (folder B)
mkdir -p .cache
newman run docs/postman/article-service.postman_collection.json \
  -e docs/postman/article-service.demo.postman_environment.json \
  --env-var "bench_url=http://127.0.0.1:9082" \
  --env-var "base_url=http://127.0.0.1:9080" \
  --timeout-script 20000 \
  --color off --disable-unicode \
  -r cli,json --reporter-json-export .cache/newman-hasil.json \
  --export-environment .cache/newman-environment-akhir.json
```

- Kode keluar newman bukan 0 bila ada assertion yang gagal. Tambahkan `--bail` untuk berhenti di kegagalan pertama.
- `.cache/` diabaikan git. Hasil JSON dan environment akhir (berisi nilai `run_token`, `article_id`, dst.) berguna untuk mengecek variabel yang diisi skrip.
- Bila `ARTICLE_CACHE_TTL` server bukan bawaan, sesuaikan `--env-var "cache_wait_ms=..."` (lebih besar dari TTL dalam milidetik).

### Dengan aplikasi Postman

Langkah 1 dan 2 di bagian "Mulai cepat" (Import, pilih environment, **Run collection**).

### Tanpa Postman: harness Node (hanya untuk pemeriksaan cepat, bukan pengganti)

Node 18+, tanpa dependensi:

```bash
node scripts/postman-harness.js docs/postman/article-service.postman_collection.json \
  docs/postman/article-service.demo.postman_environment.json
```

## Mendapatkan `author_id` (hanya folder B)

Folder A tidak memakai `author_id`. Folder B membuat artikel, sehingga butuh UUID author yang sudah ada; tidak ada endpoint pembuatan author (keputusan di `docs/decisions.md`). Nilai awalnya sudah terisi:

| | |
|---|---|
| Nilai awal | `01900000-0000-7000-8000-00000000de30` (nama "Penulis Demo") |
| Sumber | migrasi `internal/article/postgres/migrations/000002_demo_author.up.sql` |
| Database `article` | diterapkan otomatis oleh `make run` (service `migrate`) atau `make migrate` |
| Database `article_bench` | dibuat oleh migrasi saat `make seed-bench` (dan dipastikan ada lagi di langkah terakhir seed), atau `make migrate-bench` untuk database yang sudah ada; seed **tidak** menghapusnya |
| Dijaga | `TestPostmanEnvironmentUsesDemoAuthor` gagal bila id di environment berbeda dari id di migrasi, atau sama dengan `unknown_author_id` |

Memeriksa bahwa author demo ada di kedua database (dari akar repositori):

```bash
docker compose exec -T db psql -U article -d article -XAtq -F ' | ' \
  -c "SELECT id, name FROM authors WHERE id = '01900000-0000-7000-8000-00000000de30'"
docker compose exec -T db psql -U article -d article_bench -XAtq -F ' | ' \
  -c "SELECT id, name FROM authors WHERE id = '01900000-0000-7000-8000-00000000de30'"
# keduanya: 01900000-0000-7000-8000-00000000de30 | Penulis Demo
```

Bila baris itu tidak muncul, migrasi belum diterapkan pada database tersebut: `make migrate` (atau `make run`) untuk `article`, `make migrate-bench` untuk `article_bench`.
Bila `author_id` dikosongkan atau bukan UUID, request B/0.1, B/1.1, B/1.2, dan B/1.3 berhenti dengan pesan yang menunjuk bagian ini.

Memakai author lain (opsional): isi `author_id` di environment dengan id hasil perintah berikut.

```bash
# membuat author baru dan mencetak id-nya
docker compose exec -T db psql -U article -d article -XAtq \
  -c "INSERT INTO authors (id,name) VALUES (gen_random_uuid(),'Penulis Lain') RETURNING id"

# atau memilih yang sudah ada (tiap `make smoke` juga membuat beberapa)
docker compose exec -T db psql -U article -d article -XAtq -F ' | ' \
  -c "SELECT id, name FROM authors ORDER BY name LIMIT 20"
```

**Peringatan:** migrasi 000002 menaruh satu baris data demo di setiap database yang dimigrasi, termasuk produksi. Hapus migrasinya (atau jangan menjalankannya) bila itu tidak diinginkan.

## Variabel environment (sudah terisi)

Folder A (benchmark). Nilai-nilainya mengikuti seed bawaan (`N=1000000`, `SEED=20261203`); jumlah yang diharapkan di test hanya berlaku untuk seed itu (manifest: `docs/evidence/07-seed-manifest.json`).

| Variabel | Nilai awal | Arti dan cara mendapatkannya |
|---|---|---|
| `bench_url` | `http://127.0.0.1:9082` | API yang melayani `article_bench`. Port host dari `BENCH_APP_HOST_PORT` di `docker-compose.yml` (bawaan 9082); dijalankan `make run-bench`. |
| `bench_author_big` | `Redaksi Nusantara` | Author terbesar: 300.000 artikel (30%); nama yang sama dipakai satu author lain dengan 40 artikel. Dari seed (`docs/query-plans.md`). |
| `bench_author_longtail` | `Probe 50 Artikel` | Author dengan tepat 50 artikel. |
| `bench_author_longtail_variant` | `probe  50 artikel` | Penulisan lain (huruf kecil, spasi ganda) untuk author yang sama; membuktikan pencocokan nama tidak peka huruf besar/kecil dan spasi. |
| `bench_author_probe500` | `Probe 500 Artikel` | Author dengan 500 artikel; hanya dia yang memiliki kata `qbiratem` (100 artikel). |
| `bench_kw_common` | `xorvanik` | Kata di 10% artikel, seragam sepanjang waktu. |
| `bench_kw_rare` | `xavimura` | Kata yang ada di tepat 10 artikel. |
| `bench_kw_none` | `zxqvium` | Kata yang tidak pernah ada. |
| `bench_kw_probe500` | `qbiratem` | Kata di 100 artikel, semuanya milik Probe 500 Artikel. |
| `bench_kw_mixed` | `yang government` | Dua kata, Indonesia dan Inggris (AND). |
| `bench_kw_old` | `xorimax` | 1% artikel, seluruhnya di 10% waktu tertua. |

Folder B (alur tulis).

| Variabel | Nilai awal | Arti dan cara mendapatkannya |
|---|---|---|
| `base_url` | `http://127.0.0.1:9080` | API database `article`. Port host dari `APP_HOST_PORT` di `docker-compose.yml` (bawaan 9080); dijalankan `make run`. **Jangan diarahkan ke `bench_url`**: folder B menulis data. |
| `author_id` | `01900000-0000-7000-8000-00000000de30` | Author demo dari migrasi 000002 ("Penulis Demo"); lihat "Mendapatkan `author_id`". Ganti hanya bila ingin memakai author lain. |
| `unknown_author_id` | `00000000-0000-7000-8000-000000000001` | UUID valid yang tidak ada di database (berbeda dari author demo); dipakai di B/5.3 (harus 422). Ubah hanya bila Anda sengaja membuat author dengan id itu. |
| `unknown_article_id` | `00000000-0000-7000-8000-000000000002` | UUID valid yang tidak ada sebagai artikel; dipakai di B/5.13 (harus 404). |
| `cache_wait_ms` | `6000` | Jeda di B/4.5 agar cache daftar kedaluwarsa. Harus lebih besar dari TTL server: bawaan `ARTICLE_CACHE_TTL` 5 detik. Naikkan bila TTL server diubah. |

## Variabel yang diisi skrip (jangan diisi manual)

Dibuat oleh skrip test/pre-request dan disimpan di environment yang aktif, jadi bisa dilihat setelah eksekusi. Nomor request di tabel ini adalah nomor di folder B, kecuali yang berawalan A.

| Variabel | Diisi oleh | Nilai | Dipakai oleh |
|---|---|---|---|
| `bench_cursor` | A1.1, A2.1, A3.3 | `next_cursor` dari respons, dipakai apa adanya sebagai `cursor` | A1.2, A2.2, A3.4 |
| `bench_last_created_at`, `bench_page_ids` | A1.1, A2.1, A3.3 | `created_at` item terakhir dan daftar id halaman | pemeriksaan bahwa halaman berikutnya melanjutkan tanpa tumpang tindih |

Alur tulis (folder B):

| Variabel | Diisi oleh | Nilai | Dipakai oleh |
|---|---|---|---|
| `run_token` | 1.1 (pre-request) | satu kata unik per eksekusi (`pm` + waktu + acak) yang disisipkan di judul dan isi | semua pencarian, supaya hasil deterministik walau database sudah berisi data lain |
| `article_id` | 1.1 | id artikel pertama dari respons | 2.x, 3.x, 4.x, 5.11, 5.12 |
| `article_id_2`, `article_id_3` | 1.2, 1.3 | id artikel kedua dan ketiga | pemeriksaan urutan di 2.x, 3.x, 4.x |
| `author_name` | 1.1 | `author.name` apa adanya dari respons | filter `author` di 2.2 |
| `author_name_lower` | 1.1 | `author_name` huruf kecil | 2.3 (pencocokan tidak peka huruf besar/kecil) |
| `judul_awal`, `created_at_awal`, `updated_at_awal` | 1.1 | judul, `created_at`, `updated_at` saat dibuat | membandingkan sebelum dan sesudah edit di 4.x |
| `judul_diedit`, `updated_at_edit` | 4.2 | judul dan `updated_at` dari respons PATCH | 4.4, 4.5 |
| `next_cursor` | 3.1, 3.2 | nilai `next_cursor` dari respons, dipakai apa adanya sebagai `cursor` | 3.2, 3.3 (dihapus di 3.3) |

Bila ingin mengulang alur dari awal, jalankan lagi dari 1.1 (membuat `run_token` baru). Menjalankan satu request di tengah alur hanya benar bila variabel yang dipakainya sudah terisi oleh langkah sebelumnya.

## Isi alur

### Folder A: jelajah article_bench (read-only)

Setiap request memeriksa status 200, urutan terbaru dulu (`created_at` menurun, `id` menurun pada `created_at` sama), dan header `X-Cache`. Tambahan per request:

| Request | Yang diperiksa | Padanan plan |
|---|---|---|
| A0.1 | `GET /healthz` di `bench_url` | |
| A1.1-A1.3 Tanpa filter | halaman 1 (20 item, ada `next_cursor`), halaman 2 lewat cursor (lebih lama, tanpa id yang sama), `limit=50` (maksimum) | Q1, `docs/query-plans.md` |
| A2.1-A2.3 Author besar | 20 item semuanya `author.name` = Redaksi Nusantara; halaman 2; digabung keyword `xorvanik` | Q2, Q5 |
| A3.1-A3.4 Long-tail | Probe 50 Artikel: tepat 50 item dan `next_cursor` null; penulisan huruf kecil+spasi ganda memberi hasil yang sama; Probe 500 + `qbiratem`: 50 item lalu 50 item (total 100) dan `next_cursor` null | Q3 |
| A4.1-A4.5 Keyword | `xorvanik`: 20 item + cursor; `xavimura`: tepat 10 item; `zxqvium`: kosong; `yang government`: 20 item + cursor; `xorimax` (hanya di artikel lama): 20 item + cursor | Q4, Q4b, Q4c |

Waktu respons tampil di Postman; bandingkan dengan `docs/query-plans.md`. Koleksi sengaja tidak menguji batas waktu karena bergantung pada mesin.

### Folder B: alur tulis (POST/PATCH, cache, validasi)

| Folder | Yang diperiksa |
|---|---|
| 0. Prasyarat | `GET /healthz` 200; environment terpilih; `author_id` valid |
| 1. Membuat artikel | `201`, bentuk artikel, `created_at = updated_at`, tiga artikel (satu berbahasa campuran) dengan `run_token` yang sama |
| 2. Daftar dan pencarian | urutan terbaru dulu; filter `author` (persis dan huruf kecil); kata Indonesia dan Inggris dengan AND; hasil kosong `[]` |
| 3. Pagination keyset | `limit=1` menelusuri 3 artikel lewat `next_cursor`; halaman terakhir `next_cursor: null` |
| 4. Edit, pencarian, dan cache | PATCH: `created_at` tetap, `updated_at` maju; kata baru langsung bisa dicari; tepat setelah edit daftar ter-cache boleh basi tetapi **utuh** (judul lama bersama `updated_at` lama); setelah TTL: `MISS` dan data baru, posisi tidak berubah; berikutnya `HIT` |
| 5. Validasi dan galat | 13 kasus galat: amplop `{error:{code,message,details[],request_id}}`, status 400/404/415/422, `X-Request-Id` klien dikembalikan |

## Batas dan efek samping

- **Folder A tidak menulis apa pun.** Folder B menambah 3 artikel ke database `article` per eksekusi; tidak ada endpoint hapus dan tidak ada yang dihapus. Bila `base_url` diarahkan ke `bench_url`, `article_bench` ikut bertambah dan angka dataset di README tidak cocok lagi.
- **Nilai folder A bergantung pada seed:** jumlah item pada A3 dan A4 (50, 100, 10, 0) benar hanya untuk seed bawaan. Seed dengan `N` atau `SEED` lain membuat sebagian test A gagal; itu menandakan dataset berbeda, bukan API rusak.
- **Cache `bench_url`:** `X-Cache` diterima `MISS`, `HIT`, atau `SHARED`, jadi menjalankan folder A berulang dalam 5 detik tidak gagal.
- **Cache (folder B):** 4.1, 4.4, 4.5, dan 4.6 mengandaikan cache bawaan (TTL 5 detik). Dengan `ARTICLE_CACHE_TTL=0` header `X-Cache` tidak ada, sehingga pemeriksaan header gagal. Itu perilaku yang disengaja.
- **B/4.4 bergantung waktu:** bila jeda antara 4.1 dan 4.4 melebihi 5 detik (mis. dijalankan manual), hasilnya `MISS` dan sudah segar. Test memeriksa kedua kemungkinan itu. Jalur `MISS` pada 4.4 belum pernah teramati dalam percobaan saya; hanya jalur `HIT` yang dijalankan.
- **Instance lain:** cache ada di memori tiap instance. Terhadap beberapa instance di belakang penyeimbang beban, hasil B/4.x tidak deterministik.

## Status verifikasi

| Lingkungan | Status | Dicatat |
|---|---|---|
| Harness Node (`scripts/postman-harness.js`) | Lolos: **202 assertion, 0 gagal** (folder A dan B), environment apa adanya, terhadap `make run-bench` (9082) dan `make run` (9080). Uji negatif: 3 skenario sengaja salah (kata langka diganti kata umum, author long-tail diganti, `bench_url` ke dataset kecil) menghasilkan 2, 2, dan 25 kegagalan | 2026-12-03, Node v22.19.0, `docs/evidence/18-postman-bench-run.txt` |
| newman | **Terverifikasi** oleh pemilik repositori: dilaporkan berhasil, tidak ada test yang gagal | 2026-12-03 (tanggal laporan). Versi, jumlah assertion, dan keluaran **tidak dicatat**; tidak ada berkas bukti. Perintah di bagian newman memakai `newman@6.2.3`; belum tercatat apakah versi itu yang dipakai |
| Aplikasi Postman (Runner) | **Terverifikasi** oleh pemilik repositori: dilaporkan berhasil, tidak ada test yang gagal | 2026-12-03 (tanggal laporan). Versi Postman dan keluaran **tidak dicatat**; tidak ada berkas bukti |

Harness hanya meniru sebagian kecil `pm.*` dan assertion chai yang dipakai koleksi ini, serta mengodekan spasi pada nilai query menjadi `%20`. Ia membuktikan bahwa request, urutan, variabel, dan nilai yang diharapkan cocok dengan API sungguhan.
Ia **tidak** membuktikan bahwa Postman atau newman menafsirkan koleksi dengan cara yang sama; untuk itu status newman dan Postman di tabel di atas bersumber dari eksekusi nyata pemilik repositori. Karena keluarannya tidak disimpan, status itu adalah laporan, bukan bukti yang bisa diperiksa assesor.

Hal yang paling perlu diperhatikan saat verifikasi (atau verifikasi ulang) di Postman atau newman, karena di situlah harness paling mungkin berbeda:

1. **Impor** koleksi dan environment tanpa peringatan; environment terpilih dan semua variabel sudah terisi. Pastikan `make run-bench` dan `make run` sudah berjalan.
2. **A2.x dan A3.x**: nilai `author` berisi spasi (`Redaksi Nusantara`, `probe  50 artikel` dengan DUA spasi) harus sampai ke server utuh dan menemukan artikelnya (A3.2 harus 50 item); di folder B, 2.2 dan 2.3 harus menemukan 3 artikel.
3. **B/4.5**: jeda 6 detik di pre-request script harus benar-benar menunda request (log: "menunggu 6000 ms..."), dan hasilnya `X-Cache: MISS`.
4. **B/4.4**: dicatat di konsol (`4.4 X-Cache = ...`). Dalam percobaan harness hanya `HIT` yang teramati; jalur `MISS` belum pernah.
5. **B/5.6**: header `Content-Type: text/plain` pada body mentah tidak boleh ditimpa Postman menjadi `application/json` (harus 415).
6. **B/5.1**: header `X-Request-Id` kustom harus dikembalikan di `error.request_id`.
7. Ringkasan: tidak ada test yang gagal. Jumlah assertion di Postman/newman dapat berbeda dari angka harness (202) karena cara menghitungnya; yang menentukan adalah **0 gagal**.

Untuk melengkapi catatan: bila verifikasi diulang, isi versi Postman dan newman di tabel di atas dan simpan keluaran newman di `docs/evidence/` (mis. dari `--reporter-json-export`) agar bisa diperiksa. Bila ada selisih, catat butir mana yang berbeda.
Bila ada selisih, anggap koleksinya yang perlu diperbaiki, bukan API: bukti perilaku API ada di test Go dan `docs/evidence/`.
