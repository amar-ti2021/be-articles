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
| `make seed-bench` | Isi database `article_bench` dengan 1.000.000 artikel (bahan query plan). **Menghapus dan membuat ulang `article_bench`**, lihat "Verifikasi assesor" |
| `make explain-suite` | Ulangi plan sesudah perbaikan terhadap `article_bench` (hanya membaca) |

Koleksi Postman beserta environment: `docs/postman/README.md`, termasuk perintah newman. Setelah `make run`, koleksi langsung bisa dijalankan: `author_id` sudah terisi dengan author demo dari migrasi `000002_demo_author`. **Kompatibilitas dengan Postman dan newman: terverifikasi oleh pemilik repositori** (dilaporkan berhasil, 2026-12-03; versi dan keluaran tidak dicatat, jadi tidak ada berkas bukti), selain harness Node yang lolos 202 assertion.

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

Data: 1.000.000 artikel sintetis deterministik (`cmd/seed`, seed `20261203`), 42.006 author dari generator (+1 author demo dari migrasi 000002 = 42.007 di database; plan dan waktu di bawah diukur sebelum author demo ditambahkan, yang tidak memiliki artikel); **"Redaksi Nusantara" memiliki 300.000 artikel (tepat 30%)**, dan author lain bernama sama memiliki 40;
kelompok senama lain ("Budi Santoso" dst.); isi Indonesia, Inggris, dan campuran dengan kosakata, frekuensi, dan waktu kemunculan yang bervariasi. Tabel 3.491 MB, GIN 500 MB, database 4,19 GB.

Mesin: laptop Intel Core i5-1135G7 (4 core/8 thread), RAM 15 GiB, NVMe, Linux 6.12, Docker 28.4, **governor CPU `powersave`**; PostgreSQL 17.11 di container dengan pengaturan bawaan
(`shared_buffers` 160 MB, `work_mem` 4 MB, `random_page_cost` 4). Rincian: `docs/evidence/07-machine-specs.txt`. SQL yang diukur adalah salinan persis yang dikirim aplikasi (ditangkap dari log Postgres).

Empat query wajib; semua mengembalikan 21 baris (limit 20 + 1), waktu *Execution Time* hangat (run 3), plan mentah di `docs/evidence/07-baseline-explain-required.txt` (sebelum) dan `08-after-explain-required.txt` (sesudah):

| Query | Sebelum | Sesudah |
|---|---|---|
| Daftar tanpa filter | 0,06 ms (67 buffer) | 0,04 ms (70 buffer) |
| Author besar (300.040 artikel, dua author senama) | **361 ms**, 154.359 buffer | **0,09 ms**, 109 buffer |
| Author long-tail (50 artikel) | 0,05 ms | 0,07 ms |
| Keyword `xorvanik` (10% artikel) | 0,57 ms | 0,64 ms |
| Keyword langka `xavimura` (10 artikel) | **2.483 ms**, 2.980.083 buffer | **10,2 ms**, 15.230 buffer |

Matriks 85 kombinasi keyword x author: terburuk 2.582 ms menjadi 79 ms; kombinasi di atas 100 ms 29 menjadi 0; daftar id identik pada 135 dari 135 pemeriksaan terhadap query lama.
**Tidak semuanya membaik:** sembilan kombinasi lebih lambat 8-18 ms (`docs/query-plans.md`).
Keyword multi-kata diukur terpisah (16 keyword x 3 author, `docs/followup-experiments.md` bagian 2, `docs/evidence/09-multiterm.md`): id identik pada 82 dari 82 halaman, terburuk 2.612 menjadi 65 ms, tetapi 13 dari 48 kombinasi lebih lambat (terbesar +16 ms).

Perbaikan yang diterapkan (`internal/article/postgres/list.go`): `LATERAL` per author untuk daftar tanpa keyword; untuk keyword, saring pada 5.000 artikel terbaru dan jatuh ke GIN hanya bila jendela tidak penuh dan masih ada kandidat di luarnya.
Ukuran jendela 5.000 adalah hasil pengukuran pada data sintetis, bukan konstanta universal.

## Verifikasi assesor

Cara memeriksa sendiri tiga hal: dataset 1.000.000 artikel, empat query plan, dan perbandingan burst dengan cache hidup dan mati. Semua perintah di bawah sudah dijalankan pada mesin yang sama dengan bukti,
dan keluaran yang dikutip adalah keluaran nyata. **Target Makefile yang ada hanya `up`, `seed-bench`, dan `explain-suite`**; selebihnya adalah skrip di `scripts/` yang dipanggil langsung (tidak ada target `make` untuk pemeriksaan dataset atau burst).

