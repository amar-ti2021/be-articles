// Command migrate menerapkan migrasi skema ke database yang ditunjuk ARTICLE_DSN.
package main

import (
	"fmt"
	"os"

	"article-be/internal/article/postgres"
)

func main() {
	dsn := os.Getenv("ARTICLE_DSN")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "ARTICLE_DSN belum diset")
		os.Exit(2)
	}
	if err := postgres.Migrate(dsn); err != nil {
		fmt.Fprintln(os.Stderr, "migrasi gagal:", err)
		os.Exit(1)
	}
	fmt.Println("migrasi selesai")
}
