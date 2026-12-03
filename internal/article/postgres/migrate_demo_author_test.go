package postgres

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"article-be/internal/dbtest"
)

const demoAuthorName = "Penulis Demo"

// demoAuthorIDFromMigration membaca id tetap dari berkas migrasi, satu-satunya sumber kebenarannya.
func demoAuthorIDFromMigration(t *testing.T) uuid.UUID {
	t.Helper()
	sql, err := migrationsFS.ReadFile("migrations/000002_demo_author.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`'([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})'`).FindSubmatch(sql)
	if m == nil {
		t.Fatal("id author demo tidak ditemukan di migrasi 000002")
	}
	id, err := uuid.Parse(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Environment Postman harus memakai author demo dari migrasi, dan tidak boleh sama dengan unknown_author_id
// (yang dipakai untuk menguji 422 author tidak ada). Tidak butuh database.
func TestPostmanEnvironmentUsesDemoAuthor(t *testing.T) {
	demo := demoAuthorIDFromMigration(t)
	if demo.Version() != 7 {
		t.Fatalf("id demo %s bukan UUIDv7", demo)
	}

	raw, err := os.ReadFile("../../../docs/postman/article-service.demo.postman_environment.json")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Values []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"values"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	vals := map[string]string{}
	for _, v := range env.Values {
		vals[v.Key] = v.Value
	}
	if vals["author_id"] != demo.String() {
		t.Errorf("author_id di environment Postman = %q, want %q (id di migrasi 000002)", vals["author_id"], demo)
	}
	if vals["unknown_author_id"] == demo.String() {
		t.Errorf("unknown_author_id sama dengan author demo (%s); uji 422 akan salah", demo)
	}
}

func TestDemoAuthorMigration(t *testing.T) {
	demo := demoAuthorIDFromMigration(t)
	pool, dsn := dbtest.NewDatabase(t)
	ctx := context.Background()

	m, err := newMigrate(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeMigrate(m)

	count := func() (n int, name string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*), coalesce(max(name), '') FROM authors WHERE id = $1`, demo).Scan(&n, &name); err != nil {
			t.Fatal(err)
		}
		return n, name
	}

	if err := m.Up(); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if n, name := count(); n != 1 || name != demoAuthorName {
		t.Fatalf("setelah Up: jumlah=%d nama=%q, want 1 dan %q", n, name, demoAuthorName)
	}
	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM authors`).Scan(&total); err != nil || total != 1 {
		t.Fatalf("database baru harus hanya berisi author demo: total=%d err=%v", total, err)
	}

	// Turun satu langkah tanpa artikel: author demo hilang; naik lagi: ada tepat satu.
	if err := m.Steps(-1); err != nil {
		t.Fatalf("Steps(-1): %v", err)
	}
	if n, _ := count(); n != 0 {
		t.Fatalf("setelah turun tanpa artikel author demo masih ada (%d)", n)
	}
	if err := m.Up(); err != nil {
		t.Fatalf("Up ulang: %v", err)
	}
	if n, _ := count(); n != 1 {
		t.Fatalf("setelah naik ulang jumlah=%d, want 1", n)
	}

	// Sudah punya artikel: turun tidak gagal dan author dibiarkan (FK).
	if _, err := pool.Exec(ctx, `INSERT INTO articles (id, author_id, title, body) VALUES ($1, $2, 't', 'b')`, uuid.Must(uuid.NewV7()), demo); err != nil {
		t.Fatal(err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("turun saat author demo punya artikel tidak boleh gagal: %v", err)
	}
	if n, _ := count(); n != 1 {
		t.Fatalf("author demo yang punya artikel harus dibiarkan, jumlah=%d", n)
	}
}

// Seed benchmark tidak boleh membuang author demo: demo Postman atas article_bench membutuhkannya.
// Pemeriksaan teks sengaja sederhana; perilaku sebenarnya diverifikasi dengan menjalankan seed (docs/evidence/18-*).
func TestSeedBenchKeepsDemoAuthor(t *testing.T) {
	b, err := os.ReadFile("../../../scripts/seed-bench.sh")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "DELETE FROM authors") {
		t.Error("seed-bench.sh menghapus author; author demo harus dipertahankan")
	}
	if !strings.Contains(s, "ensure_demo_author\n") || !strings.Contains(s, "000002_demo_author.up.sql") {
		t.Error("seed-bench.sh harus memastikan author demo ada di akhir setup lewat SQL migrasi 000002")
	}
}
