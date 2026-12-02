package postgres_test

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"article-be/internal/article"
	"article-be/internal/article/postgres"
	"article-be/internal/dbtest"
)

// Data uji untuk membandingkan setiap jalur ListArticles dengan query referensi (bentuk lama: satu SELECT dengan
// IN (subquery) dan ORDER BY, tanpa jendela). Sebaran dibuat sengaja sulit:
//   - dua author senama dengan ejaan berbeda (jalur LATERAL harus menggabung keduanya),
//   - created_at kembar (tie-breaker id) dan id yang tidak searah dengan waktu,
//   - kata umum, menengah, langka, hanya di artikel tertua, dan yang tidak ada sama sekali.
type pathData struct {
	big, bigVariant, mid, tiny uuid.UUID
}

const pathTotal = 360

func seedPathData(t *testing.T, e env) pathData {
	t.Helper()
	d := pathData{
		big:        e.author(t, "Redaksi Uji"),
		bigVariant: e.author(t, "  redaksi   UJI "),
		mid:        e.author(t, "Penulis Menengah"),
		tiny:       e.author(t, "Penulis Kecil"),
	}
	others := make([]uuid.UUID, 6)
	for i := range others {
		others[i] = e.author(t, fmt.Sprintf("Penulis Lain %d", i))
	}
	rng := rand.New(rand.NewSource(42))
	perm := rng.Perm(pathTotal)
	base := time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)

	for i := 0; i < pathTotal; i++ {
		var author uuid.UUID
		switch x := rng.Float64(); {
		case x < 0.45:
			author = d.big
		case x < 0.52:
			author = d.bigVariant
		case x < 0.60:
			author = d.mid
		case x < 0.61:
			author = d.tiny
		default:
			author = others[rng.Intn(len(others))]
		}
		// Waktu: setiap 3 artikel berurutan berbagi created_at yang sama (kembar), indeks 0 = tertua.
		at := base.Add(time.Duration(i/3) * time.Minute)

		var words []string
		if i%5 != 0 {
			words = append(words, "kataumum")
		}
		if i%12 == 0 {
			words = append(words, "katamenengah")
		}
		if i == 7 || i == 133 || i == 251 || i == 340 {
			words = append(words, "katalangka")
		}
		if i < 6 {
			words = append(words, "katatua")
		}
		body := "isi " + strings.Join(words, " ")
		e.articleAt(t, seqID(perm[i]+1), author, fmt.Sprintf("artikel %03d", i), body, at)
	}
	return d
}

