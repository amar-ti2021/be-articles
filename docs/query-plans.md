# Query plan pada 1.000.000 artikel (langkah 6)

Bukti untuk kewajiban assessment: `EXPLAIN (ANALYZE, BUFFERS)` nyata pada data >= 1.000.000 artikel untuk empat query
(daftar tanpa filter, author besar, author long-tail, keyword), lengkap dengan jumlah baris dan spesifikasi mesin.
Dokumen ini memuat dua tahap pada data yang sama: **baseline** (query aplikasi apa adanya, sampai commit `bca2e52`) dan
**sesudah perbaikan** (commit `8ffe983`, disetujui user). Berkas bukti baseline (`07-*`) tidak diubah setelah perbaikan; bukti sesudahnya `08-*`.

## Data

Dibuat oleh `cmd/seed` (deterministik: seed `20261203`), dimuat oleh `scripts/seed-bench.sh` ke database `article_bench`
di container `article-be-db` (bukan database `article` milik pengembangan). Manifest lengkap: `docs/evidence/07-seed-manifest.json`.

| Sifat | Nilai terukur di database |
|---|---|
| Artikel / author | 1.000.000 / 42.006 dari generator (2.213 tanpa artikel); sejak migrasi 000002 diterapkan ke `article_bench`: 42.007 (+ author demo tanpa artikel). Plan dan waktu di bawah diukur sebelum itu |
| Author terbesar | "Redaksi Nusantara": 300.000 artikel (tepat 30,00%) |
| Nama sama dengan author besar | satu author "Redaksi Nusantara" lain dengan 40 artikel (long-tail) |
| Author pengukur | "Probe 1/50/500/5000 Artikel" (1, 50, 500, 5.000 artikel) |
| Kelompok senama | Budi Santoso, Sari Dewi, Siti Aminah, John Smith, Dewi Lestari, sebagian beda huruf besar/kecil atau spasi |
| Rentang waktu | 2025-01-01 s.d. 2026-12-01 (laju naik sekitar 3,5x, hari ledakan, akhir pekan lebih sepi, lima impor massal ber-`created_at` identik) |
| Diedit (`updated_at > created_at`) | 79.372 (7,9%) |
| Bahasa | ID, EN, dan campuran; pangsa EN naik dari sekitar 20% ke 40% menurut waktu |
| Ukuran | tabel 3.491 MB (heap+TOAST), GIN 500 MB, semua indeks 686 MB, database 4,19 GB |

Kosakata, frekuensi kata, dan waktu kemunculannya sengaja dibuat bervariasi (bukan kalimat berulang): beberapa kerangka kalimat
per bahasa, morfologi Indonesia/Inggris, ratusan ribu kata sintetis berdistribusi Zipf, entitas yang muncul dan memudar,
topik yang bobotnya berubah menurut waktu, bulan dan hari yang mengikuti tanggal artikel. Uji `internal/seedgen` memeriksanya
(rasio kalimat unik >= 95%, ekor panjang kata, median panjang body sekitar 550 karakter, laju kata teknologi naik 1,4x, dst).

Token pengukur (semua memuat `q` atau `x`, yang tidak pernah muncul di kosakata alami). Jumlah dokumen di database sama persis dengan manifest:

| Token | Dokumen | Profil |
|---|---:|---|
| `xorvanik` | 100.000 | 10%, seragam sepanjang waktu |
| `qeltrasi` | 10.000 | 1%, seragam |
| `quendoral` | 1.000 | 0,1%, seragam |
| `xavimura` | 10 | seragam |
| `zxqvium` | 0 | tidak pernah ada |
| `qrelundo` | 10.000 | 1%, seluruhnya di 14 hari terakhir |
| `xorimax` | 10.000 | 1%, seluruhnya di 10% waktu tertua |
| `qaldenor` | 10.000 | 1%, satu ledakan 10 hari |
| `xelitrun` | 10.000 | 1%, tren naik (peluang ~ waktu^3) |
| `xandikor` | 10 | di 5% waktu tertua |
| `qmerlika` | 10 | di 1 hari terakhir |
| `qrindavo` / `xenolga` | 15.000 / 10 | hanya di author besar |
| `xastelor` | 7.000 | 1% artikel di luar author besar, tidak pernah di author besar |
| `qbiratem` / `qlimerak` | 100 / 2.000 | hanya di "Probe 500" / "Probe 5000" |

