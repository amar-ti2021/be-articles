package seedgen

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"
)

// Gen adalah pembangkit teks milik satu goroutine. Seluruh keluaran satu baris ditentukan oleh (Seed, indeks baris),
// sehingga hasilnya tidak bergantung pada jumlah worker.
type Gen struct {
	p  *Plan
	r  *rand.Rand
	pc *rand.PCG

	poolID, poolEN []string // kata benda umum + seluruh kata benda topik, untuk Zipf umum

	// Konteks baris yang sedang dibuat.
	t     time.Time
	frac  float64
	topic int
	lang  uint8 // langID, langEN (bahasa kalimat saat ini); langMixed hanya pada tingkat dokumen
	sb    strings.Builder
}

const (
	pseudoVocab = 300000
	entityCount = 6000
)

// NewGen membuat pembangkit. Satu Gen per goroutine.
func NewGen(p *Plan) *Gen {
	g := &Gen{p: p}
	g.pc = rand.NewPCG(0, 0)
	g.r = rand.New(g.pc)
	g.poolID = append([]string(nil), generalNounsID...)
	g.poolEN = append([]string(nil), generalNounsEN...)
	for t := 0; t < numTopics; t++ {
		g.poolID = append(g.poolID, topicNounsID[t]...)
		g.poolEN = append(g.poolEN, topicNounsEN[t]...)
	}
	return g
}

func (g *Gen) seedRow(i int) { g.pc.Seed(g.p.Cfg.Seed^0xa5a5a5a5, splitmix(uint64(i)+77)) }

// zipf mengambil indeks 0..n-1 dengan peluang ~ 1/(k+v)^s (kepala berat, ekor panjang).
func (g *Gen) zipf(n int, s, v float64) int {
	// Inversi aproksimasi kontinu: cukup untuk membentuk kepala berat tanpa tabel per n.
	u := g.r.Float64()
	if s == 1 {
		s = 1.0000001
	}
	a, b := math.Pow(v, 1-s), math.Pow(float64(n)+v, 1-s)
	x := math.Pow(a+u*(b-a), 1/(1-s)) - v
	k := int(x)
	if k < 0 {
		k = 0
	}
	if k >= n {
		k = n - 1
	}
	return k
}

func (g *Gen) pick(l []string) string { return l[g.r.IntN(len(l))] }

func capFirst(s string) string {
	if s == "" {
		return s
	}
	if s[0] >= 'a' && s[0] <= 'z' {
		return string(s[0]-32) + s[1:]
	}
	return s
}

// ---------- kata sintetis dan entitas ----------

var (
	onsetsID = []string{"b", "d", "g", "h", "j", "k", "l", "m", "n", "p", "r", "s", "t", "w", "y", "c", "f", "v", "z", "ng", "ny", "sy", "kh", "b", "k", "m", "p", "s", "t", "l", "r", "n"}
	nucleiID = []string{"a", "i", "u", "e", "o", "a", "a", "i", "u", "e", "ai", "au"}
	codasID  = []string{"", "", "", "n", "ng", "k", "r", "s", "h", "m", "l"}
	onsetsEN = []string{"b", "c", "d", "f", "g", "h", "j", "k", "l", "m", "n", "p", "r", "s", "t", "v", "w", "y", "br", "tr", "st", "pl", "gr", "cr", "th", "sh", "ch", "fl", "sp", "sw"}
	nucleiEN = []string{"a", "e", "i", "o", "u", "ea", "oo", "ai", "ou", "io", "a", "e", "o"}
	codasEN  = []string{"", "", "n", "r", "s", "t", "d", "l", "m", "ck", "nd", "st", "ng", "rt"}
)

