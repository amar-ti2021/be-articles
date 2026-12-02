# Percobaan lanjutan setelah perbaikan query (langkah 6)

Tiga percobaan atas permintaan user: (1) kata umum yang hanya muncul di artikel lama, (2) keyword multi-kata campuran, (3) lonjakan HTTP dengan
cache aktif dan nonaktif untuk permintaan identik dan beragam. Semua angka adalah hasil pengukuran pada `article_bench` (1.000.000 artikel) atau
turunannya; **hasil yang buruk dicantumkan apa adanya**. Satu mesin (laptop, CPU `powersave`, Postgres bawaan), klien dan server pada mesin yang sama:
bandingkan antarkolom di dalam dokumen ini, jangan mengutip waktu absolutnya sebagai kinerja produksi.

Ringkasan: percobaan 2 sebagian besar mendukung perbaikan sebelumnya (tetapi 13 dari 48 kombinasi melambat) dan percobaan 3 menunjukkan cache sangat membantu untuk permintaan berulang dan sedikit untuk himpunan melebihi kapasitas. **Percobaan 1 mengungkap kelemahan nyata**, dan percobaan lanjutan menemukan kelemahan kedua
(nama yang dipakai banyak author). Keduanya belum diperbaiki; opsinya di bagian akhir menunggu keputusan user.

## 1. Kata umum yang hanya muncul di artikel lama: HASIL BURUK

Bahan: `scripts/old-common-bench.sh` membuat `article_bench_old` (salinan `article_bench`, yang sendiri tidak diubah) lalu menambahkan tiga kata ke body artikel lama.
Jumlah dokumen diukur setelahnya, dan tidak satu pun kata ada di 5.000 artikel terbaru:

| Kata | Dokumen cocok (terukur) | Di 5.000 artikel terbaru | Kemunculan terbaru |
|---|---:|---:|---|
| `xlamaran` | 99.752 (10%) | 0 | 2026-04-01 |
| `xlamasangat` | 200.126 (20%) | 0 | 2026-01-20 |
| `qlamasedang` | 10.170 (1%) | 0 | 2025-11-12 |

Hasil (run 3, hangat; `docs/evidence/10-old-common.{md,jsonl}`). Run 1 dingin karena database baru dibuat, sehingga run 1 query lama sampai 12,4 detik dan tidak dipakai untuk perbandingan:

| keyword | author | query lama | alur baru | jalur baru | id halaman 1/2 |
|---|---|---:|---:|---|---|
| `xlamaran` (10%) | tanpa | 1.246 ms | **6.684 ms** | GIN | identik |
| `xlamaran` | besar | 2.527 ms | 1.319 ms | GIN | identik |
| `xlamasangat` (20%) | tanpa | 1.594 ms | **2.952 ms** | GIN | identik |
| `xlamasangat` | besar | 1.262 ms | 1.428 ms | GIN | identik |
| `qlamasedang` (1%) | tanpa | 2.018 ms | **22 ms** | GIN | identik |
| `qlamasedang` | besar | 1.227 ms | 78 ms | GIN | identik |
| `xlamaran yang` (multi-kata) | tanpa | 1.341 ms | **2.838 ms** | GIN | identik |
| `xlamaran yang` | besar | 1.224 ms | 1.369 ms | GIN | identik |
| semua kata | p5000 | 14-16 ms | 16-22 ms | jendela | identik |

**Alur baru lebih lambat dari query lama untuk kata umum yang hanya ada di artikel lama**, 1,9x sampai 5,4x pada kasus tanpa author. Penyebabnya terukur:
jendela 5.000 baris tidak menemukan apa pun (10-12 ms), probe memastikan masih ada kandidat (0,7 ms), lalu GIN mengumpulkan seluruh 100-200 ribu cocok lewat
bitmap heap scan dengan 3.056.905 buffer (2,9-6,7 detik). Query lama hanya menyusuri indeks `created_at` melewati sekitar 500 ribu baris tanpa cocok (1,2-1,6 detik).
Kata 1% (`qlamasedang`) membaik karena cocoknya sedikit. Yang gagal adalah kata yang **banyak** cocok tetapi **tidak ada di jendela**.

