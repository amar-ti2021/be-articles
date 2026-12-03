**Kompatibilitas Postman dan newman: BELUM TERVERIFIKASI** (baru dijalankan dengan harness Node; lihat README, bagian "Status verifikasi").

Koleksi uji alur Article Service (`POST /articles`, `GET /articles`, `PATCH /articles/{id}`, `GET /healthz`). Dokumentasi lengkap: `docs/postman/README.md` di repositori.

**Sebelum menjalankan**
1. Impor koleksi ini dan environment "Article Service - Lokal", lalu PILIH environment itu (pojok kanan atas).
2. Jalankan layanan: `make run` (aplikasi di http://127.0.0.1:9080).
3. Isi variabel environment `author_id` (kolom Current value) dengan UUID author yang SUDAH ADA di database. Tidak ada endpoint pembuatan author. Cara mendapatkannya:
   `docker compose exec -T db psql -U article -d article -XAtq -c "INSERT INTO authors (id,name) VALUES (gen_random_uuid(),'Penulis Postman') RETURNING id"`
   atau pakai author yang sudah ada: `... -c "SELECT id, name FROM authors ORDER BY name LIMIT 20"`.

**Cara menjalankan**: Collection Runner, urutan bawaan, semua folder. Folder 4 punya satu langkah yang menunggu `cache_wait_ms` (6 detik) agar TTL cache 5 detik habis.

**Variabel yang diisi skrip** (jangan diisi manual): `run_token`, `article_id`, `article_id_2`, `article_id_3`, `author_name`, `author_name_lower`, `judul_awal`, `created_at_awal`, `updated_at_awal`, `judul_diedit`, `updated_at_edit`, `next_cursor`. Setiap eksekusi dimulai di 1.1 dengan `run_token` baru, sehingga pemeriksaan tidak terganggu data lain di database.

Efek samping: tiap eksekusi menambah 3 artikel ke database `article`. Tidak ada yang dihapus.