// pseudoWord membuat kata deterministik dari indeks. Tidak pernah memuat q atau x.
func pseudoWord(i uint64, lang uint8) string {
	h := splitmix(i + 12345)
	on, nu, co := onsetsID, nucleiID, codasID
	if lang == langEN {
		on, nu, co = onsetsEN, nucleiEN, codasEN
	}
	syl := 2 + int(h%3)
	var b strings.Builder
	for k := 0; k < syl; k++ {
		h = splitmix(h)
		b.WriteString(on[h%uint64(len(on))])
		h = splitmix(h)
		b.WriteString(nu[h%uint64(len(nu))])
		h = splitmix(h)
		if k == syl-1 || h%3 == 0 {
			b.WriteString(co[h%uint64(len(co))])
		}
	}
	return b.String()
}

// entity mengembalikan nama entitas ke-e (deterministik). Entitas baru "lahir" mengikuti garis waktu.
func entityName(e int) string {
	h := splitmix(uint64(e) + 99)
	switch e % 5 {
	case 0, 1:
		if h%4 == 0 {
			return firstEN[h%uint64(len(firstEN))] + " " + lastEN[(h>>8)%uint64(len(lastEN))]
		}
		return firstID[h%uint64(len(firstID))] + " " + lastID[(h>>8)%uint64(len(lastID))]
	case 2:
		if h%2 == 0 {
			return orgPrefixID[h%uint64(len(orgPrefixID))] + " " + capFirst(pseudoWord(uint64(e), langID))
		}
		return capFirst(pseudoWord(uint64(e), langEN)) + " " + orgPrefixEN[h%uint64(len(orgPrefixEN))]
	case 3:
		return capFirst(pseudoWord(uint64(e), langID)) + " " + capFirst(pseudoWord(uint64(e)+7, langID))
	default:
		return capFirst(pseudoWord(uint64(e)+3, langEN))
	}
}

// ent memilih entitas: sebagian besar entitas yang baru "lahir" sekitar waktu artikel (peluruhan geometris),
// sebagian kecil entitas abadi (indeks rendah). Dengan begitu nama baru muncul dan memudar sepanjang waktu.
func (g *Gen) ent() string {
	if g.r.Float64() < 0.12 {
		return entityName(g.r.IntN(150))
	}
	cur := int(g.frac * entityCount)
	off := int(g.r.ExpFloat64() * entityCount * 0.05)
	e := cur - off
	if e < 0 {
		e = g.r.IntN(150)
	}
	return entityName(e)
}

// ---------- kata dan morfologi ----------

func meN(root string) string {
	switch c := root[0]; {
	case strings.IndexByte("aiueo", c) >= 0:
		return "meng" + root
	case c == 'b' || c == 'f' || c == 'v':
		return "mem" + root
	case c == 'p':
		return "mem" + root[1:]
	case c == 't':
		return "men" + root[1:]
	case c == 'd' || c == 'c' || c == 'j' || c == 'z':
		return "men" + root
	case c == 'k':
		return "meng" + root[1:]
	case c == 'g' || c == 'h':
		return "meng" + root
	case c == 's':
		return "meny" + root[1:]
	default:
		return "me" + root
	}
}

func peN(root string) string {
	m := meN(root) // "me..." -> "pe..."
	return "pe" + m[2:]
}

func (g *Gen) verbID() string {
	root := g.pick(verbRootsID)
	switch x := g.r.Float64(); {
	case x < 0.38:
		return meN(root)
	case x < 0.58:
		return "di" + root
	case x < 0.70:
		return meN(root) + "kan"
	case x < 0.78:
		return "di" + root + "kan"
	case x < 0.85:
		return "ter" + root
	case x < 0.91:
		return "ber" + root
	default:
		return root
	}
}

func pluralEN(w string) string {
	switch {
	case strings.HasSuffix(w, "s"), strings.HasSuffix(w, "x"), strings.HasSuffix(w, "sh"), strings.HasSuffix(w, "ch"):
		return w + "es"
	case strings.HasSuffix(w, "y") && len(w) > 1 && strings.IndexByte("aeiou", w[len(w)-2]) < 0:
		return w[:len(w)-1] + "ies"
	}
	return w + "s"
}

