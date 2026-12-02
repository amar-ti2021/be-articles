# Matriks selektivitas keyword — SEBELUM → SESUDAH

Waktu eksekusi run ke-3 (hangat), dalam ms: query lama (`07-baseline-matrix.md`) → alur baru (`08-after-matrix.jsonl`). Untuk alur baru, waktu adalah
JUMLAH semua statement yang dijalankan aplikasi pada kombinasi itu (jendela, lalu probe, lalu GIN bila perlu), dan kurung memuat jalurnya.
Jumlah baris yang dikembalikan sama pada seluruh 85 kombinasi; daftar id halaman 1 dan 2 identik pada 135 pemeriksaan (`08-crosscheck-1m.txt`).

| kata | DF | tanpa author | author besar | p50 | p5000 |
|---|---:|---|---|---|---|
| `yang` | 679201 | 0.1 → **0.1** ms (jendela) | 1092.3 → **9.3** ms (jendela) | 0.2 → **0.2** ms (jendela) | 14.8 → **9.5** ms (jendela) |
| `the` | 397326 | 0.2 → **0.2** ms (jendela) | 1058.4 → **8.5** ms (jendela) | 0.2 → **0.1** ms (jendela) | 15.1 → **9.0** ms (jendela) |
| `aplikasi` | 113471 | 0.8 → **0.3** ms (jendela) | 1017.1 → **8.9** ms (jendela) | 0.1 → **0.2** ms (jendela-habis) | 13.6 → **9.6** ms (jendela) |
| `pemerintah` | 46662 | 0.8 → **0.6** ms (jendela) | 1026.1 → **10.3** ms (jendela) | 0.2 → **0.2** ms (jendela-habis) | 13.6 → **11.9** ms (jendela) |
| `jakarta` | 21180 | 4.1 → **2.6** ms (jendela) | 1004.7 → **11.1** ms (jendela) | 0.1 → **0.2** ms (jendela-habis) | 14.0 → **11.6** ms (jendela) |
| `government` | 20279 | 2.2 → **2.4** ms (jendela) | 1009.3 → **10.8** ms (jendela) | 0.1 → **0.2** ms (jendela-habis) | 13.5 → **11.5** ms (jendela) |
| `xorvanik` | 100000 | 0.6 → **0.6** ms (jendela) | 1008.8 → **9.3** ms (jendela) | 0.2 → **0.3** ms (jendela-habis) | 13.7 → **9.5** ms (jendela) |
| `qeltrasi` | 10000 | 4.7 → **4.5** ms (jendela) | 1028.7 → **14.1** ms (jendela) | 0.1 → **0.2** ms (jendela-habis) | 13.2 → **15.2** ms (jendela) |
| `quendoral` | 1000 | 29.7 → **12.5** ms (gin) | 1011.7 → **57.6** ms (gin) | 0.1 → **0.2** ms (jendela-habis) | 13.3 → **24.3** ms (gin) |
| `xavimura` | 10 | 2482.5 → **11.0** ms (gin) | 983.9 → **53.4** ms (gin) | 0.2 → **0.2** ms (jendela-habis) | 13.1 → **24.8** ms (gin) |
| `qrelundo` | 10000 | 0.3 → **0.3** ms (jendela) | 1080.1 → **9.3** ms (jendela) | 0.2 → **0.2** ms (jendela-habis) | 13.1 → **9.5** ms (jendela) |
| `xorimax` | 10000 | 2266.3 → **18.6** ms (gin) | 1073.1 → **60.0** ms (gin) | 0.1 → **0.2** ms (jendela-habis) | 13.2 → **21.2** ms (jendela) |
| `qaldenor` | 10000 | 1456.6 → **17.6** ms (gin) | 1054.3 → **63.2** ms (gin) | 0.2 → **0.3** ms (jendela-habis) | 13.8 → **16.0** ms (jendela) |
| `xelitrun` | 10000 | 1.3 → **0.8** ms (jendela) | 1079.1 → **10.7** ms (jendela) | 0.1 → **0.2** ms (jendela-habis) | 13.2 → **11.9** ms (jendela) |
| `xandikor` | 10 | 2329.3 → **10.9** ms (gin) | 1101.8 → **52.2** ms (gin) | 0.1 → **0.3** ms (jendela-habis) | 14.2 → **24.4** ms (gin) |
| `qmerlika` | 10 | 2574.9 → **11.0** ms (gin) | 1091.5 → **51.4** ms (gin) | 0.1 → **0.2** ms (jendela-habis) | 13.3 → **25.2** ms (gin) |
| `qrindavo` | 15000 | 10.5 → **28.3** ms (gin) | 1007.9 → **10.4** ms (jendela) | 0.3 → **0.2** ms (jendela-habis) | 13.7 → **28.9** ms (gin) |
| `xastelor` | 7000 | 4.1 → **5.1** ms (jendela) | 1013.1 → **78.7** ms (gin) | 0.1 → **0.2** ms (jendela-habis) | 13.2 → **14.2** ms (jendela) |
| `xenolga` | 10 | 2582.5 → **11.2** ms (gin) | 1032.6 → **52.8** ms (gin) | 0.1 → **0.2** ms (jendela-habis) | 13.6 → **24.8** ms (gin) |
| `qbiratem` | 100 | 659.2 → **11.6** ms (gin) | 1068.7 → **54.5** ms (gin) | 0.1 → **0.2** ms (jendela-habis) | 13.9 → **25.4** ms (gin) |
| `qlimerak` | 2000 | 67.7 → **12.6** ms (gin) | 1096.8 → **60.0** ms (gin) | 0.2 → **0.2** ms (jendela-habis) | 14.7 → **9.3** ms (jendela) |
| `zxqvium` | 0 | 2495.5 → **10.4** ms (gin) | — | — | — |

Terburuk: 2582 ms (xenolga, none) → 79 ms (xastelor, big).
Median seluruh kombinasi: 13.6 ms → 9.6 ms. Persentil ke-90: 1097 ms → 52 ms.
Kombinasi di atas 100 ms: 29 → 0 dari 85.