Ini adalah batas yang sebelumnya saya tandai sebagai "teoretis, belum diukur" di `docs/query-plans.md` dan perkiraan saya waktu itu (sekitar 2,3 detik) **terlalu optimistis**: yang terukur 2,8-6,7 detik.
Jarak antara 1.246 dan 6.684 ms untuk kata dengan 10% dokumen dan 2.952 ms untuk kata 20% juga menunjukkan biaya GIN tidak monoton terhadap jumlah cocok pada data ini;
saya tidak menyelidiki penyebabnya.

## 2. Keyword multi-kata campuran

Dibangun persis seperti aplikasi (`buildTSQuery`: tiap kata Indonesia ATAU Inggris, antar kata AND, kata tanpa lexeme dibuang). 16 keyword x 3 author
(`docs/evidence/09-multiterm.{md,jsonl}`); campuran: dua kata umum, umum+EN, ID+EN, umum+langka, dua langka tak beririsan, tiga kata, kata dengan sebaran waktu berbeda, emoji.

- **Kebenaran: 82 dari 82 halaman (halaman 1 dan 2) memberi id identik** dengan query lama.
- Kasus terburuk: query lama **2.612 ms** (`xavimura yang`, tanpa author, 2,98 juta buffer); alur baru **65 ms**.
- Alur baru lebih cepat lebih dari 3 ms di 26 dari 48 kombinasi, dan **lebih lambat lebih dari 3 ms di 13**. Terbesar: +16 ms (`xorvanik qeltrasi`/p5000: 13,5 menjadi 29,8 ms),
  +14 ms (`xavimura yang`/p5000), +14 ms (`pemerintah government`/p5000), +14 ms (`jakarta bandung`/p5000). Kasus tanpa author yang melambat: `xavimura xenolga` 0,0 menjadi 11,3 ms,
  `xorvanik qeltrasi quendoral` 1,3 menjadi 12,2 ms, `jakarta bandung` 4,7 menjadi 15,8 ms. Pada kasus-kasus itu planner lama sudah memilih GIN (kata gabungan jarang) sehingga
  jendela 10 ms hanya menambah biaya.
- Dengan author besar, query lama selalu sekitar 1.040-1.180 ms (991.463 buffer); alur baru 9-65 ms.
- Emoji: `yang 😀` berperilaku sama dengan `yang` (emoji dibuang), dan `😀` saja dijawab halaman kosong tanpa query.
- Kata gabungan yang kosong (`xavimura xenolga`, `xorvanik qeltrasi quendoral`: 0 cocok) tetap membayar jendela + probe + GIN (sekitar 11-12 ms tanpa author, 26-54 ms dengan author besar).

## 3. Lonjakan HTTP, cache hidup vs mati

Alat: `cmd/burst` (64 klien serentak, 12 detik per run), `scripts/burst-suite.py` (proses API baru tiap run, cache kosong; pemanasan 12 detik dibuang). Cache hidup = bawaan
(TTL 5 detik, 512 entri). "xact DB/req" = selisih `xact_commit` database dibagi jumlah permintaan (pool autocommit, jadi sebanding dengan jumlah statement;
counter statistik Postgres tertunda, sehingga angkanya perkiraan, mis. 0,92 untuk satu query per permintaan). Data mentah: `docs/evidence/11-burst*.{jsonl,txt}`.

**Jumlah URL beragam**: nama nominal "200" dan "5.000" ternyata hanya **149** dan **2.591** kunci cache berbeda (banyak nomor menghasilkan URL yang sama). Tabel memakai angka terukur.
Kapasitas cache 512 entri.

