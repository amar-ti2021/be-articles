# Batas pencarian teks: tersimpan, terindeks, dan dapat ditemukan

Bahan untuk README. Semua angka diukur pada instance proyek (PostgreSQL 17.11, Debian, collation `en_US.utf8`)
dan dikunci sebagai test di `internal/article/postgres/fts_limits_test.go`. Output mentah:
`docs/evidence/03-fts-limits-exploration.txt` dan `docs/evidence/03-fts-limits-test.log`.

## Tiga lapisan yang berbeda

| Lapisan | Arti | Jaminan |
|---|---|---|
| **Tersimpan** | Teks utuh ada di kolom `body` dan dikembalikan apa adanya oleh `GET` | Selalu, selama lolos validasi panjang (1-100.000 karakter). Diuji byte-identik, termasuk 100.000 emoji. |
| **Terindeks** | Ada lexeme yang berasal dari body di `search_tsv` | **Tidak dijamin.** Parser teks Postgres membuang token tertentu secara diam-diam (hanya `NOTICE`). `INSERT` tetap berhasil dan tidak ada error. |
| **Dapat ditemukan** | Query berisi kata itu cocok | Hanya jika terindeks, dan kata query diproses parser dan stemmer yang sama. Keterbatasan stemming ada di `docs/decisions.md`. |

Konsekuensinya: body yang berhasil disimpan belum tentu bisa dicari. Contoh terburuk yang diuji: body 100.000 emoji
tersimpan utuh, tetapi menyumbang **nol** lexeme. Artikelnya hanya bisa ditemukan lewat judul.

## Hasil per jenis isi

| Isi body | Tersimpan | Terindeks | Dapat ditemukan | Catatan |
|---|---|---|---|---|
| Teks biasa | ya | ya | ya | |
| Token 2046 byte | ya | ya | ya | Batas terbesar yang masih terindeks |
| Token 2047 byte atau lebih | ya | **tidak (token itu saja)** | tidak | Kata di sekitarnya tetap terindeks |
| Token multibyte 1023 karakter (2046 byte) | ya | ya | ya | Batasnya dalam **byte**, bukan karakter |
| Token multibyte 1024 karakter (2048 byte) | ya | **tidak (token itu saja)** | tidak | |
| Satu kata 100.000 karakter tanpa spasi | ya | **tidak** | tidak | Judul tetap terindeks |
| 100.000 emoji | ya | **tidak** | tidak | Judul tetap terindeks |
| 100.000 karakter tanda baca | ya | **tidak** | tidak | Judul tetap terindeks |
| `halo😀dunia kata😀 #tagar @pengguna` | ya | ya | `halo`, `dunia`, `kata`, `tagar`, `pengguna` ya; `😀` tidak | Emoji, `#`, dan `@` menjadi pemisah dan dibuang |
| `nomor 1️⃣ selesai` (keycap) | ya | ya | `1️⃣` (utuh) ya; `1` **tidak** | Keycap menjadi satu token dengan karakter gabungannya |
| Kata di posisi ke-20.001 | ya | ya | ya | Posisi dipotong ke 16383, lexeme tetap ada |
| 50.000 token unik CJK dalam 100.000 karakter | ya | ya (50.001 lexeme) | ya | Ukuran `tsvector` 632.786 byte mentah |

## Aturan dan batasnya

1. **Token:** token dengan panjang 2047 byte atau lebih tidak diindeks. Pesan Postgres menyebut "2047 characters",
   tetapi batas yang teramati adalah **byte**: 2046 byte masih terindeks, 2047 tidak, baik ASCII maupun multibyte.
   Hanya token itu yang hilang; judul dan kata lain dalam dokumen tetap terindeks.
2. **Judul selalu terindeks** meskipun body tidak: `search_tsv` dibangun dari `title || ' ' || body`.
3. **Emoji dan simbol** diperlakukan sebagai spasi (pemisah). Emoji tidak pernah bisa dicari. Emoji di antara huruf memisah
   kata (`halo😀dunia` menjadi `halo` dan `dunia`). Keycap (`1️⃣`) adalah satu token yang memuat karakter gabungan, jadi
   `1` biasa tidak menemukannya.
