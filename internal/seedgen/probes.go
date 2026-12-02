package seedgen

import (
	"fmt"
	"math"
	"sort"
)

// Probe adalah satu token buatan yang disisipkan ke jumlah artikel yang TEPAT, dengan profil waktu dan author tertentu.
// Semua token memuat huruf q atau x, yang tidak pernah dihasilkan kosakata alami, sehingga tidak ada tabrakan.
type Probe struct {
	Token string
	Class string // kelompok untuk matriks pengujian
	Note  string
	Count int // jumlah artikel yang benar-benar diberi token (diisi saat seleksi)

	// Batasan kelayakan.
	From, To float64 // jendela pada garis waktu, 0..1
	Author   string  // "", KindBig, "notbig", KindP500, KindP5000
	Trend    bool    // peluang terpilih ~ frac^3 (makin baru makin sering)

	want func(n, eligible int) int
}

func absolute(c int) func(n, eligible int) int { return func(int, int) int { return c } }
func fractionOfN(f float64) func(n, eligible int) int {
	return func(n, _ int) int { return int(math.Round(f * float64(n))) }
}
func fractionOfEligible(f float64) func(n, eligible int) int {
	return func(_, e int) int { return int(math.Round(f * float64(e))) }
}

// minDocs menjaga jumlah tetap berarti pada ukuran kecil (uji).
func minDocs(m int, w func(n, e int) int) func(n, e int) int {
	return func(n, e int) int {
		v := w(n, e)
		if v < m {
			v = m
		}
		if v > e {
			v = e
		}
		return v
	}
}

func (p *Plan) probeSpecs() []Probe {
	d := float64(p.days)
	return []Probe{
		// Frekuensi seragam di sepanjang waktu dan semua author.
		{Token: "xorvanik", Class: "uniform", Note: "10% artikel, seragam", From: 0, To: 1, want: minDocs(1, fractionOfN(0.10))},
		{Token: "qeltrasi", Class: "uniform", Note: "1% artikel, seragam", From: 0, To: 1, want: minDocs(1, fractionOfN(0.01))},
		{Token: "quendoral", Class: "uniform", Note: "0,1% artikel, seragam", From: 0, To: 1, want: minDocs(1, fractionOfN(0.001))},
		{Token: "xavimura", Class: "uniform", Note: "tepat 10 artikel, seragam", From: 0, To: 1, want: minDocs(1, absolute(10))},
		// Frekuensi 1% yang sama, profil waktu berbeda: ancaman utama bagi pemindaian indeks created_at.
		{Token: "qrelundo", Class: "time", Note: "1% artikel, seluruhnya di 14 hari terakhir", From: (d - 14) / d, To: 1, want: minDocs(1, fractionOfN(0.01))},
		{Token: "xorimax", Class: "time", Note: "1% artikel, seluruhnya di 10% waktu tertua", From: 0, To: 0.10, want: minDocs(1, fractionOfN(0.01))},
		{Token: "qaldenor", Class: "time", Note: "1% artikel, satu ledakan 10 hari (hari ke-395 s.d. 405)", From: 395 / d, To: 405 / d, want: minDocs(1, fractionOfN(0.01))},
		{Token: "xelitrun", Class: "time", Note: "1% artikel, tren naik (peluang ~ waktu^3)", From: 0, To: 1, Trend: true, want: minDocs(1, fractionOfN(0.01))},
		// Langka dengan profil waktu ekstrem.
		{Token: "xandikor", Class: "rare-time", Note: "tepat 10 artikel, seluruhnya di 5% waktu tertua", From: 0, To: 0.05, want: minDocs(1, absolute(10))},
		{Token: "qmerlika", Class: "rare-time", Note: "tepat 10 artikel, seluruhnya di 1 hari terakhir", From: (d - 1) / d, To: 1, want: minDocs(1, absolute(10))},
		// Berkorelasi dengan author.
		{Token: "qrindavo", Class: "author", Note: "5% artikel author besar, tidak ada di author lain", From: 0, To: 1, Author: KindBig, want: minDocs(1, fractionOfEligible(0.05))},
		{Token: "xastelor", Class: "author", Note: "1% artikel di luar author besar, tidak pernah di author besar", From: 0, To: 1, Author: "notbig", want: minDocs(1, fractionOfEligible(0.01))},
		{Token: "xenolga", Class: "author", Note: "tepat 10 artikel, hanya di author besar", From: 0, To: 1, Author: KindBig, want: minDocs(1, absolute(10))},
		{Token: "qbiratem", Class: "author", Note: "20% artikel author 500-artikel, hanya di sana", From: 0, To: 1, Author: KindP500, want: minDocs(1, fractionOfEligible(0.20))},
		{Token: "qlimerak", Class: "author", Note: "40% artikel author 5000-artikel, hanya di sana", From: 0, To: 1, Author: KindP5000, want: minDocs(1, fractionOfEligible(0.40))},
		// Tidak pernah disisipkan: kata yang tidak ada.
		{Token: "zxqvium", Class: "none", Note: "tidak pernah ada", From: 0, To: 1, want: absolute(0)},
	}
}

// selectProbes memilih artikel untuk tiap probe dengan jumlah eksak.
func (p *Plan) selectProbes() error {
	p.Probes = p.probeSpecs()
	if len(p.Probes) > 32 {
		return fmt.Errorf("seedgen: terlalu banyak probe untuk bitmask 32-bit")
	}
	n := len(p.rows)
	for k := range p.Probes {
		pr := &p.Probes[k]
		r := p.rng(1000 + uint64(k))
		var elig []int
		for i := range p.rows {
			fr := p.frac(p.rows[i].created)
			if fr < pr.From || fr >= pr.To+1e-12 {
				continue
			}
			kind := p.Authors[p.rows[i].author].Kind
			switch pr.Author {
			case "":
			case "notbig":
				if kind == KindBig || kind == KindTwin {
					continue
				}
			default:
				if kind != pr.Author {
					continue
				}
			}
			elig = append(elig, i)
		}
		cnt := pr.want(n, len(elig))
		if cnt == 0 {
			continue
		}
		if cnt > len(elig) {
			return fmt.Errorf("seedgen: probe %s butuh %d artikel tetapi hanya %d layak", pr.Token, cnt, len(elig))
		}
		var chosen []int
		if pr.Trend {
			type kv struct {
				key float64
				i   int
			}
			keys := make([]kv, len(elig))
			for j, i := range elig {
				w := math.Pow(p.frac(p.rows[i].created), 3) + 1e-9
				keys[j] = kv{-math.Log(1-r.Float64()) / w, i} // Efraimidis-Spirakis: kunci terkecil dipilih
			}
			sort.Slice(keys, func(a, b int) bool { return keys[a].key < keys[b].key })
			for _, e := range keys[:cnt] {
				chosen = append(chosen, e.i)
			}
		} else {
			for j := 0; j < cnt; j++ {
				x := j + r.IntN(len(elig)-j)
				elig[j], elig[x] = elig[x], elig[j]
				chosen = append(chosen, elig[j])
			}
		}
		for _, i := range chosen {
			p.rows[i].probes |= 1 << uint(k)
		}
		pr.Count = cnt
	}
	return nil
}
