package postgres_test

import (
	"context"
	"strings"
	"testing"

	"article-be/internal/dbtest"
)

// Test karakterisasi: mengunci perilaku full-text search pada instance Postgres yang benar-benar
// dipakai proyek (keputusan 4a: konfigurasi `indonesian` + `english`, tanpa stopword Indonesia
// kustom). Nilai `want` adalah perilaku yang DITERIMA, termasuk keterbatasan yang sudah
// disetujui (kind "batas"). Jika versi/konfigurasi Postgres berubah dan hasilnya bergeser,
// test ini gagal sebagai peringatan, bukan sebagai klaim bahwa hasilnya benar secara linguistik.

const (
	// Cara B (dipilih): tiap kata boleh cocok lewat konfigurasi mana pun, semua kata harus terpenuhi.
	perTermSQL = `
SELECT COALESCE(bool_and(v.vec @@ (plainto_tsquery('indonesian', t) || plainto_tsquery('english', t))), false)
FROM (SELECT to_tsvector('indonesian', $1::text) || to_tsvector('english', $1::text) AS vec) v,
     unnest($2::text[]) AS t`

	// Cara A (ditolak): satu query per konfigurasi, digabung OR pada seluruh query.
	wholeQuerySQL = `
SELECT (to_tsvector('indonesian', $1::text) || to_tsvector('english', $1::text))
       @@ (plainto_tsquery('indonesian', $2::text) || plainto_tsquery('english', $2::text))`
)

type matchCase struct {
	doc, query string
	want       bool
	kind       string // "cocok", "tidak-cocok", atau "batas" (keterbatasan yang diterima)
}

