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
| Validasi | title 1-255 dan body 1-100.000 **karakter** (setelah dipangkas), body request HTTP maks **2 MiB** (byte); `author_id` bukan UUID -> 400, tidak ditemukan -> 422. Satuan lengkap: bagian "Karakter vs byte". | Batas wajar, berupa konstanta. Batas request dinaikkan dari 1 MiB ke 2 MiB setelah dihitung ulang (lihat di bawah). |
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
  terburuk 50 x 100.000 karakter. Dalam byte: sekitar 5 MB jika 1 byte/karakter (teks ASCII), hingga sekitar
  20 MB jika 4 byte/karakter, belum termasuk escape JSON. 100 item akan menggandakan batas itu.
- `cursor` buram (isi `(created_at, id)`); cursor rusak -> 400.

**Cache in-process (`GET /articles`)**

- TTL **5 detik** (dihitung dari saat disimpan, tidak diperpanjang oleh hit), kunci = (query, author, limit, cursor)
  dalam bentuk baku `ListInput.Canonical()`, eviksi LRU. **Penyempurnaan atas rumusan awal "ternormalisasi":** hanya
  kesetaraan yang pasti benar yang dilebur (filter kosong atau hanya whitespace = tidak diberikan; limit bawaan = 20
  eksplisit). Huruf besar/kecil dan spasi di dalam nilai TIDAK dinormalisasi di sisi Go, karena aturannya hanya didefinisikan
  di database (`normalize_author_name`, konfigurasi FTS); dua definisi akan berselisih suatu hari. Kunci yang lebih halus
  dari kesetaraan sebenarnya hanya menurunkan hit rate, sedangkan kunci yang lebih kasar menyajikan hasil yang salah.
  Biayanya: "Sari" dan "SARI" memakai dua entri. Diuji di `TestListCacheKey`.
- Kapasitas ganda: maksimum **512 entri** dan **64 MiB** total byte; respons di atas **1 MiB** tidak di-cache.
- Alasan batas byte selain jumlah entri: respons bisa besar (lihat di atas), sehingga batas jumlah entri saja
  tidak membatasi memori. Pada ~230 baca/detik rata-rata (200.000 tulis/hari x 100 / 86.400 detik ≈ 231) dengan TTL
  5 detik, halaman panas jumlahnya sedikit; 512 entri cukup, dan permintaan unik tidak boleh mengusir yang panas
  tanpa batas, karena itu LRU.
- Kebasian: artikel baru atau hasil edit bisa tertunda hingga 5 detik per instance (konsekuensi keputusan 10).
  **Tidak ada invalidasi saat `POST`/`PATCH`** (dikonfirmasi pengguna: ikuti keputusan 10).

**Perilaku yang diuji dan dipastikan (langkah 5)**

| Pertanyaan | Jawaban | Bukti |
|---|---|---|
| Apa yang tampil setelah edit, di dalam TTL? | Snapshot lama **utuh**: body lama bersama `updated_at` lama, byte demi byte sama dengan respons yang disimpan. Tidak pernah campuran lama dan baru. | `TestHTTPCacheEditIsStaleWithinTTLAndFreshAfterExpiry`, smoke bagian 6 |
| Setelah TTL habis (tepat 5,0 dtk)? | Dimuat ulang: body baru, `updated_at` = hasil PATCH, `created_at` tidak berubah, posisi dalam daftar tidak berubah. Edit kedua memajukan `updated_at` lagi. | idem |
| Apakah kebasian berlaku untuk semua daftar? | Per kunci: kata yang belum pernah di-cache langsung segar; daftar yang sudah di-cache basi sampai TTL-nya habis. TTL dihitung per entri sejak disimpan. | idem |
| Apakah respons `POST`/`PATCH` ikut di-cache? | Tidak. Hanya `GET /articles` berstatus 200; tulis tidak pernah dilayani dari cache. | `TestListCacheOnlyAppliesToListEndpoint` |
| Apakah galat disimpan? | Tidak (400, 5xx, timeout, panic); permintaan yang sama setelah pulih dilayani nyata. | `TestListCacheDoesNotStoreErrors`, `TestErrorsAreNotCached` |
| Jumlah entri | Maks 512, yang paling lama tidak dipakai dibuang (LRU); membaca entri memajukannya. | `TestMaxEntriesEvictsLeastRecentlyUsed`, `TestHTTPCacheCapacityLimits`, smoke bagian 8 (600 kunci: kunci pertama diusir, terakhir tersisa) |
| Byte | Maks 64 MiB **terhitung** (nilai + kunci + 256); tidak pernah dilewati, diperiksa ulang dari struktur internal setelah tiap pengujian. Satu entri maks 1 MiB. | `TestMaxBytesCountsValueKeyAndOverhead`, `TestConcurrentStressKeepsInvariants`, `checkInvariants` |
| Nilai di atas 1 MiB | Tetap dilayani, tidak disimpan (permintaan serentak tetap dilebur). Tepat 1 MiB disimpan. | `TestOversizeValueIsServedButNotStored`, `TestListCacheRespectsEntrySizeLimit` |
| Berapa entri maksimum yang muat? | Entri 1 MiB hanya **63** yang muat di 64 MiB (kunci + 256 byte per entri membuat 64 melebihi batas). | `TestAccountedBytesVersusRealHeap` |
| Singleflight | N permintaan serentak untuk kunci yang sama = **satu** pemuatan ke database; sisanya `SHARED` (menunggu) atau `HIT`. Kunci berbeda tidak saling menunggu. Ada pemeriksaan ulang di dalam flight untuk celah antara lookup dan masuk flight. | `TestSingleflightCollapsesConcurrentLoads`, `TestNoDuplicateLoadsUnderContention`, `TestHTTPCacheSingleflightWithRealDatabase`, smoke bagian 7 |
| Pemanggil pertama membatalkan permintaan? | Pengikut tidak ikut gagal: pemuatan memakai konteks yang dilepas dari pembatalan (nilai konteks tetap ada), dibatasi `LoadTimeout` 10 dtk. Pemanggil yang batal langsung kembali; pemuatan tetap mengisi cache. | `TestLeaderCancellationDoesNotFailFollowers`, `TestCancelledCallerReturnsImmediately...` |
| Loader panik? | Ditangkap menjadi `PanicError` (500 generik, stack di log). Wajib: loader berjalan di goroutine singleflight, di luar jangkauan recover middleware, sehingga tanpa ini satu panic mematikan seluruh proses. | `TestLoaderPanicBecomesErrorAndIsNotCached`, mutasi C12 |
| Entri kedaluwarsa yang tidak pernah dibaca lagi? | Disapu paling sering sekali per TTL saat penyimpanan berikutnya, agar tidak menempati kapasitas tanpa batas. | `TestExpiredEntriesAreSweptWithoutBeingRead` |

