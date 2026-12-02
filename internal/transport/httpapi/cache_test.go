package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"article-be/internal/article"
	"article-be/internal/cache"
	"article-be/internal/transport/httpapi"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newTestClock() *testClock { return &testClock{t: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)} }
func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newTestCache(t *testing.T, clock *testClock, mod func(*cache.Config)) *cache.Cache {
	t.Helper()
	cfg := cache.DefaultConfig()
	if clock != nil {
		cfg.Now = clock.Now
	}
	if mod != nil {
		mod(&cfg)
	}
	c, err := cache.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func cachedHandler(svc httpapi.ArticleService, c *cache.Cache) http.Handler {
	return httpapi.New(httpapi.Config{Service: svc, ListCache: c})
}

func xcache(r response) string { return r.Header().Get("X-Cache") }

func TestListCacheHitsAndMisses(t *testing.T) {
	svc := &fakeService{page: article.Page{Items: []article.Article{newSample()}}}
	h := cachedHandler(svc, newTestCache(t, newTestClock(), nil))

	first := send(t, h, http.MethodGet, "/articles?query=pajak", "", nil)
	second := send(t, h, http.MethodGet, "/articles?query=pajak", "", nil)
	if xcache(first) != "MISS" || xcache(second) != "HIT" {
		t.Errorf("X-Cache = %q lalu %q, want MISS lalu HIT", xcache(first), xcache(second))
	}
	if len(svc.listed) != 1 {
		t.Errorf("service dipanggil %d kali, want 1", len(svc.listed))
	}
	if first.Body.String() != second.Body.String() || first.Code != 200 || second.Code != 200 {
		t.Errorf("isi respons harus identik byte demi byte:\n%s\n%s", first.Body.String(), second.Body.String())
	}
	if second.Header().Get("Content-Length") == "" || second.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("header respons dari cache tidak lengkap: %v", second.Header())
	}
}

func TestListCacheKey(t *testing.T) {
	// Masukan yang setara menurut domain berbagi satu entri; semua yang berbeda terpisah.
	tests := []struct {
		name       string
		a, b       string
		wantShared bool
	}{
		{"tanpa parameter vs limit bawaan eksplisit", "/articles", "/articles?limit=20", true},
		{"query kosong vs query hanya whitespace", "/articles?query=", "/articles?query=%20%09", true},
		{"author kosong vs hanya whitespace", "/articles", "/articles?author=%20%20", true},
		{"urutan parameter tidak berpengaruh", "/articles?query=a&author=b", "/articles?author=b&query=a", true},
		{"limit berbeda", "/articles?limit=5", "/articles?limit=6", false},
		{"query berbeda", "/articles?query=a", "/articles?query=b", false},
		{"author berbeda", "/articles?author=a", "/articles?author=b", false},
		{"query vs author dengan isi sama", "/articles?query=a", "/articles?author=a", false},
		{"cursor berbeda", "/articles?cursor=aaa", "/articles?cursor=bbb", false},
		// Tanpa awalan panjang kedua masukan ini sama-sama menjadi "q=x|a=y|a=|l=20|c=" (tabrakan antar bidang).
		{"batas bidang tidak ambigu", "/articles?query=x%7Ca%3Dy", "/articles?query=x&author=y%7Ca%3D", false},
		// Sengaja tidak dinormalisasi lebih jauh: aturan huruf besar/kecil dan spasi dalam nilai hanya ada di database.
		// Kunci yang lebih halus hanya menurunkan hit rate; kunci yang lebih kasar akan menyajikan hasil yang salah.
		{"huruf besar/kecil dianggap berbeda", "/articles?query=Pajak", "/articles?query=pajak", false},
		{"spasi di dalam nilai dianggap berbeda", "/articles?author=a+b", "/articles?author=a++b", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{}
			h := cachedHandler(svc, newTestCache(t, newTestClock(), nil))
			// Cursor tidak valid ditolak service sungguhan, tetapi fakeService menerimanya: yang diuji hanya kunci.
			send(t, h, http.MethodGet, tc.a, "", nil)
			send(t, h, http.MethodGet, tc.b, "", nil)
			if shared := len(svc.listed) == 1; shared != tc.wantShared {
				t.Errorf("service dipanggil %d kali; berbagi entri = %v, want %v", len(svc.listed), shared, tc.wantShared)
			}
		})
	}
}

func TestListCacheDoesNotStoreErrors(t *testing.T) {
	ve := &article.ValidationError{Field: "limit", Code: article.CodeOutOfRange, Message: "limit must be between 1 and 50"}
	for name, err := range map[string]error{"validasi 400": ve, "galat internal 500": errors.New("db mati"), "cursor rusak 400": article.ErrInvalidCursor} {
		t.Run(name, func(t *testing.T) {
			svc := &fakeService{err: err}
			h := cachedHandler(svc, newTestCache(t, newTestClock(), nil))
			r1 := send(t, h, http.MethodGet, "/articles?limit=999", "", nil)
			if r1.Code < 400 || xcache(r1) != "" {
				t.Errorf("galat: status=%d X-Cache=%q (galat tidak boleh berlabel cache)", r1.Code, xcache(r1))
			}
			// Setelah pulih, permintaan yang sama harus dilayani nyata, bukan galat lama.
			svc.err = nil
			r2 := send(t, h, http.MethodGet, "/articles?limit=999", "", nil)
			if r2.Code != 200 || xcache(r2) != "MISS" || len(svc.listed) != 2 {
				t.Errorf("setelah pulih: status=%d X-Cache=%q panggilan=%d; galat tidak boleh tersimpan", r2.Code, xcache(r2), len(svc.listed))
			}
		})
	}
}

