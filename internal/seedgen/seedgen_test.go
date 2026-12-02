package seedgen

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

const testN = 30000

type parsed struct {
	plan *Plan
	rows [][]string // id, author_id, title, body, created_at, updated_at
	kind map[string]string
}

var (
	once   sync.Once
	cached *parsed
)

func load(t *testing.T) *parsed {
	t.Helper()
	once.Do(func() {
		p, err := NewPlan(DefaultConfig(testN, 7))
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := p.WriteArticles(&buf, 4, nil); err != nil {
			t.Fatal(err)
		}
		r := csv.NewReader(&buf)
		r.FieldsPerRecord = 6
		rows, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		kind := map[string]string{}
		for _, a := range p.Authors {
			kind[a.ID] = a.Kind
		}
		cached = &parsed{plan: p, rows: rows, kind: kind}
	})
	if cached == nil {
		t.Fatal("pembuatan data gagal pada pemanggilan sebelumnya")
	}
	return cached
}

func ts(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02 15:04:05.999999-07", s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func hashArticles(t *testing.T, seed uint64, n, workers int) [32]byte {
	t.Helper()
	p, err := NewPlan(DefaultConfig(n, seed))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := p.WriteArticles(&buf, workers, nil); err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(buf.Bytes())
}

func TestOutputIsDeterministicAndIndependentOfWorkerCount(t *testing.T) {
	a := hashArticles(t, 1, 3000, 1)
	b := hashArticles(t, 1, 3000, 5)
	c := hashArticles(t, 1, 3000, 1)
	d := hashArticles(t, 2, 3000, 1)
	if a != b {
		t.Error("jumlah worker mengubah keluaran")
	}
	if a != c {
		t.Error("dua eksekusi dengan seed sama berbeda (ada sumber ketidakpastian, mis. iterasi map)")
	}
	if a == d {
		t.Error("seed berbeda menghasilkan data identik")
	}
	m1, m2 := manifestJSON(t, 3000, 1), manifestJSON(t, 3000, 1)
	if m1 != m2 {
		t.Error("manifest tidak deterministik")
	}
}

