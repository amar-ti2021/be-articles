package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"article-be/internal/article"
	"article-be/internal/cache"
	"article-be/internal/transport/httpapi"
)

func hdr(r apiResult) string { return r.header.Get("X-Cache") }

func parseTime(t *testing.T, v any) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, v.(string))
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// Skenario utama: edit tidak langsung terlihat di daftar yang sudah di-cache (kebasian dibatasi TTL, keputusan 10),
// dan setelah kedaluwarsa daftar menampilkan isi baru dengan updated_at baru, created_at tetap, dan urutan tetap.
func TestHTTPCacheEditIsStaleWithinTTLAndFreshAfterExpiry(t *testing.T) {
	clock := newTestClock()
	api := newLiveAPIWith(t, liveOptions{cache: newTestCache(t, clock, nil)})
	budi := api.seed("Budi")

	target := api.post(budi, "Laporan", "membahas pajak penghasilan")
	time.Sleep(5 * time.Millisecond)
	api.post(budi, "Lebih baru", "tentang cuaca")
	id := target["id"].(string)
	created := target["created_at"].(string)

	// t=0: daftar dimuat dan disimpan.
	byOld := api.do("GET", "/articles?query=pajak", nil)
	all := api.do("GET", "/articles", nil)
	if hdr(byOld) != "MISS" || hdr(all) != "MISS" || fmt.Sprint(all.titles()) != "[Lebih baru Laporan]" {
		t.Fatalf("kondisi awal: %q %q %v", hdr(byOld), hdr(all), all.titles())
	}
	if it := byOld.items()[0]; it["updated_at"] != it["created_at"] {
		t.Fatalf("artikel belum diedit: updated_at harus sama dengan created_at: %v", it)
	}

	// Edit. Respons PATCH sendiri selalu segar (tidak lewat cache).
	patch := api.do("PATCH", "/articles/"+id, map[string]string{"body": "sekarang membahas harga beras"})
	if patch.status != 200 || hdr(patch) != "" {
		t.Fatalf("PATCH: status=%d X-Cache=%q", patch.status, hdr(patch))
	}
	if patch.json["created_at"] != created {
		t.Errorf("created_at berubah: %v -> %v", created, patch.json["created_at"])
	}
	editedAt := parseTime(t, patch.json["updated_at"])
	if !editedAt.After(parseTime(t, created)) {
		t.Errorf("updated_at %v harus lebih baru dari created_at %v", editedAt, created)
	}

	// --- Sebelum kedaluwarsa (t = 4,9 dtk): snapshot lama utuh, bukan campuran lama dan baru.
	clock.Advance(4900 * time.Millisecond)
	staleOld := api.do("GET", "/articles?query=pajak", nil)
	staleAll := api.do("GET", "/articles", nil)
	if hdr(staleOld) != "HIT" || hdr(staleAll) != "HIT" {
		t.Fatalf("sebelum TTL: X-Cache = %q dan %q, want HIT", hdr(staleOld), hdr(staleAll))
	}
	if staleOld.raw != byOld.raw || staleAll.raw != all.raw {
		t.Error("hit harus identik byte demi byte dengan respons yang disimpan")
	}
	if len(staleOld.items()) != 1 || staleOld.items()[0]["body"] != "membahas pajak penghasilan" ||
		staleOld.items()[0]["updated_at"] != staleOld.items()[0]["created_at"] {
		t.Errorf("sebelum TTL: body dan updated_at lama harus tampil bersama (snapshot konsisten): %v", staleOld.items())
	}
	// Kebasian berlaku per kunci: kata baru belum pernah di-cache, jadi langsung segar.
	fresh := api.do("GET", "/articles?query=beras", nil)
	if hdr(fresh) != "MISS" || fmt.Sprint(fresh.titles()) != "[Laporan]" {
		t.Fatalf("kunci baru: X-Cache=%q titles=%v", hdr(fresh), fresh.titles())
	}
	if it := fresh.items()[0]; it["updated_at"] != patch.json["updated_at"] || it["created_at"] != created || it["body"] != "sekarang membahas harga beras" {
		t.Errorf("kunci baru harus menampilkan hasil edit: %v", it)
	}

	// --- Tepat TTL (t = 5,0 dtk): entri lama kedaluwarsa, dimuat ulang.
	clock.Advance(100 * time.Millisecond)
	afterOld := api.do("GET", "/articles?query=pajak", nil)
	afterAll := api.do("GET", "/articles", nil)
	if hdr(afterOld) != "MISS" || hdr(afterAll) != "MISS" {
		t.Fatalf("setelah TTL: X-Cache = %q dan %q, want MISS", hdr(afterOld), hdr(afterAll))
	}
	if len(afterOld.items()) != 0 {
		t.Errorf("setelah TTL kata lama tidak boleh ditemukan: %v", afterOld.titles())
	}
	if fmt.Sprint(afterAll.titles()) != "[Lebih baru Laporan]" {
		t.Errorf("urutan berubah setelah edit: %v (urutan memakai created_at, bukan updated_at)", afterAll.titles())
	}
	var edited map[string]any
	for _, it := range afterAll.items() {
		if it["id"] == id {
			edited = it
		}
	}
	if edited["body"] != "sekarang membahas harga beras" || edited["created_at"] != created || edited["updated_at"] != patch.json["updated_at"] {
		t.Errorf("setelah TTL: body baru, created_at tetap, updated_at = hasil PATCH; dapat %v", edited)
	}
	// Artikel yang tidak diedit tidak berubah sama sekali.
	if other := afterAll.items()[0]; other["title"] != "Lebih baru" || other["updated_at"] != other["created_at"] {
		t.Errorf("artikel lain berubah: %v", other)
	}
	// Kunci yang dimuat pada t=4,9 baru berumur 100 ms: masih berlaku.
	if r := api.do("GET", "/articles?query=beras", nil); hdr(r) != "HIT" {
		t.Errorf("entri berumur 100 ms harus HIT, dapat %q", hdr(r))
	}

	// Edit kedua: updated_at maju lagi, created_at tetap.
	second := api.do("PATCH", "/articles/"+id, map[string]string{"title": "Panen raya"})
	if second.status != 200 || second.json["created_at"] != created || !parseTime(t, second.json["updated_at"]).After(editedAt) {
		t.Errorf("edit kedua: %v", second.json)
	}
}