func (g *Gen) verbEN() string {
	if g.r.Float64() < 0.22 {
		v := verbsENIrregular[g.r.IntN(len(verbsENIrregular))]
		switch g.r.IntN(3) {
		case 0:
			return v.base
		case 1:
			return v.past
		default:
			return "has " + v.part
		}
	}
	b := g.pick(verbsENRegular)
	switch g.r.IntN(5) {
	case 0:
		return b
	case 1:
		return pluralEN(b)
	case 2, 3:
		if strings.HasSuffix(b, "e") {
			return b + "d"
		}
		return b + "ed"
	default:
		if strings.HasSuffix(b, "e") {
			return "is " + b[:len(b)-1] + "ing"
		}
		return "is " + b + "ing"
	}
}

// noun menghasilkan kata benda: kata topik, kata umum, kata sintetis berekor panjang, atau entitas.
func (g *Gen) noun(lang uint8) string {
	x := g.r.Float64()
	var w string
	switch {
	case x < 0.42:
		l := topicNounsID[g.topic]
		if lang == langEN {
			l = topicNounsEN[g.topic]
		}
		w = l[g.zipf(len(l), 1.15, 2)]
	case x < 0.82:
		pool := g.poolID
		if lang == langEN {
			pool = g.poolEN
		}
		w = pool[g.zipf(len(pool), 1.05, 3)]
	case x < 0.94:
		w = pseudoWord(uint64(g.zipf(pseudoVocab, 1.04, 40)), lang)
	default:
		return g.ent()
	}
	if lang == langEN && g.r.Float64() < 0.30 {
		w = pluralEN(w)
	}
	return w
}

func (g *Gen) adj(lang uint8) string {
	if lang == langEN {
		return g.pick(adjEN)
	}
	return g.pick(adjID)
}

func (g *Gen) funcWord(lang uint8) string {
	l := funcID
	if lang == langEN {
		l = funcEN
	}
	return l[g.zipf(len(l), 1.25, 1)]
}

// ---------- angka dan waktu ----------

func (g *Gen) number(lang uint8) string {
	var n int
	switch g.r.IntN(3) {
	case 0:
		n = 2 + g.r.IntN(40)
	case 1:
		n = 50 + g.r.IntN(950)
	default:
		n = 1000 + g.r.IntN(98000)
	}
	if n < 1000 {
		return fmt.Sprint(n)
	}
	sep := "."
	if lang == langEN {
		sep = ","
	}
	return fmt.Sprintf("%d%s%03d", n/1000, sep, n%1000)
}

func (g *Gen) percent(lang uint8) string {
	v := float64(g.r.IntN(400)) / 10
	if lang == langEN {
		return fmt.Sprintf("%.1f percent", v)
	}
	return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1) + " persen"
}

func (g *Gen) money(lang uint8) string {
	v := float64(1+g.r.IntN(299)) / 10
	unit := []string{"juta", "miliar", "triliun"}
	unitEN := []string{"million", "billion", "trillion"}
	u := g.r.IntN(3)
	if lang == langEN {
		return fmt.Sprintf("$%.1f %s", v, unitEN[u])
	}
	return "Rp" + strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1) + " " + unit[u]
}