func manifestJSON(t *testing.T, n int, seed uint64) string {
	t.Helper()
	p, err := NewPlan(DefaultConfig(n, seed))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := p.WriteManifest(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestRowsSatisfySchemaConstraints(t *testing.T) {
	d := load(t)
	if len(d.rows) != testN {
		t.Fatalf("baris = %d", len(d.rows))
	}
	ids := map[string]bool{}
	var prev time.Time
	edited, cnt := 0, map[time.Time]int{}
	for i, r := range d.rows {
		if ids[r[0]] || len(r[0]) != 36 || r[0][14] != '7' {
			t.Fatalf("baris %d: id %q tidak unik atau bukan UUIDv7", i, r[0])
		}
		ids[r[0]] = true
		if _, ok := d.kind[r[1]]; !ok {
			t.Fatalf("baris %d: author %q tidak ada", i, r[1])
		}
		if n := utf8.RuneCountInString(r[2]); n < 1 || n > 255 || strings.TrimSpace(r[2]) == "" {
			t.Fatalf("baris %d: judul %d karakter", i, n)
		}
		if n := utf8.RuneCountInString(r[3]); n < 1 || n > 100000 || !utf8.ValidString(r[3]) || strings.ContainsRune(r[3], 0) {
			t.Fatalf("baris %d: body %d karakter atau tidak valid", i, n)
		}
		c, u := ts(t, r[4]), ts(t, r[5])
		if u.Before(c) || u.After(d.plan.Cfg.Now) || c.Before(d.plan.Cfg.Start) || !c.Before(d.plan.Cfg.End) {
			t.Fatalf("baris %d: created %v updated %v di luar rentang", i, c, u)
		}
		if c.Before(prev) {
			t.Fatalf("baris %d: tidak terurut menurut created_at", i)
		}
		prev = c
		if u.After(c) {
			edited++
		}
		cnt[c]++
	}
	if share := float64(edited) / testN; share < 0.05 || share > 0.11 {
		t.Errorf("artikel yang diedit = %.1f%%, want sekitar 8%%", 100*share)
	}
	maxSame := 0
	for _, c := range cnt {
		if c > maxSame {
			maxSame = c
		}
	}
	if want := scaled(testN, 2000, 10); maxSame < want {
		t.Errorf("impor massal: created_at identik terbanyak = %d, want >= %d", maxSame, want)
	}
}

func TestAuthorsSkewAndSameNames(t *testing.T) {
	d := load(t)
	var big, twin, bigName *Author
	counts := map[string]int{}
	for _, r := range d.rows {
		counts[r[1]]++
	}
	groups := map[string]map[string]bool{}
	for i := range d.plan.Authors {
		a := &d.plan.Authors[i]
		if a.Articles != counts[a.ID] {
			t.Errorf("author %s: rencana %d artikel, tertulis %d", a.Name, a.Articles, counts[a.ID])
		}
		switch a.Kind {
		case KindBig:
			big = a
		case KindTwin:
			twin = a
		}
		n := normalizeName(a.Name)
		if groups[n] == nil {
			groups[n] = map[string]bool{}
		}
		groups[n][a.Name] = true
	}
	_ = bigName
	if want := int(math.Round(0.30 * testN)); big.Articles != want {
		t.Errorf("author besar = %d artikel, want tepat %d (30%%)", big.Articles, want)
	}
	if twin.Name != big.Name || twin.ID == big.ID || twin.Articles >= 100 {
		t.Errorf("kembaran harus senama, id berbeda, dan kecil: %+v", twin)
	}
	for _, name := range []string{"budi santoso", "sari dewi", "siti aminah", "john smith"} {
		if len(groups[name]) < 3 {
			t.Errorf("kelompok senama %q hanya %d ejaan", name, len(groups[name]))
		}
	}
	// Anggota kelompok senama punya volume artikel yang sangat berbeda, bukan seragam.
	var vols []int
	for _, a := range d.plan.Authors {
		if normalizeName(a.Name) == "siti aminah" {
			vols = append(vols, a.Articles)
		}
	}
	sort.Ints(vols)
	if len(vols) < 5 || vols[len(vols)-1] < 5*(vols[0]+1) {
		t.Errorf("volume anggota senama terlalu seragam: %v", vols)
	}
}

func TestProbesAreExactAndRespectTheirProfiles(t *testing.T) {
	d := load(t)
	for k, pr := range d.plan.Probes {
		matched := 0
		for i, r := range d.rows {
			if !strings.Contains(r[2], pr.Token) && !strings.Contains(r[3], pr.Token) {
				continue
			}
			matched++
			if d.plan.ProbeBits(i)&(1<<uint(k)) == 0 {
				t.Fatalf("%s muncul di baris %d yang tidak dipilih", pr.Token, i)
			}
			fr := d.plan.frac(ts(t, r[4]).UnixMicro())
			if fr < pr.From-1e-9 || fr > pr.To+1e-9 {
				t.Fatalf("%s muncul pada posisi waktu %.3f di luar %.3f..%.3f", pr.Token, fr, pr.From, pr.To)
			}
			kind := d.kind[r[1]]
			switch pr.Author {
			case "":
			case "notbig":
				if kind == KindBig || kind == KindTwin {
					t.Fatalf("%s muncul di author besar", pr.Token)
				}
			default:
				if kind != pr.Author {
					t.Fatalf("%s muncul di author %s, harus %s", pr.Token, kind, pr.Author)
				}
			}
		}
		if matched != pr.Count {
			t.Errorf("%s: %d artikel mengandung token, dicatat %d", pr.Token, matched, pr.Count)
		}
	}
	byToken := map[string]Probe{}
	for _, p := range d.plan.Probes {
		byToken[p.Token] = p
	}
	if got, want := byToken["xorvanik"].Count, int(0.10*testN); got != want {
		t.Errorf("probe 10%% = %d, want %d", got, want)
	}
	if got := byToken["zxqvium"].Count; got != 0 {
		t.Errorf("kata yang tidak ada = %d", got)
	}
	if got := byToken["xavimura"].Count; got != 10 {
		t.Errorf("probe 10 artikel = %d", got)
	}
	// Profil tren: lebih banyak di paruh akhir daripada paruh awal.
	var early, late int
	for i, r := range d.rows {
		if strings.Contains(r[3], "xelitrun") || strings.Contains(r[2], "xelitrun") {
			if d.plan.frac(d.plan.rows[i].created) < 0.5 {
				early++
			} else {
				late++
			}
		}
	}
	if late < 4*early {
		t.Errorf("probe tren: awal=%d akhir=%d, want akhir >= 4x awal", early, late)
	}
}

func TestPseudoWordsNeverCollideWithProbeLetters(t *testing.T) {
	for i := uint64(0); i < 200000; i++ {
		for _, l := range []uint8{langID, langEN} {
			if w := pseudoWord(i, l); strings.ContainsAny(w, "qx") || w == "" {
				t.Fatalf("pseudoWord(%d,%d) = %q", i, l, w)
			}
		}
	}
	for _, l := range [][]string{generalNounsID, generalNounsEN, verbRootsID, verbsENRegular, adjID, adjEN, funcID, funcEN, codeSwitch} {
		for _, w := range l {
			for _, p := range (&Plan{}).probeSpecs() {
				if w == p.Token {
					t.Errorf("kosakata alami memuat token probe %q", w)
				}
			}
		}
	}
}

var wordSplit = strings.NewReplacer(".", " ", ",", " ", ":", " ", ";", " ", "\"", " ", "(", " ", ")", " ", "\n", " ")

func words(s string) []string { return strings.Fields(strings.ToLower(wordSplit.Replace(s))) }

// Permintaan inti: kosakata bervariasi, kalimat tidak berulang.
func TestVocabularyAndSentencesAreVaried(t *testing.T) {
	d := load(t)
	vocab := map[string]int{}
	sentences, probeSent := map[string]int{}, map[string]int{}
	totalWords, totalSent, totalProbeSent := 0, 0, 0
	var lens []int
	for _, r := range d.rows {
		lens = append(lens, utf8.RuneCountInString(r[3]))
		for _, w := range words(r[3]) {
			vocab[w]++
			totalWords++
		}
		for _, s := range splitSentences(r[3]) {
			s = strings.TrimSpace(s)
			if len(s) > 15 && !strings.ContainsAny(s, "qx") { // kalimat probe dihitung terpisah di bawah
				sentences[s]++
				totalSent++
			} else if len(s) > 15 {
				probeSent[s]++
				totalProbeSent++
			}
		}
	}
	if len(vocab) < 25000 {
		t.Errorf("kosakata berbeda = %d dari %d kata; terlalu sempit", len(vocab), totalWords)
	}
	hapax := 0
	for _, c := range vocab {
		if c == 1 {
			hapax++
		}
	}
	if share := float64(hapax) / float64(len(vocab)); share < 0.30 || share > 0.90 {
		t.Errorf("kata yang muncul sekali = %.0f%% kosakata; ekor panjang yang alami sekitar 40-70%%", 100*share)
	}
	top := 0
	for _, c := range sentences {
		if c > top {
			top = c
		}
	}
	if ratio := float64(len(sentences)) / float64(totalSent); ratio < 0.95 {
		t.Errorf("kalimat berbeda = %.1f%% dari %d; terlalu banyak pengulangan", 100*ratio, totalSent)
	}
	if top > 12 {
		for s, c := range sentences {
			if c == top {
				t.Errorf("satu kalimat berulang %d kali: %q", top, s)
			}
		}
	}
	// Kalimat probe: meski token yang sama dipakai di ribuan artikel, kalimatnya sendiri harus bervariasi.
	if totalProbeSent > 1000 {
		topProbe := 0
		for _, c := range probeSent {
			if c > topProbe {
				topProbe = c
			}
		}
		if ratio := float64(len(probeSent)) / float64(totalProbeSent); ratio < 0.60 || float64(topProbe) > 0.03*float64(totalProbeSent) {
			t.Errorf("kalimat probe: %d berbeda dari %d (%.0f%%), terbanyak berulang %d kali", len(probeSent), totalProbeSent, 100*ratio, topProbe)
		}
	}
	// Distribusi panjang: median sekitar 550, ekor panjang.
	sort.Ints(lens)
	med, p99, mx := lens[len(lens)/2], lens[len(lens)*99/100], lens[len(lens)-1]
	if med < 350 || med > 900 || p99 < 4000 || mx < 15000 {
		t.Errorf("panjang body: median %d, p99 %d, maks %d", med, p99, mx)
	}
	// Kepala berat Zipf: kata paling sering jauh di atas kata ke-100.
	type kv struct {
		w string
		c int
	}
	var all []kv
	for w, c := range vocab {
		all = append(all, kv{w, c})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].c > all[j].c })
	if all[0].c < 20*all[200].c {
		t.Errorf("distribusi frekuensi terlalu datar: kata ke-1 %d kali, ke-201 %d kali", all[0].c, all[200].c)
	}
}

