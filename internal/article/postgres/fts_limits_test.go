package postgres_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Test karakterisasi batas pengindeksan. Membedakan tiga lapisan untuk sebuah body:
//
//  1. TERSIMPAN    : teks utuh ada di kolom body (selalu, selama lolos CHECK panjang).
//  2. TERINDEKS    : ada lexeme di search_tsv yang berasal dari body.
//  3. DAPAT DITEMUKAN : query berisi kata itu cocok (kata distem oleh parser/stemmer yang sama).
//
// "Berhasil disimpan" TIDAK berarti "berhasil terindeks": parser teks Postgres membuang token tertentu
// secara diam-diam (hanya NOTICE). Dokumentasi: docs/search-limits.md.

const probeSQL = `
SELECT search_tsv @@ (plainto_tsquery('indonesian', $2::text) || plainto_tsquery('english', $2::text))
FROM articles WHERE id = $1::uuid`

type probe struct {
	word  string
	found bool
}

type limitCase struct {
	name       string
	body       string
	probes     []probe
	bodyHasLex bool // apakah body menyumbang lexeme di luar judul
}

func TestStoredVersusIndexedVersusFindable(t *testing.T) {
	pool := migratedDB(t)
	ctx := context.Background()
	author := newAuthor(t, pool, "Budi Santoso")

	const title = "judul"

	// Baseline: artikel yang body-nya tidak menyumbang lexeme sama sekali (hanya tanda baca).
	baseID := insertReturningID(t, pool, author, title, "!")
	baseLexemes := lexemeCount(t, pool, baseID)

	filler := strings.Repeat("x ", 20000) // 20.000 posisi; posisi lexeme dibatasi 16383 oleh Postgres

	cases := []limitCase{
		{
			name: "teks biasa", body: "awal kalimat lalu akhir", bodyHasLex: true,
			probes: []probe{{"awal", true}, {"akhir", true}, {"judul", true}},
		},
		{
			name: "kata di posisi 20.001 (di atas batas posisi 16383)", body: filler + "probeakhir",
			bodyHasLex: true,
			// Posisi dipotong ke 16383, tetapi lexeme-nya tetap ada: tetap dapat ditemukan (tanpa pencarian frasa).
			probes: []probe{{"probeakhir", true}},
		},
		{
			name: "token ASCII 2046 byte", body: "awal " + strings.Repeat("a", 2046) + " akhir",
			bodyHasLex: true,
			probes:     []probe{{strings.Repeat("a", 2046), true}, {"awal", true}, {"akhir", true}},
		},
		{
			name: "token ASCII 2047 byte (diabaikan)", body: "awal " + strings.Repeat("a", 2047) + " akhir",
			bodyHasLex: true,
			// Hanya token terlalu panjang yang hilang; kata di sekitarnya tetap terindeks.
			probes: []probe{{strings.Repeat("a", 2047), false}, {"awal", true}, {"akhir", true}},
		},
		{
			name: "token multibyte 1023 karakter = 2046 byte", body: "awal " + strings.Repeat("é", 1023) + " akhir",
			bodyHasLex: true,
			probes:     []probe{{strings.Repeat("é", 1023), true}, {"akhir", true}},
		},
		{
			// Batasnya dalam BYTE, bukan karakter: 1024 karakter = 2048 byte sudah diabaikan.
			name: "token multibyte 1024 karakter = 2048 byte (diabaikan)", body: "awal " + strings.Repeat("é", 1024) + " akhir",
			bodyHasLex: true,
			probes:     []probe{{strings.Repeat("é", 1024), false}, {"akhir", true}},
		},
		{
			name: "satu kata 100.000 karakter tanpa spasi", body: strings.Repeat("a", 100000),
			bodyHasLex: false,
			probes:     []probe{{strings.Repeat("a", 100000), false}, {"judul", true}},
		},
		{
			name: "100.000 emoji", body: strings.Repeat("😀", 100000),
			bodyHasLex: false,
			probes:     []probe{{"😀", false}, {"judul", true}},
		},
		{
			name: "hanya tanda baca", body: strings.Repeat("!?.,;", 20000),
			bodyHasLex: false,
			probes:     []probe{{"!", false}, {"judul", true}},
		},
		{
			// Emoji bertindak sebagai pemisah kata: kata di kiri dan kanannya tetap terindeks.
			name: "emoji menempel pada kata", body: "halo😀dunia kata😀 #tagar @pengguna",
			bodyHasLex: true,
			probes:     []probe{{"halo", true}, {"dunia", true}, {"kata", true}, {"tagar", true}, {"pengguna", true}, {"😀", false}},
		},
		{
			// Keycap (angka + variation selector + keycap) menjadi SATU token yang memuat karakter gabungan.
			name: "emoji keycap 1 + VS16 + keycap", body: "nomor 1️⃣ selesai",
			bodyHasLex: true,
			probes:     []probe{{"1️⃣", true}, {"1", false}, {"nomor", true}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := insertReturningID(t, pool, author, title, tc.body)

			// 1. Tersimpan: utuh dan byte-identik, apa pun isinya.
			var stored bool
			var chars int
			if err := pool.QueryRow(ctx,
				`SELECT body = $2::text, char_length(body) FROM articles WHERE id = $1::uuid`, id, tc.body).Scan(&stored, &chars); err != nil {
				t.Fatal(err)
			}
			// Jumlah rune di Go harus sama dengan char_length di DB (keduanya menghitung code point).
			if wantChars := utf8.RuneCountInString(tc.body); !stored || chars != wantChars {
				t.Fatalf("TERSIMPAN: utuh=%v karakter=%d, want utuh=true karakter=%d", stored, chars, wantChars)
			}

			// 2. Terindeks: body menyumbang lexeme atau tidak.
			lex := lexemeCount(t, pool, id)
			var size int
			if err := pool.QueryRow(ctx, `SELECT pg_column_size(search_tsv) FROM articles WHERE id = $1::uuid`, id).Scan(&size); err != nil {
				t.Fatal(err)
			}
			t.Logf("tersimpan=%d karakter | terindeks=%d lexeme (baseline judul saja=%d), %d byte tsvector", chars, lex, baseLexemes, size)
			if gotHas := lex > baseLexemes; gotHas != tc.bodyHasLex {
				t.Errorf("TERINDEKS: body menyumbang lexeme=%v (lexeme=%d, baseline=%d), want %v", gotHas, lex, baseLexemes, tc.bodyHasLex)
			}

			// 3. Dapat ditemukan.
			for _, p := range tc.probes {
				var found bool
				if err := pool.QueryRow(ctx, probeSQL, id, p.word).Scan(&found); err != nil {
					t.Fatal(err)
				}
				if found != p.found {
					t.Errorf("DAPAT DITEMUKAN: %q => %v, want %v", shorten(p.word), found, p.found)
				}
			}
		})
	}
}

