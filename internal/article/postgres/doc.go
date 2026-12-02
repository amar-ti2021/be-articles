// Package postgres adalah adapter Postgres untuk port di paket article.
//
// Hanya paket ini (dan internal/dbtest untuk test) yang boleh mengandung SQL, mengimpor driver,
// atau menyebut tsvector/tsquery dan nama konfigurasi bahasa pencarian.
package postgres