func TestHTTPCacheNewArticleAppearsOnlyAfterTTL(t *testing.T) {
	clock := newTestClock()
	api := newLiveAPIWith(t, liveOptions{cache: newTestCache(t, clock, nil)})
	budi := api.seed("Budi")
	api.post(budi, "pertama", "isi")

	if r := api.do("GET", "/articles", nil); hdr(r) != "MISS" || fmt.Sprint(r.titles()) != "[pertama]" {
		t.Fatalf("awal: %q %v", hdr(r), r.titles())
	}
	time.Sleep(3 * time.Millisecond)
	api.post(budi, "kedua", "isi")

	clock.Advance(4999 * time.Millisecond)
	if r := api.do("GET", "/articles", nil); hdr(r) != "HIT" || fmt.Sprint(r.titles()) != "[pertama]" {
		t.Errorf("1 ms sebelum TTL: %q %v, want HIT tanpa artikel baru", hdr(r), r.titles())
	}
	clock.Advance(time.Millisecond)
	if r := api.do("GET", "/articles", nil); hdr(r) != "MISS" || fmt.Sprint(r.titles()) != "[kedua pertama]" {
		t.Errorf("tepat TTL: %q %v, want MISS dengan artikel baru di atas", hdr(r), r.titles())
	}
}

// Cursor dan filter bagian dari kunci: bila tidak, halaman atau author yang salah akan disajikan.
func TestHTTPCachedPaginationAndFiltersReturnTheRightPages(t *testing.T) {
	api := newLiveAPIWith(t, liveOptions{cache: newTestCache(t, newTestClock(), nil)})
	sari := api.seed("Sari")
	budi := api.seed("Budi")
	const total = 23
	for i := 1; i <= total; i++ {
		who := sari
		if i%2 == 0 {
			who = budi
		}
		api.post(who, fmt.Sprintf("artikel %02d", i), "isi")
		time.Sleep(2 * time.Millisecond)
	}

	walk := func() ([]string, []string) {
		var titles, sources []string
		cursor := ""
		for pages := 0; pages < 10; pages++ {
			path := "/articles?limit=5"
			if cursor != "" {
				path += "&cursor=" + cursor
			}
			res := api.do("GET", path, nil)
			titles = append(titles, res.titles()...)
			sources = append(sources, hdr(res))
			next, _ := res.json["next_cursor"].(string)
			if next == "" {
				break
			}
			cursor = next
		}
		return titles, sources
	}
	first, src1 := walk()
	second, src2 := walk()

	if len(first) != total {
		t.Fatalf("jumlah = %d, want %d", len(first), total)
	}
	for i, title := range first {
		if want := fmt.Sprintf("artikel %02d", total-i); title != want {
			t.Fatalf("urutan[%d] = %q, want %q (halaman yang salah disajikan?)", i, title, want)
		}
	}
	if fmt.Sprint(first) != fmt.Sprint(second) {
		t.Error("penelusuran kedua (dari cache) berbeda dari yang pertama")
	}
	for _, s := range src1 {
		if s != "MISS" {
			t.Errorf("penelusuran pertama: %v", src1)
			break
		}
	}
	for _, s := range src2 {
		if s != "HIT" {
			t.Errorf("penelusuran kedua harus seluruhnya HIT: %v", src2)
			break
		}
	}

	a := api.do("GET", "/articles?author=sari&limit=50", nil)
	b := api.do("GET", "/articles?author=budi&limit=50", nil)
	if len(a.items()) != 12 || len(b.items()) != 11 || hdr(a) != "MISS" || hdr(b) != "MISS" {
		t.Errorf("filter author: sari=%d budi=%d %q %q", len(a.items()), len(b.items()), hdr(a), hdr(b))
	}
	if again := api.do("GET", "/articles?author=SARI&limit=50", nil); hdr(again) != "MISS" || len(again.items()) != 12 {
		t.Errorf("variasi huruf besar/kecil harus memuat sendiri tetapi hasilnya sama: %q %d", hdr(again), len(again.items()))
	}
}

