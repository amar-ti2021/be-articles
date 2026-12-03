-- Satu author demo dengan id tetap, supaya koleksi Postman di docs/postman/ langsung bisa dipakai setelah `make run`
-- tanpa mengambil uuid secara manual (belum ada endpoint pembuatan author).
-- Id ini dipakai sebagai nilai awal author_id di docs/postman/article-service.local.postman_environment.json dan dijaga
-- tetap sama oleh test (TestPostmanEnvironmentUsesDemoAuthor). Berbeda dari unknown_author_id (0000...0001) yang sengaja tidak ada.
-- Catatan: migrasi ini menaruh data demo di database mana pun yang dimigrasi, termasuk produksi.
INSERT INTO authors (id, name)
VALUES ('01900000-0000-7000-8000-00000000de30', 'Penulis Demo')
ON CONFLICT (id) DO NOTHING;