**Pengukuran memori (menjawab "belum diukur" di atas)**, `TestAccountedBytesVersusRealHeap`, heap sesudah GC dibanding byte terhitung:

| Ukuran respons | Entri | Terhitung | Heap nyata | Nyata/terhitung |
|---|---|---|---|---|
| 1 KiB | 512 | 0,67 MiB | 0,64 MiB | 0,95 |
| 20 KiB | 512 | 10,17 MiB | 10,14 MiB | 1,00 |
| 32 KiB + 1 byte (pembulatan alokator terburuk) | 512 | 16,17 MiB | 20,14 MiB | **1,25** |
| 125 KiB | 512 | 62,67 MiB | 64,14 MiB | 1,02 |
| 1 MiB | 63 | 63,02 MiB | 63,02 MiB | 1,00 |

Kesimpulan: overhead tetap sungguhan sekitar 220 byte per entri, di bawah asumsi 256. Untuk objek besar alokator Go
membulatkan ke kelas ukuran atau halaman 8 KiB, sehingga heap nyata bisa sampai **~1,25x** byte terhitung. Jadi batas
64 MiB berarti **sekitar 80 MiB heap hidup pada kasus terburuk**, ditambah respons yang sedang diproses (tidak
dihitung) dan ruang GC (RSS proses bisa lebih tinggi lagi, bergantung `GOGC`; belum diukur). Test menjaga batas atas 1,30x
dan batas bawah 0,85x. Angka 256 dipertahankan karena akuntansi sengaja dibuat sederhana dan terjelaskan.

**Hal yang sengaja belum ada:** pembatalan cache oleh klien (`Cache-Control: no-cache`), endpoint metrik (angka
`Stats()` hanya bisa dibaca di test; di server terlihat lewat header `X-Cache`), dan cache bersama antar instance
(keputusan 10: tanpa Redis; setiap instance punya cache sendiri, jadi kebasian maksimum tetap 5 dtk per instance).

## Karakter vs byte

| Batas | Satuan | Diukur pada | Ditegakkan oleh |
|---|---|---|---|
| `title` 1-255 | karakter (code point Unicode) | teks setelah `strings.TrimSpace` | aplikasi (jumlah rune) + CHECK `char_length` di DB sebagai pagar belakang |
| `body` 1-100.000 | karakter (code point Unicode) | sama | sama |
| `query`, `author` maks 200 | karakter (code point) | nilai **mentah** (tanpa pemangkasan, sebelum normalisasi) | aplikasi |
| Body request HTTP maks 2 MiB | **byte** | byte mentah request (JSON beserta escape-nya), dicek sebelum parse | `http.MaxBytesReader`; lebih -> 413 |
| Respons yang boleh di-cache maks 1 MiB | **byte** | panjang JSON respons yang sudah diserialisasi | cache |
| Memori cache maks 64 MiB | **byte** | byte terhitung, lihat di bawah | cache |

