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

**Bukti yang masih harus dilampirkan:** EXPLAIN (ANALYZE, BUFFERS) pada seed >= 1.000.000 artikel untuk kata sangat
umum, menengah, langka, dan tidak ada yang cocok (langkah 6). Tanpa plan itu, kandidat ini belum lengkap.

## Kandidat kegagalan AI nyata #2: test yang ditulis AI tidak mendeteksi kode yang rusak

**Yang terjadi:** pada langkah 3, AI menulis integration test untuk urutan "terbaru dulu dengan tie-breaker id" dan
pagination keyset pada data dengan `created_at` kembar. Semua test lolos pada percobaan pertama.

**Bukti bahwa test-nya lemah:** AI menjalankan uji mutasi (menghapus tie-breaker `id` dari `ORDER BY`). Hasilnya: **tidak
ada satu pun test yang gagal** (`docs/evidence/04-mutation-check.txt`, M1 percobaan 1). Penyebabnya, indeks
`(created_at DESC, id DESC)` kebetulan mengurutkan data kembar dengan benar, jadi kode yang salah tetap lolos.

**Yang dilakukan:** menambah `TestOrderingAndKeysetDoNotDependOnPlanner`, yang mematikan semua jalur indeks (seqscan +
sort) sehingga urutan tidak bisa bergantung pada indeks. Setelah itu mutasi M1 digagalkan oleh test tersebut. Satu mutasi
lain (M3) awalnya tidak terpasang karena pola `sed` yang salah; itu kesalahan skrip, bukan kelemahan test, dan diulang.
