// Package seedgen membuat data uji skala besar yang deterministik (seed tetap = keluaran identik) untuk bukti EXPLAIN:
// garis waktu dengan laju tumbuh dan ledakan, satu author raksasa (30%), author senama, kosakata campuran ID/EN yang
// bervariasi menurut topik dan waktu, serta token "probe" dengan frekuensi dan profil waktu yang dikendalikan.
//
// Paket ini murni Go: tidak mengenal database. Keluarannya CSV yang dimuat dengan COPY.
package seedgen

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"time"
)

// Config mengatur generator.
type Config struct {
	Articles int
	Seed     uint64
	Start    time.Time // awal garis waktu created_at
	End      time.Time // akhir (eksklusif)
	Now      time.Time // batas atas updated_at
}

// DefaultConfig: ~23 bulan, berakhir sehari sebelum tanggal pengerjaan.
func DefaultConfig(articles int, seed uint64) Config {
	return Config{
		Articles: articles, Seed: seed,
		Start: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		Now:   time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
	}
}

// Jenis author.
const (
	KindBig   = "big"
	KindTwin  = "twin" // nama sama dengan big, artikel sedikit
	KindP1    = "probe1"
	KindP50   = "probe50"
	KindP500  = "probe500"
	KindP5000 = "probe5000"
	KindGroup = "group" // anggota kelompok senama
	KindTail  = "tail"
	KindEmpty = "empty" // tanpa artikel
)

// Nama author khusus. BigName dipakai bersama oleh KindBig dan KindTwin (keputusan: nama tidak unik).
const BigName = "Redaksi Nusantara"

// Author adalah satu baris tabel authors beserta rencana jumlah artikelnya.
type Author struct {
	ID       string
	Name     string
	Kind     string
	Articles int // jumlah artikel akhir (diisi setelah penugasan)

	lang   uint8 // bahasa pilihan: langID, langEN, langMixed
	d0, d1 int   // jendela aktif (indeks hari, inklusif)
}

const (
	langID uint8 = iota
	langEN
	langMixed
)

type rowMeta struct {
	author    int32
	created   int64 // mikrodetik sejak epoch
	editDelay int64 // 0 = tidak pernah diedit
	probes    uint32
}

// Plan adalah seluruh rencana: author, metadata artikel terurut menurut created_at, dan probe.
type Plan struct {
	Cfg     Config
	Authors []Author
	Probes  []Probe
	Batches []time.Time // created_at yang dibagi banyak artikel (impor massal)

	rows       []rowMeta
	startMicro int64
	endMicro   int64
	days       int
	dayCum     []float64
	hourCum    [24]float64
}

func splitmix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func (p *Plan) rng(stream uint64) *rand.Rand {
	return rand.New(rand.NewPCG(p.Cfg.Seed, splitmix(stream)))
}

// Rows mengembalikan jumlah artikel.
func (p *Plan) Rows() int { return len(p.rows) }

// CreatedAt mengembalikan created_at baris ke-i (terurut menaik).
func (p *Plan) CreatedAt(i int) time.Time { return time.UnixMicro(p.rows[i].created).UTC() }

// AuthorOf mengembalikan indeks author pada baris ke-i.
func (p *Plan) AuthorOf(i int) int { return int(p.rows[i].author) }

// ProbeBits mengembalikan bitmask probe baris ke-i (bit k = Probes[k]).
func (p *Plan) ProbeBits(i int) uint32 { return p.rows[i].probes }

// EditedAt mengembalikan updated_at baris ke-i.
func (p *Plan) EditedAt(i int) time.Time {
	return time.UnixMicro(p.rows[i].created + p.rows[i].editDelay).UTC()
}

// Frac memetakan waktu ke posisi 0..1 pada garis waktu.
func (p *Plan) frac(micro int64) float64 {
	return float64(micro-p.startMicro) / float64(p.endMicro-p.startMicro)
}

func (p *Plan) buildTimeline() {
	c := p.Cfg
	p.startMicro, p.endMicro = c.Start.UnixMicro(), c.End.UnixMicro()
	p.days = int(c.End.Sub(c.Start).Hours() / 24)
	bursts := map[int]float64{} // hari ledakan: berita besar
	for _, b := range []struct {
		day  int
		mult float64
		span int
	}{{45, 3.2, 2}, {130, 4.5, 1}, {211, 3.0, 3}, {305, 5.0, 1}, {360, 3.5, 4}, {520, 4.0, 2}, {610, 6.0, 1}} {
		for k := 0; k < b.span; k++ {
			bursts[b.day+k] = b.mult
		}
	}
	p.dayCum = make([]float64, p.days)
	sum := 0.0
	for d := 0; d < p.days; d++ {
		fr := float64(d) / float64(p.days)
		w := 1 + 2.5*fr // laju tumbuh 3,5x
		switch c.Start.AddDate(0, 0, d).Weekday() {
		case time.Saturday:
			w *= 0.65
		case time.Sunday:
			w *= 0.55
		}
		if m, ok := bursts[d]; ok {
			w *= m
		}
		sum += w
		p.dayCum[d] = sum
	}
	// Jam (UTC): puncak pagi dan malam waktu Indonesia barat (UTC+7).
	hs := 0.0
	for h := 0; h < 24; h++ {
		w := 0.25
		if h >= 1 && h <= 4 { // 08-11 WIB
			w = 1.0
		}
		if h >= 12 && h <= 14 { // 19-21 WIB
			w = 0.8
		}
		hs += w
		p.hourCum[h] = hs
	}
}

