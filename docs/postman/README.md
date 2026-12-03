# Koleksi Postman

Berkas:

| Berkas | Isi |
|---|---|
| `article-service.postman_collection.json` | Koleksi (Postman v2.1): 32 request dalam 6 folder, dengan skrip pre-request dan test |
| `article-service.local.postman_environment.json` | Environment "Article Service - Lokal" (5 variabel awal, `author_id` sudah terisi) |
| `collection-description.md` | Teks yang sama dengan deskripsi di dalam koleksi (ringkasan prasyarat) |

Sumber kebenaran adalah JSON ini. Bila diubah lewat aplikasi Postman, ekspor ulang ke berkas yang sama.

## Mulai cepat

1. Jalankan layanan dari akar repositori: `make run` (db, migrasi, dan aplikasi di `http://127.0.0.1:9080`). Migrasi `000002_demo_author` membuat author demo, sehingga **tidak ada uuid yang perlu diambil manual**.
2. Postman: **Import** kedua berkas JSON dan pilih environment **Article Service - Lokal** di pojok kanan atas. `author_id` sudah terisi dengan author demo.
3. Klik kanan koleksi, **Run collection**, biarkan urutan bawaan dan semua folder. Seluruh alur terukur 6,3 detik dengan harness (langkah 4.5 menunggu 6 detik), jadi sebagian besar waktu adalah jeda itu.

> **Kompatibilitas dengan aplikasi Postman dan newman: BELUM TERVERIFIKASI.** Koleksi baru dijalankan dengan harness Node buatan sendiri; lihat "Status verifikasi" di bawah. Perintah newman di bagian ini mengikuti dokumentasi newman, belum dijalankan.

### Dengan newman

Prasyarat: Node.js dan npm (versi minimum yang didukung newman 6.2.3 tidak saya periksa; harness di mesin ini berjalan di Node v22.19.0) dan layanan berjalan (`make run`). `author_id` sudah terisi di berkas environment (author demo), jadi `--env-var "author_id=..."` hanya perlu bila Anda memakai author lain. Jalankan dari akar repositori.

```bash
# pasang sekali, versi dipin (atau pakai npx --yes newman@6.2.3 sebagai pengganti `newman` di bawah)
npm install -g newman@6.2.3

# jalankan seluruh alur
newman run docs/postman/article-service.postman_collection.json \
  -e docs/postman/article-service.local.postman_environment.json

# lengkap: alamat lain, log tanpa warna, laporan JSON, variabel akhir diekspor, batas waktu skrip untuk jeda 4.5
mkdir -p .cache
newman run docs/postman/article-service.postman_collection.json \
  -e docs/postman/article-service.local.postman_environment.json \
  --env-var "base_url=http://127.0.0.1:9080" \
  --env-var "author_id=<uuid-lain-bila-perlu>" \
  --timeout-script 20000 \
  --color off --disable-unicode \
  -r cli,json --reporter-json-export .cache/newman-hasil.json \
  --export-environment .cache/newman-environment-akhir.json
```

- Kode keluar newman bukan 0 bila ada assertion yang gagal. Tambahkan `--bail` untuk berhenti di kegagalan pertama.
- `.cache/` diabaikan git. Hasil JSON dan environment akhir (berisi nilai `run_token`, `article_id`, dst.) berguna untuk mengecek variabel yang diisi skrip.
- Bila `ARTICLE_CACHE_TTL` server bukan bawaan, sesuaikan `--env-var "cache_wait_ms=..."` (lebih besar dari TTL dalam milidetik).

### Dengan aplikasi Postman

Langkah 2 dan 3 di atas (Import, pilih environment, **Run collection**).

### Tanpa Postman: harness Node (hanya untuk pemeriksaan cepat, bukan pengganti)

Node 18+, tanpa dependensi:

```bash
node scripts/postman-harness.js docs/postman/article-service.postman_collection.json \
  docs/postman/article-service.local.postman_environment.json
```

## Mendapatkan `author_id`

Tidak ada endpoint pembuatan author (keputusan di `docs/decisions.md`), jadi `author_id` harus berupa UUID author yang sudah ada di database `article`. Nilai awalnya sudah terisi:

| | |
|---|---|
| Nilai awal | `01900000-0000-7000-8000-00000000de30` (nama "Penulis Demo") |
| Sumber | migrasi `internal/article/postgres/migrations/000002_demo_author.up.sql`, diterapkan otomatis oleh `make run` (service `migrate`) atau `make migrate` |
| Dijaga | `TestPostmanEnvironmentUsesDemoAuthor` gagal bila id di environment berbeda dari id di migrasi, atau sama dengan `unknown_author_id` |

Memeriksa bahwa author demo ada (dari akar repositori):

```bash
docker compose exec -T db psql -U article -d article -XAtq -F ' | ' \
  -c "SELECT id, name FROM authors WHERE id = '01900000-0000-7000-8000-00000000de30'"
# 01900000-0000-7000-8000-00000000de30 | Penulis Demo
```

Bila baris itu tidak muncul, migrasi belum diterapkan pada database tersebut (mis. database dibuat sebelum 000002 ada): jalankan `make migrate` (atau `make run`).
Bila `author_id` dikosongkan atau bukan UUID, request 0.1, 1.1, 1.2, dan 1.3 berhenti dengan pesan yang menunjuk bagian ini.

Memakai author lain (opsional): isi `author_id` di environment dengan id hasil perintah berikut.

```bash
# membuat author baru dan mencetak id-nya
docker compose exec -T db psql -U article -d article -XAtq \
  -c "INSERT INTO authors (id,name) VALUES (gen_random_uuid(),'Penulis Lain') RETURNING id"

# atau memilih yang sudah ada (tiap `make smoke` juga membuat beberapa)
docker compose exec -T db psql -U article -d article -XAtq -F ' | ' \
  -c "SELECT id, name FROM authors ORDER BY name LIMIT 20"
```

Database `article_bench` (data bukti query plan) bukan database yang dilayani aplikasi di port 9080, jadi author dari sana tidak berlaku.
**Peringatan:** migrasi 000002 menaruh satu baris data demo di setiap database yang dimigrasi, termasuk produksi. Hapus migrasinya (atau jangan menjalankannya) bila itu tidak diinginkan. `scripts/seed-bench.sh` membuang author demo dari database bukti, supaya jumlah author tetap sama dengan generator.

## Variabel environment (diisi sekali)

| Variabel | Nilai awal | Arti dan cara mendapatkannya |
|---|---|---|
| `base_url` | `http://127.0.0.1:9080` | Alamat layanan. Port host dari `APP_HOST_PORT` di `docker-compose.yml` (bawaan 9080). Ubah bila Compose dijalankan dengan port lain. |
| `author_id` | `01900000-0000-7000-8000-00000000de30` | Author demo dari migrasi 000002 ("Penulis Demo"); lihat "Mendapatkan `author_id`". Ganti hanya bila ingin memakai author lain. |
| `unknown_author_id` | `00000000-0000-7000-8000-000000000001` | UUID valid yang tidak ada di database (berbeda dari author demo); dipakai di 5.3 (harus 422). Ubah hanya bila Anda sengaja membuat author dengan id itu. |
| `unknown_article_id` | `00000000-0000-7000-8000-000000000002` | UUID valid yang tidak ada sebagai artikel; dipakai di 5.13 (harus 404). |
| `cache_wait_ms` | `6000` | Jeda di 4.5 agar cache daftar kedaluwarsa. Harus lebih besar dari TTL server: bawaan `ARTICLE_CACHE_TTL` 5 detik. Naikkan bila TTL server diubah. |

## Variabel yang diisi skrip (jangan diisi manual)

Dibuat oleh skrip test/pre-request dan disimpan di environment yang aktif, jadi bisa dilihat setelah eksekusi.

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

| Folder | Yang diperiksa |
|---|---|
| 0. Prasyarat | `GET /healthz` 200; environment terpilih; `author_id` valid |
| 1. Membuat artikel | `201`, bentuk artikel, `created_at = updated_at`, tiga artikel (satu berbahasa campuran) dengan `run_token` yang sama |
| 2. Daftar dan pencarian | urutan terbaru dulu; filter `author` (persis dan huruf kecil); kata Indonesia dan Inggris dengan AND; hasil kosong `[]` |
| 3. Pagination keyset | `limit=1` menelusuri 3 artikel lewat `next_cursor`; halaman terakhir `next_cursor: null` |
| 4. Edit, pencarian, dan cache | PATCH: `created_at` tetap, `updated_at` maju; kata baru langsung bisa dicari; tepat setelah edit daftar ter-cache boleh basi tetapi **utuh** (judul lama bersama `updated_at` lama); setelah TTL: `MISS` dan data baru, posisi tidak berubah; berikutnya `HIT` |
| 5. Validasi dan galat | 13 kasus galat: amplop `{error:{code,message,details[],request_id}}`, status 400/404/415/422, `X-Request-Id` klien dikembalikan |