// Skenario terburuk yang dicoba untuk ukuran tsvector: 100.000 karakter berisi 50.000 token unik aksara CJK
// (dua konfigurasi diindeks sekaligus). Terukur ~632 KB mentah. Percobaan di luar batas body (104.026 token,
// 1.248.320 byte) juga tidak error (docs/evidence/03-fts-limits-exploration.txt, bagian J), jadi batas Postgres
// bukan pada ukuran total. Ini hasil ukur, BUKAN bukti batas atas teoretis.
func TestWorstCaseTsvectorSizeStaysUnderPostgresLimit(t *testing.T) {
	pool := migratedDB(t)
	ctx := context.Background()
	author := newAuthor(t, pool, "Budi Santoso")

	var tokens []string
	for i := 0; i < 20992; i++ {
		tokens = append(tokens, string(rune(19968+i))) // CJK Unified Ideographs (BMP)
	}
	for i := 0; i < 30000; i++ {
		tokens = append(tokens, string(rune(131072+i))) // CJK Extension B (di luar BMP, 4 byte UTF-8)
	}
	body := string([]rune(strings.Join(tokens, " "))[:100000])

	id := insertReturningID(t, pool, author, "judul", body)

	// pg_column_size pada kolom tersimpan bisa terkompresi (TOAST); batas 1 MiB berlaku pada nilai TANPA
	// kompresi. Menggabungkan dengan tsvector kosong membuat nilai baru di memori, jadi ukurannya mentah.
	var stored, raw, lex int
	if err := pool.QueryRow(ctx,
		`SELECT pg_column_size(search_tsv), pg_column_size(search_tsv || ''::tsvector), length(search_tsv)
		 FROM articles WHERE id = $1::uuid`, id).Scan(&stored, &raw, &lex); err != nil {
		t.Fatal(err)
	}
	t.Logf("50.000 token CJK unik: %d lexeme; tsvector %d byte mentah, %d byte tersimpan", lex, raw, stored)
	if lex < 49000 {
		t.Errorf("lexeme = %d, hampir semua token seharusnya terindeks", lex)
	}
	if raw >= 900000 {
		t.Errorf("tsvector mentah %d byte jauh di atas hasil ukur sebelumnya (~632 KB); tinjau ulang batas body", raw)
	}

	// Token acak di tengah (di luar BMP) tetap dapat ditemukan.
	var found bool
	if err := pool.QueryRow(ctx, probeSQL, id, string(rune(131072+19008))).Scan(&found); err != nil || !found {
		t.Errorf("token CJK di luar BMP seharusnya dapat ditemukan (found=%v err=%v)", found, err)
	}
}