// sampleTime mengambil waktu pada jendela hari [d0, d1] mengikuti laju harian dan pola jam.
func (p *Plan) sampleTime(r *rand.Rand, d0, d1 int) int64 {
	lo := 0.0
	if d0 > 0 {
		lo = p.dayCum[d0-1]
	}
	u := lo + r.Float64()*(p.dayCum[d1]-lo)
	d := sort.SearchFloat64s(p.dayCum[d0:d1+1], u) + d0
	if d > d1 {
		d = d1
	}
	hu := r.Float64() * p.hourCum[23]
	h := sort.SearchFloat64s(p.hourCum[:], hu)
	if h > 23 {
		h = 23
	}
	t := p.startMicro + int64(d)*86400e6 + int64(h)*3600e6 + r.Int64N(3600e6)
	if t >= p.endMicro {
		t = p.endMicro - 1
	}
	return t
}

// NewPlan menyusun seluruh rencana. Deterministik untuk Config yang sama.
func NewPlan(cfg Config) (*Plan, error) {
	if cfg.Articles < 1000 {
		return nil, fmt.Errorf("seedgen: minimal 1000 artikel, dapat %d", cfg.Articles)
	}
	p := &Plan{Cfg: cfg}
	p.buildTimeline()
	if err := p.buildAuthors(); err != nil {
		return nil, err
	}
	p.assignRows()
	if err := p.selectProbes(); err != nil {
		return nil, err
	}
	return p, nil
}

// scaled menskalakan jumlah absolut untuk 1.000.000 artikel ke ukuran sebenarnya.
func scaled(n int, base, min int) int {
	v := int(math.Round(float64(base) * float64(n) / 1e6))
	if v < min {
		v = min
	}
	return v
}

