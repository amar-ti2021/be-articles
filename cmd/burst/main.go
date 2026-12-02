// Command burst mengirim lonjakan permintaan GET /articles ke layanan yang berjalan dan melaporkan throughput,
// persentil latensi, kode status, dan sebaran header X-Cache. Hanya untuk pengukuran (bukan bagian layanan).
//
//	burst -mode identical -path '/articles?query=xavimura' -duration 12s -concurrency 64
//	burst -mode varied -distinct 5000 -dist zipf -duration 12s
//
// Mode varied membentuk himpunan URL berbeda yang deterministik (kata, multi-kata, author, limit, kursor), lalu memilih
// dari himpunan itu secara seragam atau Zipf. Keluaran: satu baris JSON.
package main

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"sort"
	"sync"
	"time"
)

var (
	words   = []string{"yang", "the", "aplikasi", "pemerintah", "jakarta", "government", "xorvanik", "qeltrasi", "quendoral", "xavimura", "zxqvium", "qrelundo", "xorimax", "qaldenor", "xelitrun", "xandikor", "qmerlika"}
	authors = []string{"Redaksi Nusantara", "Probe 1 Artikel", "Probe 50 Artikel", "Probe 500 Artikel", "Probe 5000 Artikel", "Budi Santoso", "Sari Dewi", "Siti Aminah", "John Smith", "Dewi Lestari"}
)

const (
	timelineStart = 1735689600000000 // 2025-01-01 UTC dalam mikrodetik
	timelineSpan  = 700 * 86400 * 1000000
	fixedID       = "ffffffff-ffff-7fff-bfff-ffffffffffff"
)

// pathFor membentuk URL ke-i. Deterministik: nomor yang sama selalu menghasilkan URL yang sama.
func pathFor(i int) string {
	r := rand.New(rand.NewPCG(uint64(i), 0x9e3779b97f4a7c15))
	q := url.Values{}
	switch x := r.Float64(); {
	case x < 0.35:
	case x < 0.80:
		q.Set("query", words[r.IntN(len(words))])
	default:
		q.Set("query", words[r.IntN(len(words))]+" "+words[r.IntN(len(words))])
	}
	if r.Float64() < 0.40 {
		q.Set("author", authors[r.IntN(len(authors))])
	}
	q.Set("limit", fmt.Sprint([]int{10, 20, 50}[r.IntN(3)]))
	if r.Float64() < 0.30 {
		micro := int64(timelineStart) + r.Int64N(timelineSpan)
		q.Set("cursor", base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("v1.%d.%s", micro, fixedID))))
	}
	return "/articles?" + q.Encode()
}

type result struct {
	dur    time.Duration
	status int
	cache  string
	err    bool
}

func main() {
	base := flag.String("base", "http://127.0.0.1:9081", "alamat layanan")
	mode := flag.String("mode", "varied", "identical | varied")
	path := flag.String("path", "/articles?limit=20", "path untuk mode identical")
	distinct := flag.Int("distinct", 1000, "jumlah URL berbeda (mode varied)")
	dist := flag.String("dist", "uniform", "uniform | zipf (mode varied)")
	conc := flag.Int("concurrency", 64, "jumlah klien serentak")
	dur := flag.Duration("duration", 12*time.Second, "lama lonjakan")
	label := flag.String("label", "", "label skenario pada keluaran")
	list := flag.Int("list", 0, "cetak N URL pertama mode varied beserta jumlah URL yang benar-benar berbeda, lalu keluar")
	flag.Parse()

	if *list > 0 {
		seen := map[string]bool{}
		for i := 0; i < *distinct; i++ {
			seen[pathFor(i)] = true
		}
		fmt.Printf("dari %d nomor URL, yang benar-benar berbeda: %d\n", *distinct, len(seen))
		for i := 0; i < *list; i++ {
			fmt.Printf("%d %s\n", i, pathFor(i))
		}
		return
	}

	tr := &http.Transport{MaxIdleConnsPerHost: *conc, MaxConnsPerHost: *conc}
	client := &http.Client{Transport: tr, Timeout: 60 * time.Second}

	deadline := time.Now().Add(*dur)
	out := make([][]result, *conc)
	var wg sync.WaitGroup
	start := time.Now()
	for w := 0; w < *conc; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(w)+1, 12345))
			var z *rand.Zipf
			if *mode == "varied" && *dist == "zipf" {
				z = rand.NewZipf(rand.New(rand.NewPCG(uint64(w)+1, 999)), 1.1, 1, uint64(*distinct-1))
			}
			for time.Now().Before(deadline) {
				p := *path
				if *mode == "varied" {
					var i int
					if z != nil {
						i = int(z.Uint64())
					} else {
						i = r.IntN(*distinct)
					}
					p = pathFor(i)
				}
				t0 := time.Now()
				resp, err := client.Get(*base + p)
				res := result{dur: time.Since(t0)}
				if err != nil {
					res.err = true
				} else {
					_, _ = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
					res.status, res.cache = resp.StatusCode, resp.Header.Get("X-Cache")
				}
				out[w] = append(out[w], res)
			}
		}(w)
	}
	wg.Wait()
	elapsed := time.Since(start)

	var all []time.Duration
	status, cache := map[int]int{}, map[string]int{}
	errs := 0
	for _, rs := range out {
		for _, r := range rs {
			if r.err {
				errs++
				continue
			}
			all = append(all, r.dur)
			status[r.status]++
			c := r.cache
			if c == "" {
				c = "(tanpa header)"
			}
			cache[c]++
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	pct := func(p float64) float64 {
		if len(all) == 0 {
			return 0
		}
		return float64(all[min(len(all)-1, int(p*float64(len(all))))].Microseconds()) / 1000
	}
	rep := map[string]any{
		"label": *label, "mode": *mode, "path": *path, "distinct": *distinct, "dist": *dist, "concurrency": *conc,
		"seconds": elapsed.Seconds(), "requests": len(all) + errs, "rps": float64(len(all)) / elapsed.Seconds(),
		"p50_ms": pct(0.50), "p95_ms": pct(0.95), "p99_ms": pct(0.99), "max_ms": pct(1),
		"status": status, "x_cache": cache, "client_errors": errs,
	}
	if err := json.NewEncoder(os.Stdout).Encode(rep); err != nil {
		os.Exit(1)
	}
}