Kata alami (frekuensi dokumen terukur): `yang` 679.201 (68%), `the` 397.326 (40%), `aplikasi` 113.471, `pemerintah` 46.662,
`jakarta` 21.180, `government` 20.279. Catatan: `the`/`and` tetap terindeks (tanpa stopword khusus, sesuai keputusan awal).

## Mesin dan pengaturan

Detail mentah: `docs/evidence/07-machine-specs.txt`.

- Laptop Intel Core i5-1135G7 (4 core/8 thread, 2,4 GHz, turbo 4,2 GHz), RAM 15 GiB (sekitar 6,4 GiB tersedia saat uji), NVMe SK hynix, Linux 6.12, Docker 28.4.
- **Governor CPU `powersave`**: waktu absolut bisa berubah antarsesi. Yang dijadikan bukti adalah bentuk plan, jumlah buffer, dan jumlah baris, yang tidak bergantung pada kecepatan CPU.
- PostgreSQL 17.11 di container, **semua pengaturan bawaan**: `shared_buffers=160MB`, `work_mem=4MB`, `effective_cache_size=5GB`, `random_page_cost=4`, `jit=on`, `max_parallel_workers_per_gather=2`.
  Nilai bawaan itu sengaja tidak disetel (tidak ada klaim bahwa itu konfigurasi produksi). `random_page_cost=4` memang dibuat untuk disk putar dan cenderung membuat planner enggan memakai indeks.
- Sesi uji memakai `plan_cache_mode = force_custom_plan`, sama dengan pool aplikasi.

SQL yang dijalankan adalah **salinan persis dari yang dikirim aplikasi**, ditangkap dari log Postgres
(`docs/evidence/07-captured-sql.txt`), bukan ditulis ulang tangan. `scripts/explain-suite.py` memuatnya lewat `PREPARE`/`EXECUTE`.

Tentang "dingin": database di-restart sebelum suite, sehingga `shared_buffers` kosong pada run 1. Cache OS tetap hangat, dan
saya tidak punya hak root untuk mengosongkannya. Maka `read=` pada plan berarti "tidak ada di shared_buffers" (bisa dari cache OS),
bukan "dibaca dari disk". Run 2 dan 3 adalah run hangat.

## Empat query wajib (baseline)

Plan lengkap (EXPLAIN ANALYZE, BUFFERS, SETTINGS; tiga run tiap query): `docs/evidence/07-baseline-explain-required.txt`.
Waktu di bawah adalah *Execution Time* run 1 / run 3 (hangat). Semua mengembalikan 21 baris (limit 20 + 1).

| Query | Plan | Run 1 / 3 | Buffer (hit+read) |
|---|---|---|---|
| Q1 daftar tanpa filter | `Index Scan articles_created_at_id_idx` + `Limit` | 0,45 / 0,06 ms | 67 |
| Q1b sama, kursor di tengah (baris ke-500.001) | idem, `Index Cond` pada kursor | 1,6 / 0,07 ms | 58 |
| **Q2 author besar** | `Nested Loop` 300.040 baris + `Sort` top-N + `Limit` | **390 / 361 ms** | **154.366** |
| **Q2b author besar, kursor di tengah** | idem | **228 / 196 ms** | **82.929** |
| Q3 author long-tail (50 artikel) | `Index Scan articles_author_created_at_id_idx` | 0,30 / 0,05 ms | 59 |
| Q4 keyword `xorvanik` (10%) | `Index Scan articles_created_at_id_idx` + filter `@@` | 1,25 / 0,57 ms | 902 |