// when menghasilkan keterangan waktu yang bergantung pada tanggal artikel (bulan sendiri 80%, bulan lain +-1).
func (g *Gen) when(lang uint8) string {
	// Bulan digeser secara aritmetika (bukan AddDate: 29 Januari + 1 bulan meluap ke 1 Maret) dan tanggal dibatasi 28.
	off := 0
	switch x := g.r.Float64(); {
	case x < 0.10:
		off = -1
	case x < 0.20:
		off = 1
	}
	mo := int(g.t.Month()) - 1 + off
	yr := g.t.Year()
	if mo < 0 {
		mo, yr = mo+12, yr-1
	} else if mo > 11 {
		mo, yr = mo-12, yr+1
	}
	day := g.t.Day()
	if day > 28 {
		day = 28
	}
	t := time.Date(yr, time.Month(mo+1), day, 0, 0, 0, 0, time.UTC)
	months, days := monthsID, weekdaysID
	if lang == langEN {
		months, days = monthsEN, weekdaysEN
	}
	m, y, d := months[t.Month()-1], t.Year(), t.Day()
	if lang == langEN {
		switch g.r.IntN(7) {
		case 0:
			return fmt.Sprintf("on %s (%s %d)", days[t.Weekday()], m, d)
		case 1:
			return fmt.Sprintf("in %s %d", m, y)
		case 2:
			return fmt.Sprintf("in %d", y)
		case 3:
			return "last week"
		case 4:
			return "late this month"
		case 5:
			return fmt.Sprintf("in the second quarter of %d", y)
		default:
			return fmt.Sprintf("on %d %s %d", d, m, y)
		}
	}
	switch g.r.IntN(7) {
	case 0:
		return fmt.Sprintf("pada %s (%d %s)", days[t.Weekday()], d, m)
	case 1:
		return fmt.Sprintf("pada bulan %s %d", m, y)
	case 2:
		return fmt.Sprintf("pada tahun %d", y)
	case 3:
		return "pekan lalu"
	case 4:
		return "akhir bulan ini"
	case 5:
		return fmt.Sprintf("pada kuartal kedua %d", y)
	default:
		return fmt.Sprintf("pada %d %s %d", d, m, y)
	}
}

// ---------- frasa dan kalimat ----------

func (g *Gen) np(lang uint8) string {
	if lang == langEN {
		switch g.r.IntN(7) {
		case 0:
			return "the " + g.noun(lang)
		case 1:
			return g.noun(lang)
		case 2:
			return "a " + g.adj(lang) + " " + g.noun(lang)
		case 3:
			return g.adj(lang) + " " + g.noun(lang)
		case 4:
			return "the " + g.noun(lang) + " of " + g.ent()
		case 5:
			return g.number(lang) + " " + g.noun(lang)
		default:
			return "the " + g.adj(lang) + " " + g.noun(lang)
		}
	}
	switch g.r.IntN(8) {
	case 0:
		return g.noun(lang)
	case 1:
		return g.noun(lang) + " " + g.adj(lang)
	case 2:
		return "para " + g.noun(lang)
	case 3:
		return g.noun(lang) + " yang " + g.adj(lang)
	case 4:
		return g.noun(lang) + " dari " + g.ent()
	case 5:
		return g.noun(lang) + " " + g.noun(lang)
	case 6:
		return "sebuah " + g.noun(lang)
	default:
		return g.number(lang) + " " + g.noun(lang)
	}
}

func (g *Gen) pred(lang uint8) string {
	if lang == langEN {
		return g.verbEN()
	}
	return g.verbID()
}

func (g *Gen) pp(lang uint8) string {
	if g.r.Float64() < 0.35 {
		return ""
	}
	if lang == langEN {
		switch g.r.IntN(5) {
		case 0:
			return " in " + g.pick(places)
		case 1:
			return " " + g.when(lang)
		case 2:
			return " for " + g.np(lang)
		case 3:
			return " with " + g.np(lang)
		default:
			return " since " + g.when(lang)
		}
	}
	switch g.r.IntN(5) {
	case 0:
		return " di " + g.pick(places)
	case 1:
		return " " + g.when(lang)
	case 2:
		return " untuk " + g.np(lang)
	case 3:
		return " dengan " + g.np(lang)
	default:
		return " sejak " + g.when(lang)
	}
}

// ppForce seperti pp tetapi tidak pernah kosong (untuk kalimat yang diawali keterangan).
func (g *Gen) ppForce(lang uint8) string {
	for {
		if s := strings.TrimSpace(g.pp(lang)); s != "" {
			return s
		}
	}
}