Catatan:

- Karakter berarti code point, bukan byte dan bukan grapheme. Emoji gabungan dihitung beberapa karakter.
  `char_length` Postgres pada encoding UTF8 menghitung code point, sama dengan jumlah rune di Go.
- Teks yang disimpan adalah teks yang sudah dipangkas, jadi angka di aplikasi dan di DB selalu sama.
- Satu karakter = 1 sampai 4 byte UTF-8. Teks Indonesia/Inggris kebanyakan 1 byte, jadi body 100.000 karakter
  sekitar 100 KB; paling besar 400.000 byte.
- JSON dapat menulis karakter sebagai escape `\uXXXX` (6 byte; 12 byte untuk karakter di luar BMP seperti emoji).
  Body 100.000 karakter yang seluruhnya di-escape bisa mencapai sekitar 1,2 MB. Batas request 1 MiB akan menolak artikel
  yang sebenarnya valid, karena itu dinaikkan ke 2 MiB.
- Ditolak dengan 400: UTF-8 tidak valid dan karakter NUL (U+0000), yang tidak bisa disimpan Postgres.

### Apa yang dihitung dalam batas memori cache

- Yang disimpan di cache: byte JSON respons final (hanya status 200), bukan struct Go. Ukuran entri jadi pasti
  dan tidak ada serialisasi ulang pada tiap hit.
- **Byte terhitung** per entri = panjang JSON respons + panjang kunci + 256 byte (perkiraan overhead struct, node LRU,
  dan entri map). Batas 64 MiB berlaku pada jumlah byte terhitung ini.
- **Tidak dihitung:** respons yang sedang diproses (singleflight, sementara), buffer driver dan database, serta heap
  Go lainnya. Pemakaian memori proses sebenarnya bisa lebih tinggi dari 64 MiB. **Sudah diukur di langkah 5:** heap hidup
  paling banyak ~1,25x byte terhitung (lihat "Pengukuran memori" di atas); RSS proses belum diukur.
- Dua batas berlaku sekaligus (512 entri dan 64 MiB terhitung). Setelah penambahan, entri paling lama tidak dipakai
  (LRU) dibuang sampai keduanya terpenuhi.
- Konsekuensi: entri di atas 1 MiB tidak disimpan. Dengan 50 item per halaman, halaman yang rata-rata body-nya di atas
  sekitar 20 KB tidak ter-cache. Efektivitas cache bergantung pada ukuran body yang nyata; diverifikasi dengan seed.

## Author demo (migrasi 000002)

| Hal | Keputusan | Alasan / bukti |
|---|---|---|
| Migrasi | `000002_demo_author` menyisipkan satu author "Penulis Demo" dengan id tetap `01900000-0000-7000-8000-00000000de30` (`ON CONFLICT DO NOTHING`); migrasi `000001` tidak diubah | Koleksi Postman langsung bisa dijalankan setelah `make run` tanpa mengambil uuid manual. Id berbeda dari `unknown_author_id` Postman (`0000...0001`). |
| Turun | Menghapus author demo hanya bila belum punya artikel; bila sudah punya, dibiarkan | Menghapus langsung gagal karena FK dan memblokir `migrate down` pada database yang sudah dipakai Postman. Diuji dengan mutasi. |
| Konsekuensi | Satu baris data demo di database mana pun yang dimigrasi, termasuk produksi | Diterima atas permintaan; ditulis di `docs/postman/README.md`. |
| Database bukti | `scripts/seed-bench.sh` TIDAK menghapus author demo; langkah terakhirnya (`ensure_demo_author`, SQL migrasi yang sama, idempoten) memastikan author itu ada lagi seandainya tabel dikosongkan. `make migrate-bench` menerapkan migrasi ke `article_bench` yang sudah ada tanpa DROP | Permintaan: `article_bench` menjadi alur utama demo Postman, yang butuh author demo; dataset bukti tidak boleh kehilangannya. Jumlah author di database menjadi hasil generator + 1 (42.007 untuk N=1.000.000); author demo tidak punya artikel sehingga tidak mengubah plan. Diverifikasi pada `article_bench` (migrasi versi 1 → 2 tanpa menghapus 1.000.000 artikel) dan pada seed database kecil. |
| API demo benchmark | Profil Compose `bench`: service `migrate-bench` dan `app-bench` (port host 9082, `BENCH_APP_HOST_PORT`), DSN ke `article_bench`; dijalankan `make run-bench`, tidak ikut `make run`. Folder A koleksi Postman memakai `bench_url`, hanya membaca | Port di atas 9000 dan tidak bentrok dengan 9080 (aplikasi) dan 9081 (`scripts/burst-suite.py`). `random_page_cost` TIDAK diubah (keputusan menunggu pengguna), jadi kata umum lama (`yang`) bisa lambat di demo; kata demo dipilih dari yang plan-nya sudah terukur. |
| Konsistensi | `TestPostmanEnvironmentUsesDemoAuthor` membandingkan id di migrasi dengan environment Postman; `TestDemoAuthorMigration` menguji naik, turun, dan naik ulang | Mencegah id di dua tempat berselisih. |