| Skenario | Cache | Permintaan | rps | p50 ms | p99 ms | max ms | xact DB/req | RSS puncak |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| identik, murah (`limit=20`) | mati | 56.252 | 4.684 | 13,6 | 19,9 | 62,7 | 0,92 | 28 MB |
| | hidup | 476.334 | 39.691 | 1,0 | 7,1 | 27,1 | 0 | 23 MB |
| identik, kata langka `xavimura` | mati | 2.578 | 212 | 298 | 377 | 408 | 3,83 | 26 MB |
| | hidup | 505.616 | 42.126 | 1,0 | 6,8 | 33,7 | 0 | 25 MB |
| identik, `xorvanik` + author besar | mati | 3.450 | 281 | 226 | 263 | 306 | 2,00 | 26 MB |
| | hidup | 473.582 | 39.458 | 1,0 | 7,1 | 29,9 | 0 | 23 MB |
| beragam, 149 kunci (muat di cache) | mati | 2.341 | 182 | 271 | 997 | 1.642 | 2,19 | 29 MB |
| | hidup | 362.675 | 29.172 | 1,0 | 8,8 | 1.233 | 0,003 | 37 MB |
| beragam, 2.591 kunci seragam (melebihi kapasitas) | mati | 2.334 | 186 | 281 | 995 | 2.113 | 2,33 | 28 MB |
| | hidup | 3.495 | 271 | 114 | 952 | 4.644 | 1,37 | 63 MB |
| beragam, 2.591 kunci Zipf | mati | 556 | 38 | 1.283 | 3.655 | 3.956 | 2,80 | 27 MB |
| | hidup | 10.882 | 852 | 0,4 | 891 | 2.214 | 0,39 | 62 MB |

Semua status 200, 0 galat klien pada seluruh run.

- **Identik:** cache hidup menyajikan 40.000 rps dan nyaris tanpa query ke database. Di tiap run hanya **3 MISS** untuk ratusan ribu permintaan (satu per kedaluwarsa TTL 5 detik; 12 detik berarti
  tiga kali) dan **181 SHARED** (permintaan yang menunggu pemuat singleflight), jadi singleflight bekerja pada kedaluwarsa dan tidak ada badai query. Cache mati: 212-281 rps untuk query berat, dibatasi pool 8 koneksi.
- **Beragam, himpunan kecil (149 kunci):** hit rate 99,4% (360.574 HIT dari 362.675), tetapi **max 1.233 ms**: pengisian awal 149 kunci serentak mengantre di pool 8 koneksi.
- **Beragam, melebihi kapasitas (2.591 kunci seragam):** manfaat cache kecil. Diulang total 4 run per mode (angka tabel adalah run pertama; ulangan di `11-burst-repeat-5000-seragam.jsonl`):
  rps mati 167-214 vs hidup 220-279 (sekitar +30-50%), p50 mati 211-310 vs hidup 109-133 ms, **p99 sama sekitar 0,9-1,1 detik**. **Latensi maksimum cenderung lebih buruk dengan cache hidup**
  (2,9-4,6 detik vs 2,1-3,8 detik mati; pada keempat run nilai hidup tidak lebih rendah dari median nilai mati). Empat run tidak cukup untuk memastikan penyebabnya; dugaan saya (permintaan yang menunggu pemuat singleflight
  ikut menunggu query lambat) **tidak diukur**. Hit rate sekitar 44%, lebih tinggi dari rasio kapasitas karena generator menghasilkan banyak URL sederhana yang sama.
- **Zipf:** cache hidup 852 rps vs 38 rps, tetapi p99 tetap 891 ms dan max 2,2 detik karena permintaan yang MISS tetap lambat. Rendahnya 38 rps pada cache mati **bukan sifat umum**: URL teratas
  generator (`author=Budi Santoso&query=xorimax`, peringkat 0) memakan 285-360 ms dan paling sering dipilih, sehingga ia menahan pool. Ini kebetulan data uji, tetapi sekaligus kasus nyata (lihat 4).
- **Memori:** RSS puncak proses API 23-37 MB dengan himpunan kecil dan **59-63 MB** pada kunci melebihi kapasitas (cache penuh 512 entri). Ini ukuran RSS pertama dengan cache terisi penuh pada beban beragam;
  ukuran isi respons di data uji kecil (21 artikel), bukan kasus 1 MiB per entri.

## 4. Kelemahan kedua yang ditemukan: nama yang dipakai banyak author