func (g *Gen) clause(lang uint8) string {
	if lang == langEN {
		return g.np(lang) + " " + g.verbEN() + " " + g.np(lang)
	}
	return g.np(lang) + " " + g.verbID() + " " + g.np(lang)
}

// bag: deretan kata tanpa tata bahasa; membentuk frekuensi kata fungsi yang alami (Zipf).
func (g *Gen) bag(lang uint8) string {
	n := 6 + g.r.IntN(9)
	words := make([]string, n)
	for i := range words {
		if g.r.Float64() < 0.45 {
			words[i] = g.funcWord(lang)
		} else {
			words[i] = g.noun(lang)
		}
	}
	return strings.Join(words, " ")
}

func (g *Gen) sentence(lang uint8) string {
	if lang == langEN {
		switch g.r.IntN(15) {
		case 0:
			return g.np(lang) + " " + g.verbEN() + " " + g.np(lang) + g.pp(lang)
		case 1:
			return capFirst(g.ppForce(lang)) + ", " + g.clause(lang)
		case 2:
			return "According to " + g.ent() + ", " + g.clause(lang)
		case 3:
			return g.np(lang) + " is " + g.np(lang) + " that is " + g.adj(lang)
		case 4:
			return "However, " + g.np(lang) + " has not yet " + g.pick(verbsENRegular) + "ed " + g.np(lang)
		case 5:
			return g.ent() + " " + g.pick(speechVerbsEN) + " that " + g.clause(lang)
		case 6:
			return "Meanwhile, " + g.np(lang) + " will " + g.pick(verbsENRegular) + " " + g.np(lang) + g.pp(lang)
		case 7:
			return "\"" + capFirst(g.clause(lang)) + ",\" " + g.pick(speechVerbsEN) + " " + g.ent()
		case 8:
			return "A total of " + g.number(lang) + " " + g.noun(lang) + " were recorded" + g.pp(lang)
		case 9:
			return g.np(lang) + " rose " + g.percent(lang) + " compared with " + g.when(lang)
		case 10:
			return "There are three key points: " + g.noun(lang) + ", " + g.noun(lang) + ", and " + g.noun(lang)
		case 11:
			return g.clause(lang) + " because " + g.clause(lang)
		case 12:
			return "If " + g.clause(lang) + ", then " + g.clause(lang)
		case 13:
			return g.np(lang) + " worth " + g.money(lang) + " " + g.verbEN() + g.pp(lang)
		default:
			return g.bag(lang)
		}
	}
	switch g.r.IntN(15) {
	case 0:
		return g.np(lang) + " " + g.verbID() + " " + g.np(lang) + g.pp(lang)
	case 1:
		return capFirst(g.ppForce(lang)) + ", " + g.clause(lang)
	case 2:
		return "Menurut " + g.ent() + ", " + g.clause(lang)
	case 3:
		return g.np(lang) + " adalah " + g.np(lang) + " yang " + g.adj(lang)
	case 4:
		return "Namun, " + g.np(lang) + " belum " + g.verbID() + " " + g.np(lang)
	case 5:
		return g.ent() + " " + g.pick(speechVerbsID) + " bahwa " + g.clause(lang)
	case 6:
		return "Sementara itu, " + g.np(lang) + " akan " + g.verbID() + " " + g.np(lang) + g.pp(lang)
	case 7:
		return "\"" + capFirst(g.clause(lang)) + ",\" kata " + g.ent()
	case 8:
		return "Sebanyak " + g.number(lang) + " " + g.noun(lang) + " tercatat" + g.pp(lang)
	case 9:
		return g.np(lang) + " naik " + g.percent(lang) + " dibanding " + g.when(lang)
	case 10:
		return "Ada tiga hal penting: " + g.noun(lang) + ", " + g.noun(lang) + ", dan " + g.noun(lang)
	case 11:
		return g.clause(lang) + " karena " + g.clause(lang)
	case 12:
		return "Jika " + g.clause(lang) + ", maka " + g.clause(lang)
	case 13:
		return g.np(lang) + " senilai " + g.money(lang) + " " + g.verbID() + g.pp(lang)
	default:
		return g.bag(lang)
	}
}