## Keputusan toolchain dan lingkungan (langkah 1)

| Hal | Keputusan | Alasan / bukti |
|---|---|---|
| Go | Dijalankan di container, image dipin digest: `golang@sha256:ea47ee45…adcb52` = `golang:1.26-bookworm`, go1.26.11 | Host tidak punya Go. Wrapper `scripts/go.sh`. |
| Postgres | `postgres@sha256:ff871389…d4b` = `postgres:17.11` (Debian) | Debian, bukan alpine: locale/collation mendekati produksi (`en_US.utf8`, lihat bukti 01). |
| Port host | DB `127.0.0.1:9432`, aplikasi `9080` (nanti) | Di atas 9000; dicek terhadap port listen host, bukan dengan memindai container. |
| Container lain di host | Tidak disentuh | Host menjalankan container proyek lain, termasuk Postgres lain. Compose proyek ini memakai nama `article-be-db` dan volume `article-be-pgdata`. |
| Integration test | `make test-integration` mengeset `REQUIRE_INTEGRATION=1`: DB tak tersedia = gagal; ada `SKIP` di log = gagal | Validasi akhir tidak boleh lolos tanpa benar-benar menjalankan integration test. Bukti: `docs/evidence/01-require-integration-guard.txt`. |
| Batas modul | `internal/archtest` memindai berkas `.go` di luar adapter untuk import driver dan token `tsvector`, `tsquery`, dst. | Detail Postgres tidak bocor ke handler. |

## Keputusan langkah 2 (skema dan migrasi)

| Hal | Keputusan | Alasan / bukti |
|---|---|---|
| Alat migrasi | `golang-migrate` v4.20.1 dengan driver `pgx5`, file SQL di `internal/article/postgres/migrations/` ditanam (`embed`) | Sesuai default (tidak menulis runner sendiri). Berkas ada di dalam paket adapter karena `embed` hanya bisa membaca dari direktori paket; ini juga menjaga SQL tetap di adapter. Perubahan dari rencana awal (`migrations/` di root). |
| Penerapan | `make migrate` (`cmd/migrate`, memakai `ARTICLE_DSN`) | Aman diulang: panggilan kedua tidak berbuat apa-apa. |
| Pagar data di DB | CHECK panjang `title` 1-255, `body` 1-100.000, `authors.name` 1-200 (karakter), `updated_at >= created_at`, FK `articles.author_id` | Pagar belakang selain validasi aplikasi. Nama author dibatasi 200 karakter, sama dengan batas parameter `author`. |
| `updated_at` | Diisi aplikasi saat edit, tidak memakai trigger | Konvensional dan sederhana. Konsekuensi: edit lewat SQL langsung tidak memperbarui `updated_at`. |
| `created_at` | Default `now()` dari DB | Aplikasi memakai `RETURNING`. Tidak berubah saat edit (diuji). |
| Isolasi test | `dbtest.NewDatabase` membuat database acak per test dan menghapusnya (`DROP ... WITH (FORCE)`) | Database utama `article` tetap bersih untuk seed. Diverifikasi: 0 database uji tertinggal setelah test. |

Hasil yang perlu diketahui:

- **Edit konsisten:** setelah `UPDATE title/body`, kata lama tidak lagi cocok dan kata baru cocok tanpa reindex
  manual (`TestSearchColumnFollowsEdits`). Itulah alasan kolom generated.
- **Karakter, bukan byte, di DB:** 255 huruf `é` (510 byte) diterima untuk `title`, dan 100.000 huruf `é` (200.000 byte)
  untuk `body`; 256 dan 100.001 karakter ditolak.
- **Berhasil di-insert tidak sama dengan terindeks.** Body 100.000 karakter berisi token unik, satu kata 100.000
  karakter, dan 100.000 emoji semuanya berhasil di-insert (tersimpan utuh), tetapi dua yang terakhir menyumbang nol
  lexeme dan tidak dapat dicari; hanya judulnya yang terindeks. Rincian tiga lapisan (tersimpan, terindeks, dapat
  ditemukan), batas token 2046 byte, perilaku emoji, dan batas posisi ada di `docs/search-limits.md`.
- **Aturan sisi query (ditetapkan sebagai default, diimplementasikan di langkah 3):** kata query yang tidak menghasilkan
  lexeme (emoji, tanda baca, kata di atas 2046 byte) diabaikan; jika semua kata diabaikan, hasilnya kosong. Query yang
  kosong atau hanya spasi tetap dianggap tidak diberikan. Alasan: tanpa ini rancangan per kata membuat `halo 😀` tidak
  menemukan apa pun (`TestQuerySideDropsTermsWithoutLexemes`).
