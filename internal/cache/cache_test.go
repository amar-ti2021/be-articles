package cache

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *fakeClock { return &fakeClock{t: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)} }
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newCache(t *testing.T, mod func(*Config)) (*Cache, *fakeClock) {
	t.Helper()
	clock := newClock()
	cfg := DefaultConfig()
	cfg.Now = clock.Now
	if mod != nil {
		mod(&cfg)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c, clock
}

// counting menghitung eksekusi loader dan mengembalikan "v<n>" sehingga pemuatan ulang terlihat.
type counting struct{ n atomic.Int64 }

func (l *counting) load(context.Context) ([]byte, error) {
	return []byte(fmt.Sprintf("v%d", l.n.Add(1))), nil
}

// checkInvariants menghitung ulang byte dan jumlah entri dari struktur internal dan membandingkannya dengan
// penghitung cache serta batas konfigurasi. Dipakai di akhir hampir semua test kapasitas.
func checkInvariants(t *testing.T, c *Cache) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var sum int64
	n := 0
	for el := c.ll.Front(); el != nil; el = el.Next() {
		e := el.Value.(*entry)
		want := int64(len(e.value)) + int64(len(e.key)) + EntryOverhead
		if e.size != want {
			t.Errorf("entri %q: size tercatat %d, seharusnya %d", e.key, e.size, want)
		}
		if c.items[e.key] != el {
			t.Errorf("entri %q: peta dan list tidak sinkron", e.key)
		}
		sum += e.size
		n++
	}
	if sum != c.bytes {
		t.Errorf("byte tercatat %d != jumlah entri %d", c.bytes, sum)
	}
	if n != len(c.items) {
		t.Errorf("list %d entri != peta %d entri", n, len(c.items))
	}
	if n > c.cfg.MaxEntries {
		t.Errorf("entri %d melebihi MaxEntries %d", n, c.cfg.MaxEntries)
	}
	if c.bytes > c.cfg.MaxBytes {
		t.Errorf("byte terhitung %d melebihi MaxBytes %d", c.bytes, c.cfg.MaxBytes)
	}
}

func get(t *testing.T, c *Cache, key string, l *counting) (string, Source) {
	t.Helper()
	v, src, err := c.Get(context.Background(), key, l.load)
	if err != nil {
		t.Fatal(err)
	}
	return string(v), src
}