// docSentence memilih bahasa kalimat menurut bahasa dokumen. Dokumen campuran berganti bahasa antarkalimat dan
// menyisipkan istilah Inggris di kalimat Indonesia (campur kode).
func (g *Gen) docSentence(doc uint8) string {
	lang := doc
	if doc == langMixed {
		switch x := g.r.Float64(); {
		case x < 0.50:
			lang = langID
		case x < 0.80:
			lang = langEN
		default:
			return capFirst(g.pick(codeSwitch)) + " " + g.pick(codeSwitch) + " " + g.funcWord(langID) + " " + g.np(langID) + " " + g.verbID() + " " + g.np(langID)
		}
	}
	s := g.sentence(lang)
	if lang == langID && g.r.Float64() < 0.06 {
		s += " untuk " + g.pick(codeSwitch)
	}
	return s
}

// ---------- judul dan badan ----------

func (g *Gen) title(lang uint8) string {
	var t string
	if lang == langEN {
		switch g.r.IntN(8) {
		case 0:
			t = g.ent() + " " + g.verbEN() + " " + g.np(lang)
		case 1:
			t = capFirst(g.noun(lang)) + ": " + g.adj(lang) + " " + g.noun(lang) + " in " + g.pick(places)
		case 2:
			t = "How to " + g.pick(verbsENRegular) + " " + g.np(lang) + " for " + g.np(lang)
		case 3:
			t = g.number(lang) + " facts about " + g.noun(lang)
		case 4:
			t = "Why " + g.np(lang) + " matters " + g.when(lang)
		case 5:
			t = capFirst(g.np(lang)) + " " + g.pick(verbsENRegular) + "s " + g.percent(lang)
		case 6:
			t = g.ent() + " on " + g.noun(lang) + " and " + g.noun(lang)
		default:
			t = capFirst(g.np(lang)) + " " + g.verbEN() + " " + g.np(lang)
		}
	} else {
		switch g.r.IntN(8) {
		case 0:
			t = g.ent() + " " + g.verbID() + " " + g.np(lang)
		case 1:
			t = capFirst(g.noun(lang)) + " " + g.adj(lang) + ": " + g.noun(lang) + " di " + g.pick(places)
		case 2:
			t = "Cara " + meN(g.pick(verbRootsID)) + " " + g.np(lang) + " untuk " + g.np(lang)
		case 3:
			t = g.number(lang) + " fakta tentang " + g.noun(lang)
		case 4:
			t = "Mengapa " + g.np(lang) + " penting " + g.when(lang)
		case 5:
			t = capFirst(g.np(lang)) + " naik " + g.percent(lang)
		case 6:
			t = g.ent() + " soal " + g.noun(lang) + " dan " + g.noun(lang)
		default:
			t = capFirst(g.np(lang)) + " " + g.verbID() + " " + g.np(lang)
		}
	}
	t = capFirst(t)
	if len(t) > 200 {
		t = t[:200]
		if i := strings.LastIndexByte(t, ' '); i > 20 {
			t = t[:i]
		}
	}
	return t
}

var probeSentencesID = []string{
	"Istilah %s ikut dibahas dalam sesi tersebut.", "Beberapa pihak menyebut %s sebagai contoh.", "(lihat juga: %s)",
	"Kode internalnya disebut %s.", "Tidak sedikit yang membandingkannya dengan %s.", "Dokumen itu mencantumkan %s di lampiran.",
}
var probeSentencesEN = []string{
	"The term %s came up during the session.", "Some described %s as an example.", "(see also: %s)",
	"Its internal code name was %s.", "Several people compared it with %s.", "The document lists %s in the appendix.",
}

