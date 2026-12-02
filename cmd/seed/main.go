// Command seed menulis data uji skala besar ke stdout sebagai CSV (untuk COPY) atau manifest JSON.
//
//	seed -table authors  > authors.csv
//	seed -table articles > articles.csv      (urut created_at, kolom: id, author_id, title, body, created_at, updated_at)
//	seed -table manifest > manifest.json
//
// Deterministik: -seed dan -articles yang sama menghasilkan keluaran yang sama persis.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"article-be/internal/seedgen"
)

func main() {
	n := flag.Int("articles", 1_000_000, "jumlah artikel")
	seed := flag.Uint64("seed", 20261203, "seed acak")
	table := flag.String("table", "", "authors | articles | manifest")
	workers := flag.Int("workers", max(1, runtime.NumCPU()-2), "jumlah worker pembangkit teks")
	flag.Parse()

	start := time.Now()
	plan, err := seedgen.NewPlan(seedgen.DefaultConfig(*n, *seed))
	if err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "rencana siap: %d artikel, %d author (%.1f dtk)\n", plan.Rows(), len(plan.Authors), time.Since(start).Seconds())

	switch *table {
	case "authors":
		err = plan.WriteAuthors(os.Stdout)
	case "manifest":
		err = plan.WriteManifest(os.Stdout)
	case "articles":
		last := time.Now()
		err = plan.WriteArticles(os.Stdout, *workers, func(done int) {
			if time.Since(last) > 10*time.Second || done == plan.Rows() {
				last = time.Now()
				fmt.Fprintf(os.Stderr, "  %d/%d (%.0f%%) setelah %.0f dtk\n", done, plan.Rows(), 100*float64(done)/float64(plan.Rows()), time.Since(start).Seconds())
			}
		})
	default:
		fmt.Fprintln(os.Stderr, "seed: -table harus authors, articles, atau manifest")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}
