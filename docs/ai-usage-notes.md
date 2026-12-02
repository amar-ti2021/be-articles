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
