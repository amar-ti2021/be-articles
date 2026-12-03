# Kontrak API

Basis: `http://127.0.0.1:9080` (Compose). JSON UTF-8. Semua respons galat memakai satu amplop.
Dibuktikan oleh `internal/transport/httpapi/*_test.go` dan transkrip `docs/evidence/05-http-live-transcript.txt`.

## Endpoint

| Metode dan path | Sukses | Keterangan |
|---|---|---|
| `POST /articles` | `201` + artikel | Body: `author_id` (UUID, wajib), `title`, `body`. `Content-Type: application/json` wajib. |
| `GET /articles` | `200` `{"items":[...],"next_cursor":...}` (string, atau `null` di halaman terakhir) | Terbaru dulu (`created_at DESC, id DESC`). Parameter di bawah. |
| `PATCH /articles/{id}` | `200` + artikel | Body: `title` dan/atau `body` (minimal satu). Field yang tidak ada = tidak diubah. `null` ditolak. `created_at` dan author tidak bisa diubah. |
| `GET /healthz` | `200` `{"status":"ok"}` | `503` jika database tidak terjangkau. |

`GET /articles`: `query` (kata kunci judul + isi, maks 200 karakter), `author` (nama persis, tidak peka huruf besar/kecil
dan spasi, maks 200 karakter), `limit` (1..50, bawaan 20), `cursor` (token dari `next_cursor`, buram). Parameter ganda
ditolak. Parameter yang tidak dikenal diabaikan.

Artikel: `{"id","author":{"id","name"},"title","body","created_at","updated_at"}`. Waktu RFC 3339 UTC dengan pecahan
detik (hingga mikrodetik). `author.name` dikembalikan **apa adanya** seperti tersimpan.

## Galat

```json
{"error":{"code":"validation_failed","message":"request is invalid",
          "details":[{"field":"limit","code":"out_of_range","message":"limit must be between 1 and 50"}],
          "request_id":"..."}}
```

| Status | `error.code` | Kapan |
|---|---|---|
| 400 | `validation_failed` | Validasi; `details[]` berisi `field`, `code`, `message`. Kode detail: `required`, `too_long`, `invalid_characters`, `out_of_range`, `invalid_format`, `invalid_type`, `unknown_field`, `duplicate`, `invalid_cursor`, `invalid_query_string`. |
| 400 | `invalid_json` | Body bukan satu nilai JSON yang valid. |
| 404 | `article_not_found` / `not_found` | Artikel (PATCH) atau route tidak ada. |
| 405 | `method_not_allowed` | Header `Allow` diisi. |
| 413 | `payload_too_large` | Body melebihi 2 MiB (byte). |
| 415 | `unsupported_media_type` | `Content-Type` bukan `application/json`. |
| 422 | `author_not_found` | `author_id` valid tetapi tidak ada. |
| 503 | `unavailable` | Batas waktu permintaan (10 dtk) terlampaui atau dibatalkan. |
| 500 | `internal_error` | Pesan generik; detail hanya di log server, dikaitkan lewat `request_id`. |

`X-Request-Id` dipakai ulang bila klien mengirim nilai yang wajar (`[A-Za-z0-9._-]{1,64}`); jika tidak, dibuat server.

## Cache `GET /articles`

Respons 200 disimpan **di memori proses** selama **5 detik** (dihitung dari saat disimpan), per kombinasi
(`query`, `author`, `limit`, `cursor`). Header `X-Cache` pada `GET /articles` yang sukses: `MISS` (dimuat dari database),
`HIT` (dari cache), `SHARED` (menunggu pemuatan permintaan serentak lain; satu pemuatan untuk semuanya).

- **Tidak ada invalidasi.** Artikel baru atau hasil `PATCH` bisa belum terlihat di daftar sampai 5 detik. Selama itu daftar
  yang sudah di-cache menampilkan snapshot lama **utuh** (body lama beserta `updated_at` lama, tidak pernah campuran);
  setelah itu body baru, `updated_at` baru, `created_at` tidak berubah, dan posisi dalam daftar tidak berubah.
- Respons `POST` dan `PATCH` selalu segar dan tidak pernah dari cache. Galat tidak pernah di-cache.
- Batas: 512 entri, 64 MiB byte terhitung, 1 MiB per respons (lebih besar tetap dilayani, tidak disimpan). Entri yang paling
  lama tidak dipakai dibuang lebih dulu.
- Setiap instance punya cache sendiri. `ARTICLE_CACHE_TTL=0` mematikan cache (tidak ada header `X-Cache`).
- Kunci memakai nilai parameter apa adanya: `?query=Pajak` dan `?query=pajak` hasilnya sama tetapi memakai dua entri.

## Batas

Satuan **karakter** untuk title (255), body (100.000), query/author (200); satuan **byte** hanya untuk body HTTP (2 MiB).
Lihat `docs/decisions.md` ("Karakter vs byte") dan `docs/search-limits.md` untuk batas pencarian.

## Yang sengaja belum ada

- Tidak ada endpoint pembuatan author (`POST /authors`); author dibuat langsung di database. Satu-satunya yang ada sejak awal adalah author demo "Penulis Demo" (id `01900000-0000-7000-8000-00000000de30`) dari migrasi `000002_demo_author`, untuk koleksi Postman.
- Tidak ada `GET /articles/{id}`, `DELETE`, autentikasi, atau pembatasan laju.
- `Location` tidak dikirim pada `201` karena belum ada endpoint untuk satu artikel.