func TestTextSearchConfigsExist(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()

	for _, cfg := range []string{"indonesian", "english", "simple"} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_ts_config WHERE cfgname = $1`, cfg).Scan(&n); err != nil {
			t.Fatalf("query pg_ts_config(%s): %v", cfg, err)
		}
		if n != 1 {
			t.Errorf("konfigurasi pencarian %q tidak ada di instance ini (jumlah=%d)", cfg, n)
		}
	}
}

// Keputusan 4a: tanpa stopword Indonesia kustom. Kata fungsi Indonesia tetap diindeks,
// sedangkan konfigurasi Inggris membuang "the".
func TestStopwordBehaviourMatchesDecision(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()

	var idVec, enVec string
	if err := pool.QueryRow(ctx,
		`SELECT to_tsvector('indonesian', 'yang dan di')::text, to_tsvector('english', 'the')::text`,
	).Scan(&idVec, &enVec); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"'yang'", "'dan'", "'di'"} {
		if !strings.Contains(idVec, w) {
			t.Errorf("kata fungsi Indonesia %s seharusnya tetap diindeks (tanpa stopword kustom); vec=%q", w, idVec)
		}
	}
	if enVec != "" {
		t.Errorf(`konfigurasi english seharusnya membuang "the"; vec=%q`, enVec)
	}
}

func TestMatchingExamplesPerTerm(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()

	const (
		id1 = "Pemerintah menerbitkan aturan baru tentang pajak penghasilan"
		id2 = "Dia sedang menulis laporan keuangan"
		id3 = "Harga beras naik"
		en1 = "The company is running a new startup program"
		mx1 = "Meeting kemarin membahas running budget perusahaan"
	)
	cases := []matchCase{
		// Indonesia
		{id1, "menerbitkan", true, "cocok"},
		{id2, "penulis", true, "cocok"}, // penulis dan menulis sama-sama distem ke "ulis"
		{id3, "BERAS", true, "cocok"},
		{"Kebijakan perpajakan baru", "pajak", true, "cocok"},
		{id3, "gula", false, "tidak-cocok"},
		{id1, "terbit", false, "batas"},                   // akar tidak menemukan turunan: stem "erbit"
		{id2, "tulis", false, "batas"},                    // stem turunan "ulis"
		{"Makanan khas daerah", "makan", true, "batas"},   // kata beda arti disamakan stemmer
		{"Harga pajak naik", "aja", false, "tidak-cocok"}, // bukan substring
		{id3, "berass", false, "tidak-cocok"},             // typo tidak dikoreksi
		{id3, "rice", false, "tidak-cocok"},               // tanpa pencocokan lintas bahasa
		// Inggris
		{en1, "run", true, "cocok"},
		{en1, "runs", true, "cocok"},
		{en1, "walk", false, "tidak-cocok"},
		{"The universe is expanding", "university", true, "batas"}, // stem sama "univers"
		// Kata umum (efek tanpa stopword Indonesia kustom)
		{en1, "the", true, "batas"},
		{id3, "the", false, "tidak-cocok"},
		{id3, "yang", false, "tidak-cocok"},
		{"Pemerintah yang baru mengumumkan kebijakan", "yang", true, "batas"},
		// Campuran
		{"Startup lokal mendapatkan pendanaan seri A dari investor", "startup pendanaan", true, "cocok"},
		{mx1, "run budget", true, "cocok"},
		{mx1, "bahas running", true, "cocok"},
		{mx1, "bahas run", true, "cocok"}, // stemmer Indonesia dan Inggris dalam satu query
		{mx1, "rapat", false, "tidak-cocok"},
		{mx1, "budget rapat", false, "tidak-cocok"},
	}

	for _, c := range cases {
		t.Run(c.kind+"/"+c.query+"@"+firstWords(c.doc, 3), func(t *testing.T) {
			var got bool
			if err := pool.QueryRow(ctx, perTermSQL, c.doc, strings.Fields(c.query)).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("doc=%q query=%q: got %v, want %v (%s)", c.doc, c.query, got, c.want, c.kind)
			}
		})
	}
}

// Kata akar vs bentuk turunan pada konfigurasi indonesian. Setengah dari pasangan ini gagal;
// ini keterbatasan yang diterima dan dicatat di README.
func TestIndonesianRootVsDerived(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()

	pairs := []struct {
		root, derived string
		finds         bool
	}{
		{"baca", "membaca", true},
		{"jalan", "berjalan", true},
		{"sapu", "menyapu", true},
		{"pukul", "memukul", true},
		{"pajak", "perpajakan", true},
		{"tulis", "menulis", false},
		{"terbit", "menerbitkan", false},
		{"kirim", "mengirim", false},
		{"masak", "memasak", false},
		{"tanam", "menanam", false},
	}
	for _, p := range pairs {
		t.Run(p.root+"->"+p.derived, func(t *testing.T) {
			var got bool
			err := pool.QueryRow(ctx,
				`SELECT to_tsvector('indonesian', $1::text) @@ plainto_tsquery('indonesian', $2::text)`,
				p.derived, p.root).Scan(&got)
			if err != nil {
				t.Fatal(err)
			}
			if got != p.finds {
				t.Errorf("akar %q vs turunan %q: got %v, want %v", p.root, p.derived, got, p.finds)
			}
		})
	}
}

// Alasan memilih cara B: pada query campuran yang butuh stemmer berbeda per kata,
// cara A (gabungan penuh) melewatkan dokumen yang cocok.
func TestPerTermBeatsWholeQuery(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()

	const doc = "Pajak naik; the company is running"
	tests := []struct {
		query        string
		whole, perTm bool
	}{
		{"run pajak", true, true},
		{"runs perpajakan", false, true}, // 'runs' butuh stemmer Inggris, 'perpajakan' butuh Indonesia
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			var whole, perTerm bool
			if err := pool.QueryRow(ctx, wholeQuerySQL, doc, tc.query).Scan(&whole); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, perTermSQL, doc, strings.Fields(tc.query)).Scan(&perTerm); err != nil {
				t.Fatal(err)
			}
			if whole != tc.whole || perTerm != tc.perTm {
				t.Errorf("query %q: whole=%v (want %v), perTerm=%v (want %v)", tc.query, whole, tc.whole, perTerm, tc.perTm)
			}
		})
	}
}

func firstWords(s string, n int) string {
	f := strings.Fields(s)
	if len(f) > n {
		f = f[:n]
	}
	return strings.Join(f, "_")
}