func TestListCacheOnlyAppliesToListEndpoint(t *testing.T) {
	svc := &fakeService{article: newSample()}
	h := cachedHandler(svc, newTestCache(t, newTestClock(), nil))
	body := `{"author_id":"` + sampleAuthor.String() + `","title":"t","body":"b"}`
	for i := 0; i < 2; i++ {
		if r := send(t, h, http.MethodPost, "/articles", body, jsonHeader); r.Header().Get("X-Cache") != "" || r.Code != 201 {
			t.Errorf("POST: status=%d X-Cache=%q", r.Code, r.Header().Get("X-Cache"))
		}
		if r := send(t, h, http.MethodPatch, "/articles/"+sampleArticle.String(), `{"title":"x"}`, jsonHeader); r.Header().Get("X-Cache") != "" || r.Code != 200 {
			t.Errorf("PATCH: status=%d X-Cache=%q", r.Code, r.Header().Get("X-Cache"))
		}
	}
	if len(svc.created) != 2 || len(svc.updated) != 2 {
		t.Errorf("tulis tidak boleh pernah dilayani dari cache: created=%d updated=%d", len(svc.created), len(svc.updated))
	}
}

func TestListWithoutCacheHasNoCacheHeader(t *testing.T) {
	svc := &fakeService{}
	h := newHandler(svc)
	send(t, h, http.MethodGet, "/articles", "", nil)
	r := send(t, h, http.MethodGet, "/articles", "", nil)
	if xcache(r) != "" || len(svc.listed) != 2 {
		t.Errorf("tanpa cache: X-Cache=%q panggilan=%d", xcache(r), len(svc.listed))
	}
}

func TestListCacheRespectsEntrySizeLimit(t *testing.T) {
	big := newSample()
	big.Body = strings.Repeat("a", 5000)
	svc := &fakeService{page: article.Page{Items: []article.Article{big}}}
	c := newTestCache(t, newTestClock(), func(cfg *cache.Config) { cfg.MaxEntryBytes = 4096 })
	h := cachedHandler(svc, c)

	r1 := send(t, h, http.MethodGet, "/articles", "", nil)
	r2 := send(t, h, http.MethodGet, "/articles", "", nil)
	if r1.Code != 200 || r2.Code != 200 || xcache(r1) != "MISS" || xcache(r2) != "MISS" {
		t.Errorf("respons di atas batas harus tetap dilayani tetapi tidak di-cache: %d/%d %q/%q", r1.Code, r2.Code, xcache(r1), xcache(r2))
	}
	if s := c.Stats(); s.Entries != 0 || s.Rejected != 2 {
		t.Errorf("stats = %+v", s)
	}
}

func TestListCachePanicIsContained(t *testing.T) {
	h := cachedHandler(&fakeService{panicOn: true}, newTestCache(t, newTestClock(), nil))
	r := send(t, h, http.MethodGet, "/articles", "", nil)
	if r.Code != 500 || r.errorField(t, "code") != "internal_error" || strings.Contains(r.Body.String(), "rahasia") {
		t.Errorf("status=%d %s", r.Code, r.Body.String())
	}
	// Server tetap hidup dan melayani permintaan lain.
	if r := send(t, h, http.MethodGet, "/healthz", "", nil); r.Code != 200 {
		t.Errorf("healthz setelah panic = %d", r.Code)
	}
}

// gateService menahan ListArticles sampai dilepas dan menghitung panggilan.
type gateService struct {
	fakeService
	calls   atomic.Int64
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gateService) ListArticles(ctx context.Context, in article.ListInput) (article.Page, error) {
	g.calls.Add(1)
	g.once.Do(func() { close(g.entered) })
	<-g.release
	return article.Page{Items: []article.Article{newSample()}}, nil
}

func TestListCacheSingleflightOverHTTP(t *testing.T) {
	const clients = 25
	g := &gateService{entered: make(chan struct{}), release: make(chan struct{})}
	srv := httptest.NewServer(cachedHandler(g, newTestCache(t, nil, nil)))
	defer srv.Close()

	type out struct {
		cache string
		body  string
		code  int
	}
	results := make(chan out, clients)
	for i := 0; i < clients; i++ {
		go func() {
			resp, err := http.Get(srv.URL + "/articles?query=pajak")
			if err != nil {
				results <- out{code: -1}
				return
			}
			defer resp.Body.Close()
			var sb strings.Builder
			buf := make([]byte, 4096)
			for {
				n, rerr := resp.Body.Read(buf)
				sb.Write(buf[:n])
				if rerr != nil {
					break
				}
			}
			results <- out{resp.Header.Get("X-Cache"), sb.String(), resp.StatusCode}
		}()
	}
	<-g.entered
	time.Sleep(150 * time.Millisecond) // beri waktu semua klien tiba dan menunggu pemuatan yang sedang berjalan
	close(g.release)

	counts := map[string]int{}
	var first string
	for i := 0; i < clients; i++ {
		r := <-results
		if r.code != 200 {
			t.Fatalf("status = %d", r.code)
		}
		if first == "" {
			first = r.body
		} else if r.body != first {
			t.Fatal("respons dari klien berbeda isi")
		}
		counts[r.cache]++
	}
	if g.calls.Load() != 1 {
		t.Errorf("service dipanggil %d kali untuk %d klien serentak, want 1", g.calls.Load(), clients)
	}
	if counts["MISS"] != 1 || counts["SHARED"] < clients/2 {
		t.Errorf("X-Cache = %v, want tepat 1 MISS dan sebagian besar SHARED", counts)
	}
}