Nama "Budi Santoso" ternyata dipakai oleh **246 author** (9.766 artikel), bukan 12 seperti saya tulis di `docs/query-plans.md`: kelompok yang disengaja ditambah nama acak dari ekor panjang yang kebetulan sama.
`docs/evidence/11-burst-urls.txt`:

| keyword, author=Budi Santoso | query lama | alur baru | jalur |
|---|---:|---:|---|
| `xorimax` | 65-72 ms | **338-345 ms** | jendela 77 + probe 5 + GIN 257 |
| `yang quendoral` | 58-64 ms | **84-86 ms** | jendela 73 + probe 5 + GIN 7 |
| `yang` | 20 ms | **64-67 ms** | jendela |

Id identik pada semua pemeriksaan, tetapi alur baru 3-5x lebih lambat: jendela per author (LATERAL) membaca hingga 5.000 baris untuk setiap `author_id` senama (246 author), lalu menggabungkannya.
Dokumen `docs/query-plans.md` memuat "paling banyak 15 author senama"; itu salah untuk data ini dan sudah dikoreksi di sana.

## Opsi (belum diterapkan; menunggu keputusan user)

Dua kelemahan, satu akar yang sama: jendela dan GIN dipilih tanpa tahu biayanya. Opsi di bawah adalah usulan; **tidak ada yang diukur**.

1. **Terima dan dokumentasikan.** Kasus terburuk tetap di bawah 7 detik (kata 10% hanya di artikel lama), 65 ms untuk semua kombinasi di data uji awal, dan nama dengan ratusan author senama 3-5x lebih lambat dari query lama.
2. **Jendela adaptif:** bila jendela 5.000 kosong, perlebar bertahap (mis. 50 ribu, 500 ribu) dengan penelusuran terurut sebelum GIN. Batas biaya = baris yang dilewati (sekitar 1,2-1,6 detik untuk kasus 10-20% di atas), jauh di bawah 6,7 detik GIN.
   Perlu diukur, dan tidak membantu kata langka yang cocoknya di luar semua jendela.
3. **Batasi jendela per author dari total, bukan per `author_id`:** membaca `limit`-teratas per author tetapi jendela keyword dipotong total (mis. 5.000 untuk gabungan, bukan 5.000 x 246).
   Mengurangi biaya nama dengan banyak author; perlu diukur dan diuji kesetaraannya.
4. **Kembali ke query lama untuk keyword dan hanya memakai LATERAL untuk author tanpa keyword.** Menghilangkan kelemahan 1 dan 4, tetapi mengembalikan kasus 2,6 detik untuk kata langka.

Setiap opsi butuh pengukuran ulang pada `article_bench` dan `article_bench_old` dengan alat yang sudah ada (`explain-suite.py compare`, `burst-suite.py`).

## 5. Percobaan perbaikan tanpa mengganti query aplikasi

Atas permintaan user: coba perbaikan tanpa mengubah SQL aplikasi, (a) batasi jendela keyword 5.000 artikel gabungan semua author untuk nama dengan banyak author, (b) cari bagian
pekerjaan database yang paling mahal untuk kata yang banyak muncul, lalu bandingkan dengan query lama dan query sekarang. "Query lama" = SQL sebelum langkah 6; "sekarang" = alur `list.go` yang sudah di-commit.
Tidak ada kode aplikasi yang diubah; semua di `scripts/explain-*.py` dan satu parameter DSN.

### 5.1 Bagian paling mahal: perencana memilih Seq Scan

`EXPLAIN (ANALYZE, BUFFERS)` langkah GIN untuk `xlamaran` tanpa author (`article_bench_old`): **node `Seq Scan on articles` memakan 8.307 dari 8.361 ms** (3.056.758 buffer, 561 ribu dibaca dari disk),
bukan `Bitmap Index Scan` pada indeks GIN. Perencana memperkirakan 192.804 baris cocok (aktual 99.752) dan, dengan `random_page_cost = 4` (bawaan, asumsi disk putar) pada tabel yang
seluruhnya ada di cache, menilai bitmap heap scan lebih mahal. Jika Seq Scan dilarang (`enable_seqscan=off`) rencana yang sama dengan GIN selesai dalam 164-168 ms dengan 48.639 buffer.
Jadi biayanya bukan GIN itu sendiri, melainkan pilihan rencana (`docs/evidence/12-levers-gin-step.jsonl`).