Q1, Q3, Q4 baik. **Q2 bermasalah**, dan penyebabnya bukan indeks yang hilang:

```
Limit  (actual time=361.466..361.470 rows=21)
  ->  Sort  (Sort Key: a.created_at DESC, a.id DESC; top-N heapsort, 51kB)
        ->  Nested Loop  (actual rows=300040)
              ->  Index Scan authors_name_normalized_idx   (rows=2)          <- DUA author bernama sama
              ->  Index Scan articles_author_created_at_id_idx (rows=150020 loops=2)
```

Nama "Redaksi Nusantara" dipakai dua author (keputusan: nama tidak unik, dan assessment memang meminta begitu). Dengan satu `author_id`
indeks `(author_id, created_at DESC, id DESC)` sudah terurut dan cukup 21 baris. Dengan dua `author_id`, planner tidak menggabung dua
rentang terurut (tidak ada *merge append* untuk `IN (subquery)`), sehingga ia membaca seluruh 300.040 baris lalu mengurutkan. Estimasinya
juga meleset jauh: `rows=48` (nyata 300.040), karena planner memakai rata-rata 70 artikel per author padahal sebaran sangat miring.

## Matriks selektivitas keyword (baseline)

85 kombinasi (kata x author), tiga run tiap kombinasi: `docs/evidence/07-baseline-matrix.md` (tabel), `07-baseline-matrix.jsonl` (mentah).
Hasil yang menentukan:

1. **Kata umum tanpa filter author cepat.** `yang` (68%) 0,1 ms, `the` 0,2 ms, `xorvanik` (10%) 0,6 ms. Planner menelusuri indeks `created_at`
   dan berhenti di 21 cocok. Ini membenarkan koreksi user pada klaim awal saya (lihat `docs/ai-usage-notes.md`).
2. **Kata langka atau tidak ada memindai seluruh tabel.** `xavimura` (10 artikel) 2,48 s dan 2,98 juta buffer; `zxqvium` (0 artikel) 2,50 s;
   `xenolga`, `xandikor`, `qmerlika` (masing-masing 10) 2,3-2,6 s. Karena cocoknya kurang dari 21, `LIMIT` tidak pernah terpenuhi.
3. **Sebaran waktu menggagalkan asumsi planner, bukan hanya frekuensi.** `xorimax` (1%, hanya di 10% waktu tertua) 2,27 s; `qaldenor` (1%, ledakan 10 hari)
   1,46 s; `qbiratem` (100 dokumen) 0,66 s; sedangkan `qrelundo` (1%, hanya 14 hari terakhir) 0,3 ms dan `qeltrasi` (1%, seragam) 4,7 ms.
   Frekuensi sama, hasil beda 4 tingkat besaran.
4. **Penyebab estimasi.** Statistik `search_tsv` hanya menyimpan 1000 elemen tersering (frekuensi minimum 3,0%). Kata yang tidak ada di daftar itu dianggap
   berfrekuensi sekitar 0,5-1% (`xavimura` diperkirakan 9.967 baris, nyata 10). Dengan perkiraan itu, menelusuri indeks `created_at` tampak murah
   (sekitar 2.100 baris untuk 21 cocok). Menaikkan target statistik tidak menyelesaikan kasus 3 karena asumsi keseragaman waktu tetap salah.
5. **Dengan author besar, semua kata lambat, termasuk kata umum:** 1,0-1,1 s dan 991.463 buffer untuk setiap kata (kasus Q2 ditambah saringan `@@` pada 300.000 baris).
   "Probe 5000 Artikel" 13-15 ms (19.781 buffer), "Probe 50 Artikel" kurang dari 1 ms.

## Prototipe dan perbaikan yang diterapkan

