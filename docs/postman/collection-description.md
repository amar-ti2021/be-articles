**Kompatibilitas Postman dan newman: terverifikasi oleh pemilik repositori** (dilaporkan 2026-12-03: berhasil; versi dan keluaran eksekusi tidak dicatat; lihat README, bagian "Status verifikasi"). Harness Node juga lolos (202 assertion, 0 gagal).

Koleksi uji Article Service. Dokumentasi lengkap: `docs/postman/README.md` di repositori.

- **Folder A** (demo utama, hanya membaca): menjelajahi database benchmark `article_bench` (1.000.000 artikel) lewat `{{bench_url}}` (`make run-bench`, port 9082): tanpa filter, author besar, author long-tail, dan keyword.
- **Folder B** (alur tulis): POST/PATCH, pencarian, pagination, cache, dan validasi pada database `article` lewat `{{base_url}}` (`make run`, port 9080). Menulis 3 artikel per eksekusi; jangan diarahkan ke `article_bench`.

**Sebelum menjalankan** (dari akar repositori)
1. `make up`, lalu `make seed-bench` sekali (MENGHAPUS dan membuat ulang `article_bench`, lama; lewati bila data sudah ada; `make migrate-bench` bila `article_bench` dibuat sebelum migrasi 000002).
2. `make run-bench` (API benchmark, port 9082) dan `make run` (API database `article`, port 9080).
3. Impor koleksi dan environment "Article Service - Demo Assesor", lalu PILIH environment itu (pojok kanan atas). Semua variabel sudah terisi; `author_id` adalah author demo ("Penulis Demo", `01900000-0000-7000-8000-00000000de30`) yang dibuat migrasi `000002_demo_author` di kedua database. Untuk memakai author lain, ganti `author_id` (README, bagian "Mendapatkan author_id").

**Cara menjalankan**: Collection Runner, urutan bawaan (folder A lalu B). Folder B punya satu langkah yang menunggu `cache_wait_ms` (6 detik) agar TTL cache 5 detik habis. Jumlah item yang diharapkan di folder A (50, 100, 10, 0) berlaku untuk seed bawaan.

**Variabel yang diisi skrip** (jangan diisi manual): folder A: `bench_cursor`, `bench_last_created_at`, `bench_page_ids`; folder B: `run_token`, `article_id`, `article_id_2`, `article_id_3`, `author_name`, `author_name_lower`, `judul_awal`, `created_at_awal`, `updated_at_awal`, `judul_diedit`, `updated_at_edit`, `next_cursor`.