4. **Posisi:** posisi lexeme dipotong ke 16383, dan paling banyak 255 posisi disimpan per lexeme (teramati). Ini tidak
   berpengaruh pada pencarian kata yang dipilih (AND tanpa frasa). **Kalau pencarian frasa ditambahkan kelak,
   batas ini berlaku** dan frasa di posisi di atas 16383 tidak dapat dicocokkan secara andal.
5. **Ukuran `tsvector`:** kasus terburuk yang saya coba di dalam batas body (50.000 token unik CJK dalam 100.000
   karakter, dua konfigurasi diindeks) menghasilkan **632.786 byte** mentah dan semua tokennya terindeks. Ukuran tersimpan
   lebih kecil (405.293 byte) karena kompresi penyimpanan. Saya juga mencoba melampaui batas body: 104.026 token CJK/Hangul
   (208.051 karakter, dua kali batas body) menghasilkan `tsvector` **1.248.320 byte** mentah dan tetap berhasil tanpa error.
   Jadi batas "sekitar 1 MiB" Postgres **bukan** pada ukuran total `tsvector`; angka ini konsisten dengan batas pada area data
   lexeme (teks lexeme dan posisi), tetapi itu dugaan dari angka tersebut, belum saya verifikasi di kode sumber. Kesimpulan
   praktis yang terbukti: dengan batas body 100.000 karakter, saya tidak berhasil memicu batas ukuran `tsvector` pada
   percobaan apa pun. Itu hasil ukur, **bukan bukti batas atas teoretis**.
6. **Sisi query:** kata di query yang tidak menghasilkan lexeme (emoji, tanda baca, kata di atas 2046 byte) hilang dari
   `tsquery`, bukan menjadi "tidak cocok". Aturan untuk adapter (diimplementasikan di `Store.ListArticles`, diuji di `TestKeywordSearch`):
   - kata yang tidak menghasilkan lexeme **diabaikan**, jadi `halo 😀` sama dengan `halo`;
   - jika **semua** kata diabaikan, hasilnya **kosong** (bukan semua artikel). Alasan: konsisten dengan Postgres
     (`tsquery` kosong tidak cocok apa pun) dan query yang tidak bisa cocok tidak boleh mengembalikan seluruh tabel;
   - ini berbeda dari `query` yang kosong atau hanya spasi, yang dianggap tidak diberikan (tanpa filter).
   Tanpa aturan ini, rancangan per kata yang sudah diputuskan akan membuat `halo 😀` tidak menemukan apa pun; ini
   dibuktikan di `TestQuerySideDropsTermsWithoutLexemes`.
7. **Bergantung locale:** parser mengklasifikasi huruf non-ASCII memakai locale database. Semua hasil di atas diukur pada
   `en_US.utf8`.

## Belum diuji atau belum ditangani

- Aksara non-Latin selain CJK (Arab, Sirilik, Jawa, dan lain-lain) dan perilaku pada locale selain `en_US.utf8`.
- URL panjang: teramati sekali lewat `psql` (host tetap terindeks, jalur 3000 karakter tidak), belum dikunci test.
- Ukuran indeks GIN dan waktu query pada skala 1 juta artikel (langkah 6).
- **Tidak ada peringatan ke klien** saat body tersimpan tetapi tidak (seluruhnya) terindeks: `POST` mengembalikan sukses
  biasa. Menambah peringatan, atau menolak body yang tidak menyumbang lexeme, adalah perubahan perilaku API yang
  sengaja ditunda.
- Pesan dan SQLSTATE error batas ukuran `tsvector` **tidak berhasil diverifikasi** karena batasnya tidak berhasil dipicu
  (bagian J di `docs/evidence/03-fts-limits-exploration.txt`). Karena itu tidak ada kode penanganan khusus untuk error itu.
  Jika terjadi di produksi, `POST` akan menghasilkan 500.