// Angka yang diputuskan proyek harus tetap sama; mengubahnya wajib disengaja dan disertai pembaruan docs/decisions.md.
func TestDefaultConfigMatchesDecisions(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.TTL != 5*time.Second || cfg.MaxEntries != 512 || cfg.MaxBytes != 64<<20 || cfg.MaxEntryBytes != 1<<20 || EntryOverhead != 256 {
		t.Errorf("konfigurasi bawaan menyimpang dari keputusan: %+v overhead=%d", cfg, EntryOverhead)
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	for name, mod := range map[string]func(*Config){
		"TTL nol":           func(c *Config) { c.TTL = 0 },
		"TTL negatif":       func(c *Config) { c.TTL = -time.Second },
		"MaxEntries nol":    func(c *Config) { c.MaxEntries = 0 },
		"MaxBytes nol":      func(c *Config) { c.MaxBytes = 0 },
		"MaxEntryBytes nol": func(c *Config) { c.MaxEntryBytes = 0 },
		"LoadTimeout nol":   func(c *Config) { c.LoadTimeout = 0 },
	} {
		cfg := DefaultConfig()
		mod(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: New harus menolak", name)
		}
	}
}

// --- TTL: sebelum dan sesudah kedaluwarsa ---

func TestTTLBoundary(t *testing.T) {
	c, clock := newCache(t, nil)
	l := &counting{}

	if v, src := get(t, c, "k", l); v != "v1" || src != Miss {
		t.Fatalf("awal: %s %v", v, src)
	}
	clock.Advance(5*time.Second - time.Nanosecond)
	if v, src := get(t, c, "k", l); v != "v1" || src != Hit {
		t.Errorf("1 ns sebelum TTL harus Hit dengan nilai lama: %s %v", v, src)
	}
	clock.Advance(time.Nanosecond) // tepat TTL
	if v, src := get(t, c, "k", l); v != "v2" || src != Miss {
		t.Errorf("tepat TTL harus Miss dan memuat ulang: %s %v", v, src)
	}
	if s := c.Stats(); s.Loads != 2 || s.Expired != 1 || s.Hits != 1 {
		t.Errorf("stats = %+v", s)
	}
	checkInvariants(t, c)
}

func TestHitDoesNotExtendTTL(t *testing.T) {
	c, clock := newCache(t, nil)
	l := &counting{}
	get(t, c, "k", l) // t=0
	clock.Advance(4 * time.Second)
	if _, src := get(t, c, "k", l); src != Hit {
		t.Fatal("t=4s harus Hit")
	}
	clock.Advance(time.Second) // t=5s: dihitung dari saat disimpan, bukan dari hit terakhir
	if v, src := get(t, c, "k", l); src != Miss || v != "v2" {
		t.Errorf("t=5s harus Miss meski baru di-hit pada t=4s: %s %v", v, src)
	}
}

func TestErrorsAreNotCached(t *testing.T) {
	c, _ := newCache(t, nil)
	boom := errors.New("boom")
	calls := 0
	load := func(context.Context) ([]byte, error) {
		calls++
		if calls == 1 {
			return nil, boom
		}
		return []byte("ok"), nil
	}
	if _, _, err := c.Get(context.Background(), "k", load); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	v, src, err := c.Get(context.Background(), "k", load)
	if err != nil || string(v) != "ok" || src != Miss || calls != 2 {
		t.Errorf("setelah galat harus memuat ulang: %s %v %v calls=%d", v, src, err, calls)
	}
	if s := c.Stats(); s.Entries != 1 {
		t.Errorf("entries = %d", s.Entries)
	}
}

func TestExpiredEntriesAreSweptWithoutBeingRead(t *testing.T) {
	c, clock := newCache(t, nil)
	l := &counting{}
	for _, k := range []string{"a", "b", "c"} {
		get(t, c, k, l)
	}
	clock.Advance(5 * time.Second)
	get(t, c, "d", l) // penyimpanan memicu sapuan; a, b, c tidak pernah dibaca lagi
	s := c.Stats()
	if s.Entries != 1 || s.Expired != 3 {
		t.Errorf("entries=%d expired=%d, want 1 dan 3", s.Entries, s.Expired)
	}
	checkInvariants(t, c)
}

// --- kapasitas ---

func TestMaxEntriesEvictsLeastRecentlyUsed(t *testing.T) {
	c, _ := newCache(t, func(c *Config) { c.MaxEntries = 3 })
	l := &counting{}
	get(t, c, "a", l)
	get(t, c, "b", l)
	get(t, c, "c", l)
	get(t, c, "a", l) // a menjadi paling baru dipakai; b paling lama
	get(t, c, "d", l) // melebihi 3 entri: b dibuang

	// Urutan tetap: memeriksa kunci yang hilang (Miss) menyisipkannya dan mengusir entri lain, jadi dilakukan terakhir.
	for _, check := range []struct {
		key  string
		want Source
	}{{"a", Hit}, {"c", Hit}, {"d", Hit}, {"b", Miss}} {
		if _, src := get(t, c, check.key, l); src != check.want {
			t.Errorf("%s: %v, want %v", check.key, src, check.want)
		}
	}
	if s := c.Stats(); s.Evictions < 1 {
		t.Errorf("stats = %+v", s)
	}
	checkInvariants(t, c)
}

func TestMaxBytesCountsValueKeyAndOverhead(t *testing.T) {
	value := strings.Repeat("x", 100)
	size := int64(len(value) + len("k1") + EntryOverhead) // 358
	c, _ := newCache(t, func(c *Config) { c.MaxBytes = 2*size + 10; c.MaxEntries = 100 })
	load := func(context.Context) ([]byte, error) { return []byte(value), nil }
	put := func(k string) { c.Get(context.Background(), k, load) }

	put("k1")
	if got := c.Stats().Bytes; got != size {
		t.Fatalf("byte terhitung = %d, want %d (100 nilai + 2 kunci + %d overhead)", got, size, EntryOverhead)
	}
	put("k2")
	put("k3") // dua entri sudah 716 <= 726; entri ketiga memaksa k1 (paling lama) keluar
	s := c.Stats()
	if s.Entries != 2 || s.Bytes != 2*size || s.Evictions != 1 {
		t.Errorf("stats = %+v, want 2 entri, %d byte, 1 eviksi", s, 2*size)
	}
	if _, src, _ := c.Get(context.Background(), "k1", load); src != Miss {
		t.Errorf("k1 seharusnya sudah dibuang")
	}
	checkInvariants(t, c)
}

func TestOversizeValueIsServedButNotStored(t *testing.T) {
	c, _ := newCache(t, func(c *Config) { c.MaxEntryBytes = 100 })
	calls := 0
	mk := func(n int) Loader {
		return func(context.Context) ([]byte, error) { calls++; return []byte(strings.Repeat("x", n)), nil }
	}

	if v, _, err := c.Get(context.Background(), "besar", mk(101)); err != nil || len(v) != 101 {
		t.Fatalf("nilai di atas batas tetap harus dikembalikan: len=%d err=%v", len(v), err)
	}
	if s := c.Stats(); s.Entries != 0 || s.Bytes != 0 || s.Rejected != 1 {
		t.Errorf("101 byte: stats = %+v, want tidak tersimpan", s)
	}
	c.Get(context.Background(), "besar", mk(101))
	if calls != 2 {
		t.Errorf("nilai yang tidak disimpan harus dimuat ulang: calls=%d", calls)
	}

	c.Get(context.Background(), "pas", mk(100)) // tepat batas: disimpan
	if s := c.Stats(); s.Entries != 1 {
		t.Errorf("100 byte tepat batas harus disimpan: %+v", s)
	}
	checkInvariants(t, c)
}

func TestEntryLargerThanTotalBudgetIsRejected(t *testing.T) {
	c, _ := newCache(t, func(c *Config) { c.MaxBytes = 300; c.MaxEntryBytes = 1000 })
	v, _, err := c.Get(context.Background(), "k", func(context.Context) ([]byte, error) { return make([]byte, 100), nil })
	if err != nil || len(v) != 100 {
		t.Fatal(err)
	}
	// 100 + 1 + 256 = 357 > 300: lolos MaxEntryBytes tetapi tidak muat di MaxBytes.
	if s := c.Stats(); s.Entries != 0 || s.Rejected != 1 {
		t.Errorf("stats = %+v", s)
	}
}

func TestReplacingAnEntryKeepsAccountingExact(t *testing.T) {
	c, clock := newCache(t, nil)
	for i, n := range []int{10, 5000, 7, 300} {
		n := n
		c.Get(context.Background(), "k", func(context.Context) ([]byte, error) { return make([]byte, n), nil })
		clock.Advance(6 * time.Second) // kedaluwarsa, sehingga Get berikutnya memuat dan mengganti
		_ = i
	}
	checkInvariants(t, c)
	if s := c.Stats(); s.Entries > 1 {
		t.Errorf("kunci sama tidak boleh menggandakan entri: %+v", s)
	}
}

// Uji acak bersama dengan -race: invarian tetap berlaku di bawah beban serentak dan kapasitas sempit.
func TestConcurrentStressKeepsInvariants(t *testing.T) {
	c, clock := newCache(t, func(c *Config) { c.MaxEntries = 8; c.MaxBytes = 4000; c.MaxEntryBytes = 600 })
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			r := rand.New(rand.NewSource(seed))
			for i := 0; i < 400; i++ {
				key := fmt.Sprintf("k%d", r.Intn(30))
				n := r.Intn(800)
				c.Get(context.Background(), key, func(context.Context) ([]byte, error) { return make([]byte, n), nil })
				if r.Intn(20) == 0 {
					clock.Advance(time.Second)
				}
			}
		}(int64(g))
	}
	wg.Wait()
	checkInvariants(t, c)
}