func TestLanguageMixAndFunctionWords(t *testing.T) {
	d := load(t)
	var onlyID, onlyEN, both int
	for _, r := range d.rows {
		b := " " + strings.Join(words(r[3]), " ") + " "
		id, en := strings.Contains(b, " yang "), strings.Contains(b, " the ")
		switch {
		case id && en:
			both++
		case id:
			onlyID++
		case en:
			onlyEN++
		}
	}
	n := float64(testN)
	if float64(onlyID)/n < 0.35 || float64(onlyEN)/n < 0.12 || float64(both)/n < 0.05 {
		t.Errorf("campuran bahasa: ID=%d EN=%d campuran=%d dari %d", onlyID, onlyEN, both, testN)
	}
}

// Waktu kemunculan: kosakata dan topik tidak seragam sepanjang garis waktu.
func TestVocabularyChangesOverTime(t *testing.T) {
	d := load(t)
	n := len(d.rows)
	third := func(lo, hi int, pred func(body string) bool) float64 {
		c := 0
		for _, r := range d.rows[lo:hi] {
			if pred(r[3]) {
				c++
			}
		}
		return float64(c) / float64(hi-lo)
	}
	// Pangsa bahasa Inggris naik.
	isEN := func(b string) bool { return strings.Contains(" "+strings.Join(words(b), " ")+" ", " the ") }
	early, late := third(0, n/4, isEN), third(3*n/4, n, isEN)
	if late < early+0.06 {
		t.Errorf("pangsa dokumen berbahasa Inggris: awal %.2f, akhir %.2f; harus naik", early, late)
	}
	// Topik teknologi naik.
	// Laju kata khas teknologi per seribu kata (bukan kehadiran per dokumen: kata umum mengaburkannya).
	techWords := map[string]bool{}
	for _, w := range []string{"aplikasi", "perangkat", "jaringan", "algoritma", "sensor", "robot", "application", "device", "network", "algorithm"} {
		techWords[w] = true
	}
	rate := func(lo, hi int) float64 {
		hits, total := 0, 0
		for _, r := range d.rows[lo:hi] {
			for _, w := range words(r[3]) {
				total++
				if techWords[w] {
					hits++
				}
			}
		}
		return 1000 * float64(hits) / float64(total)
	}
	te, tl := rate(0, n/3), rate(2*n/3, n)
	if tl < 1.4*te {
		t.Errorf("laju kata teknologi per 1000 kata: sepertiga awal %.2f, akhir %.2f; harus naik", te, tl)
	}
	// Nama bulan mengikuti tanggal artikel (+-1 bulan).
	checked := 0
	for _, r := range d.rows {
		c := ts(t, r[4])
		for m, name := range monthsID {
			if strings.Contains(r[3], "pada bulan "+name+" ") {
				checked++
				diff := (int(c.Month()) - 1 - m + 12) % 12
				if diff != 0 && diff != 1 && diff != 11 {
					t.Fatalf("artikel %v menyebut bulan %s", c.Format("2006-01-02"), name)
				}
			}
		}
	}
	if checked < 100 {
		t.Errorf("hanya %d sebutan bulan yang dapat diperiksa", checked)
	}
	// Entitas (nama) lahir dan memudar: himpunan entitas awal dan akhir hampir tidak beririsan.
	g := NewGen(d.plan)
	sample := func(frac float64) map[string]bool {
		g.seedRow(0)
		g.frac = frac
		s := map[string]bool{}
		for i := 0; i < 4000; i++ {
			s[g.ent()] = true
		}
		return s
	}
	a, b := sample(0.05), sample(0.95)
	inter := 0
	for e := range a {
		if b[e] {
			inter++
		}
	}
	if jac := float64(inter) / float64(len(a)+len(b)-inter); jac > 0.35 {
		t.Errorf("entitas awal dan akhir terlalu mirip (Jaccard %.2f); entitas baru harus bermunculan", jac)
	}
}