// reference adalah query lama (tanpa jendela, tanpa LATERAL) sebagai pembanding hasil.
func reference(t *testing.T, e env, keyword, author string, after *article.Cursor, limit int) []uuid.UUID {
	t.Helper()
	var (
		where []string
		args  []any
	)
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if keyword != "" {
		p := arg(keyword)
		where = append(where, "a.search_tsv @@ (plainto_tsquery('indonesian', "+p+") || plainto_tsquery('english', "+p+"))")
	}
	if author != "" {
		where = append(where, "a.author_id IN (SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name("+arg(author)+"::text))")
	}
	if after != nil {
		where = append(where, "(a.created_at, a.id) < ("+arg(after.CreatedAt)+"::timestamptz, "+arg(after.ID)+"::uuid)")
	}
	sql := "SELECT a.id FROM articles a"
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
	}
	sql += " ORDER BY a.created_at DESC, a.id DESC LIMIT " + arg(limit)
	rows, err := e.pool.Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("referensi: %v", err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// Setiap jalur harus mengembalikan halaman yang persis sama dengan referensi, di setiap halaman, pada setiap
// kombinasi filter, ukuran jendela, dan pengaturan planner.
func TestListPathsMatchReferenceQuery(t *testing.T) {
	planners := []struct {
		name   string
		params map[string]string
	}{
		{"planner bawaan", nil},
		{"tanpa index scan (seqscan+bitmap)", map[string]string{"enable_indexscan": "off", "enable_indexonlyscan": "off"}},
		{"tanpa seqscan", map[string]string{"enable_seqscan": "off"}},
	}
	windows := []struct {
		name string
		rows int
	}{
		{"jendela besar (selalu jalur jendela)", 1_000_000},
		{"jendela 40 (memaksa GIN)", 40},
		{"jendela 1 (batas bawah, naik ke limit+1)", 1},
	}
	keywords := []string{"", "kataumum", "katamenengah", "katalangka", "katatua", "tidakadakata"}
	authors := []string{"", "Redaksi Uji", "REDAKSI   uji", "Penulis Menengah", "Penulis Kecil", "Tidak Ada Author"}
	limits := []int{1, 7, 50}

	var mu sync.Mutex
	seen := map[string]bool{}
	ran := 0 // jumlah subtest yang benar-benar mendapat database

	for _, pl := range planners {
		t.Run(pl.name, func(t *testing.T) {
			e := newEnvWithPlannerParams(t, pl.params) // dilewati (atau gagal bila REQUIRE_INTEGRATION=1) tanpa database
			mu.Lock()
			ran++
			mu.Unlock()
			seedPathData(t, e)
			for _, w := range windows {
				store := postgres.NewStore(e.pool, postgres.WithKeywordWindow(w.rows), postgres.WithTrace(func(p string) {
					mu.Lock()
					seen[p] = true
					mu.Unlock()
				}))
				for _, kw := range keywords {
					for _, au := range authors {
						for _, lim := range limits {
							name := fmt.Sprintf("%s/kw=%q/author=%q/limit=%d", w.name, kw, au, lim)
							var after *article.Cursor
							for page := 0; ; page++ {
								want := reference(t, e, kw, au, after, lim+1)
								got, err := store.ListArticles(context.Background(), article.ListCriteria{Keyword: kw, AuthorName: au, Limit: lim, After: after})
								if err != nil {
									t.Fatalf("%s halaman %d: %v", name, page, err)
								}
								wantItems := want
								if len(wantItems) > lim {
									wantItems = wantItems[:lim]
								}
								if fmt.Sprint(ids(got.Items)) != fmt.Sprint(wantItems) {
									t.Fatalf("%s halaman %d:\n got %v\nwant %v", name, page, ids(got.Items), wantItems)
								}
								if (got.Next != nil) != (len(want) > lim) {
									t.Fatalf("%s halaman %d: Next=%v tetapi referensi punya %d baris", name, page, got.Next != nil, len(want))
								}
								if got.Next == nil {
									break
								}
								after = got.Next
								if page > pathTotal {
									t.Fatalf("%s: pagination tidak berhenti", name)
								}
							}
						}
					}
				}
			}
		})
	}

	// Tanpa database semua subtest dilewati, sehingga tidak ada jalur yang bisa dibuktikan dan pemeriksaan di bawah
	// tidak berlaku. Bila database wajib ada (REQUIRE_INTEGRATION=1), pemeriksaan ini tidak boleh ikut dilewati.
	if ran == 0 {
		if os.Getenv(dbtest.EnvRequire) == "1" {
			t.Fatal("tidak ada subtest yang berjalan padahal database wajib ada; ekuivalensi jalur tidak terbukti")
		}
		return
	}
	for _, p := range []string{postgres.PathNewest, postgres.PathAuthor, postgres.PathWindow, postgres.PathWindowExhausted, postgres.PathGIN} {
		if !seen[p] {
			t.Errorf("jalur %q tidak pernah dijalankan oleh test ini; ekuivalensinya tidak terbukti", p)
		}
	}
}

// Jalur harus dipilih sesuai rancangan, bukan kebetulan: kata yang cocok di luar jendela HARUS lewat GIN,
// dan jendela yang tidak penuh TIDAK boleh jatuh ke GIN (kata umum di akhir daftar akan memindai ratusan ribu baris).
func TestListPathSelection(t *testing.T) {
	e := newEnv(t)
	seedPathData(t, e)
	var path string
	store := postgres.NewStore(e.pool, postgres.WithKeywordWindow(40), postgres.WithTrace(func(p string) { path = p }))
	run := func(c article.ListCriteria) {
		t.Helper()
		path = ""
		if c.Limit == 0 {
			c.Limit = 5
		}
		if _, err := store.ListArticles(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}

	run(article.ListCriteria{})
	if path != postgres.PathNewest {
		t.Errorf("tanpa filter: jalur %q", path)
	}
	run(article.ListCriteria{AuthorName: "redaksi uji"})
	if path != postgres.PathAuthor {
		t.Errorf("author saja: jalur %q", path)
	}
	run(article.ListCriteria{Keyword: "kataumum"})
	if path != postgres.PathWindow {
		t.Errorf("kata umum: jalur %q, want jendela", path)
	}
	run(article.ListCriteria{Keyword: "katatua"}) // hanya di 6 artikel tertua, di luar jendela 40 terbaru
	if path != postgres.PathGIN {
		t.Errorf("kata di luar jendela: jalur %q, want gin", path)
	}
	run(article.ListCriteria{Keyword: "tidakadakata"})
	if path != postgres.PathGIN {
		t.Errorf("kata tidak ada, jendela penuh: jalur %q, want gin", path)
	}

	// Kursor di ujung daftar: sisa kandidat kurang dari jendela, jadi jendela sudah memeriksa semuanya.
	oldest := article.Cursor{CreatedAt: time.Date(2026, 1, 1, 0, 3, 0, 123456000, time.UTC), ID: seqID(pathTotal + 1)}
	run(article.ListCriteria{Keyword: "kataumum", Limit: 50, After: &oldest})
	if path != postgres.PathWindowExhausted && path != postgres.PathWindow {
		t.Errorf("kursor di ujung: jalur %q", path)
	}
	run(article.ListCriteria{Keyword: "tidakadakata", After: &oldest})
	if path != postgres.PathWindowExhausted {
		t.Errorf("kursor di ujung, tanpa cocok: jalur %q, want jendela-habis (bukan GIN)", path)
	}
}
