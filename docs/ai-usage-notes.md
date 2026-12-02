# Catatan penggunaan AI (bahan README)

Dokumen assessment mewajibkan transparansi pemakaian AI dan SATU kegagalan AI yang nyata (prompt/kutipan,
jawaban AI, bukti salahnya, dan tindakan penggantinya). Catatan ini dikumpulkan saat kejadian, bukan direkonstruksi.

## Pemakaian

- Eksplorasi ide dan perbandingan opsi (Postgres FTS vs search engine, pagination, cache).
- Penulisan kode awal dan test, dengan keputusan desain diambil user satu per satu (lihat `docs/decisions.md`).
- Verifikasi perilaku FTS pada Postgres sungguhan (container sementara, lalu instance Compose proyek).

## Kandidat kegagalan AI nyata #1: klaim keliru soal kata umum dan sort

**Jawaban AI (sesi desain, perbandingan FTS vs search engine):** "Titik lemahnya. Indeks GIN tidak mengembalikan hasil
berurutan. Kata umum (jutaan cocok) memaksa sort besar, sedangkan kata langka membuat scan lewat indeks `created_at`
terlalu lama."

**Koreksi user:** "menurutku kata umum tidak selalu memaksa postgre melakukan sort besar. itu tergantung pada query,
indeks dan distribusi data. planner bisa pakai indeks urutan dan berhenti setelah menemukan cukup artikel yang cocok,
benar kan?"

**Yang benar:** planner dapat menelusuri indeks `created_at DESC` dan berhenti setelah `LIMIT` baris cocok; untuk kata
umum itu justru kasus baik. Risiko sebenarnya ada pada estimasi yang meleset, kata langka atau tidak ada yang cocok,
dan sebaran cocok yang mengumpul. AI mengakui klaim terlalu kuat dan mengusulkan matriks uji selektivitas.

**Bukti (langkah 6, 1.000.000 artikel, `docs/query-plans.md` dan `docs/evidence/07-baseline-matrix.md`):** koreksi user terbukti benar,
dan separuh klaim AI yang lain ternyata benar tetapi dengan alasan yang berbeda.

| Kata | Dokumen cocok | Waktu (hangat) | Buffer | Plan |
|---|---:|---:|---:|---|
| `yang` | 679.201 (68%) | 0,1 ms | 146 | `Index Scan` pada `created_at`, berhenti di 21 cocok |
| `xorvanik` | 100.000 (10%) | 0,6 ms | 902 | idem |
| `xavimura` | 10 | 2.483 ms | 2.980.083 | idem, tetapi memindai seluruh indeks |
| `zxqvium` | 0 | 2.496 ms | 2.980.053 | idem |
| `xorimax` (1%, hanya di 10% waktu tertua) | 10.000 | 2.266 ms | 2.868.426 | idem |

Jadi "kata umum memaksa sort besar" salah: kata umum adalah kasus tercepat. "Kata langka membuat scan indeks `created_at` terlalu lama" benar,
tetapi penyebabnya bukan jumlah cocok semata: statistik tsvector hanya mengenal 1000 kata tersering dan menganggap kata lain berfrekuensi
sekitar 0,5-1%, serta mengasumsikan sebaran waktu seragam. Kata yang cocok di kurang dari 21 artikel, atau yang cocoknya menumpuk di waktu lama, tidak
pernah memenuhi `LIMIT`. Perbedaan frekuensi yang sama (1%) memberi hasil 0,3 ms (`qrelundo`, 14 hari terakhir) sampai 2.266 ms (`xorimax`, waktu tertua).

**Tindakan pengganti:** AI mengakui klaim terlalu kuat, mengukur matriks pada data nyata, memprototipkan strategi jendela terbatas dengan cadangan GIN
(`docs/evidence/07-prototype-strategies.txt`), dan setelah disetujui user menerapkannya. Kasus terburuk dari 85 kombinasi turun dari 2.582 ms ke 79 ms,
dengan id hasil identik pada 135 pemeriksaan di data 1.000.000 artikel (`docs/evidence/08-*`, `docs/query-plans.md`). Sembilan kombinasi justru melambat 8-18 ms; itu dicatat, bukan disembunyikan.

## Kandidat kegagalan AI nyata #2: test yang ditulis AI tidak mendeteksi kode yang rusak

**Yang terjadi:** pada langkah 3, AI menulis integration test untuk urutan "terbaru dulu dengan tie-breaker id" dan
pagination keyset pada data dengan `created_at` kembar. Semua test lolos pada percobaan pertama.

**Bukti bahwa test-nya lemah:** AI menjalankan uji mutasi (menghapus tie-breaker `id` dari `ORDER BY`). Hasilnya: **tidak
ada satu pun test yang gagal** (`docs/evidence/04-mutation-check.txt`, M1 percobaan 1). Penyebabnya, indeks
`(created_at DESC, id DESC)` kebetulan mengurutkan data kembar dengan benar, jadi kode yang salah tetap lolos.

**Yang dilakukan:** menambah `TestOrderingAndKeysetDoNotDependOnPlanner`, yang mematikan semua jalur indeks (seqscan +
sort) sehingga urutan tidak bisa bergantung pada indeks. Setelah itu mutasi M1 digagalkan oleh test tersebut. Satu mutasi
lain (M3) awalnya tidak terpasang karena pola `sed` yang salah; itu kesalahan skrip, bukan kelemahan test, dan diulang.