- **Indeks:** keempat bentuk query (daftar terbaru, filter author + terbaru, keyword, nama author ternormalisasi) DAPAT memakai
  indeksnya masing-masing. Ini dibuktikan dengan `EXPLAIN` pada tabel kecil dengan `enable_seqscan=off`, jadi hanya
  bukti "bisa dipakai", bukan performa; plan performa memakai seed besar di langkah 6.
- **Normalisasi nama:** NBSP sengaja tidak ditangani (`Budi  Santoso` tetap dua NBSP); huruf non-ASCII
  mengikuti locale instance (`en_US.utf8`: `ÉMILE` menjadi `émile`).

## Keputusan langkah 3 (domain, port, adapter)

| Hal | Keputusan | Alasan / bukti |
|---|---|---|
| Port | Satu interface `ArticleStore` (`CreateArticle`, `ListArticles`); tidak ada port "Search" terpisah | Keyword hanyalah filter pada daftar yang urutannya tetap `created_at DESC`. Didefinisikan di sisi service (`internal/article/store.go`). |
| Validasi | Di `Service`, bukan di handler: title/body dipangkas (`strings.TrimSpace`, Unicode) lalu dihitung dalam karakter; UTF-8 tidak valid dan NUL ditolak; `limit` 1..50 (`nil` = 20); cursor rusak = `ErrInvalidCursor` | Satu tempat untuk aturan; handler hanya menerjemahkan error. Kode error stabil: `required`, `too_long`, `invalid_characters`, `out_of_range`. |
| `query`/`author` | Nilai mentah diteruskan ke adapter; nilai yang hanya berisi spasi, tab, CR, LF dianggap tidak diberikan | Normalisasi nama hanya di SQL (satu definisi "spasi"), bukan di Go. NBSP bukan whitespace menurut definisi proyek, jadi `query` berisi NBSP saja dianggap non-kosong tetapi tanpa kata, hasilnya kosong. |
| ID | UUIDv7 dari `github.com/google/uuid` v1.6.0, dibuat di `Service` | Sesuai keputusan 3. |
| Cursor | Token buram: base64url dari `v1.<mikrodetik>.<uuid>`; tidak ditandatangani | Hanya memuat posisi. Mikrodetik karena itu presisi `timestamptz`; nanodetik Go akan merusak perbandingan keyset. Hanya UUID kanonik huruf kecil diterima. Panjang maksimum 200 karakter. |
| Keyset | `(created_at, id) < (cursor)` dengan `ORDER BY created_at DESC, id DESC`; mengambil `limit+1` baris untuk tahu ada halaman berikutnya | Tanpa `COUNT`, tanpa halaman kosong di ujung. Tie-breaker `id` wajib; diverifikasi tidak bergantung pada indeks (lihat uji mutasi). |
| Keyword | Dua tahap dalam adapter: (1) satu query kecil membangun teks `tsquery` per kata (Indonesia ATAU Inggris, antar kata AND, kata tanpa lexeme dibuang), (2) query utama memakai teks itu sebagai parameter | Parameter (bukan subquery) membuat planner melihat nilai `tsquery` sebagai konstanta dan bisa memperkirakan seberapa umum keyword-nya. Biaya: satu round trip tambahan per pencarian. Semua kata dibuang = `Page` kosong tanpa menyentuh tabel artikel. |
| Pool | `postgres.NewPool` memasang `plan_cache_mode=force_custom_plan` | Rencana generik tidak melihat nilai parameter; pilihan indeks `created_at` vs GIN sangat bergantung pada nilainya. |
| Filter author | `author_id IN (SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name($n))` | Semi-join sederhana. Bentuk ini diganti di langkah 6 (LATERAL per author) setelah bukti EXPLAIN; lihat bagian langkah 6. |
| Kesalahan penyimpanan | FK `articles_author_id_fkey` dipetakan ke `ErrAuthorNotFound`; error lain dibungkus dan diteruskan | ID ganda tidak boleh dilaporkan sebagai "author tidak ada" (diuji). |

Keterbatasan keyset yang perlu diketahui: `created_at` diisi `now()` (awal transaksi). Artikel yang baru di-commit
dengan `created_at` lebih lama daripada batas cursor yang sudah dipegang klien tidak akan muncul pada penelusuran yang
sedang berjalan. Dengan `INSERT` satu statement yang berdurasi milidetik, jendela ini sangat sempit, tetapi tidak nol.

Kualitas test: uji mutasi menemukan bahwa test urutan awal tidak mendeteksi hilangnya tie-breaker `id` (indeks
kebetulan menyembunyikannya). Test ditambah (`TestOrderingAndKeysetDoNotDependOnPlanner`, seqscan + sort dipaksa) lalu
keempat mutasi digagalkan. Lihat `docs/evidence/04-mutation-check.txt` dan `docs/ai-usage-notes.md`.