Pengungkit yang dicoba hanya parameter sesi (bisa dipasang di DSN/pool): `enable_seqscan=off` (hanya diagnosis, tidak disarankan sebagai pengaturan tetap), `random_page_cost=1.1`, dan `work_mem=64MB`.
`work_mem` tidak memberi tambahan (164 vs 168 ms). `random_page_cost=1.1` memilih rencana yang sama dengan `enable_seqscan=off`.

### 5.2 Perbandingan selang-seling `random_page_cost` 4 (bawaan) vs 1,1 (alur penuh, run ke-3, tiga putaran, tiap putaran diselingi)

Putaran selang-seling dipakai karena pengukuran pertama (satu lever berurutan) berderau: RAM bebas mesin hanya 231 MB dan satu run `xlamaran` author besar bawaan sempat 10-11 detik
lalu 1,4 detik pada putaran berikutnya. Semua putaran ditampilkan, bukan yang terbaik.

`article_bench_old`, kata umum hanya di artikel lama (ms; query lama dari bagian 1, diukur pada waktu lain):

| keyword, author | query lama | sekarang (3 putaran) | `random_page_cost=1,1` (3 putaran) |
|---|---:|---|---|
| `xlamaran`, tanpa | 1.246 | 7.703 / 7.990 / 8.150 | **169 / 178 / 177** |
| `xlamasangat`, tanpa | 1.594 | 7.564 / 3.303 / 2.834 | **617 / 320 / 255** |
| `xlamaran yang`, tanpa | 1.341 | 2.879 / 2.763 / 2.809 | **163 / 161 / 161** |
| `qlamasedang` (1%), tanpa | 2.018 | 22 / 26 / 21 | 28 / 23 / 22 |
| `xlamaran`, author besar | 2.527 | 10.202 / 1.733 / 1.378 | 2.452 / 1.676 / 1.370 |
| `xlamasangat`, author besar | 1.262 | 1.381 / 1.362 / 1.331 | 1.206 / 1.299 / 1.474 |
| `xlamaran yang`, author besar | 1.224 | 1.385 / 1.384 / 1.368 | 1.248 / 1.250 / 1.261 |
| semua kata, p5000 | 14-16 | 15-26 | 15-30 |

**Tidak membaik: kata umum hanya di artikel lama dengan author besar tetap 1,2-1,5 detik** (setara query lama, bukan lebih baik; rencananya adalah bitmap pada indeks author, 1,02 juta buffer).
Saya tidak menemukan pengungkit sesi yang mengubahnya.

Matriks `article_bench` (8 keyword x 4 author + 3 tanpa keyword = 35 kasus, `docs/evidence/12-session-levers-matrix.jsonl`): **0 kasus lebih lambat** (ambang: lebih dari 3 ms dan 10%), 8 lebih cepat, 27 setara.
Delapan yang membaik semuanya "Budi Santoso" (246 author): mis. `xorimax` 329-359 menjadi 39 ms, `yang` 60 menjadi 16 ms. Maksimum seluruh matriks: 359 ms (bawaan) vs 74 ms.

HTTP end-to-end, API asli dengan `&random_page_cost=1.1` di DSN, cache mati, `article_bench_old` (detik, tiga permintaan berurutan; `12-http-rpc.txt`):

| URL | bawaan | rpc 1,1 |
|---|---|---|
| `query=xlamaran` | 8,3 / 8,0 / 7,8 | 0,38 / 0,21 / 0,18 |
| `query=xlamasangat` | 8,2 / 7,8 / 8,0 | 0,82 / 0,31 / 0,30 |
| `query=xlamaran yang` | 8,0 / 8,1 / 8,4 | 0,20 / 0,17 / 0,17 |
| author besar + `xlamaran` | 6,4 / 1,8 / 1,4 | 1,9 / 1,3 / 1,3 |
| `Budi Santoso` + `xorimax` | 0,62 / 0,34 / 0,33 | 0,12 / 0,07 / 0,07 |