func TestHTTPCacheCapacityLimits(t *testing.T) {
	t.Run("jumlah entri: LRU yang dibuang", func(t *testing.T) {
		c := newTestCache(t, newTestClock(), func(cfg *cache.Config) { cfg.MaxEntries = 3 })
		api := newLiveAPIWith(t, liveOptions{cache: c})
		api.post(api.seed("Budi"), "satu", "isi")

		for _, limit := range []int{1, 2, 3} {
			if r := api.do("GET", fmt.Sprintf("/articles?limit=%d", limit), nil); hdr(r) != "MISS" {
				t.Fatalf("limit=%d: %q", limit, hdr(r))
			}
		}
		if r := api.do("GET", "/articles?limit=1", nil); hdr(r) != "HIT" { // limit=1 menjadi paling baru dipakai
			t.Fatalf("limit=1 kedua: %q", hdr(r))
		}
		api.do("GET", "/articles?limit=4", nil) // entri ke-4: yang paling lama tidak dipakai (limit=2) dibuang
		s := c.Stats()
		if s.Entries != 3 || s.Evictions != 1 {
			t.Errorf("stats = %+v, want 3 entri dan 1 eviksi", s)
		}
		// Urutan tetap, MISS terakhir: memuat kunci yang hilang menyisipkannya dan mengusir entri lain.
		for _, check := range []struct {
			limit int
			want  string
		}{{1, "HIT"}, {3, "HIT"}, {4, "HIT"}, {2, "MISS"}} {
			if r := api.do("GET", fmt.Sprintf("/articles?limit=%d", check.limit), nil); hdr(r) != check.want {
				t.Errorf("limit=%d: %q, want %q", check.limit, hdr(r), check.want)
			}
		}
	})

	t.Run("byte terhitung: tidak pernah melewati batas", func(t *testing.T) {
		const maxBytes = 2500
		c := newTestCache(t, newTestClock(), func(cfg *cache.Config) { cfg.MaxBytes = maxBytes })
		api := newLiveAPIWith(t, liveOptions{cache: c})
		api.post(api.seed("Budi"), "satu", strings.Repeat("x", 380))

		api.do("GET", "/articles?limit=1", nil)
		one := c.Stats().Bytes
		if one == 0 || 2*one > maxBytes || 3*one <= maxBytes {
			t.Fatalf("prasyarat uji: satu entri = %d byte terhitung; harus muat 2 tetapi tidak 3 dalam %d", one, maxBytes)
		}
		for limit := 2; limit <= 6; limit++ {
			api.do("GET", fmt.Sprintf("/articles?limit=%d", limit), nil)
			if s := c.Stats(); s.Bytes > maxBytes {
				t.Fatalf("setelah limit=%d: %d byte terhitung melebihi batas %d", limit, s.Bytes, maxBytes)
			}
		}
		if s := c.Stats(); s.Entries != 2 || s.Evictions != 4 {
			t.Errorf("stats = %+v, want 2 entri dan 4 eviksi (6 kunci, 2 muat)", s)
		}
	})
}