## Batas dan efek samping

- **Menulis data:** setiap eksekusi menambah 3 artikel ke database `article`. Tidak ada endpoint hapus dan tidak ada yang dihapus; data bertambah.
- **Cache:** 4.1, 4.4, 4.5, dan 4.6 mengandaikan cache bawaan (TTL 5 detik). Dengan `ARTICLE_CACHE_TTL=0` header `X-Cache` tidak ada, sehingga pemeriksaan header gagal. Itu perilaku yang disengaja.
- **4.4 bergantung waktu:** bila jeda antara 4.1 dan 4.4 melebihi 5 detik (mis. dijalankan manual), hasilnya `MISS` dan sudah segar. Test memeriksa kedua kemungkinan itu. Jalur `MISS` pada 4.4 belum pernah teramati dalam percobaan saya; hanya jalur `HIT` yang dijalankan.
- **Instance lain:** cache ada di memori tiap instance. Terhadap beberapa instance di belakang penyeimbang beban, hasil 4.x tidak deterministik.

## Status verifikasi

| Lingkungan | Status | Dicatat |
|---|---|---|
| Harness Node (`scripts/postman-harness.js`) | Lolos: **115 assertion, 0 gagal** terhadap aplikasi di `http://127.0.0.1:9080`; run terakhir memakai environment apa adanya (author demo) setelah `make run` | 2026-12-03, Node v22.19.0, `docs/evidence/16-postman-demo-author-run.txt` (sebelumnya `15-...`, dengan author yang dibuat manual) |
| newman 6.2.3 | **BELUM TERVERIFIKASI** | belum dijalankan |
| Aplikasi Postman (Runner) | **BELUM TERVERIFIKASI** | belum dijalankan |

Harness hanya meniru sebagian kecil `pm.*` dan assertion chai yang dipakai koleksi ini, serta mengodekan spasi pada nilai query menjadi `%20`. Ia membuktikan bahwa request, urutan, variabel, dan nilai yang diharapkan cocok dengan API sungguhan.
Ia **tidak** membuktikan bahwa Postman atau newman menafsirkan koleksi dengan cara yang sama. Status newman dan Postman tetap "belum terverifikasi" sampai tabel di atas diperbarui berdasarkan eksekusi nyata.

Hal yang paling perlu diperhatikan saat verifikasi di Postman atau newman, karena di situlah harness paling mungkin berbeda:

1. **Impor** koleksi dan environment tanpa peringatan; environment terpilih dan `author_id` sudah terisi (author demo). Pastikan `make run` sudah dijalankan sehingga migrasi 000002 diterapkan.
2. **2.2 dan 2.3**: nilai `author` berisi spasi (`Penulis Postman`) harus sampai ke server sebagai satu nilai dan menemukan 3 artikel.
3. **4.5**: jeda 6 detik di pre-request script harus benar-benar menunda request (log: "menunggu 6000 ms..."), dan hasilnya `X-Cache: MISS`.
4. **4.4**: dicatat di konsol (`4.4 X-Cache = ...`). Dalam percobaan harness hanya `HIT` yang teramati; jalur `MISS` belum pernah.
5. **5.6**: header `Content-Type: text/plain` pada body mentah tidak boleh ditimpa Postman menjadi `application/json` (harus 415).
6. **5.1**: header `X-Request-Id` kustom harus dikembalikan di `error.request_id`.
7. Ringkasan: tidak ada test yang gagal. Jumlah assertion di Postman/newman dapat berbeda dari angka harness (115) karena cara menghitungnya; yang menentukan adalah **0 gagal**.

Setelah menjalankannya, perbarui tabel di atas (lingkungan, status, tanggal, versi Postman atau newman) dan, bila ada selisih, catat butir mana yang berbeda. Simpan keluaran newman di `docs/evidence/` (mis. dari `--reporter-json-export`) agar bisa diperiksa.
Bila ada selisih, anggap koleksinya yang perlu diperbaiki, bukan API: bukti perilaku API ada di test Go dan `docs/evidence/`.