## Keputusan langkah 4 (HTTP)

| Hal | Keputusan | Alasan |
|---|---|---|
| Status validasi | 400 untuk semua kegagalan validasi; 422 hanya untuk `author_id` yang valid tetapi tidak ada | Membedakan "permintaan salah bentuk" dari "rujukan ke sumber daya yang tidak ada". Klien dapat bereaksi berbeda (perbaiki input vs buat author dulu). |
| Amplop galat | Satu bentuk untuk semua non-2xx, termasuk 404/405 dari router | Klien cukup satu parser. Router bawaan `ServeMux` menjawab 404/405 dengan teks polos, jadi pencocokan metode dilakukan sendiri. |
| `PATCH` | Field tidak ada = tidak diubah; `null` = ditolak; `{}` = 400; string kosong = 400 (`required`) | `null` ambigu (hapus atau abaikan), dan title/body tidak boleh kosong. Memakai `json.RawMessage` untuk membedakan "tidak ada" dari `null`. |
| Field tidak dikenal | Ditolak (`DisallowUnknownFields`), mis. `author_id` pada PATCH | Salah ketik (`judul`) tidak boleh diam-diam diabaikan; `author_id` memang tidak bisa diubah. |
| Parameter query | Parameter ganda ditolak; `limit` harus bilangan bulat; nama yang tidak dikenal diabaikan | Ganda ambigu. Tidak menolak nama tak dikenal agar klien tetap kompatibel bila parameter ditambah (kekurangan: salah ketik `limt` tidak terdeteksi). |
| `author_id` | Hanya bentuk kanonik 36 karakter (huruf besar/kecil boleh); `urn:`, kurung kurawal, tanpa tanda hubung ditolak | `uuid.Parse` menerima banyak bentuk; satu bentuk lebih mudah diprediksi. |
| Batas body | 2 MiB (byte) lewat `MaxBytesReader`, 413 bila lebih | Body 100.000 karakter ber-escape penuh ~1,2 MB. Diuji dengan body 100.000 karakter `\u0001` (diterima) dan >2 MiB (413). |
| Timeout | 10 dtk per permintaan (konteks), `ReadHeaderTimeout` 5 dtk, `ReadTimeout` 15 dtk, `WriteTimeout` 30 dtk | Konvensional. Konteks dibatalkan akan membatalkan query Postgres. |
| Log akses | Metode, path, status, byte, durasi (ms), request id; **tanpa query string** | Query berisi teks pencarian pengguna. Diverifikasi pada container: 0 kemunculan kata pencarian di log. |
| JSON | HTML tidak di-escape (`<`, `&` apa adanya); `items` selalu `[]` bila kosong, `next_cursor` `null` | Lebih ramah klien; diuji dengan mutasi. |
| Container | Image `scratch` (21 MB), biner statis, pengguna 65532, rootfs read-only, `cap_drop: ALL`; migrasi sebagai service sekali jalan | `app` menunggu `migrate` selesai. Healthcheck memakai biner itu sendiri (`api -healthcheck`) karena tidak ada curl. |
| Author | Belum ada `POST /authors`; skrip smoke membuat author lewat SQL | Di luar yang diwajibkan; ditandai di `docs/api.md`. |

## Keputusan langkah 6 (data besar dan bukti query plan)

