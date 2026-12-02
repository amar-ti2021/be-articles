// Package archtest memeriksa batas modul secara otomatis: detail Postgres tidak boleh bocor
// keluar dari adapter.
package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Direktori yang BOLEH memuat detail Postgres.
var allowedDirs = []string{
	"internal/article/postgres",
	"internal/dbtest",
	"internal/archtest", // berkas ini sendiri memuat token terlarang sebagai string
}

// Token yang dilarang di luar allowedDirs (huruf kecil; pencocokan tidak peka huruf besar/kecil).
var forbidden = []string{
	"github.com/jackc/pgx",
	"database/sql",
	"tsvector",
	"tsquery",
	"ts_rank",
	"plainto_",
	"to_tsvector",
}

func TestPostgresDetailsStayInAdapter(t *testing.T) {
	root := moduleRoot(t)

	var scanned int
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if rel == ".git" || rel == ".cache" || rel == "docs" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || isAllowed(rel) {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		scanned++
		low := strings.ToLower(string(data))
		for _, tok := range forbidden {
			if strings.Contains(low, tok) {
				t.Errorf("%s memuat %q: detail Postgres hanya boleh ada di internal/article/postgres", rel, tok)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("memeriksa %d berkas .go di luar adapter", scanned)
}

func isAllowed(rel string) bool {
	for _, dir := range allowedDirs {
		if rel == dir || strings.HasPrefix(rel, dir+"/") {
			return true
		}
	}
	return false
}

// moduleRoot naik dari direktori test sampai menemukan go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod tidak ditemukan dari direktori test")
		}
		dir = parent
	}
}
