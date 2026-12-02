# Log keputusan

Referensi kebutuhan: `docs/assessment-document/Backend_Assessment_2026.pdf` (tidak ikut git; lihat `.gitignore`).
Tiap keputusan di bawah diambil user, kecuali yang bertanda **(default)**: itu pilihan konvensional
dari pengembang untuk detail yang mudah diubah, dengan alasan tercatat.

## Keputusan desain (user)

| # | Keputusan | Alasan singkat |
|---|---|---|
| 1 | Postgres FTS saja, tanpa search engine; pencarian di balik satu port baca; detail Postgres hanya di `internal/article/postgres` | Kebutuhan awal: keyword + urutan terbaru (tanpa relevansi); lebih sedikit komponen; konsisten saat edit. Batas modul dijaga `internal/archtest`. |
| 2 | Tambah `updated_at`; urutan tetap `created_at DESC`; Docker Compose | `created_at` tidak berubah saat edit (dokumen, constraint 5). |
| 3 | ID `uuid` native (UUIDv7, dibuat di aplikasi) untuk `articles.id`, `articles.author_id`, `authors.id`; API menampilkan string | Ringkas (16 byte vs ~37) dan urut waktu. **Menyimpang dari skema dokumen (`text`)**; dokumen tidak melarang. |
| 4 | `POST /articles` menerima `author_id` yang ada; tanpa endpoint author; FK ke `authors.id` | Dokumen hanya mewajibkan dua endpoint. Kandidat bonus: `POST /authors`, parameter `author_id` opsional di GET. |
| 5 | `author=<nama>` mencocokkan SEMUA author bernama sama (gabungan); tiap artikel membawa `author.id` dan `author.name` | Sesuai "Filter articles by the author's name"; ambiguitas terlihat di respons. |
| 6 | Pencocokan nama tidak peka huruf besar/kecil, spasi tepi dipangkas, whitespace berulang digabung (spasi, tab, CR, LF); normalisasi di kedua sisi lewat satu fungsi SQL immutable; nama asli tidak diubah | Konsisten untuk data seed/migrasi; dilakukan di SQL agar definisi "spasi" tunggal. |
| 7 | Bahasa campuran: `tsvector` gabungan `indonesian` + `english`, tanpa stopword Indonesia kustom | Bahasa tidak tercatat per artikel dan bisa campuran dalam satu artikel. Keterbatasan diterima, lihat di bawah. |
| 8 | Pagination keyset/cursor | Biaya konstan di halaman dalam; stabil saat 200.000 artikel/hari masuk. |
| 9 | `PATCH /articles/{id}` ditambahkan | Membuat constraint 5 (artikel diedit) bisa diuji ujung ke ujung. |
| 10 | Cache in-process TTL pendek + singleflight, tanpa Redis | Lebih sedikit komponen; kebasian dibatasi TTL. |

### Keterbatasan pencarian yang diterima (keputusan 7)

Terkunci sebagai test karakterisasi di `internal/article/postgres/fts_characterization_test.go`:

1. Query kata akar sering gagal pada turunan: `tulis`/menulis, `terbit`/menerbitkan, `kirim`/mengirim,
   `tanam`/menanam, `masak`/memasak (5 dari 10 pasangan yang diuji; sampel kecil dipilih tangan).
2. Stemmer menyamakan kata beda arti: `makan`/Makanan, `university`/universe.
3. Kata umum cocok dengan hampir semua artikel (`the`, `yang`), karena tanpa stopword Indonesia kustom.
4. Tidak ada pencocokan lintas bahasa (`rice` tidak menemukan "beras"), tidak ada substring, tidak ada koreksi typo.

## Default pengembang (konvensional, mudah diubah)