### Database tujuan

| Hal | Nilai |
|---|---|
| Container | `article-be-db` (dari `docker-compose.yml`; `make up`), PostgreSQL 17.11 |
| Alamat | `127.0.0.1:9432` (hanya loopback) |
| Database bukti | **`article_bench`**. Semua skrip di bawah hanya memakai database ini. Database aplikasi `article` tidak disentuh. |
| Akun | `article` / `article` (kredensial pengembangan lokal dari Compose) |
| API untuk burst | Dijalankan skrip sendiri di `127.0.0.1:9081`, terhadap `article_bench` |

### Prasyarat

- Docker dengan Compose v2, `bash`, `python3` (hanya pustaka standar; selalu dijalankan dengan `-I`). Go tidak perlu ada di host (`scripts/go.sh` memakai container terpin).
- Akses internet pada pemakaian pertama: image Postgres dan Go ditarik, dan modul Go diunduh ke `.cache/` (diabaikan git).
- Port 9432 dan 9081 di loopback harus bebas untuk proyek ini. `make up` memakai `DB_HOST_PORT` bila Anda perlu port lain, tetapi `scripts/burst-suite.py` menulis `9432` dan `9081` langsung di kodenya.
- Disk: database bukti 4,19 GB. `scripts/seed-bench.sh` menolak mulai bila sisa disk di `/home` kurang dari 4.500 MB dan menghentikan pemuatan bila turun di bawah 1.500 MB (yang diperiksa selalu `/home`, di mana pun volume Docker berada).
- RAM: bukti diambil pada 15 GiB dengan Postgres bawaan. Batas minimum tidak saya uji.

### Efek seed terhadap data (baca sebelum menjalankan)

`make seed-bench` (= `make up` lalu `scripts/seed-bench.sh`) menjalankan **`DROP DATABASE IF EXISTS article_bench`** lalu membuatnya ulang. **Seluruh isi `article_bench` yang sudah ada dihapus dan tidak bisa dikembalikan.**
Skrip menolak nama database yang tidak berawalan `article_bench`, dan tidak menyentuh `article` maupun container lain. Data tidak ikut git, jadi pada clone baru `article_bench` belum ada dan seed wajib dijalankan sekali.

- Deterministik: `SEED=20261203` dan `N=1000000` memberi data yang sama persis. Parameter dapat diubah lewat variabel lingkungan `N`, `SEED`, `BENCH_DB`, `WORKERS`, `MIN_FREE_MB`.
- Berkas yang ditulis: `.cache/seed` (biner generator) dan `.cache/manifest-article_bench.json` (jumlah dokumen tiap token pengukur).
- Durasi: tahap `COPY` terukur **440 detik** pada mesin bukti. Pembangunan generator, migrasi, dan `VACUUM (ANALYZE)` tidak saya ukur terpisah, jadi total lebih lama dari itu.
- Jangan menjalankan seed bila `article_bench` Anda perlu dipertahankan. Untuk menguji skrip seed saja, pakai database lain: `N=20000 BENCH_DB=article_bench_smoke scripts/seed-bench.sh`.
  Database kecil itu tidak cukup untuk `explain-suite` (kasus kursor di tengah mengambil baris ke-500.001).
- Perintah di langkah 2-4 hanya membaca (`SELECT`, `EXPLAIN ANALYZE` pada `SELECT`, dan `GET /articles`); tidak ada yang menulis ke `article_bench`.

### Langkah 1: siapkan database (sekali)

```bash
make up            # menyalakan container article-be-db (aman diulang)
make seed-bench    # MENGHAPUS DAN MEMBUAT ULANG article_bench; lewati bila datanya sudah ada dan ingin dipertahankan
```

Migrasi 000002 menambah satu author demo ("Penulis Demo", tanpa artikel) ke database mana pun, termasuk `article_bench`; `seed-bench.sh` **tidak** menghapusnya dan memastikannya ada lagi di langkah terakhir. Jadi `authors` = 42.006 dari generator + 1 = **42.007**. Untuk `article_bench` yang sudah ada dan dibuat sebelum migrasi 000002, `make migrate-bench` menambahkannya tanpa menghapus data. Akhir keluaran seed: `articles=1000000`, `authors=42007`, `author demo ada: ...`, dan `ukuran total=` (sekitar 4,2 GB). Demo Postman atas dataset ini: `docs/postman/README.md` (`make run-bench`, port 9082).

### Langkah 2: periksa dataset