func TestZipfHelperHasAHeavyHeadAndStaysInRange(t *testing.T) {
	g := NewGen(load(t).plan)
	g.seedRow(1)
	counts := make([]int, 100)
	for i := 0; i < 200000; i++ {
		k := g.zipf(100, 1.1, 2)
		if k < 0 || k >= 100 {
			t.Fatalf("di luar rentang: %d", k)
		}
		counts[k]++
	}
	if !(counts[0] > 3*counts[10] && counts[10] > counts[60]) {
		t.Errorf("bukan kepala berat: %d %d %d", counts[0], counts[10], counts[60])
	}
}

func TestManifestMatchesData(t *testing.T) {
	d := load(t)
	var b bytes.Buffer
	if err := d.plan.WriteManifest(&b); err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err := json.Unmarshal(b.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Articles != testN || len(m.Probes) != 16 || len(m.Special) != 6 {
		t.Errorf("manifest = %d artikel, %d probe, %d author khusus", m.Articles, len(m.Probes), len(m.Special))
	}
}

// splitSentences memecah pada titik yang diikuti spasi/baris baru/akhir teks (titik desimal "6.4" tidak memecah).
func splitSentences(b string) []string {
	var out []string
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\n' {
			out = append(out, b[start:i])
			start = i + 1
		} else if b[i] == '.' && (i+1 == len(b) || b[i+1] == ' ' || b[i+1] == '\n') {
			out = append(out, b[start:i])
			start = i + 1
		}
	}
	return append(out, b[start:])
}
