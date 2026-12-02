package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"article-be/internal/article/postgres"
	"article-be/internal/dbtest"
)

// migratedDB membuat database uji kosong lalu menerapkan migrasi.
func migratedDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, dsn := dbtest.NewDatabase(t)
	if err := postgres.Migrate(dsn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return pool
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func newAuthor(t *testing.T, pool *pgxpool.Pool, name string) string {
	t.Helper()
	var id string
	err := pool.QueryRow(context.Background(),
		`INSERT INTO authors (id, name) VALUES (gen_random_uuid(), $1) RETURNING id::text`, name).Scan(&id)
	if err != nil {
		t.Fatalf("insert author %q: %v", name, err)
	}
	return id
}

func insertArticle(pool *pgxpool.Pool, authorID, title, body string) error {
	_, err := pool.Exec(context.Background(),
		`INSERT INTO articles (id, author_id, title, body) VALUES (gen_random_uuid(), $1::uuid, $2, $3)`,
		authorID, title, body)
	return err
}

func TestMigrateAppliesSchemaAndIsRepeatable(t *testing.T) {
	pool, dsn := dbtest.NewDatabase(t)
	ctx := context.Background()

	for i := 0; i < 2; i++ { // panggilan kedua harus no-op, bukan error
		if err := postgres.Migrate(dsn); err != nil {
			t.Fatalf("Migrate panggilan ke-%d: %v", i+1, err)
		}
	}

	cols := map[string]string{
		"articles.id":         "uuid",
		"articles.author_id":  "uuid",
		"articles.title":      "text",
		"articles.body":       "text",
		"articles.created_at": "timestamp with time zone",
		"articles.updated_at": "timestamp with time zone",
		"articles.search_tsv": "tsvector",
		"authors.id":          "uuid",
		"authors.name":        "text",
	}
	for col, wantType := range cols {
		table, column, _ := strings.Cut(col, ".")
		var got string
		err := pool.QueryRow(ctx,
			`SELECT data_type FROM information_schema.columns WHERE table_name = $1 AND column_name = $2`,
			table, column).Scan(&got)
		if err != nil {
			t.Errorf("kolom %s tidak ada: %v", col, err)
			continue
		}
		if got != wantType {
			t.Errorf("kolom %s bertipe %q, want %q", col, got, wantType)
		}
	}

	for _, idx := range []string{
		"articles_created_at_id_idx", "articles_author_created_at_id_idx",
		"articles_search_tsv_idx", "authors_name_normalized_idx",
	} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE indexname = $1`, idx).Scan(&n); err != nil || n != 1 {
			t.Errorf("indeks %s: n=%d err=%v", idx, n, err)
		}
	}

	var fk int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE contype = 'f' AND conrelid = 'articles'::regclass`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("FK articles->authors: n=%d err=%v", fk, err)
	}
}

