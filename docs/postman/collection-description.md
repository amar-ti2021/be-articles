**Kompatibilitas Postman dan newman: BELUM TERVERIFIKASI** (baru dijalankan dengan harness Node; lihat README, bagian "Status verifikasi").

Koleksi uji alur Article Service (`POST /articles`, `GET /articles`, `PATCH /articles/{id}`, `GET /healthz`). Dokumentasi lengkap: `docs/postman/README.md` di repositori.

**Sebelum menjalankan**
1. Impor koleksi ini dan environment "Article Service - Lokal", lalu PILIH environment itu (pojok kanan atas).
2. Jalankan layanan: `make run` (aplikasi di http://127.0.0.1:9080).
3. `author_id` sudah terisi dengan author demo (`01900000-0000-7000-8000-00000000de30`, "Penulis Demo") yang dibuat migrasi `000002_demo_author` saat `make run`; tidak perlu mengambil uuid manual. Untuk memakai author lain, isi kolom Current value `author_id` dengan UUID author yang SUDAH ADA di database (tidak ada endpoint pembuatan author); caranya ada di README, bagian "Mendapatkan author_id".

**Cara menjalankan**: Collection Runner, urutan bawaan, semua folder. Folder 4 punya satu langkah yang menunggu `cache_wait_ms` (6 detik) agar TTL cache 5 detik habis.

**Variabel yang diisi skrip** (jangan diisi manual): `run_token`, `article_id`, `article_id_2`, `article_id_3`, `author_name`, `author_name_lower`, `judul_awal`, `created_at_awal`, `updated_at_awal`, `judul_diedit`, `updated_at_edit`, `next_cursor`. Setiap eksekusi dimulai di 1.1 dengan `run_token` baru, sehingga pemeriksaan tidak terganggu data lain di database.

Efek samping: tiap eksekusi menambah 3 artikel ke database `article`. Tidak ada yang dihapus.