| Hal | Keputusan | Alasan / bukti |
|---|---|---|
| Data uji | Generator deterministik `cmd/seed` + `internal/seedgen` (murni Go, keluaran CSV, dimuat dengan `COPY` oleh `scripts/seed-bench.sh` ke database `article_bench` di container db) | `pgx` tetap hanya di adapter (diuji `archtest`). Seed yang sama menghasilkan keluaran yang sama persis, tanpa bergantung jumlah worker. |
| Variasi data | Beberapa kerangka kalimat per bahasa, morfologi ID/EN, kata sintetis Zipf, entitas yang lahir dan memudar, topik berbobot waktu, bulan mengikuti tanggal artikel; 16 token probe berjumlah eksak dengan profil waktu dan author berbeda | Permintaan user: variasikan kosakata, frekuensi keyword, dan waktu kemunculannya. Diuji: rasio kalimat unik >= 95%, ekor panjang kata, kata teknologi naik 1,4x, probe tepat di jendela waktunya. |
| Ukuran body | Median 550 karakter (log-normal, ekor sampai 90.000) | Median 900 memproyeksikan 6,1 GB pada sisa disk 7,7 GB; hasil akhir 4,19 GB untuk 1.000.000 artikel. Pemuatan menjaga sisa disk di atas 1,5 GB. |
| Nama author senama | Satu author raksasa (300.000 artikel) dan satu author kecil (40) memakai nama "Redaksi Nusantara"; ditambah kelompok senama dengan variasi huruf/spasi | Menjalankan keputusan "nama tidak unik" pada kasus terburuk. Inilah yang membuka temuan Q2. |
| Bukti | Baseline (`07-*`) tidak diubah setelah perbaikan; bukti sesudah dipisah (`08-*`). SQL ditangkap dari log Postgres, bukan ditulis ulang | Menghindari bukti yang secara diam-diam diubah sesuai hasil yang diinginkan. |
| Filter author tanpa keyword | `LATERAL`: `limit` teratas per `author_id` senama dari indeks `(author_id, created_at, id)`, lalu gabung dan potong | Baseline Q2: 300.040 baris dibaca dan diurutkan (361 ms, 154.366 buffer). Sesudah: 0,09 ms, 109 buffer. |
| Keyword | Jendela 5.000 artikel terbaru; bila kurang dari `limit` dan masih ada kandidat di luar jendela, GIN lewat CTE `MATERIALIZED` | Baseline: kata yang cocok di kurang dari 21 artikel atau menumpuk di waktu lama memindai seluruh tabel (hingga 2,6 detik, 3 juta buffer). Penyebab: statistik `tsvector` hanya 1000 elemen tersering dan asumsi waktu seragam. Sesudah: terburuk 79 ms dari 85 kombinasi. |
| Ukuran jendela | `DefaultKeywordWindow = 5000`, dapat diubah lewat `WithKeywordWindow` | Dipilih dari pengukuran (biaya terbatas sekitar 10 ms, cukup untuk kata di sekitar 0,4% artikel); bukan nilai universal. |
| Harga yang diterima | Sembilan dari 85 kombinasi lebih lambat 8-18 ms (query lama kebetulan cepat) | Kasus terburuk turun dari 2,6 detik ke 79 ms. Daftar lengkapnya di `docs/query-plans.md`. |
| Pengaturan Postgres | Bawaan (`shared_buffers` 160 MB, `random_page_cost` 4) | Tidak disetel agar bukti tidak bergantung pada konfigurasi khusus. Diketahui `random_page_cost` 4 menguntungkan seq/bitmap scan pada SSD. |
| Kebenaran | Setiap jalur harus sama dengan query lama: test referensi pada data kecil (3 planner x 3 jendela x 6 x 6 x 3), 11 mutasi tertangkap, dan 135 pemeriksaan identik pada 1.000.000 artikel | Perubahan performa tanpa bukti kesetaraan tidak diterima. |

## Indeks bukti