// --- singleflight ---

func TestSingleflightCollapsesConcurrentLoads(t *testing.T) {
	const callers = 50
	c, _ := newCache(t, nil)

	var loads atomic.Int64
	entered := make(chan struct{})
	release := make(chan struct{})
	load := func(context.Context) ([]byte, error) {
		if loads.Add(1) == 1 {
			close(entered)
		}
		<-release
		return []byte("hasil"), nil
	}

	type result struct {
		v   string
		src Source
		err error
	}
	results := make(chan result, callers)
	var arrived atomic.Int64
	for i := 0; i < callers; i++ {
		go func() {
			arrived.Add(1)
			v, src, err := c.Get(context.Background(), "panas", load)
			results <- result{string(v), src, err}
		}()
	}
	<-entered
	for arrived.Load() < callers { // semua pemanggil sudah berangkat sebelum pemuatan dilepas
		runtime.Gosched()
	}
	time.Sleep(50 * time.Millisecond) // beri waktu pengikut masuk ke flight yang sedang berjalan
	close(release)

	counts := map[Source]int{}
	for i := 0; i < callers; i++ {
		r := <-results
		if r.err != nil || r.v != "hasil" {
			t.Fatalf("hasil = %+v", r)
		}
		counts[r.src]++
	}
	if loads.Load() != 1 {
		t.Errorf("loader dieksekusi %d kali untuk %d pemanggil serentak, want 1", loads.Load(), callers)
	}
	if counts[Miss] != 1 || counts[Miss]+counts[Shared]+counts[Hit] != callers {
		t.Errorf("sumber = %v, want tepat satu Miss", counts)
	}
	if counts[Shared] < callers/2 {
		t.Errorf("hanya %d dari %d pemanggil berbagi pemuatan; uji tidak menjalankan konkurensi yang dimaksud", counts[Shared], callers)
	}
	s := c.Stats()
	if s.Loads != 1 || s.Shared != uint64(counts[Shared]) {
		t.Errorf("stats = %+v, sumber = %v", s, counts)
	}
}

