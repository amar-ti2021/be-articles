# Query plan pada 1.000.000 artikel (langkah 6)

Bukti untuk kewajiban assessment: `EXPLAIN (ANALYZE, BUFFERS)` nyata pada data >= 1.000.000 artikel untuk empat query
(daftar tanpa filter, author besar, author long-tail, keyword), lengkap dengan jumlah baris dan spesifikasi mesin.
Dokumen ini memuat **baseline** (query aplikasi apa adanya, commit `a58700a`). Perbaikan, bila disetujui, dicatat terpisah
agar baseline tidak tertimpa.

## Data

Dibuat oleh `cmd/seed` (deterministik: seed `20261203`), dimuat oleh `scripts/seed-bench.sh` ke database `article_bench`
di container `article-be-db` (bukan database `article` milik pengembangan). Manifest lengkap: `docs/evidence/07-seed-manifest.json`.

| Sifat | Nilai terukur di database |
|---|---|
| Artikel / author | 1.000.000 / 42.006 (sekitar 2.000 author tanpa artikel) |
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
| Q1 daftar tanpa filter | `Index Scan articles_created_at_id_idx` + `Limit` | 0,45 / 0,06 ms | 146 |
| Q1b sama, kursor di tengah (baris ke-500.001) | idem, `Index Cond` pada kursor | 1,6 / 0,07 ms | sekitar 150 |
| **Q2 author besar** | `Nested Loop` 300.040 baris + `Sort` top-N + `Limit` | **390 / 361 ms** | **154.366** |
| **Q2b author besar, kursor di tengah** | idem | **228 / 196 ms** | sekitar 98.000 |
| Q3 author long-tail (50 artikel) | `Index Scan articles_author_created_at_id_idx` | 0,30 / 0,05 ms | 204 |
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

## Prototipe perbaikan (belum diterapkan di aplikasi)

`scripts/explain-prototype.py` membandingkan strategi alternatif di SQL murni; hasil: `docs/evidence/07-prototype-strategies.txt`.

| Strategi | Ide | Hasil terbaik / terburuk pada matriks |
|---|---|---|
| `lateral` | author tanpa keyword: top-21 per `author_id` lewat `LATERAL`, lalu gabung dan potong 21 | Q2: **365 ms -> 0,1 ms**, 154.359 -> 57 buffer |
| `window` | saring keyword hanya pada 5.000 baris terbaru (per author lewat `LATERAL`) | biaya terbatas sekitar 10 ms (sekitar 15.000 buffer); cukup untuk kata dengan DF >= sekitar 0,4%; kata umum + author besar: 1.152 -> **8,8 ms** |
| `gin` | paksa jalur GIN (`CTE MATERIALIZED`), urutkan hasilnya | kata langka: `xavimura` 2.380 -> **0,1 ms**, `xorimax` 2.271 -> **9,3 ms**, `qaldenor` 1.347 -> 5,9 ms; **kata umum: 2.262-2.462 ms (jebakan)** |

Hanya gabungan yang masuk akal: coba `window` dulu (bukan jebakan untuk kata umum dan berhenti cepat), dan bila hasilnya kurang dari 21 baris
jalankan `gin` (biayanya sebanding dengan jumlah cocok, kecil untuk kata yang gagal lolos jendela). `lateral` menggantikan `IN (subquery)` untuk filter author.
Prototipe belum menyentuh kode produk. Keputusan penerapannya menunggu persetujuan user.

## Batasan bukti

- Satu mesin, CPU `powersave`, Postgres tanpa penyetelan; waktu absolut bukan klaim kinerja produksi.
- "Dingin" hanya untuk `shared_buffers` (lihat atas).
- Teks sintetis: distribusi kata Zipf dan frekuensi token terkendali, tetapi bukan korpus nyata; kemiripan dengan data produksi tidak diklaim.
- Matriks memakai kata tunggal. Query multi-kata (AND) tidak diukur di sini.