```bash
psqlb() { docker exec -i article-be-db psql -U article -d article_bench -X -q -At -F ' | ' "$@"; }

psqlb -c "SELECT 'articles=' || count(*) FROM articles" -c "SELECT 'authors=' || count(*) FROM authors"
# articles=1000000 / authors=42007     (42.006 dari generator + author demo)

psqlb -c "SELECT au.name, count(*), round(100.0*count(*)/(SELECT count(*) FROM articles),2) FROM articles a JOIN authors au ON au.id=a.author_id GROUP BY au.id, au.name ORDER BY 2 DESC LIMIT 3"
# Redaksi Nusantara | 300000 | 30.00     (author besar: tepat 30%)
# Probe 5000 Artikel | 5000 | 0.50
# Dian Saputra | 2528 | 0.25

psqlb -c "SELECT au.id, au.name, count(a.id) FROM authors au LEFT JOIN articles a ON a.author_id=au.id WHERE normalize_author_name(au.name)=normalize_author_name('Redaksi Nusantara') GROUP BY 1,2 ORDER BY 3 DESC"
# dua author berbeda bernama sama: satu dengan 300000 artikel, satu dengan 40

psqlb -c "SELECT normalize_author_name(name), count(*) FROM authors GROUP BY 1 HAVING count(*)>1 ORDER BY 2 DESC LIMIT 5"
# budi | 603, john | 313, siti | 271, budi santoso | 246, agus | 241   (banyak author senama)

psqlb -c "SELECT 'author dengan <100 artikel=' || count(*) FILTER (WHERE n<100) || ' dari ' || count(*) FROM (SELECT au.id, count(a.id) n FROM authors au LEFT JOIN articles a ON a.author_id=au.id GROUP BY au.id) t"
# author dengan <100 artikel=41155 dari 42007     (ekor panjang; 41.154 dari 42.006 tanpa author demo)

psqlb -c "SELECT 'yang (ID)=' || count(*) FILTER (WHERE search_tsv @@ plainto_tsquery('indonesian','yang')) || ' | government (EN)=' || count(*) FILTER (WHERE search_tsv @@ plainto_tsquery('english','government')) || ' | keduanya=' || count(*) FILTER (WHERE search_tsv @@ plainto_tsquery('indonesian','yang') AND search_tsv @@ plainto_tsquery('english','government')) FROM articles"
# yang (ID)=679201 | government (EN)=20279 | keduanya=2862     (bahasa campuran, termasuk dalam satu artikel)

psqlb -c "SELECT min(created_at)::date, max(created_at)::date, count(*) FILTER (WHERE updated_at > created_at) FROM articles"
# 2025-01-01 | 2026-12-01 | 79372     (rentang waktu; artikel yang pernah diedit)

python3 -I scripts/explain-suite.py specs      # spesifikasi mesin, pengaturan Postgres, ukuran tabel dan indeks (sekitar 1 detik)
```

Jumlah dokumen tiap token pengukur (mis. `xorvanik` 100.000, `xavimura` 10) ada di `docs/evidence/07-seed-manifest.json` dan, setelah seed, di `.cache/manifest-article_bench.json`.

### Langkah 3: ulangi empat query plan

```bash
make explain-suite > .cache/plans-sesudah.txt      # sekitar 12 detik; 12 skenario, tiga run per statement, plan lengkap
python3 -I scripts/explain-suite.py required > .cache/plans-sebelum.txt   # pembanding: SQL lama sebelum perbaikan (sekitar 5 detik)

# ringkasan: judul skenario dan Execution Time tiap run
awk '/^Q[0-9]+[a-z]? /{q=$0} /Execution Time/{print q " -> " $0}' .cache/plans-sesudah.txt
```

`make explain-suite` hanyalah `python3 -I scripts/explain-suite.py after-required`. Empat query wajib adalah **Q1** (daftar tanpa filter), **Q2** (author besar), **Q3** (author long-tail), dan **Q4** (keyword); sisanya variasi (kursor di tengah, kata langka, dengan author besar).
Plan lengkap berisi `EXPLAIN (ANALYZE, BUFFERS)` dan pengaturan sesi. Beberapa skenario terdiri dari lebih dari satu statement (jendela, probe, GIN); total alur adalah jumlah *Execution Time* statementnya pada run yang sama.