| Berkas | Isi |
|---|---|
| `docs/evidence/01-fts-config-verification.txt` | Versi, collation, konfigurasi `indonesian`/`english`/`simple` dan stopword pada instance Compose proyek |
| `docs/evidence/01-test-integration.log` | Output `make test-integration` penuh: 6 test tingkat atas dan 37 subtest lolos, 0 gagal, 0 skip |
| `docs/evidence/01-require-integration-guard.txt` | Tanpa DSN, `REQUIRE_INTEGRATION=1` menggagalkan test; tanpa keduanya test dilewati |
| `docs/evidence/02-test-integration.log` | Output `make test-integration` penuh setelah langkah 2: 13 test tingkat atas dan 65 subtest lolos, 0 gagal, 0 skip |
| `docs/evidence/02-schema-dump.sql` | Skema nyata di database utama setelah `make migrate` (`pg_dump -s`) |
| `docs/evidence/03-fts-limits-exploration.txt` + `.sql` | Eksplorasi batas pengindeksan (token panjang, multibyte, emoji, posisi, ukuran `tsvector`) dan percobaan melampaui batas body |
| `docs/evidence/03-fts-limits-test.log` | Test karakterisasi tersimpan/terindeks/dapat ditemukan (23 test dan subtest lolos) |
| `docs/evidence/04-test-integration.log` | Output `make test-integration` penuh setelah langkah 3 (domain, port, adapter) |
| `docs/evidence/04-mutation-check.txt` | Uji mutasi pada adapter: empat kerusakan sengaja, semua digagalkan test (setelah test urutan diperkuat) |
| `docs/evidence/05-test-integration-http.log` | Output `make test-integration` penuh setelah handler HTTP ditambahkan |
| `docs/evidence/05-http-mutation-check.txt` | Sepuluh mutasi pada lapisan HTTP, semua tertangkap |
| `docs/evidence/05-http-live-transcript.txt` | (dihapus dari berkas kerja; ada di riwayat git) transkrip sebelum cache ada; digantikan 06 |
| `docs/evidence/06-cache-test-race.log` | Test paket cache dengan `-race`, termasuk pengukuran heap nyata vs byte terhitung |
| `docs/evidence/06-cache-mutation-check.txt` | Empat belas mutasi pada cache (TTL, kapasitas, LRU, singleflight, panic); C12 dan C14 dicatat beserta kesalahan percobaan pertama |
| `docs/evidence/06-http-cache-mutation-check.txt` | Delapan mutasi pada penyambungan cache di handler (kunci, header); K6 dan cacat test acak dicatat |
| `docs/evidence/06-test-integration.log` | `make test-integration` penuh setelah cache ditambahkan |
| `docs/evidence/06-http-live-transcript.txt` | Transkrip `scripts/http-smoke.sh` pada container sungguhan (56 pemeriksaan): edit basi di dalam TTL dan segar sesudahnya, singleflight 30 serentak, kapasitas 512 entri |
| `docs/evidence/07-seed-manifest.json` | Parameter data uji 1.000.000 artikel, author khusus, kelompok senama, dan 16 probe beserta jumlah dokumennya (cocok persis dengan database) |
| `docs/evidence/07-machine-specs.txt` | Spesifikasi mesin, pengaturan Postgres, dan ukuran tabel/indeks |
| `docs/evidence/07-captured-sql.txt` | SQL BASELINE yang dikirim aplikasi (log Postgres) |
| `docs/evidence/07-baseline-explain-required.txt` | EXPLAIN (ANALYZE, BUFFERS) baseline untuk query wajib, tiga run tiap query |
| `docs/evidence/07-baseline-matrix.{md,jsonl}` | Matriks keyword x author baseline (85 kombinasi, tiga run) |
| `docs/evidence/07-prototype-strategies.txt` | Perbandingan strategi `lateral`/`window`/`gin` di SQL murni sebelum menyentuh kode |
| `docs/evidence/08-captured-sql.txt` | SQL yang dikirim aplikasi SESUDAH perbaikan (log Postgres) |
| `docs/evidence/08-after-explain-required.txt` | EXPLAIN sesudah untuk 12 skenario, tiap statement dalam alur, tiga run |
| `docs/evidence/08-after-matrix.{md,jsonl}` | Matriks sesudah dan perbandingan sebelum -> sesudah |
| `docs/evidence/08-crosscheck-1m.txt` | 135 pemeriksaan id halaman 1 dan 2: query lama vs alur baru pada 1.000.000 artikel, semua identik |
| `docs/evidence/08-list-paths-mutation.txt` | 11 mutasi pada jalur ListArticles, semua tertangkap |
| `docs/evidence/08-test-integration.log` | `make test-integration` penuh setelah perbaikan: 0 gagal, 0 skip |
| `docs/evidence/09-multiterm.{md,jsonl}` | Keyword multi-kata: 16 keyword x 3 author, lama vs sekarang, id identik 82/82 halaman (rincian: `docs/followup-experiments.md` bagian 2) |
| `docs/evidence/10-old-common.{md,jsonl}` | Kata umum yang hanya ada di artikel lama (`article_bench_old`): alur baru lebih lambat dari query lama (bagian 1) |
| `docs/evidence/11-burst*.{jsonl,txt}` | Burst HTTP, cache hidup vs mati, permintaan identik dan beragam; jumlah URL berbeda yang sebenarnya (bagian 3) |
| `docs/evidence/12-*` | Pengungkit sisi database (`random_page_cost=1.1`), jendela gabungan, HTTP dengan DSN (bagian 5) |
| `docs/evidence/13-final-test-integration.log` | `make test-integration` penuh sebelum README: 0 gagal, 0 skip |
| `docs/evidence/14-*` | Perbaikan `make test` tanpa DSN: log tanpa DSN, `make test-integration` ulang, dan uji mutasi penjaga pemeriksaan jalur |
| `docs/evidence/20-seed-demo-author-kept.txt` | Seed pada database kecil baru (`article_bench_demochk`, N=20000): 846 author generator + author demo = 847, `author demo ada`; lalu `ensure-demo` memulihkan author demo yang sengaja dihapus |
| `docs/evidence/19-test-integration-bench-demo.log` | `make test-integration` penuh setelah demo benchmark: 376 lolos, 0 gagal, 0 skip (termasuk `TestSeedBenchKeepsDemoAuthor`, diuji mutasi) |
| `docs/evidence/18-postman-bench-run.txt` | Koleksi Postman penuh (folder A benchmark di 9082 + folder B tulis di 9080), environment apa adanya: 202 assertion lolos, 0 gagal (harness Node) |
| `docs/evidence/17-test-integration-demo-author.log` | `make test-integration` penuh setelah migrasi 000002: 375 lolos, 0 gagal, 0 skip |
| `docs/evidence/16-postman-demo-author-run.txt` | Koleksi Postman dengan environment apa adanya (author demo dari migrasi 000002) setelah `make run`: 115 assertion lolos (harness Node) |
| `docs/evidence/15-postman-harness-run.txt` | Alur koleksi Postman dijalankan dengan `scripts/postman-harness.js`: 115 assertion lolos (bukan newman/Postman; lihat `docs/postman/README.md`) |