// tokenSentence membuat kalimat yang memuat token probe. Separuhnya templat pendek, separuhnya kerangka tata bahasa
// dengan token menggantikan kata benda, sehingga kalimat probe tidak berulang di ribuan artikel.
func (g *Gen) tokenSentence(doc uint8, tok string) string {
	lang := doc
	if doc == langMixed {
		lang = langID
		if g.r.Float64() < 0.4 {
			lang = langEN
		}
	}
	if g.r.Float64() < 0.35 {
		tpl := probeSentencesID
		if lang == langEN {
			tpl = probeSentencesEN
		}
		return capFirst(fmt.Sprintf(tpl[g.r.IntN(len(tpl))], tok))
	}
	var s string
	if lang == langEN {
		switch g.r.IntN(6) {
		case 0:
			s = g.np(lang) + " " + g.verbEN() + " " + tok + g.pp(lang)
		case 1:
			s = g.np(lang) + " and " + tok + " " + g.verbEN() + " " + g.np(lang)
		case 2:
			s = "According to " + g.ent() + ", " + tok + " " + g.verbEN() + " " + g.np(lang)
		case 3:
			s = g.clause(lang) + " because " + tok + " " + g.verbEN() + " " + g.np(lang)
		case 4:
			s = "\"" + capFirst(g.np(lang)) + " " + g.verbEN() + " " + tok + ",\" " + g.pick(speechVerbsEN) + " " + g.ent()
		default:
			s = "Meanwhile, " + g.np(lang) + " " + g.verbEN() + " " + tok + " " + g.when(lang)
		}
	} else {
		switch g.r.IntN(6) {
		case 0:
			s = g.np(lang) + " " + g.verbID() + " " + tok + g.pp(lang)
		case 1:
			s = g.np(lang) + " dan " + tok + " " + g.verbID() + " " + g.np(lang)
		case 2:
			s = "Menurut " + g.ent() + ", " + tok + " " + g.verbID() + " " + g.np(lang)
		case 3:
			s = g.clause(lang) + " karena " + tok + " " + g.verbID() + " " + g.np(lang)
		case 4:
			s = "\"" + capFirst(g.np(lang)) + " " + g.verbID() + " " + tok + ",\" kata " + g.ent()
		default:
			s = "Sementara itu, " + g.np(lang) + " " + g.verbID() + " " + tok + " " + g.when(lang)
		}
	}
	return capFirst(s) + "."
}

// randomLen mengembalikan target panjang badan dalam karakter: log-normal (median 550) dengan ekor sangat panjang.
func (g *Gen) randomLen() int {
	if g.r.Float64() < 0.0015 {
		return 15000 + g.r.IntN(60000)
	}
	n := int(math.Exp(math.Log(550) + 0.9*g.r.NormFloat64()))
	if n < 60 {
		n = 60
	}
	if n > 14000 {
		n = 14000
	}
	return n
}

// topicFor memilih topik menurut bobot yang bergantung pada waktu: teknologi naik, politik melonjak menjelang pemilu,
// olahraga bergelombang, kesehatan melonjak di satu periode.
func (g *Gen) topicFor() int {
	f := g.frac
	d := f * float64(g.p.days)
	w := [numTopics]float64{1.2, 1.0, 0.6 + 1.2*f, 0.9, 0.7, 0.6, 0.5, 0.6, 0.6, 0.8}
	if d > 330 && d < 395 {
		w[1] *= 3
	}
	if (d > 150 && d < 185) || (d > 470 && d < 510) {
		w[3] *= 2.5
	}
	if d > 100 && d < 160 {
		w[4] *= 2.2
	}
	if d > 560 && d < 600 {
		w[8] *= 2.5
	}
	sum := 0.0
	for _, x := range w {
		sum += x
	}
	u := g.r.Float64() * sum
	for i, x := range w {
		if u < x {
			return i
		}
		u -= x
	}
	return numTopics - 1
}

// Row adalah satu baris tabel articles siap ditulis.
type Row struct {
	ID, AuthorID, Title, Body string
	Created, Updated          time.Time
}