Yang dibandingkan antara mesin Anda dan bukti di repo (`docs/evidence/07-baseline-explain-required.txt`, `08-after-explain-required.txt`) adalah **bentuk plan, jumlah baris, dan jumlah buffer**, bukan waktu mutlak. Governor CPU mesin bukti `powersave`,
dan run pertama tiap statement adalah "dingin" hanya untuk `shared_buffers` (cache OS tetap hangat). Contoh pengulangan pada mesin yang sama dengan beban latar yang lebih tinggi dari saat bukti diambil: Q2 (author besar) SQL lama 553-1.162 ms (bukti di repo: 361 ms), sesudah perbaikan 0,14-0,33 ms. Selisih ratusan kali tetap terlihat, tetapi waktu lama sangat bergantung beban mesin.

### Langkah 4: bandingkan burst, cache mati vs hidup

```bash
mkdir -p .cache
scripts/go.sh build -o .cache/api ./cmd/api && scripts/go.sh build -o .cache/burst ./cmd/burst

# Satu skenario, cache mati lalu hidup (sekitar 25 detik):
python3 -I scripts/burst-suite.py nowarm only=identik-murah > .cache/burst-hasil.jsonl

# Seluruh suite (6 skenario x 2 mode x 12 detik + 12 detik pemanasan; sekitar 2,5-3 menit):
python3 -I scripts/burst-suite.py > .cache/burst-hasil.jsonl

python3 -I - <<'EOF'
import json
print(f"{'skenario':28} {'cache':6} {'req':>7} {'rps':>7} {'p50 ms':>7} {'p99 ms':>7} {'max ms':>7}  X-Cache")
for l in open('.cache/burst-hasil.jsonl'):
    r = json.loads(l)
    print(f"{r['label']:28} {r['cache']:6} {r['requests']:>7} {r['rps']:>7.0f} {r['p50_ms']:>7.1f} {r['p99_ms']:>7.1f} {r['max_ms']:>7.1f}  {r['x_cache']}")
EOF
```

- Skenario: `identik-murah`, `identik-kata-langka`, `identik-kata+author-besar`, `beragam-200-url-seragam`, `beragam-5000-url-seragam`, `beragam-5000-url-zipf`. Argumen opsional: `nowarm` (tanpa pemanasan), `only=<nama skenario>`, `repeat=<N>`.
  Lingkungan: `BURST_SECONDS` (bawaan `12s`) dan `BURST_CONC` (bawaan `64` klien).
- "mati" = `ARTICLE_CACHE_TTL=0` (tanpa header `X-Cache`); "hidup" = bawaan (TTL 5 detik, 512 entri). Tiap run memulai proses API baru, jadi cache selalu kosong di awal. Skrip juga mencatat `db_xacts_per_request` dan memori proses (`rss_kb_*`) di JSON mentahnya.
- Contoh keluaran nyata untuk `identik-murah` pada mesin ini: cache mati 5.612 rps (p50 11,1 ms); cache hidup 50.945 rps (p50 0,8 ms) dengan `MISS` 3, `SHARED` 181, sisanya `HIT`. Artinya satu pemuatan per kedaluwarsa TTL dan singleflight meleburkan permintaan serentak.
- Label "200" dan "5000" adalah nomor URL; jumlah URL yang benar-benar berbeda lebih sedikit (149 dan 2.591). Pada skenario "beragam" yang kuncinya melebihi 512, manfaat cache kecil; rinciannya di `docs/followup-experiments.md` bagian 3 dan `docs/evidence/11-burst*`.
- Pembatasan: klien dan server berada di satu mesin, dan angka dari mesin berbeda tidak dapat dibandingkan langsung; yang bermakna adalah rasio antara mati dan hidup serta sebaran `X-Cache`.
- Skrip memakai API di `127.0.0.1:9081` dan menghentikannya di akhir tiap run. Bila skrip terhenti paksa, periksa `ss -ltn | grep :9081` dan hentikan prosesnya lewat PID.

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
- Riwayat git lengkap dan tidak di-squash; pesan commit memuat tautan sesi. Sesi kerja saat ini: https://claude.ai/code/session_018zJn8kijoyv7qhcYZME8Sx
  (tautan bagikan: https://claude.ai/code/cshk_018zJn8kijoyv7qhcYZME8Sx7qvHG9guAsUoYCZs5cJ17e). 23 commit awal masih memuat tautan sesi sebelumnya di trailer-nya; riwayat tidak ditulis ulang, jadi tidak diubah.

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
- `docs/decisions.md` (keputusan dan indeks bukti), `docs/api.md`, `docs/search-limits.md`, `docs/query-plans.md`, `docs/followup-experiments.md`, `docs/ai-usage-notes.md`, `docs/postman/` (koleksi dan environment Postman), `docs/evidence/` (output mentah).
