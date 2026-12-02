// Package cache adalah cache in-process untuk byte respons: TTL pendek, eviksi LRU, dua batas kapasitas (jumlah entri
// dan byte terhitung), dan singleflight agar permintaan serentak untuk kunci yang sama hanya memicu satu pemuatan.
//
// Paket ini tidak mengenal HTTP, artikel, atau Postgres. Aturan lengkap dan alasan angkanya ada di docs/decisions.md
// ("Cache in-process" dan "Apa yang dihitung dalam batas memori cache").
package cache

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

// Nilai bawaan (keputusan proyek). Semuanya eksplisit dan dijaga oleh TestDefaultConfigMatchesDecisions.
const (
	DefaultTTL           = 5 * time.Second
	DefaultMaxEntries    = 512
	DefaultMaxBytes      = 64 << 20 // byte TERHITUNG, bukan memori proses; lihat EntryOverhead
	DefaultMaxEntryBytes = 1 << 20  // panjang nilai (JSON respons); lebih besar dari ini tidak disimpan
	DefaultLoadTimeout   = 10 * time.Second

	// EntryOverhead adalah perkiraan byte tetap per entri (struct, node list, entri map) yang ditambahkan ke
	// panjang nilai dan panjang kunci. Diukur terhadap heap sungguhan di TestAccountedBytesVersusRealHeap.
	EntryOverhead = 256
)

// Config mengatur Cache. Semua batas wajib positif.
type Config struct {
	TTL           time.Duration
	MaxEntries    int
	MaxBytes      int64
	MaxEntryBytes int
	// LoadTimeout membatasi satu pemuatan. Pemuatan dilepas dari pembatalan pemanggil pertama (lihat Get), jadi
	// butuh batas waktunya sendiri.
	LoadTimeout time.Duration
	// Now dapat diganti di test; nil berarti time.Now.
	Now func() time.Time
}

// DefaultConfig mengembalikan konfigurasi proyek.
func DefaultConfig() Config {
	return Config{
		TTL: DefaultTTL, MaxEntries: DefaultMaxEntries, MaxBytes: DefaultMaxBytes,
		MaxEntryBytes: DefaultMaxEntryBytes, LoadTimeout: DefaultLoadTimeout,
	}
}

// Source menyatakan dari mana hasil Get berasal.
type Source int

const (
	// Hit: dari cache, tanpa pemuatan.
	Hit Source = iota + 1
	// Miss: pemanggil ini yang memuat (menjadi "leader" singleflight).
	Miss
	// Shared: pemanggil ini menunggu pemuatan milik pemanggil lain.
	Shared
)

func (s Source) String() string {
	switch s {
	case Hit:
		return "HIT"
	case Miss:
		return "MISS"
	case Shared:
		return "SHARED"
	}
	return ""
}

// Loader memuat nilai untuk satu kunci. Hasilnya TIDAK boleh diubah setelah dikembalikan: slice yang sama dibagikan
// ke semua pemanggil dan disimpan di cache.
type Loader func(ctx context.Context) ([]byte, error)

// PanicError dikembalikan jika Loader panik. Loader berjalan di goroutine singleflight, di luar jangkauan recover
// milik pemanggil, sehingga panic harus ditangkap di sini agar tidak mematikan proses.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic di loader cache: %v", e.Value) }

// Stats adalah cuplikan penghitung dan pemakaian saat ini.
type Stats struct {
	Hits      uint64 // Get dilayani dari cache
	Loads     uint64 // jumlah eksekusi Loader
	Shared    uint64 // Get yang dilayani oleh pemuatan pemanggil lain
	Evictions uint64 // entri dibuang karena batas kapasitas (LRU)
	Expired   uint64 // entri dibuang karena TTL lewat
	Rejected  uint64 // nilai tidak disimpan karena di atas batas ukuran
	Entries   int
	Bytes     int64 // byte terhitung saat ini
}

type entry struct {
	key     string
	value   []byte
	expires time.Time
	size    int64
}

// Cache aman dipakai banyak goroutine.
type Cache struct {
	cfg   Config
	now   func() time.Time
	group singleflight.Group

	mu        sync.Mutex
	ll        *list.List // depan = paling baru dipakai
	items     map[string]*list.Element
	bytes     int64
	lastSweep time.Time
	stats     Stats
}

// New memvalidasi cfg lalu membuat Cache.
func New(cfg Config) (*Cache, error) {
	switch {
	case cfg.TTL <= 0:
		return nil, errors.New("cache: TTL harus positif")
	case cfg.MaxEntries <= 0:
		return nil, errors.New("cache: MaxEntries harus positif")
	case cfg.MaxBytes <= 0:
		return nil, errors.New("cache: MaxBytes harus positif")
	case cfg.MaxEntryBytes <= 0:
		return nil, errors.New("cache: MaxEntryBytes harus positif")
	case cfg.LoadTimeout <= 0:
		return nil, errors.New("cache: LoadTimeout harus positif")
	}
	c := &Cache{cfg: cfg, now: cfg.Now, ll: list.New(), items: make(map[string]*list.Element)}
	if c.now == nil {
		c.now = time.Now
	}
	c.lastSweep = c.now()
	return c, nil
}

