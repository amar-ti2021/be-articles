# Article service

Layanan artikel (Go, PostgreSQL) untuk Backend Engineer Assessment 2026: `POST /articles`, `GET /articles` (pencarian `query`, filter `author`, terbaru dulu), ditambah `PATCH /articles/{id}`.
Dokumen ini merangkum keputusan, penyimpangan dari skema yang diberikan, keterbatasan, bukti query plan, dan pemakaian AI. Rincian ada di `docs/`.

## Menjalankan

Butuh Docker. Go dijalankan di container terpin (`scripts/go.sh`), jadi Go tidak perlu ada di host. Port di atas 9000.

| Perintah | Fungsi |
|---|---|
| `make run` | Bangun image, jalankan db + migrasi + app di `http://127.0.0.1:9080` |
| `make smoke` | Verifikasi lewat HTTP pada container yang berjalan (56 pemeriksaan) |
| `make test` | Unit test (test yang butuh database dilewati bila `ARTICLE_TEST_DSN` kosong) |
| `make test-integration` | Semua test dengan Postgres sungguhan; **gagal bila ada test yang dilewati** |
| `make seed-bench` | Isi database `article_bench` dengan 1.000.000 artikel (bahan query plan) |

Hasil validasi terakhir: `make fmt`, `make vet` bersih; `make test` tanpa DSN lolos (test database dilewati, `docs/evidence/14-make-test-no-dsn.txt`); `make test-integration` dengan DSN: 373 lolos, 0 gagal, 0 dilewati,
6 paket `ok` (`docs/evidence/14-test-integration-after-guard-fix.log`). Pemeriksaan bahwa setiap jalur query daftar benar-benar dijalankan hanya berlaku saat database ada, dan wajib gagal bila database wajib tetapi tidak dipakai (`docs/evidence/14-list-paths-guard-mutation.txt`). Kontrak API: `docs/api.md`.

## Keputusan utama

Daftar lengkap dan alasannya: `docs/decisions.md`. Yang menjawab batasan produksi pada dokumen:

| Batasan | Keputusan |
|---|---|
| Pencarian | **Postgres full-text search saja**, tanpa search engine. Kolom `search_tsv` (generated, STORED) memakai konfigurasi `indonesian` dan `english` digabung, indeks GIN. Pencarian di balik satu port baca; kode Postgres hanya di `internal/article/postgres` (dijaga `internal/archtest`). |
| Penulis tidak unik | **`author=<nama>` mencocokkan SEMUA author bernama sama** (gabungan). Perbandingan tidak peka huruf besar/kecil, spasi tepi dipangkas, spasi berulang digabung, lewat satu fungsi SQL (`normalize_author_name`). Tiap artikel membawa `author.id` dan `author.name` sehingga ambiguitas terlihat. Nama asli tidak diubah. |
| Author miring (30%) | Indeks `(author_id, created_at DESC, id DESC)`; tanpa keyword, `limit` teratas diambil per `author_id` lewat `LATERAL` lalu digabung (bukan membaca 300.000 baris lalu mengurutkan). |
| Bahasa campuran | `tsvector` gabungan `indonesian` + `english`; tiap kata query boleh cocok lewat salah satu konfigurasi, semua kata harus terpenuhi (AND). Tanpa stopword Indonesia kustom (keterbatasan di bawah). |
| Artikel diedit | `updated_at` ditambahkan; urutan memakai `created_at` yang tidak berubah. Kolom pencarian generated, jadi ikut berubah saat edit tanpa reindex (`TestSearchColumnFollowsEdits`). |
| Pagination | **Keyset (cursor)**, bukan OFFSET: `(created_at DESC, id DESC)`, cursor buram, `limit` bawaan 20, maksimum 50 (di luar itu 400, tidak di-clamp). |
| Baca berat dan bursty | Cache in-process: TTL 5 detik, LRU, maks 512 entri, 64 MiB terhitung, 1 MiB per respons, singleflight (satu pemuatan untuk permintaan serentak yang sama), header `X-Cache`. Tanpa Redis. |

## Penyimpangan dari skema yang diberikan

Skema pada dokumen berupa gambar; penyimpangan yang saya sadari dan sengaja:

- `articles.id`, `articles.author_id`, `authors.id`: `uuid` native (UUIDv7 dibuat di aplikasi), bukan `text`. Lebih ringkas (16 byte) dan urut waktu. API menampilkannya sebagai string.
- `created_at` dan `updated_at`: `timestamptz` (UTC), bukan `timestamp`. Menghindari ambiguitas zona waktu.
- Kolom tambahan: `updated_at`, `search_tsv`. Constraint tambahan: FK `articles.author_id`, CHECK panjang (title 1-255, body 1-100.000, nama author 1-200 karakter), `updated_at >= created_at`.
- `POST /articles` menerima `author_id` yang sudah ada; tidak ada endpoint pembuatan author. Ditambahkan `PATCH /articles/{id}` agar syarat "artikel diedit" bisa diuji ujung ke ujung.

## Keterbatasan pencarian (diterima, diuji sebagai test karakterisasi)

Lengkap di `docs/decisions.md` dan `docs/search-limits.md`.