func TestSingleflightDoesNotShareAcrossKeys(t *testing.T) {
	c, _ := newCache(t, nil)
	var inFlight, peak atomic.Int64
	release := make(chan struct{})
	load := func(context.Context) ([]byte, error) {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		<-release
		inFlight.Add(-1)
		return []byte("x"), nil
	}
	var wg sync.WaitGroup
	for _, k := range []string{"a", "b"} {
		wg.Add(1)
		go func() { defer wg.Done(); c.Get(context.Background(), k, load) }()
	}
	deadline := time.Now().Add(2 * time.Second)
	for inFlight.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	if peak.Load() != 2 {
		t.Errorf("dua kunci berbeda harus dimuat bersamaan, puncak serentak = %d", peak.Load())
	}
}

func TestLeaderCancellationDoesNotFailFollowers(t *testing.T) {
	c, _ := newCache(t, nil)
	started := make(chan struct{})
	release := make(chan struct{})
	var loads atomic.Int64
	load := func(ctx context.Context) ([]byte, error) {
		loads.Add(1)
		close(started)
		select {
		case <-release:
			return []byte("selesai"), nil
		case <-ctx.Done():
			return nil, ctx.Err() // terjadi bila konteks pemuatan ikut dibatalkan: itu yang dicegah
		}
	}

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderDone := make(chan error, 1)
	go func() { _, _, err := c.Get(leaderCtx, "k", load); leaderDone <- err }()
	<-started

	followerDone := make(chan Source, 1)
	var followerErr atomic.Value
	go func() {
		v, src, err := c.Get(context.Background(), "k", load)
		if err != nil || string(v) != "selesai" {
			followerErr.Store(fmt.Sprintf("v=%q err=%v", v, err))
		}
		followerDone <- src
	}()
	time.Sleep(30 * time.Millisecond) // pengikut sudah menunggu flight yang sama

	cancelLeader()
	if err := <-leaderDone; !errors.Is(err, context.Canceled) {
		t.Errorf("leader harus segera kembali dengan context.Canceled, dapat %v", err)
	}
	close(release)

	if src := <-followerDone; src != Shared && src != Hit {
		t.Errorf("sumber pengikut = %v", src)
	}
	if e := followerErr.Load(); e != nil {
		t.Errorf("pengikut ikut gagal akibat pembatalan leader: %v", e)
	}
	if loads.Load() != 1 {
		t.Errorf("loads = %d", loads.Load())
	}
	if _, src, _ := c.Get(context.Background(), "k", load); src != Hit {
		t.Errorf("hasil pemuatan yang pemanggilnya sudah batal tetap harus mengisi cache, sumber = %v", src)
	}
}