// Get mengembalikan nilai untuk key: dari cache jika masih berlaku, jika tidak lewat load. Permintaan serentak untuk
// key yang sama berbagi satu pemuatan (singleflight).
//
// Pemuatan memakai konteks yang dilepas dari pembatalan ctx (nilai konteks tetap ada) dan dibatasi LoadTimeout.
// Alasannya: bila pemanggil pertama membatalkan permintaannya, pemanggil lain yang menunggu pemuatan yang sama tidak
// boleh ikut gagal. Pemanggil yang ctx-nya dibatalkan langsung kembali dengan ctx.Err(), dan pemuatan tetap selesai
// serta mengisi cache. Galat dari Loader tidak disimpan.
func (c *Cache) Get(ctx context.Context, key string, load Loader) ([]byte, Source, error) {
	if v, ok := c.lookup(key); ok {
		return v, Hit, nil
	}

	var led, fromCache atomic.Bool
	ch := c.group.DoChan(key, func() (any, error) {
		led.Store(true)
		// Periksa ulang: pemuatan lain bisa saja selesai antara lookup di atas dan masuknya kita ke flight ini.
		if v, ok := c.lookup(key); ok {
			fromCache.Store(true)
			return v, nil
		}
		return c.runLoad(ctx, key, load)
	})

	select {
	case res := <-ch:
		if res.Err != nil {
			return nil, Miss, res.Err
		}
		v := res.Val.([]byte)
		switch {
		case led.Load() && fromCache.Load():
			return v, Hit, nil
		case led.Load():
			return v, Miss, nil
		default:
			c.mu.Lock()
			c.stats.Shared++
			c.mu.Unlock()
			return v, Shared, nil
		}
	case <-ctx.Done():
		return nil, Miss, ctx.Err()
	}
}

func (c *Cache) runLoad(parent context.Context, key string, load Loader) (v any, err error) {
	defer func() {
		if p := recover(); p != nil {
			v, err = nil, &PanicError{Value: p, Stack: debug.Stack()}
		}
	}()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), c.cfg.LoadTimeout)
	defer cancel()

	c.mu.Lock()
	c.stats.Loads++
	c.mu.Unlock()

	b, err := load(ctx)
	if err != nil {
		return nil, err
	}
	c.store(key, b)
	return b, nil
}

// lookup mengembalikan nilai yang masih berlaku dan menandainya sebagai paling baru dipakai. TTL dihitung dari saat
// disimpan dan TIDAK diperpanjang oleh hit, supaya kebasian terbatas tepat TTL.
func (c *Cache) lookup(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	e := el.Value.(*entry)
	if !c.now().Before(e.expires) {
		c.removeLocked(el)
		c.stats.Expired++
		return nil, false
	}
	c.ll.MoveToFront(el)
	c.stats.Hits++
	return e.value, true
}

func (c *Cache) store(key string, value []byte) {
	size := int64(len(value)) + int64(len(key)) + EntryOverhead

	c.mu.Lock()
	defer c.mu.Unlock()

	if el, ok := c.items[key]; ok {
		c.removeLocked(el)
	}
	if len(value) > c.cfg.MaxEntryBytes || size > c.cfg.MaxBytes {
		c.stats.Rejected++
		return
	}

	now := c.now()
	// Entri kedaluwarsa yang tidak pernah dibaca lagi tidak boleh menempati kapasitas tanpa batas: sapu semuanya
	// paling sering sekali per TTL. n <= MaxEntries, jadi murah.
	if now.Sub(c.lastSweep) >= c.cfg.TTL {
		for el := c.ll.Back(); el != nil; {
			prev := el.Prev()
			if !now.Before(el.Value.(*entry).expires) {
				c.removeLocked(el)
				c.stats.Expired++
			}
			el = prev
		}
		c.lastSweep = now
	}

	c.items[key] = c.ll.PushFront(&entry{key: key, value: value, expires: now.Add(c.cfg.TTL), size: size})
	c.bytes += size
	for c.ll.Len() > c.cfg.MaxEntries || c.bytes > c.cfg.MaxBytes {
		c.removeLocked(c.ll.Back())
		c.stats.Evictions++
	}
}

func (c *Cache) removeLocked(el *list.Element) {
	e := el.Value.(*entry)
	c.ll.Remove(el)
	delete(c.items, e.key)
	c.bytes -= e.size
}

// Stats mengembalikan cuplikan penghitung dan pemakaian saat ini.
func (c *Cache) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.stats
	s.Entries, s.Bytes = c.ll.Len(), c.bytes
	return s
}