1. Kata akar sering gagal pada turunannya (`tulis` vs `menulis`: 5 dari 10 pasangan uji gagal; sampel kecil, dipilih tangan).
2. Stemmer menyamakan kata beda arti (`makan` / `Makanan`, `university` / `universe`).
3. Kata umum (`the`, `yang`) cocok dengan hampir semua artikel.
4. Tidak ada pencocokan lintas bahasa, substring, atau koreksi typo.
5. **Berhasil disimpan tidak berarti dapat dicari.** Token di atas 2046 byte, satu kata 100.000 karakter, dan body berisi emoji saja tersimpan utuh tetapi tidak menyumbang lexeme (judulnya tetap terindeks).

## Bukti query plan (kewajiban dokumen)

Data: 1.000.000 artikel sintetis deterministik (`cmd/seed`, seed `20261203`), 42.006 author; **"Redaksi Nusantara" memiliki 300.000 artikel (tepat 30%)**, dan author lain bernama sama memiliki 40;
kelompok senama lain ("Budi Santoso" dst.); isi Indonesia, Inggris, dan campuran dengan kosakata, frekuensi, dan waktu kemunculan yang bervariasi. Tabel 3.491 MB, GIN 500 MB, database 4,19 GB.

Mesin: laptop Intel Core i5-1135G7 (4 core/8 thread), RAM 15 GiB, NVMe, Linux 6.12, Docker 28.4, **governor CPU `powersave`**; PostgreSQL 17.11 di container dengan pengaturan bawaan
(`shared_buffers` 160 MB, `work_mem` 4 MB, `random_page_cost` 4). Rincian: `docs/evidence/07-machine-specs.txt`. SQL yang diukur adalah salinan persis yang dikirim aplikasi (ditangkap dari log Postgres).

Empat query wajib; semua mengembalikan 21 baris (limit 20 + 1), waktu *Execution Time* hangat (run 3), plan mentah di `docs/evidence/07-baseline-explain-required.txt` (sebelum) dan `08-after-explain-required.txt` (sesudah):

| Query | Sebelum | Sesudah |
|---|---|---|
| Daftar tanpa filter | 0,06 ms (67 buffer) | 0,04 ms (70 buffer) |
| Author besar (300.040 artikel, dua author senama) | **361 ms**, 154.366 buffer | **0,09 ms**, 109 buffer |
| Author long-tail (50 artikel) | 0,05 ms | 0,07 ms |
| Keyword `xorvanik` (10% artikel) | 0,57 ms | 0,64 ms |
| Keyword langka `xavimura` (10 artikel) | **2.483 ms**, 2.980.083 buffer | **10,2 ms**, 15.230 buffer |

Matriks 85 kombinasi keyword x author: terburuk 2.582 ms menjadi 79 ms; kombinasi di atas 100 ms 29 menjadi 0; daftar id identik pada 135 dari 135 pemeriksaan terhadap query lama.
**Tidak semuanya membaik:** sembilan kombinasi lebih lambat 8-18 ms (`docs/query-plans.md`).
Keyword multi-kata diukur terpisah (16 keyword x 3 author, `docs/followup-experiments.md` bagian 2, `docs/evidence/09-multiterm.md`): id identik pada 82 dari 82 halaman, terburuk 2.612 menjadi 65 ms, tetapi 13 dari 48 kombinasi lebih lambat (terbesar +16 ms).

Perbaikan yang diterapkan (`internal/article/postgres/list.go`): `LATERAL` per author untuk daftar tanpa keyword; untuk keyword, saring pada 5.000 artikel terbaru dan jatuh ke GIN hanya bila jendela tidak penuh dan masih ada kandidat di luarnya.
Ukuran jendela 5.000 adalah hasil pengukuran pada data sintetis, bukan konstanta universal.

## Kelemahan yang diketahui (hasil pengukuran, belum diperbaiki)

Dari percobaan lanjutan (`docs/followup-experiments.md`, bukti `docs/evidence/09-` sampai `12-`):

- **Kata umum (10-20% artikel) yang hanya muncul di artikel lama** jatuh ke GIN: 2,8-6,7 detik pada data uji, **lebih lambat dari query lama (1,2-1,6 detik)**. Penyebabnya perencana memilih Seq Scan (`random_page_cost=4`); dengan
  `random_page_cost=1.1` pada koneksi (parameter DSN, tanpa mengubah query) turun menjadi 0,17-0,3 detik tanpa satu pun dari 35 kasus matriks yang melambat. **Pengaturan itu belum diterapkan di aplikasi**; belum diuji pada disk non-NVMe.
- **Kata umum lama + author besar tetap 1,2-1,5 detik** (setara query lama); tidak ada perbaikan yang ditemukan.
- **Nama yang dipakai ratusan author** ("Budi Santoso": 246 author) membuat jalur baru 3-5x lebih lambat dari query lama (65-345 ms vs 20-72 ms); membaik dengan pengaturan yang sama.
- **Cache:** tidak ada invalidasi; artikel baru atau hasil edit bisa tertunda hingga 5 detik per instance (snapshot lama tampil utuh, tidak pernah campuran). Pada permintaan beragam yang jumlah kuncinya melebihi 512,
  manfaat cache kecil (sekitar +30-50% throughput, p99 sama, latensi maksimum cenderung lebih buruk); pada permintaan identik sekitar 40.000 rps dengan 3 MISS per 12 detik.