// Row membangun baris ke-i. Aman dipanggil dari satu goroutine per Gen.
func (g *Gen) Row(i int) Row {
	p := g.p
	g.seedRow(i)
	meta := p.rows[i]
	au := p.Authors[meta.author]
	g.t = time.UnixMicro(meta.created).UTC()
	g.frac = p.frac(meta.created)
	g.topic = g.topicFor()

	// Bahasa dokumen: pilihan author 80% (tubuh redaksi: campuran), sisanya menurut pangsa global yang berubah menurut waktu.
	doc := au.lang
	if au.Kind == KindBig || au.Kind == KindTwin || g.r.Float64() < 0.20 {
		pEN := 0.20 + 0.20*g.frac
		switch x := g.r.Float64(); {
		case x < pEN:
			doc = langEN
		case x < pEN+0.13:
			doc = langMixed
		default:
			doc = langID
		}
	}
	titleLang := doc
	if titleLang == langMixed {
		titleLang = langID
		if g.r.Float64() < 0.4 {
			titleLang = langEN
		}
	}

	var tokens []string
	for k := range p.Probes {
		if meta.probes&(1<<uint(k)) != 0 {
			tokens = append(tokens, p.Probes[k].Token)
		}
	}

	title := g.title(titleLang)
	for _, tok := range tokens {
		if g.r.Float64() < 0.15 {
			title += " " + tok
		}
	}

	target := g.randomLen()
	var paras []string
	total := 0
	for total < target {
		n := 2 + g.r.IntN(5)
		g.sb.Reset()
		for s := 0; s < n; s++ {
			if s > 0 {
				g.sb.WriteByte(' ')
			}
			g.sb.WriteString(capFirst(g.docSentence(doc)))
			g.sb.WriteByte('.')
		}
		switch x := g.r.Float64(); {
		case x < 0.04:
			g.sb.WriteString(" #" + pseudoWord(uint64(g.zipf(5000, 1.1, 5)), langID))
		case x < 0.06:
			g.sb.WriteString(" @" + strings.ToLower(pseudoWord(uint64(g.r.IntN(200000)), langEN)))
		case x < 0.08:
			g.sb.WriteString(" https://example.co.id/" + fmt.Sprintf("%04d/%02d/", g.t.Year(), int(g.t.Month())) + strings.ToLower(pseudoWord(uint64(g.r.IntN(900000)), langEN)) + "-" + strings.ToLower(pseudoWord(uint64(g.r.IntN(900000)), langID)))
		case x < 0.095:
			g.sb.WriteString(" " + emojis[g.r.IntN(len(emojis))])
		}
		para := g.sb.String()
		paras = append(paras, para)
		total += len(para) + 2
		if len(paras) > 400 {
			break
		}
	}
	for _, tok := range tokens {
		k := g.r.IntN(len(paras))
		paras[k] += " " + g.tokenSentence(doc, tok)
	}
	body := strings.Join(paras, "\n\n")
	if r := []rune(body); len(r) > 100000 {
		body = string(r[:100000])
	}

	return Row{
		ID:       g.rowID(meta.created),
		AuthorID: au.ID,
		Title:    title,
		Body:     body,
		Created:  g.t,
		Updated:  time.UnixMicro(meta.created + meta.editDelay).UTC(),
	}
}

// rowID membuat UUIDv7: 48 bit milidetik + bit acak dari RNG baris.
func (g *Gen) rowID(createdMicro int64) string {
	var b [16]byte
	ms := uint64(createdMicro / 1000)
	for i := 0; i < 6; i++ {
		b[i] = byte(ms >> (8 * (5 - i)))
	}
	hi, lo := g.r.Uint64(), g.r.Uint64()
	for i := 0; i < 8; i++ {
		b[6+i] = byte(hi >> (8 * i))
		if 6+i+8 < 16 {
			b[6+i+8] = byte(lo >> (8 * i))
		}
	}
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}