func TestConstraints(t *testing.T) {
	pool := migratedDB(t)
	author := newAuthor(t, pool, "Budi Santoso")

	const (
		checkViolation = "23514"
		fkViolation    = "23503"
	)
	tests := []struct {
		name        string
		title, body string
		wantState   string // kosong = harus berhasil
	}{
		{"title kosong ditolak", "", "isi", checkViolation},
		{"title 256 karakter ditolak", strings.Repeat("a", 256), "isi", checkViolation},
		{"title 255 karakter diterima", strings.Repeat("a", 255), "isi", ""},
		// Batas dalam KARAKTER, bukan byte: 255 huruf 'é' = 510 byte, tetap diterima.
		{"title 255 karakter multibyte (510 byte) diterima", strings.Repeat("é", 255), "isi", ""},
		{"body kosong ditolak", "judul", "", checkViolation},
		{"body 100.001 karakter ditolak", "judul", strings.Repeat("a", 100001), checkViolation},
		{"body 100.000 karakter diterima", "judul", strings.Repeat("a", 100000), ""},
		{"body 100.000 karakter multibyte (200.000 byte) diterima", "judul", strings.Repeat("é", 100000), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := insertArticle(pool, author, tc.title, tc.body)
			if got := sqlState(err); got != tc.wantState {
				t.Fatalf("SQLSTATE = %q (err=%v), want %q", got, err, tc.wantState)
			}
		})
	}

	t.Run("author tidak dikenal ditolak FK", func(t *testing.T) {
		err := insertArticle(pool, "00000000-0000-0000-0000-000000000000", "judul", "isi")
		if got := sqlState(err); got != fkViolation {
			t.Fatalf("SQLSTATE = %q (err=%v), want %q", got, err, fkViolation)
		}
	})

	t.Run("updated_at tidak boleh sebelum created_at", func(t *testing.T) {
		_, err := pool.Exec(context.Background(),
			`INSERT INTO articles (id, author_id, title, body, created_at, updated_at)
			 VALUES (gen_random_uuid(), $1::uuid, 't', 'b', now(), now() - interval '1 hour')`, author)
		if got := sqlState(err); got != checkViolation {
			t.Fatalf("SQLSTATE = %q (err=%v), want %q", got, err, checkViolation)
		}
	})

	t.Run("nama author boleh sama (tidak unik)", func(t *testing.T) {
		a := newAuthor(t, pool, "Sari Dewi")
		b := newAuthor(t, pool, "Sari Dewi")
		if a == b {
			t.Fatal("dua author dengan nama sama seharusnya punya id berbeda")
		}
	})

	t.Run("nama author 201 karakter ditolak", func(t *testing.T) {
		_, err := pool.Exec(context.Background(),
			`INSERT INTO authors (id, name) VALUES (gen_random_uuid(), $1)`, strings.Repeat("n", 201))
		if got := sqlState(err); got != checkViolation {
			t.Fatalf("SQLSTATE = %q (err=%v), want %q", got, err, checkViolation)
		}
	})
}