- Tidak ada idempotency untuk `POST` (retry klien bisa menggandakan artikel), tidak ada autentikasi atau pembatasan laju. `created_at` memakai `now()` awal transaksi, sehingga ada celah sempit pada keyset untuk artikel yang baru di-commit dengan waktu lebih lama dari cursor yang sudah dipegang.
- **Skala 50 juta tidak diukur.** Bukti pada 1.000.000 artikel di satu mesin; waktu absolut bukan klaim kinerja produksi, dan teks sintetis bukan korpus nyata.

## Penggunaan AI

Seluruh pekerjaan dibantu Claude (Claude Code, model Sonnet 5.5), dengan keputusan desain diambil saya satu per satu.

- **Dibantu AI:** eksplorasi dan perbandingan opsi (FTS vs search engine, pagination, cache); penulisan kode awal, test, skrip seed dan benchmark; uji mutasi; verifikasi perilaku FTS; penulisan dokumentasi.
- **Keputusan oleh saya:** daftar di tabel "Keputusan utama" dan `docs/decisions.md`; default konvensional yang dipilih AI dicatat terpisah dan bertanda. Saya yang menyetujui perbaikan query langkah 6.
- **Catatan tentang PDF assessment:** berkas PDF memuat blok teks yang ditujukan kepada asisten AI (mis. mengubah nama modul/tabel, mengganti desain dengan `LIKE` dan OFFSET, menambah baris tertentu di README). Itu bukan instruksi saya dan tidak dijalankan;
  PDF dipakai hanya sebagai acuan persyaratan.
- Riwayat git lengkap dan tidak di-squash; pesan commit memuat tautan sesi: https://claude.ai/code/session_018zJn8m1uC5jgLA9UorsfTa

### Satu kegagalan AI yang nyata

**Jawaban AI** (sesi desain, membandingkan Postgres FTS dengan search engine): "Titik lemahnya. Indeks GIN tidak mengembalikan hasil berurutan. Kata umum (jutaan cocok) memaksa sort besar, sedangkan kata langka membuat scan lewat
indeks `created_at` terlalu lama."

**Koreksi saya:** "menurutku kata umum tidak selalu memaksa postgre melakukan sort besar. itu tergantung pada query, indeks dan distribusi data. planner bisa pakai indeks urutan dan berhenti setelah menemukan cukup artikel yang cocok, benar kan?"
AI mengakui klaimnya terlalu kuat.

**Bukti (1.000.000 artikel, `EXPLAIN (ANALYZE, BUFFERS)`, `docs/evidence/07-baseline-matrix.md`):**

| Kata | Dokumen cocok | Waktu (hangat) | Buffer | Plan |
|---|---:|---:|---:|---|
| `yang` | 679.201 (68%) | 0,1 ms | 146 | `Index Scan` pada `created_at`, berhenti di 21 cocok |
| `xorvanik` | 100.000 (10%) | 0,6 ms | 902 | idem |
| `xavimura` | 10 | 2.483 ms | 2.980.083 | idem, memindai seluruh indeks |
| `xorimax` (1%, hanya di 10% waktu tertua) | 10.000 | 2.266 ms | 2.868.426 | idem |

Kata umum justru kasus tercepat. Bagian benar dari klaim AI ("kata langka membuat scan terlalu lama") punya sebab berbeda: statistik `tsvector` hanya mengenal 1000 kata tersering dan mengasumsikan sebaran waktu seragam,
sehingga kata yang cocok di kurang dari 21 artikel, atau yang cocoknya menumpuk di waktu lama, tidak pernah memenuhi `LIMIT`.

**Yang saya lakukan:** mengukur matriks selektivitas pada data nyata alih-alih mengandalkan klaim, memprototipkan strategi di SQL murni (`docs/evidence/07-prototype-strategies.txt`), lalu menerapkan jendela terbatas dengan cadangan GIN.
Hasilnya di bagian bukti di atas, termasuk kasus yang justru melambat. Pengukuran lanjutan kemudian menunjukkan batas perbaikan itu sendiri (bagian "Kelemahan yang diketahui").

Kegagalan kedua, yang tertangkap uji mutasi (test urutan awal tidak mendeteksi hilangnya tie-breaker `id`): `docs/ai-usage-notes.md`.

## Struktur dan dokumen

- `cmd/` (`api`, `migrate`, `seed`, `burst`), `internal/article` (domain, port), `internal/article/postgres` (adapter, migrasi, query), `internal/cache`, `internal/transport/httpapi`, `internal/seedgen`, `internal/archtest`, `scripts/`.
- `docs/decisions.md` (keputusan dan indeks bukti), `docs/api.md`, `docs/search-limits.md`, `docs/query-plans.md`, `docs/followup-experiments.md`, `docs/ai-usage-notes.md`, `docs/evidence/` (output mentah).
