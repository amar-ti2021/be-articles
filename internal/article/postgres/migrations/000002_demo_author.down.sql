-- Menghapus author demo hanya bila belum punya artikel; bila sudah punya, dibiarkan agar migrasi turun tidak gagal karena FK.
DELETE FROM authors
WHERE id = '01900000-0000-7000-8000-00000000de30'
  AND NOT EXISTS (SELECT 1 FROM articles WHERE author_id = '01900000-0000-7000-8000-00000000de30');