`scripts/explain-prototype.py` membandingkan strategi alternatif di SQL murni sebelum menyentuh kode (`docs/evidence/07-prototype-strategies.txt`):
`lateral` (author tanpa keyword: 365 ms -> 0,1 ms), `window` (saring keyword pada 5.000 baris terbaru: biaya terbatas sekitar 10 ms) dan `gin`
(paksa jalur GIN: kata langka 2.380 -> 0,1 ms, tetapi kata umum 2.262-2.462 ms, jebakan bila dipakai sendirian). User menyetujui menerapkan keduanya
(`internal/article/postgres/list.go`, `ListArticles`):

1. **Tanpa keyword, dengan author:** ambil `limit` teratas per `author_id` lewat `LATERAL` dari indeks `(author_id, created_at, id)`, lalu gabungkan dan potong.
2. **Dengan keyword:** saring hanya pada 5.000 artikel terbaru (jendela, `DefaultKeywordWindow`; awalan dari urutan penuh, sehingga bila sudah ada `limit` yang cocok itu pasti
   `limit` teratas yang sebenarnya). Bila kurang, hitung apakah kandidat di luar jendela masih ada (`count` terbatas 5.000, hanya index-only scan). Bila ada, ambil lewat GIN
   (CTE `MATERIALIZED`, lalu urut dan potong). Jendela yang tidak penuh dianggap final, supaya kata umum di ujung daftar tidak jatuh ke GIN.

SQL yang benar-benar dikirim aplikasi setelah perubahan: `docs/evidence/08-captured-sql.txt` (ditangkap dari log Postgres; suite "sesudah" memakai teks itu apa adanya).

### Empat query wajib, sesudah

Plan lengkap tiga run tiap statement: `docs/evidence/08-after-explain-required.txt`. Kolom waktu: jumlah *Execution Time* semua statement dalam alur, run 1 / run 3.

| Query | Alur | Sebelum (run 3) | Sesudah (run 1 / 3) | Buffer sesudah |
|---|---|---|---|---|
| Q1 daftar tanpa filter | terbaru | 0,06 ms | 0,09 / 0,04 ms | 70 |
| Q1b kursor di tengah | terbaru | 0,07 ms | 0,10 / 0,05 ms | 70 |
| **Q2 author besar** | LATERAL | **361 ms** (154.366 buffer) | **0,18 / 0,09 ms** | **109** |
| **Q2b author besar, kursor di tengah** | LATERAL | **196 ms** (82.929 buffer) | **0,18 / 0,08 ms** | **105** |
| Q3 author long-tail | LATERAL | 0,05 ms | 0,13 / 0,07 ms | 90 |
| Q4 keyword `xorvanik` (10%) | jendela | 0,57 ms | 0,74 / 0,64 ms | 905 |
| Q4b keyword langka `xavimura` (10 artikel) | jendela, probe, GIN | **2.483 ms** (2.980.083 buffer) | **11,6 / 10,2 ms** | 15.230 |
| Q4c `xorimax` (1%, hanya di waktu tertua) | jendela, probe, GIN | **2.266 ms** | **22,1 / 18,6 ms** | 20.407 |
| Q5 `xorvanik` + author besar | jendela | **1.009 ms** (991.463 buffer) | **12,8 / 9,2 ms** | 4.986 |
| Q5b `xavimura` + author besar | jendela, probe, GIN | **984 ms** | **63,8 / 50,3 ms** | 22.565 |
| Q6 `xorvanik`, kursor di tengah | jendela | tidak diukur | 1,0 / 0,46 ms | 722 |
| Q6b `xavimura` + author besar, kursor di tengah | jendela, probe, GIN | tidak diukur | 41,7 / 37,7 ms | 20.352 |

Plan Q2 sekarang: `Nested Loop` -> `Limit` -> `Sort` (42 baris) -> `Index Scan authors_name_normalized_idx` (2 author) dan, untuk tiap author,
`Limit` 21 -> `Index Scan articles_author_created_at_id_idx` (`loops=2`, 21 baris per loop). Sebelumnya 300.040 baris dibaca lalu diurutkan.

### Matriks sesudah