// Kolom search_tsv dibangun otomatis dan ikut berubah saat title/body diedit (constraint 5).
func TestSearchColumnFollowsEdits(t *testing.T) {
	pool := migratedDB(t)
	ctx := context.Background()
	author := newAuthor(t, pool, "Budi Santoso")

	var id string
	err := pool.QueryRow(ctx,
		`INSERT INTO articles (id, author_id, title, body) VALUES (gen_random_uuid(), $1::uuid, $2, $3) RETURNING id::text`,
		author, "Menulis laporan", "The company is running a program").Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	matches := func(cfg, word string) bool {
		t.Helper()
		var ok bool
		q := fmt.Sprintf(`SELECT search_tsv @@ plainto_tsquery('%s', $2::text) FROM articles WHERE id = $1::uuid`, cfg)
		if err := pool.QueryRow(ctx, q, id, word).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if !matches("indonesian", "penulis") || !matches("english", "run") {
		t.Fatal("kolom search_tsv seharusnya cocok untuk 'penulis' (stem Indonesia) dan 'run' (stem Inggris)")
	}

	var createdBefore, createdAfter string
	_ = pool.QueryRow(ctx, `SELECT created_at::text FROM articles WHERE id = $1::uuid`, id).Scan(&createdBefore)

	if _, err := pool.Exec(ctx,
		`UPDATE articles SET title = 'Membaca buku', body = 'Rapat kemarin', updated_at = now() WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}

	if matches("indonesian", "penulis") || matches("english", "run") {
		t.Error("setelah edit, kata lama tidak boleh lagi cocok")
	}
	if !matches("indonesian", "baca") || !matches("indonesian", "rapat") {
		t.Error("setelah edit, kata baru harus cocok tanpa reindex manual")
	}

	_ = pool.QueryRow(ctx, `SELECT created_at::text FROM articles WHERE id = $1::uuid`, id).Scan(&createdAfter)
	if createdBefore != createdAfter {
		t.Errorf("created_at berubah saat edit: %s -> %s", createdBefore, createdAfter)
	}
}

func TestNormalizeAuthorName(t *testing.T) {
	pool := migratedDB(t)
	ctx := context.Background()

	tests := []struct {
		name, in, want string
	}{
		{"huruf kecil", "Budi Santoso", "budi santoso"},
		{"spasi tepi dan berulang", "  Budi   Santoso  ", "budi santoso"},
		{"tab dan newline", "Budi\t\tSantoso\n", "budi santoso"},
		{"CRLF di tengah", "BUDI\r\n  SANTOSO", "budi santoso"},
		{"hanya whitespace", " \t\r\n ", ""},
		{"kosong", "", ""},
		// Perilaku bergantung locale database (en_US.utf8 pada instance proyek).
		{"huruf non-ASCII", "ÉMILE Zola", "émile zola"},
		// Batas yang dinyatakan: NBSP bukan "whitespace" menurut definisi proyek ini.
		{"NBSP tidak ditangani", "Budi\u00a0\u00a0Santoso", "budi\u00a0\u00a0santoso"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			if err := pool.QueryRow(ctx, `SELECT normalize_author_name($1::text)`, tc.in).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("normalize(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	t.Run("NULL tetap NULL", func(t *testing.T) {
		var got *string
		if err := pool.QueryRow(ctx, `SELECT normalize_author_name(NULL::text)`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != nil {
			t.Errorf("got %q, want NULL", *got)
		}
	})
}

// Memastikan bentuk query yang akan dipakai adapter DAPAT memakai tiap indeks (ekspresi dan urutan
// cocok). Tabel di sini kecil dan seqscan dimatikan, jadi ini bukti "bisa dipakai", BUKAN bukti performa;
// plan performa memakai seed besar di langkah 6.
func TestIndexesAreUsableByQueryShapes(t *testing.T) {
	pool := migratedDB(t)
	ctx := context.Background()

	author := newAuthor(t, pool, "Budi Santoso")
	for i := 0; i < 30; i++ {
		if err := insertArticle(pool, author, fmt.Sprintf("Judul %d", i), "Menulis laporan keuangan"); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name, query, wantIndex string
	}{
		{"daftar terbaru",
			`SELECT id FROM articles ORDER BY created_at DESC, id DESC LIMIT 20`,
			"articles_created_at_id_idx"},
		{"filter author + terbaru",
			fmt.Sprintf(`SELECT id FROM articles WHERE author_id = '%s' ORDER BY created_at DESC, id DESC LIMIT 20`, author),
			"articles_author_created_at_id_idx"},
		{"keyword",
			`SELECT id FROM articles WHERE search_tsv @@ plainto_tsquery('indonesian', 'menulis')`,
			"articles_search_tsv_idx"},
		{"nama author ternormalisasi",
			`SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name('  BUDI   santoso ')`,
			"authors_name_normalized_idx"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
				t.Fatal(err)
			}
			rows, err := tx.Query(ctx, `EXPLAIN `+tc.query)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var plan strings.Builder
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					t.Fatal(err)
				}
				plan.WriteString(line + "\n")
			}
			if !strings.Contains(plan.String(), tc.wantIndex) {
				t.Errorf("plan tidak memakai %s:\n%s", tc.wantIndex, plan.String())
			}
		})
	}
}

// Body ekstrem di batas atas tidak boleh membuat insert gagal karena batas internal tsvector
// (maks ~1 MB per tsvector; kata di atas 2047 karakter diabaikan dengan NOTICE, bukan error).
func TestExtremeBodiesAreAccepted(t *testing.T) {
	pool := migratedDB(t)
	author := newAuthor(t, pool, "Budi Santoso")

	// Banyak token unik: memaksimalkan jumlah lexeme (dua konfigurasi diindeks sekaligus).
	var distinct strings.Builder
	for i := 0; distinct.Len() < 100000; i++ {
		fmt.Fprintf(&distinct, "w%05d ", i)
	}
	distinctBody := distinct.String()[:100000]

	tests := []struct {
		name, body string
	}{
		{"100.000 karakter token unik", distinctBody},
		{"satu kata 100.000 karakter tanpa spasi", strings.Repeat("a", 100000)},
		{"emoji 100.000 karakter (4 byte masing-masing)", strings.Repeat("😀", 100000)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := len([]rune(tc.body)); got != 100000 {
				t.Fatalf("fixture salah: %d karakter", got)
			}
			if err := insertArticle(pool, author, "judul", tc.body); err != nil {
				t.Fatalf("insert body ekstrem gagal: %v", err)
			}
		})
	}
}