func TestCancelledCallerReturnsImmediatelyAndFlightStillFillsCache(t *testing.T) {
	c, _ := newCache(t, nil)
	release := make(chan struct{})
	load := func(context.Context) ([]byte, error) { <-release; return []byte("v"), nil }

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := c.Get(ctx, "k", load)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Fatalf("err=%v setelah %v; pemanggil harus kembali saat konteksnya habis", err, time.Since(start))
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for c.Stats().Entries == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if c.Stats().Entries != 1 {
		t.Error("pemuatan yang pemanggilnya sudah menyerah tetap harus mengisi cache")
	}
}

func TestLoadHasItsOwnTimeout(t *testing.T) {
	c, _ := newCache(t, func(c *Config) { c.LoadTimeout = 40 * time.Millisecond })
	_, _, err := c.Get(context.Background(), "k", func(ctx context.Context) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want DeadlineExceeded dari LoadTimeout", err)
	}
	if c.Stats().Entries != 0 {
		t.Error("pemuatan yang gagal tidak boleh disimpan")
	}
}

type ctxKey struct{}

func TestLoaderContextKeepsValues(t *testing.T) {
	c, _ := newCache(t, nil)
	ctx := context.WithValue(context.Background(), ctxKey{}, "request-123")
	var got any
	c.Get(ctx, "k", func(ctx context.Context) ([]byte, error) { got = ctx.Value(ctxKey{}); return []byte("x"), nil })
	if got != "request-123" {
		t.Errorf("nilai konteks hilang: %v (id permintaan dipakai untuk log)", got)
	}
}

func TestLoaderPanicBecomesErrorAndIsNotCached(t *testing.T) {
	c, _ := newCache(t, nil)
	_, _, err := c.Get(context.Background(), "k", func(context.Context) ([]byte, error) { panic("rahasia internal") })
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != "rahasia internal" || len(pe.Stack) == 0 {
		t.Fatalf("err = %v, want *PanicError dengan stack", err)
	}
	if c.Stats().Entries != 0 {
		t.Error("panic tidak boleh disimpan")
	}
	l := &counting{}
	if v, src := get(t, c, "k", l); v != "v1" || src != Miss {
		t.Errorf("cache harus tetap berfungsi setelah panic: %s %v", v, src)
	}
}

// --- akuntansi terhadap heap sungguhan ---

func heapAfterGC() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// Mengukur apakah byte terhitung (nilai + kunci + EntryOverhead) menutupi pemakaian heap sungguhan. Ini jawaban atas
// "belum diukur" di docs/decisions.md; angkanya dicatat lewat t.Log (docs/evidence/06-*).
//
// Temuan: untuk respons kecil/sedang perkiraan menutupi (overhead nyata ~220 B < 256 B). Untuk objek besar alokator Go
// membulatkan ke kelipatan halaman 8 KiB (dan ke kelas ukuran untuk objek <= 32 KiB), sehingga heap nyata bisa SEDIKIT di
// atas byte terhitung; kasus terburuk adalah nilai sedikit di atas batas kelas ukuran (32 KiB + 1 byte, ~+25%).
// Karena itu batas atas yang dijamin di sini adalah realBound = 1,30 x byte terhitung, bukan 1,00.
const realBound = 1.30

