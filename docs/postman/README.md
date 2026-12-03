# Koleksi Postman

Berkas:

| Berkas | Isi |
|---|---|
| `article-service.postman_collection.json` | Koleksi (Postman v2.1): 32 request dalam 6 folder, dengan skrip pre-request dan test |
| `article-service.local.postman_environment.json` | Environment "Article Service - Lokal" (5 variabel awal) |
| `collection-description.md` | Teks yang sama dengan deskripsi di dalam koleksi (ringkasan prasyarat) |

Sumber kebenaran adalah JSON ini. Bila diubah lewat aplikasi Postman, ekspor ulang ke berkas yang sama.

## Mulai cepat

1. Jalankan layanan dari akar repositori: `make run` (db + migrasi + aplikasi di `http://127.0.0.1:9080`).
2. Dapatkan `author_id` (bagian di bawah).
3. Postman: **Import** kedua berkas JSON, pilih environment **Article Service - Lokal** di pojok kanan atas, buka environment itu dan isi kolom **Current value** pada `author_id`.
4. Klik kanan koleksi, **Run collection**, biarkan urutan bawaan dan semua folder. Seluruh alur terukur 6,3 detik dengan harness (langkah 4.5 menunggu 6 detik), jadi sebagian besar waktu adalah jeda itu.

Tanpa Postman, dengan Node 18+ saja (tanpa dependensi):

```bash
node scripts/postman-harness.js docs/postman/article-service.postman_collection.json \
  docs/postman/article-service.local.postman_environment.json "author_id=<uuid>"
```

Dengan newman (perintah standar newman; **belum saya jalankan**, lihat "Status verifikasi"):

```bash
npx newman run docs/postman/article-service.postman_collection.json \
  -e docs/postman/article-service.local.postman_environment.json --env-var "author_id=<uuid>"
```

## Mendapatkan `author_id`

Tidak ada endpoint pembuatan author (keputusan di `docs/decisions.md`), jadi `author_id` harus berupa UUID author yang **sudah ada** di database `article`. Dari akar repositori, setelah `make run` atau `make up`:

```bash
# membuat satu author khusus untuk koleksi ini dan mencetak id-nya
docker compose exec -T db psql -U article -d article -XAtq \
  -c "INSERT INTO authors (id,name) VALUES (gen_random_uuid(),'Penulis Postman') RETURNING id"

# atau memakai author yang sudah ada (tiap `make smoke` juga membuat beberapa)
docker compose exec -T db psql -U article -d article -XAtq -F ' | ' \
  -c "SELECT id, name FROM authors ORDER BY name LIMIT 20"
```

Keluarannya (mis. `fa85c1c1-5572-416d-b4e8-27148a5372e6`) ditempel ke `author_id`. Database `article_bench` (data bukti query plan) bukan database yang dilayani aplikasi di port 9080, jadi author dari sana tidak berlaku.
Bila `author_id` kosong atau bukan UUID, request 0.1, 1.1, 1.2, dan 1.3 berhenti dengan pesan yang menunjuk bagian ini.

## Variabel environment (diisi sekali)

| Variabel | Nilai awal | Arti dan cara mendapatkannya |
|---|---|---|
| `base_url` | `http://127.0.0.1:9080` | Alamat layanan. Port host dari `APP_HOST_PORT` di `docker-compose.yml` (bawaan 9080). Ubah bila Compose dijalankan dengan port lain. |
| `author_id` | *(kosong, wajib diisi)* | UUID author yang sudah ada; lihat bagian di atas. |
| `unknown_author_id` | `00000000-0000-7000-8000-000000000001` | UUID valid yang tidak ada di database; dipakai di 5.3 (harus 422). Ubah hanya bila Anda sengaja membuat author dengan id itu. |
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

Seluruh alur dijalankan dengan `scripts/postman-harness.js` terhadap aplikasi di `http://127.0.0.1:9080`: **115 assertion lolos, 0 gagal** (`docs/evidence/15-postman-harness-run.txt`). Harness itu hanya meniru sebagian kecil `pm.*` dan assertion chai yang dipakai koleksi ini;
**koleksi belum dijalankan di aplikasi Postman maupun newman**, karena itu perilaku khas Postman (mis. pengodean spasi pada nilai query `author` dan `query`, serta penanganan `setTimeout` di pre-request script) belum terbukti di sana. Harness mengodekan spasi menjadi `%20`, sama dengan perilaku umum Postman.
Bila ada selisih saat dijalankan di Postman, anggap koleksi yang salah, bukan API: bukti perilaku API ada di test Go dan `docs/evidence/`.
