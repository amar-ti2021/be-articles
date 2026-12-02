package postgres

import (
	"embed"
	"errors"
	"fmt"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	// Driver database "pgx5" untuk golang-migrate.
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// Migrasi ditanam ke binary supaya `cmd/migrate` dan test memakai berkas yang sama.
//
//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrate menerapkan semua migrasi yang belum dijalankan. Aman dipanggil berulang kali.
// dsn berbentuk URL: postgres://user:pass@host:port/db?sslmode=disable
func Migrate(dsn string) error {
	m, err := newMigrate(dsn)
	if err != nil {
		return err
	}
	defer closeMigrate(m)

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("menerapkan migrasi: %w", err)
	}
	return nil
}

func newMigrate(dsn string) (*migrate.Migrate, error) {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("membuka sumber migrasi: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, toMigrateURL(dsn))
	if err != nil {
		return nil, fmt.Errorf("menyiapkan migrasi: %w", err)
	}
	return m, nil
}

func closeMigrate(m *migrate.Migrate) {
	// Kesalahan saat menutup koneksi migrasi tidak mengubah hasil migrasi.
	_, _ = m.Close()
}

// toMigrateURL mengganti skema postgres:// menjadi pgx5:// yang dikenali driver golang-migrate.
func toMigrateURL(dsn string) string {
	for _, prefix := range []string{"postgres://", "postgresql://"} {
		if strings.HasPrefix(dsn, prefix) {
			return "pgx5://" + strings.TrimPrefix(dsn, prefix)
		}
	}
	return dsn
}