func TestAccountedBytesVersusRealHeap(t *testing.T) {
	cases := []struct {
		name        string
		valueSize   int
		loads       int
		wantEntries int
	}{
		{"1 KiB (overhead per entri dominan)", 1 << 10, 512, 512},
		{"20 KiB", 20 << 10, 512, 512},
		{"32 KiB + 1 byte (pembulatan alokator terburuk)", 32<<10 + 1, 512, 512},
		{"125 KiB (byte terhitung mendekati 64 MiB)", 125 << 10, 512, 512},
		{"1 MiB = batas per entri (hanya 63 muat: kunci + overhead membuat 64 melewati 64 MiB)", 1 << 20, 64, 63},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			before := heapAfterGC()
			for i := 0; i < tc.loads; i++ {
				// Kunci berukuran realistis: kunci GET /articles ~ 60-300 byte.
				key := fmt.Sprintf("q=5:pajak|a=0:|l=20|c=60:%s", strings.Repeat(fmt.Sprintf("%04d", i), 15))
				n := tc.valueSize
				c.Get(context.Background(), key, func(context.Context) ([]byte, error) { return make([]byte, n), nil })
			}
			after := heapAfterGC()
			s := c.Stats()
			runtime.KeepAlive(c)

			real := int64(after) - int64(before)
			ratio := float64(real) / float64(s.Bytes)
			t.Logf("entri=%d  byte terhitung=%d (%.2f MiB)  heap nyata=%d (%.2f MiB)  nyata/terhitung=%.3f", s.Entries, s.Bytes,
				float64(s.Bytes)/(1<<20), real, float64(real)/(1<<20), ratio)

			if s.Entries != tc.wantEntries {
				t.Fatalf("entri = %d, want %d", s.Entries, tc.wantEntries)
			}
			if s.Bytes > cfg.MaxBytes {
				t.Errorf("byte terhitung %d > MaxBytes %d", s.Bytes, cfg.MaxBytes)
			}
			if limit := int64(float64(s.Bytes)*realBound) + 64<<10; real > limit {
				t.Errorf("heap nyata %d melebihi %.2f x byte terhitung %d: perkiraan terlalu optimistis", real, realBound, s.Bytes)
			}
			if ratio < 0.85 {
				t.Errorf("heap nyata hanya %.2f x byte terhitung: perkiraan terlalu boros, periksa EntryOverhead", ratio)
			}
		})
	}
}

// Pemuatan ganda yang terjadi di celah antara lookup pertama dan masuknya ke flight (flight sebelumnya sudah selesai
// dan dihapus dari grup, hasilnya sudah ada di cache). Tanpa pemeriksaan ulang di dalam flight, sebagian pemanggil
// memuat lagi. Loader sengaja cepat supaya celah itu sering terjadi; TTL tidak habis, jadi tiap putaran harus tepat
// satu pemuatan.
func TestNoDuplicateLoadsUnderContention(t *testing.T) {
	c, _ := newCache(t, nil)
	const rounds, callers = 300, 32
	var loads atomic.Int64
	for r := 0; r < rounds; r++ {
		key := fmt.Sprintf("putaran-%d", r)
		var start sync.WaitGroup
		start.Add(1)
		var wg sync.WaitGroup
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				start.Wait()
				c.Get(context.Background(), key, func(context.Context) ([]byte, error) { loads.Add(1); return []byte("x"), nil })
			}()
		}
		start.Done()
		wg.Wait()
	}
	if loads.Load() != rounds {
		t.Errorf("pemuatan = %d untuk %d kunci, want tepat %d (satu per kunci)", loads.Load(), rounds, rounds)
	}
}