func (p *Plan) newID(r *rand.Rand) string {
	var b [16]byte
	hi, lo := r.Uint64(), r.Uint64()
	for i := 0; i < 8; i++ {
		b[i] = byte(hi >> (8 * i))
		b[8+i] = byte(lo >> (8 * i))
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

func formatUUID(b [16]byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type group struct {
	name  string
	count int
}

func (p *Plan) buildAuthors() error {
	n := p.Cfg.Articles
	r := p.rng(1)
	D := p.days

	add := func(name, kind string, d0, d1 int) int {
		p.Authors = append(p.Authors, Author{ID: p.newID(r), Name: name, Kind: kind, lang: langMixed, d0: d0, d1: d1})
		return len(p.Authors) - 1
	}
	// Author khusus (urutan menentukan indeks 0..5 yang dipakai assignRows).
	add(BigName, KindBig, 0, D-1)
	add(BigName, KindTwin, 0, D-1)
	add("Probe 1 Artikel", KindP1, 420, 420)
	add("Probe 50 Artikel", KindP50, 300, 360)
	add("Probe 500 Artikel", KindP500, 0, D-1)
	add("Probe 5000 Artikel", KindP5000, 0, D-1)

	tail := n / 25
	if tail < 200 {
		tail = 200
	}
	if tail > 40000 {
		tail = 40000
	}
	groups := []group{{"Budi Santoso", 12}, {"Sari Dewi", 7}, {"Siti Aminah", 15}, {"John Smith", 9}, {"Dewi Lestari", 5}}
	forced := map[int]string{} // peringkat tail -> nama kelompok
	for gi, g := range groups {
		m := g.count
		if m > tail/60 {
			m = tail / 60
		}
		for j := 0; j < m; j++ {
			// Tersebar geometris agar anggota kelompok punya volume artikel yang sangat berbeda.
			rank := int(5 * math.Pow(float64(tail)/5, (float64(j)+0.5*float64(gi)/float64(len(groups)))/float64(m)))
			for {
				if _, used := forced[rank]; !used && rank < tail {
					break
				}
				rank++
				if rank >= tail {
					rank = 5 + r.IntN(tail-5)
				}
			}
			name := g.name
			switch j % 4 {
			case 1:
				name = lowerASCII(name) // beda huruf besar/kecil saja
			case 2:
				name = "  " + insertExtraSpace(name) + " " // beda spasi saja
			}
			forced[rank] = name
		}
	}
	for rank := 0; rank < tail; rank++ {
		name, isGroup := forced[rank]
		kind := KindTail
		if isGroup {
			kind = KindGroup
		} else {
			name = personName(r)
		}
		d0 := r.IntN(D)
		tenure := int(math.Exp(math.Log(150) + 1.0*r.NormFloat64()))
		if tenure < 3 {
			tenure = 3
		}
		d1 := d0 + tenure
		if d1 > D-1 {
			d1 = D - 1
		}
		i := add(name, kind, d0, d1)
		switch x := r.Float64(); {
		case x < 0.60:
			p.Authors[i].lang = langID
		case x < 0.85:
			p.Authors[i].lang = langEN
		}
	}
	for k := 0; k < tail/20; k++ {
		add(personName(r), KindEmpty, 0, D-1)
	}
	return nil
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func insertExtraSpace(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			return s[:i] + "   " + s[i+1:]
		}
	}
	return s
}

func personName(r *rand.Rand) string {
	pickZ := func(list []string) string {
		// Peringkat berbobot condong ke depan: nama populer lebih sering dipakai.
		i := int(float64(len(list)) * math.Pow(r.Float64(), 1.8))
		return list[i]
	}
	first, last := firstID, lastID
	if r.Float64() < 0.25 {
		first, last = firstEN, lastEN
	}
	switch x := r.Float64(); {
	case x < 0.45:
		return pickZ(first) + " " + pickZ(last)
	case x < 0.70:
		return pickZ(first) + " " + pickZ(firstID) + " " + pickZ(last)
	case x < 0.85:
		return pickZ(first) + " " + string(rune('A'+r.IntN(26))) + ". " + pickZ(last)
	default:
		return pickZ(first)
	}
}

// assignRows menetapkan author dan waktu tiap artikel, lalu mengurutkan menurut created_at.
func (p *Plan) assignRows() {
	n := p.Cfg.Articles
	r := p.rng(2)

	const (
		iBig = iota
		iTwin
		iP1
		iP50
		iP500
		iP5000
	)
	// Urutan tetap (bukan map): urutan iterasi map acak akan mengubah urutan konsumsi RNG dan merusak determinisme.
	counts := [...]int{
		iBig:   int(math.Round(0.30 * float64(n))),
		iTwin:  scaled(n, 40, 3),
		iP1:    1,
		iP50:   scaled(n, 50, 5),
		iP500:  scaled(n, 500, 10),
		iP5000: scaled(n, 5000, 50),
	}
	var tailIdx []int
	for i, a := range p.Authors {
		if a.Kind == KindTail || a.Kind == KindGroup {
			tailIdx = append(tailIdx, i)
		}
	}
	cum := make([]float64, len(tailIdx))
	s := 0.0
	for k := range tailIdx {
		s += math.Pow(float64(k)+20, -0.85)
		cum[k] = s
	}

	authorOf := make([]int32, 0, n)
	for i, c := range counts {
		for k := 0; k < c; k++ {
			authorOf = append(authorOf, int32(i))
		}
	}
	for len(authorOf) < n {
		k := sort.SearchFloat64s(cum, r.Float64()*s)
		if k >= len(tailIdx) {
			k = len(tailIdx) - 1
		}
		authorOf = append(authorOf, int32(tailIdx[k]))
	}

	p.rows = make([]rowMeta, n)
	for i, a := range authorOf {
		au := &p.Authors[a]
		au.Articles++
		t := p.sampleTime(r, au.d0, au.d1)
		var delay int64
		if r.Float64() < 0.08 { // sekitar 8% artikel pernah diedit
			d := math.Exp(math.Log(6*3600e6) + 1.6*r.NormFloat64())
			delay = int64(math.Min(math.Max(d, 60e6), 45*86400e6))
			if t+delay > p.Cfg.Now.UnixMicro() {
				delay = p.Cfg.Now.UnixMicro() - t
			}
		}
		p.rows[i] = rowMeta{author: a, created: t, editDelay: delay}
	}

	// Impor massal: banyak artikel dengan created_at identik (menguji tie-breaker id).
	batchSize := scaled(n, 2000, 10)
	for k, day := range []int{70, 200, 333, 450, 590} {
		if day >= p.days {
			continue
		}
		at := p.startMicro + int64(day)*86400e6 + 3*3600e6
		p.Batches = append(p.Batches, time.UnixMicro(at).UTC())
		want := iBig
		if k == 4 {
			want = -1 // satu impor dari berbagai author
		}
		var pool []int
		for i := range p.rows {
			if (want >= 0 && int(p.rows[i].author) == want) || (want < 0 && p.Authors[p.rows[i].author].Kind == KindTail) {
				pool = append(pool, i)
			}
		}
		for j := 0; j < batchSize && j < len(pool); j++ {
			x := j + r.IntN(len(pool)-j)
			pool[j], pool[x] = pool[x], pool[j]
			p.rows[pool[j]].created = at
			p.rows[pool[j]].editDelay = 0
		}
	}

	// Urut menurut created_at (stabil menurut indeks awal).
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return p.rows[idx[a]].created < p.rows[idx[b]].created })
	sorted := make([]rowMeta, n)
	for i, j := range idx {
		sorted[i] = p.rows[j]
	}
	p.rows = sorted
}