| Hal | Default | Alasan |
|---|---|---|
| Kolom `tsvector` | generated `STORED` + indeks GIN | Planner dapat menelusuri indeks `created_at` dan mengecek `@@` tanpa menghitung ulang `to_tsvector` per baris; ikut berubah otomatis saat edit. Harga: heap lebih besar. |
| Semantik keyword | Semua kata harus cocok (AND), tanpa operator; tiap kata boleh cocok lewat konfigurasi Indonesia atau Inggris (per kata) | Standar. Terbukti lebih akurat daripada gabungan penuh: `TestPerTermBeatsWholeQuery`. |
| `query`/`author` kosong atau hanya spasi | Dianggap tidak ada | Konvensional. Maksimal 200 karakter, lebih dari itu 400. |
| Protokol | REST/JSON, `net/http` standar | Dokumen menulis endpoint bergaya REST. |
| Pembuatan ID | Di aplikasi, UUIDv7 | Domain memegang identitas; mudah di-test; tidak bergantung versi Postgres. |
| Idempotency `POST` | Tidak diimplementasikan | Tidak ada di constraint dokumen. Retry klien bisa membuat duplikat (keterbatasan, dicatat). |
| Validasi | title 1-255, body 1-100.000 karakter (setelah dipangkas), body request maks 1 MiB; `author_id` bukan UUID -> 400, tidak ditemukan -> 422 | Batas wajar, berupa konstanta. |
| Format error | `{"error":{"code","message"}}`; 500 tanpa detail internal | Konvensional dan sederhana. |
| Bentuk item list | `id`, `title`, `body` penuh, `author{id,name}`, `created_at`, `updated_at` (RFC 3339 UTC); tanpa hasil -> 200 list kosong | Paling sederhana; ditinjau ulang jika seed menunjukkan payload terlalu besar. |
| Tipe waktu | `timestamptz` (UTC) | Menghindari ambiguitas zona waktu. Dokumen memakai `timestamp` (penyimpangan kecil). |
| Indeks awal | btree `(created_at DESC, id DESC)`, btree `(author_id, created_at DESC, id DESC)`, GIN `tsvector`, indeks fungsi nama author | Tambah partial/komposit hanya jika EXPLAIN menuntut. |
| Driver, migrasi | `pgx` (pool native), file SQL bernomor | Standar de facto di Go; tanpa ORM (dokumen melarang ORM). |
| Test | `testing` bawaan; unit test service dengan fake; integration test adapter ke Postgres Compose | Tanpa dependensi tambahan. |
| Nama modul | `article-be` | Sama dengan nama direktori proyek. |

## Batas yang ditetapkan eksplisit (diminta user)

**Pagination `GET /articles`**

- `limit` default **20**, maksimum **50**. Nilai di luar 1..50 ditolak dengan 400 (tidak di-clamp diam-diam).
- Alasan maksimum 50, bukan 100: item membawa `body` penuh (hingga 100.000 karakter), jadi satu halaman
  terburuk 50 x 100.000 karakter, sekitar 5 MB. 100 akan menggandakan batas itu.
- `cursor` buram (isi `(created_at, id)`); cursor rusak -> 400.

**Cache in-process (`GET /articles`)**

- TTL **5 detik**, kunci = (query ternormalisasi, nama author ternormalisasi, cursor, limit), eviksi LRU.
- Kapasitas ganda: maksimum **512 entri** dan **64 MiB** total byte; respons di atas **1 MiB** tidak di-cache.
- Alasan batas byte selain jumlah entri: respons bisa besar (lihat di atas), sehingga batas jumlah entri saja
  tidak membatasi memori. Pada ~230 baca/detik rata-rata (200.000 tulis/hari x 100 / 86.400 detik ≈ 231) dengan TTL
  5 detik, halaman panas jumlahnya sedikit; 512 entri cukup, dan permintaan unik tidak boleh mengusir yang panas
  tanpa batas, karena itu LRU.
- Kebasian: artikel baru atau hasil edit bisa tertunda hingga 5 detik per instance (konsekuensi keputusan 10).

## Keputusan toolchain dan lingkungan (langkah 1)

| Hal | Keputusan | Alasan / bukti |
|---|---|---|
| Go | Dijalankan di container, image dipin digest: `golang@sha256:ea47ee45…adcb52` = `golang:1.26-bookworm`, go1.26.11 | Host tidak punya Go. Wrapper `scripts/go.sh`. |
| Postgres | `postgres@sha256:ff871389…d4b` = `postgres:17.11` (Debian) | Debian, bukan alpine: locale/collation mendekati produksi (`en_US.utf8`, lihat bukti 01). |
| Port host | DB `127.0.0.1:9432`, aplikasi `9080` (nanti) | Di atas 9000; dicek terhadap port listen host, bukan dengan memindai container. |
| Container lain di host | Tidak disentuh | Host menjalankan container proyek lain, termasuk Postgres lain. Compose proyek ini memakai nama `article-be-db` dan volume `article-be-pgdata`. |
| Integration test | `make test-integration` mengeset `REQUIRE_INTEGRATION=1`: DB tak tersedia = gagal; ada `SKIP` di log = gagal | Validasi akhir tidak boleh lolos tanpa benar-benar menjalankan integration test. Bukti: `docs/evidence/01-require-integration-guard.txt`. |
| Batas modul | `internal/archtest` memindai berkas `.go` di luar adapter untuk import driver dan token `tsvector`, `tsquery`, dst. | Detail Postgres tidak bocor ke handler. |

## Indeks bukti

| Berkas | Isi |
|---|---|
| `docs/evidence/01-fts-config-verification.txt` | Versi, collation, konfigurasi `indonesian`/`english`/`simple` dan stopword pada instance Compose proyek |
| `docs/evidence/01-test-integration.log` | Output `make test-integration` penuh: 6 test tingkat atas dan 37 subtest lolos, 0 gagal, 0 skip |
| `docs/evidence/01-require-integration-guard.txt` | Tanpa DSN, `REQUIRE_INTEGRATION=1` menggagalkan test; tanpa keduanya test dilewati |