Catatan: angka HTTP bawaan untuk `xlamasangat` (8 detik) lebih buruk daripada alur SQL yang sama (2,8-7,6 detik); keduanya memuat derau cache/disk yang tidak saya pisahkan.

### 5.3 Jendela 5.000 gabungan untuk nama dengan banyak author

Prototipe (`scripts/explain-author-window.py`) mengambil `(id, created_at)` sempit dari indeks, memotong gabungan semua author senama ke 5.000, baru menggabung ke `articles` dan menyaring keyword.
Dua varian: `sempit` (LATERAL per author) dan `merge` (satu cabang `UNION ALL` per author_id; SQL dinamis, 246 cabang untuk "Budi Santoso", jadi hanya batas atas teoretis). Hanya LANGKAH JENDELA yang diukur;
jika jendela menghasilkan kurang dari `limit`, langkah probe dan GIN yang sama dengan sekarang tetap menyusul, sehingga **kasus fallback tidak berubah**. Id halaman 1 sama dengan query lama di semua kasus yang bisa dibandingkan.

Langkah jendela, "Budi Santoso" (246 author, 9.766 artikel), run ke-3, ms (`12-author-window-*.jsonl`):

| keyword | lama | sekarang bawaan | sekarang rpc 1,1 | sempit bawaan | sempit rpc 1,1 |
|---|---:|---:|---:|---:|---:|
| `yang` | 23 | 70 | 16 | 4,5 | 6,8 |
| `xorvanik` | 59 | 64 | 17 | 5,1 | 4,7 |
| `xorimax` (jendela tidak cukup, lanjut GIN) | 63 | 77 | 29 | 24 | 27 |

Tanpa pengaturan sesi, jendela gabungan memotong 70 menjadi 4,5 ms. **Dengan `random_page_cost=1,1` selisihnya mengecil menjadi sekitar 10 ms**, dan pada kasus yang jatuh ke GIN praktis nol.
Biayanya: mengganti SQL aplikasi (LATERAL sempit) atau SQL dinamis (merge), dan semantik probe perlu disesuaikan.

### Kesimpulan dan kekurangannya

Pilihan terbaik dari yang diukur: **`random_page_cost=1,1` pada koneksi aplikasi** (parameter DSN/pool, tanpa mengubah query). Ia memperbaiki kata umum yang hanya ada di artikel lama tanpa author
(sekitar 8 detik menjadi sekitar 0,17-0,3 detik, jauh di bawah query lama 1,2-1,6 detik) dan nama dengan banyak author, dengan 0 kasus lebih lambat di 35 kasus matriks. Jendela 5.000 gabungan tidak layak dikerjakan lebih dulu.

Kekurangan dan yang belum dibuktikan:
- **Kata umum lama + author besar tetap 1,2-1,5 detik** (setara query lama). Belum ada perbaikan.
- Pengaturan itu mengatakan kepada perencana bahwa akses acak murah (SSD atau data di cache). Pada disk putar atau data yang lebih besar dari RAM bisa memilih rencana yang lebih lambat. Mesin uji ini NVMe dan data muat di cache OS; produksi tidak saya ukur.
- Berlaku untuk seluruh query di koneksi itu (termasuk create/update), bukan hanya daftar. Yang saya ukur hanya alur daftar; test integrasi, smoke, dan burst belum dijalankan dengan pengaturan ini.
- Kasus kata langka dan jendela tidak cukup (GIN dengan author) sedikit lebih lambat dari query lama pada beberapa kombinasi sebagaimana bagian 2 dan 4; pengaturan ini tidak mengubah itu.
- Pengukuran berderau (RAM bebas rendah, satu mesin, klien dan server bersama); selisih puluhan persen tidak bermakna, selisih 10-50x (8 detik vs 0,17 detik) bermakna.
