package postgres

import (
	"context"
	"testing"

	"article-be/internal/dbtest"
)

// Migrasi harus bisa dibatalkan dan diterapkan ulang bersih.
func TestMigrateDownRemovesSchemaAndReapplies(t *testing.T) {
	pool, dsn := dbtest.NewDatabase(t)
	ctx := context.Background()

	m, err := newMigrate(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeMigrate(m)

	if err := m.Up(); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if err := m.Down(); err != nil {
		t.Fatalf("Down: %v", err)
	}

	var tables, funcs int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM information_schema.tables WHERE table_name IN ('articles','authors')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_proc WHERE proname = 'normalize_author_name'`).Scan(&funcs); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || funcs != 0 {
		t.Fatalf("setelah Down masih ada objek: tabel=%d fungsi=%d", tables, funcs)
	}

	if err := m.Up(); err != nil {
		t.Fatalf("Up ulang setelah Down: %v", err)
	}
}
