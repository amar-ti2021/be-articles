# Matriks selektivitas keyword — BASELINE (query aplikasi saat ini)

Setiap sel: waktu eksekusi run ke-3 (hangat) · buffer (hit+read, node teratas) · jumlah baris yang dikembalikan (batas 21 = limit 20 + 1).
Semua run ada di `07-baseline-matrix.jsonl`. 1.000.000 artikel; 'author besar' = 'Redaksi Nusantara' (300.000 artikel, ditambah satu author senama berartikel 40);
p50 = 'Probe 50 Artikel'; p5000 = 'Probe 5000 Artikel'. DF = jumlah artikel yang mengandung kata (dihitung di database; sama dengan manifest untuk token buatan).

| kata | DF | profil | tanpa author | author besar | p50 | p5000 |
|---|---:|---|---|---|---|---|
| `yang` | 679201 | kata alami (Indonesia/Inggris) | 0.1 ms · 146 buf · 21 baris | 1092.3 ms · 991463 buf · 21 baris | 0.2 ms · 204 buf · 21 baris | 14.8 ms · 19781 buf · 21 baris |
| `the` | 397326 | kata alami (Indonesia/Inggris) | 0.2 ms · 228 buf · 21 baris | 1058.4 ms · 991463 buf · 21 baris | 0.2 ms · 204 buf · 21 baris | 15.1 ms · 19781 buf · 21 baris |
| `aplikasi` | 113471 | kata alami (Indonesia/Inggris) | 0.8 ms · 522 buf · 21 baris | 1017.1 ms · 991463 buf · 21 baris | 0.1 ms · 204 buf · 4 baris | 13.6 ms · 19781 buf · 21 baris |
| `pemerintah` | 46662 | kata alami (Indonesia/Inggris) | 0.8 ms · 961 buf · 21 baris | 1026.1 ms · 991463 buf · 21 baris | 0.2 ms · 204 buf · 4 baris | 13.6 ms · 19781 buf · 21 baris |
| `jakarta` | 21180 | kata alami (Indonesia/Inggris) | 4.1 ms · 2698 buf · 21 baris | 1004.7 ms · 991463 buf · 21 baris | 0.1 ms · 204 buf · 0 baris | 14.0 ms · 19781 buf · 21 baris |
| `government` | 20279 | kata alami (Indonesia/Inggris) | 2.2 ms · 3465 buf · 21 baris | 1009.3 ms · 991463 buf · 21 baris | 0.1 ms · 204 buf · 0 baris | 13.5 ms · 19781 buf · 21 baris |
| `xorvanik` | 100000 | 10% artikel, seragam | 0.6 ms · 902 buf · 21 baris | 1008.8 ms · 991463 buf · 21 baris | 0.2 ms · 204 buf · 4 baris | 13.7 ms · 19781 buf · 21 baris |
| `qeltrasi` | 10000 | 1% artikel, seragam | 4.7 ms · 7039 buf · 21 baris | 1028.7 ms · 991463 buf · 21 baris | 0.1 ms · 204 buf · 1 baris | 13.2 ms · 19781 buf · 21 baris |
| `quendoral` | 1000 | 0,1% artikel, seragam | 29.7 ms · 49647 buf · 21 baris | 1011.7 ms · 991463 buf · 21 baris | 0.1 ms · 204 buf · 0 baris | 13.3 ms · 19781 buf · 3 baris |
| `xavimura` | 10 | tepat 10 artikel, seragam | 2482.5 ms · 2980083 buf · 10 baris | 983.9 ms · 991463 buf · 1 baris | 0.2 ms · 204 buf · 0 baris | 13.1 ms · 19781 buf · 0 baris |
| `qrelundo` | 10000 | 1% artikel, seluruhnya di 14 hari terakhir | 0.3 ms · 443 buf · 21 baris | 1080.1 ms · 991463 buf · 21 baris | 0.2 ms · 204 buf · 0 baris | 13.1 ms · 19781 buf · 21 baris |
| `xorimax` | 10000 | 1% artikel, seluruhnya di 10% waktu tertua | 2266.3 ms · 2868426 buf · 21 baris | 1073.1 ms · 991463 buf · 21 baris | 0.1 ms · 204 buf · 0 baris | 13.2 ms · 19781 buf · 21 baris |
| `qaldenor` | 10000 | 1% artikel, satu ledakan 10 hari (hari ke-395 s.d. 405) | 1456.6 ms · 1708686 buf · 21 baris | 1054.3 ms · 991463 buf · 21 baris | 0.2 ms · 204 buf · 0 baris | 13.8 ms · 19781 buf · 21 baris |
| `xelitrun` | 10000 | 1% artikel, tren naik (peluang ~ waktu^3) | 1.3 ms · 1346 buf · 21 baris | 1079.1 ms · 991463 buf · 21 baris | 0.1 ms · 204 buf · 0 baris | 13.2 ms · 19781 buf · 21 baris |
| `xandikor` | 10 | tepat 10 artikel, seluruhnya di 5% waktu tertua | 2329.3 ms · 2980083 buf · 10 baris | 1101.8 ms · 991463 buf · 5 baris | 0.1 ms · 204 buf · 0 baris | 14.2 ms · 19781 buf · 0 baris |
| `qmerlika` | 10 | tepat 10 artikel, seluruhnya di 1 hari terakhir | 2574.9 ms · 2980083 buf · 10 baris | 1091.5 ms · 991463 buf · 0 baris | 0.1 ms · 204 buf · 0 baris | 13.3 ms · 19781 buf · 0 baris |
| `qrindavo` | 15000 | 5% artikel author besar, tidak ada di author lain | 10.5 ms · 16935 buf · 21 baris | 1007.9 ms · 991463 buf · 21 baris | 0.3 ms · 204 buf · 0 baris | 13.7 ms · 19781 buf · 0 baris |
| `xastelor` | 7000 | 1% artikel di luar author besar, tidak pernah di author besar | 4.1 ms · 6472 buf · 21 baris | 1013.1 ms · 991463 buf · 0 baris | 0.1 ms · 204 buf · 1 baris | 13.2 ms · 19781 buf · 21 baris |
| `xenolga` | 10 | tepat 10 artikel, hanya di author besar | 2582.5 ms · 2980083 buf · 10 baris | 1032.6 ms · 991463 buf · 10 baris | 0.1 ms · 204 buf · 0 baris | 13.6 ms · 19781 buf · 0 baris |
| `qbiratem` | 100 | 20% artikel author 500-artikel, hanya di sana | 659.2 ms · 780288 buf · 21 baris | 1068.7 ms · 991463 buf · 0 baris | 0.1 ms · 204 buf · 0 baris | 13.9 ms · 19781 buf · 0 baris |
| `qlimerak` | 2000 | 40% artikel author 5000-artikel, hanya di sana | 67.7 ms · 106473 buf · 21 baris | 1096.8 ms · 991463 buf · 0 baris | 0.2 ms · 204 buf · 0 baris | 14.7 ms · 19781 buf · 21 baris |
| `zxqvium` | 0 | tidak pernah ada | 2495.5 ms · 2980053 buf · 0 baris | — | — | — |
