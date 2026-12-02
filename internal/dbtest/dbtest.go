// Package dbtest berisi helper untuk integration test yang butuh Postgres sungguhan.
//
// Aturan: jika REQUIRE_INTEGRATION=1, database yang tidak tersedia adalah KEGAGALAN, bukan skip.
// Dengan begitu validasi akhir (make test-integration) tidak bisa lolos tanpa benar-benar
// menjalankan integration test.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// EnvDSN adalah variabel lingkungan berisi DSN database uji.
	EnvDSN = "ARTICLE_TEST_DSN"
	// EnvRequire bernilai "1" saat integration test wajib berjalan (tidak boleh dilewati).
	EnvRequire = "REQUIRE_INTEGRATION"
)

// Pool mengembalikan pool koneksi ke database uji.
//
// Tanpa EnvDSN, test dilewati; kecuali EnvRequire=1, maka test gagal.
// Jika EnvDSN diset tetapi database tidak terjangkau, test selalu gagal.
func Pool(t testing.TB) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv(EnvDSN)
	if dsn == "" {
		if os.Getenv(EnvRequire) == "1" {
			t.Fatalf("%s kosong padahal %s=1: integration test wajib berjalan", EnvDSN, EnvRequire)
		}
		t.Skipf("%s tidak diset; integration test dilewati", EnvDSN)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("membuat pool database uji: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("database uji tidak terjangkau: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// NewDatabase membuat database kosong khusus test (nama acak) di server yang ditunjuk EnvDSN, lalu
// mengembalikan pool dan DSN ke database itu. Database dihapus saat test selesai.
// Dengan begitu test yang mengubah skema tidak mengotori database utama (yang nanti berisi seed).
// EnvDSN harus berbentuk URL: postgres://user:pass@host:port/db?sslmode=disable
func NewDatabase(t testing.TB) (*pgxpool.Pool, string) {
	t.Helper()

	admin := Pool(t)
	ctx := context.Background()

	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("membuat nama database uji: %v", err)
	}
	name := "article_test_" + hex.EncodeToString(raw)
	ident := pgx.Identifier{name}.Sanitize()

	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatalf("CREATE DATABASE %s: %v", name, err)
	}
	// Dijalankan setelah pool database uji ditutup (cleanup berjalan terbalik dari urutan pendaftaran).
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("DROP DATABASE %s: %v", name, err)
		}
	})

	u, err := url.Parse(os.Getenv(EnvDSN))
	if err != nil || u.Scheme == "" {
		t.Fatalf("%s harus berbentuk URL postgres://...: %v", EnvDSN, err)
	}
	u.Path = "/" + name
	dsn := u.String()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("membuat pool ke %s: %v", name, err)
	}
	t.Cleanup(pool.Close)
	return pool, dsn
}
