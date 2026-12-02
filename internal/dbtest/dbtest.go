// Package dbtest berisi helper untuk integration test yang butuh Postgres sungguhan.
//
// Aturan: jika REQUIRE_INTEGRATION=1, database yang tidak tersedia adalah KEGAGALAN, bukan skip.
// Dengan begitu validasi akhir (make test-integration) tidak bisa lolos tanpa benar-benar
// menjalankan integration test.
package dbtest

import (
	"context"
	"os"
	"testing"
	"time"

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