// countingGate membungkus service nyata: menghitung panggilan ListArticles dan menahannya sampai dilepas.
type countingGate struct {
	httpapi.ArticleService
	calls   atomic.Int64
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *countingGate) ListArticles(ctx context.Context, in article.ListInput) (article.Page, error) {
	g.calls.Add(1)
	g.once.Do(func() { close(g.entered) })
	<-g.release
	return g.ArticleService.ListArticles(ctx, in)
}

func TestHTTPCacheSingleflightWithRealDatabase(t *testing.T) {
	const clients = 20
	gate := &countingGate{entered: make(chan struct{}), release: make(chan struct{})}
	api := newLiveAPIWith(t, liveOptions{
		cache: newTestCache(t, nil, nil),
		wrap:  func(inner httpapi.ArticleService) httpapi.ArticleService { gate.ArticleService = inner; return gate },
	})
	budi := api.seed("Budi")
	for i := 0; i < 3; i++ {
		api.post(budi, fmt.Sprintf("a%d", i), "isi pajak")
	}

	results := make(chan apiResult, clients)
	for i := 0; i < clients; i++ {
		go func() { results <- api.do(http.MethodGet, "/articles?query=pajak", nil) }()
	}
	<-gate.entered
	time.Sleep(150 * time.Millisecond)
	close(gate.release)

	counts := map[string]int{}
	var first string
	for i := 0; i < clients; i++ {
		r := <-results
		if r.status != 200 || len(r.items()) != 3 {
			t.Fatalf("status=%d %s", r.status, r.raw)
		}
		if first == "" {
			first = r.raw
		} else if r.raw != first {
			t.Fatal("isi respons berbeda antar klien")
		}
		counts[hdr(r)]++
	}
	if gate.calls.Load() != 1 {
		t.Errorf("query ke database sebanyak %d untuk %d klien serentak, want 1", gate.calls.Load(), clients)
	}
	if counts["MISS"] != 1 || counts["SHARED"] < clients/2 {
		t.Errorf("X-Cache = %v", counts)
	}
}