`docs/evidence/08-after-matrix.md` (tabel sebelum -> sesudah) dan `08-after-matrix.jsonl` (mentah). Dari 85 kombinasi:

- Terburuk: **2.582 ms -> 79 ms**. Median 13,6 -> 9,6 ms. Persentil ke-90: 1.097 -> 52 ms. Kombinasi di atas 100 ms: **29 -> 0**.
- Jalur terpakai: jendela 38, jendela-habis 19, GIN 28.
- **Tidak semua membaik.** Sembilan kombinasi lebih lambat lebih dari 3 ms, semuanya antara +8 dan +18 ms: `qrindavo` tanpa author (10,5 -> 28,3 ms) dan delapan kombinasi
  yang semuanya memakai author "Probe 5000" (sekitar 13 -> 21-29 ms). Penyebabnya sama: query lama kebetulan cepat (indeks author sudah memadai), sedangkan alur baru
  membayar jendela (sekitar 10 ms) lalu GIN (sekitar 10-15 ms). Ini harga yang diterima untuk membatasi kasus terburuk, dan tercatat di sini agar tidak tampak hilang.
- Kebenaran: jumlah baris sama pada 85 kombinasi, dan **daftar id halaman 1 dan 2 identik pada 135 dari 135 pemeriksaan** terhadap query lama pada 1.000.000 artikel
  (`docs/evidence/08-crosscheck-1m.txt`, `scripts/explain-suite.py crosscheck`). Pada data kecil, `TestListPathsMatchReferenceQuery` membandingkan setiap halaman dengan
  query referensi untuk 3 pengaturan planner x 3 ukuran jendela x 6 keyword x 6 filter author x 3 limit, dan 11 mutasi semuanya tertangkap (`08-list-paths-mutation.txt`).

### Batas yang masih ada setelah perbaikan

- Kata yang sangat umum tetapi **tidak ada di 5.000 artikel terbaru** (jendela kurang dari `limit`, kandidat di luar jendela masih ada) jatuh ke GIN. Pada awalnya ini hanya batas teoretis
  dengan perkiraan sekitar 2,3 detik; setelah diukur (`docs/followup-experiments.md`, bagian 1) ternyata **2,8-6,7 detik untuk kata dengan 10-20% dokumen, lebih lambat dari query lama (1,2-1,6 detik)**.
- Jendela 5.000 dan ambang `limit` adalah konstanta hasil pengukuran pada data sintetis ini, bukan nilai universal. Dapat diatur lewat `WithKeywordWindow`.
- Biaya per author senama: tiap `author_id` membaca hingga `limit` baris (tanpa keyword) atau hingga jendela (dengan keyword). Kalimat awal dokumen ini bahwa paling banyak 15 author senama **salah**:
  "Budi Santoso" dipakai 246 author (9.766 artikel) karena nama acak dari ekor panjang ikut bertabrakan. Dengan nama itu, alur baru 3-5x lebih lambat dari query lama
  (`docs/followup-experiments.md`, bagian 4).
- Query multi-kata diukur di `docs/followup-experiments.md` (bagian 2).

## Batasan bukti

- Satu mesin, CPU `powersave`, Postgres tanpa penyetelan; waktu absolut bukan klaim kinerja produksi.
- "Dingin" hanya untuk `shared_buffers` (lihat atas).
- Teks sintetis: distribusi kata Zipf dan frekuensi token terkendali, tetapi bukan korpus nyata; kemiripan dengan data produksi tidak diklaim.
- Matriks di dokumen ini memakai kata tunggal. **Query multi-kata (AND) diukur terpisah** di `docs/followup-experiments.md` bagian 2 (bukti `docs/evidence/09-multiterm.{md,jsonl}`): 16 keyword x 3 author = 48 kombinasi,
  id halaman 1 dan 2 identik dengan query lama pada 82 dari 82 halaman, kasus terburuk 2.612 menjadi 65 ms, 26 kombinasi lebih cepat dan **13 lebih lambat** lebih dari 3 ms (terbesar +16 ms).