// Sisi query: token yang tidak menghasilkan lexeme (emoji, kata terlalu panjang) menghilang dari tsquery.
// Karena itu pencarian per kata di adapter HARUS mengabaikan kata semacam itu, bukan menganggapnya "tidak cocok",
// kalau tidak "halo 😀" tidak akan menemukan apa pun.
func TestQuerySideDropsTermsWithoutLexemes(t *testing.T) {
	pool := migratedDB(t)
	ctx := context.Background()

	tests := []struct {
		name, query string
		wantNodes   int
	}{
		{"emoji saja", "😀", 0},
		{"kata dan emoji", "halo 😀", 1},
		{"kata 3000 huruf", strings.Repeat("a", 3000), 0},
		{"kata dan token 3000 huruf", "halo " + strings.Repeat("a", 3000), 1},
		{"tanda baca saja", "!?.", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var nodes int
			if err := pool.QueryRow(ctx, `SELECT numnode(plainto_tsquery('indonesian', $1::text))`, tc.query).Scan(&nodes); err != nil {
				t.Fatal(err)
			}
			if nodes != tc.wantNodes {
				t.Errorf("numnode(%q) = %d, want %d", shorten(tc.query), nodes, tc.wantNodes)
			}
		})
	}

	// Akibat langsung pada rancangan per kata: satu kata kosong membuat seluruh AND gagal jika tidak dibuang.
	var naive bool
	err := pool.QueryRow(ctx, perTermSQL, "halo dunia", strings.Fields("halo 😀")).Scan(&naive)
	if err != nil {
		t.Fatal(err)
	}
	if naive {
		t.Error("query naif per kata ('halo' + emoji) seharusnya GAGAL cocok; kata tanpa lexeme harus dibuang oleh adapter")
	}
}

func insertReturningID(t *testing.T, pool *pgxpool.Pool, authorID, title, body string) string {
	t.Helper()
	var id string
	err := pool.QueryRow(context.Background(),
		`INSERT INTO articles (id, author_id, title, body) VALUES (gen_random_uuid(), $1::uuid, $2, $3) RETURNING id::text`,
		authorID, title, body).Scan(&id)
	if err != nil {
		t.Fatalf("insert artikel: %v", err)
	}
	return id
}

func lexemeCount(t *testing.T, pool *pgxpool.Pool, id string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT length(search_tsv) FROM articles WHERE id = $1::uuid`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func shorten(s string) string {
	r := []rune(s)
	if len(r) > 24 {
		return fmt.Sprintf("%s…(%d karakter)", string(r[:12]), len(r))
	}
	return s
}
