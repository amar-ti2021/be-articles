package postgres

import (
	"context"
	"fmt"
	"strings"

	"article-be/internal/article"
)

// DefaultKeywordWindow adalah ukuran jendela pencarian keyword bawaan. Ditentukan dari pengukuran pada 1.000.000
// artikel (docs/query-plans.md): biayanya terbatas sekitar 10 ms dan cukup untuk kata yang cocok di sekitar 0,4% artikel atau lebih.
const DefaultKeywordWindow = 5000

// Jalur eksekusi ListArticles (nama untuk Store.trace).
const (
	pathNewest          = "terbaru"       // tanpa keyword, tanpa author: telusuri indeks created_at
	pathAuthor          = "author"        // tanpa keyword, dengan author: LATERAL top-k per author
	pathWindow          = "jendela"       // keyword: jendela cukup, hasil final
	pathWindowExhausted = "jendela-habis" // keyword: jendela tidak penuh, seluruh kandidat sudah diperiksa
	pathGIN             = "gin"           // keyword: jendela kurang, pakai indeks GIN
)

// ListArticles mengambil satu halaman memakai keyset pada (created_at DESC, id DESC).
//
// Semua jalur mengembalikan hasil yang SAMA (halaman teratas dari artikel yang cocok setelah kursor); yang berbeda hanya
// cara mencarinya. Alasan ada beberapa jalur (bukti: docs/query-plans.md):
//
//   - Filter author lewat IN (subquery) dengan lebih dari satu author_id senama membuat planner membaca SEMUA artikel
//     author itu lalu mengurutkannya (300.040 baris, 361 ms). Jalur LATERAL mengambil `limit` teratas per author_id dari
//     indeks (author_id, created_at, id) lalu menggabungkannya; biayanya bergantung pada limit dan jumlah author senama.
//   - Keyword: statistik tsvector tidak mengenal kata di luar 1000 tersering dan menganggap waktu seragam, sehingga planner
//     memilih menyusuri indeks created_at sambil menyaring. Itu sangat cepat untuk kata umum, tetapi kata yang cocok di
//     kurang dari `limit` artikel (atau menumpuk di waktu lama) memindai seluruh tabel (2,5 detik). Karena itu: periksa
//     dulu `window` artikel terbaru; bila sudah cukup, selesai. Bila tidak, dan masih ada kandidat di luar jendela, pakai GIN
//     (biaya sebanding dengan jumlah cocok, kecil untuk kata yang tidak lolos jendela).
func (s *Store) ListArticles(ctx context.Context, c article.ListCriteria) (article.Page, error) {
	limit := c.Limit + 1 // satu baris lebih untuk mengetahui adanya halaman berikutnya tanpa COUNT

	var (
		items []article.Article
		err   error
	)
	if c.Keyword == "" {
		items, err = s.listWithoutKeyword(ctx, c, limit)
	} else {
		// Keyword yang tidak mengandung kata sama sekali (mis. hanya NBSP) tidak bisa cocok dengan apa pun.
		terms := strings.Fields(c.Keyword)
		if len(terms) == 0 {
			return article.Page{}, nil
		}
		tsq, qerr := s.buildTSQuery(ctx, terms)
		if qerr != nil {
			return article.Page{}, qerr
		}
		if tsq == nil { // semua kata tidak menghasilkan lexeme: hasil kosong
			return article.Page{}, nil
		}
		items, err = s.listWithKeyword(ctx, c, *tsq, limit)
	}
	if err != nil {
		return article.Page{}, err
	}

	page := article.Page{Items: items}
	if len(items) > c.Limit {
		page.Items = items[:c.Limit]
		last := page.Items[c.Limit-1]
		page.Next = &article.Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}

func (s *Store) tracePath(p string) {
	if s.trace != nil {
		s.trace(p)
	}
}

// args mengumpulkan argumen posisi ($1, $2, ...). Nilai yang sama boleh dipakai berkali-kali dalam satu statement.
type args struct{ vals []any }

func (a *args) add(v any) string {
	a.vals = append(a.vals, v)
	return fmt.Sprintf("$%d", len(a.vals))
}

// filters adalah penanda posisi untuk bagian query yang dipakai bersama oleh semua jalur.
type filters struct {
	a      args
	author string // "$n::text" atau ""
	after  string // kondisi kursor dengan awalan alias, lihat afterCond
}

func newFilters(c article.ListCriteria) *filters {
	f := &filters{}
	if c.AuthorName != "" {
		f.author = f.a.add(c.AuthorName) + "::text"
	}
	if c.After != nil {
		f.after = "(%s.created_at, %s.id) < (" + f.a.add(c.After.CreatedAt) + "::timestamptz, " + f.a.add(c.After.ID) + "::uuid)"
	}
	return f
}

// afterCond mengembalikan kondisi kursor untuk alias tertentu, atau "" bila tidak ada kursor.
func (f *filters) afterCond(alias string) string {
	if f.after == "" {
		return ""
	}
	return fmt.Sprintf(f.after, alias, alias)
}

func and(conds ...string) string {
	var parts []string
	for _, c := range conds {
		if c != "" {
			parts = append(parts, c)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(parts, "\n  AND ")
}

// authorIDs memilih semua author_id yang namanya sama setelah normalisasi (satu-satunya definisi ada di database).
func (f *filters) authorIDs() string {
	return "SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name(" + f.author + ")"
}

// perAuthorTopK menghasilkan subquery yang mengembalikan `n` artikel terbaru (setelah kursor) dari SETIAP author senama,
// lalu memotong gabungannya menjadi `n` teratas. cols dipilih dari alias x. Hasilnya terurut menurun.
func (f *filters) perAuthorTopK(cols, n string) string {
	return "SELECT " + prefix("l", cols) + `
    FROM (` + f.authorIDs() + `) f
    CROSS JOIN LATERAL (
        SELECT ` + prefix("x", cols) + `
        FROM articles x
        ` + and("x.author_id = f.id", f.afterCond("x")) + `
        ORDER BY x.created_at DESC, x.id DESC
        LIMIT ` + n + `
    ) l
    ORDER BY l.created_at DESC, l.id DESC
    LIMIT ` + n
}

// newestK menghasilkan `n` artikel terbaru (setelah kursor) tanpa filter author, terurut menurun.
func (f *filters) newestK(cols, n string) string {
	return "SELECT " + prefix("x", cols) + `
    FROM articles x
    ` + and(f.afterCond("x")) + `
    ORDER BY x.created_at DESC, x.id DESC
    LIMIT ` + n
}

// candidates memilih rumus yang sesuai filter author.
func (f *filters) candidates(cols, n string) string {
	if f.author != "" {
		return f.perAuthorTopK(cols, n)
	}
	return f.newestK(cols, n)
}

// prefix menambahkan alias ke daftar kolom "a, b, c" -> "x.a, x.b, x.c".
func prefix(alias, cols string) string {
	if cols == "*" {
		return alias + ".*"
	}
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = alias + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

// selectArticles membungkus subquery kandidat (alias a, memuat semua kolom artikel) dengan nama author.
func selectArticles(from, where string) string {
	return "SELECT " + articleColumns + "\nFROM (" + from + ") a JOIN authors au ON au.id = a.author_id\n" + where +
		"ORDER BY a.created_at DESC, a.id DESC"
}

func (s *Store) listWithoutKeyword(ctx context.Context, c article.ListCriteria, limit int) ([]article.Article, error) {
	f := newFilters(c)
	n := f.a.add(limit)
	if c.AuthorName == "" {
		s.tracePath(pathNewest)
		return s.query(ctx, selectArticles(f.newestK("*", n), "")+"\nLIMIT "+n, f.a.vals)
	}
	s.tracePath(pathAuthor)
	return s.query(ctx, selectArticles(f.perAuthorTopK("*", n), ""), f.a.vals)
}

func (s *Store) listWithKeyword(ctx context.Context, c article.ListCriteria, tsq string, limit int) ([]article.Article, error) {
	window := max(s.window, limit)

	// Setiap statement punya daftar argumennya sendiri: Postgres menolak parameter yang tidak dipakai statement itu.

	// 1) Jendela: saring keyword hanya pada `window` kandidat terbaru. Jendela adalah awalan dari urutan penuh, sehingga bila
	//    sudah ada `limit` yang cocok, itulah `limit` teratas yang sebenarnya.
	f := newFilters(c)
	k := f.a.add(tsq) + "::text::tsquery"
	n := f.a.add(limit)
	w := f.a.add(window)
	items, err := s.query(ctx, selectArticles(f.candidates("*", w), "WHERE a.search_tsv @@ "+k+"\n")+"\nLIMIT "+n, f.a.vals)
	if err != nil {
		return nil, err
	}
	if len(items) >= limit {
		s.tracePath(pathWindow)
		return items, nil
	}

	// 2) Jendela yang tidak penuh berarti semua kandidat sudah diperiksa: hasilnya final.
	f = newFilters(c)
	w = f.a.add(window)
	var inWindow int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM ("+f.candidates("id, created_at", w)+") c", f.a.vals...).Scan(&inWindow); err != nil {
		return nil, fmt.Errorf("memeriksa jendela pencarian: %w", err)
	}
	if inWindow < window {
		s.tracePath(pathWindowExhausted)
		return items, nil
	}

	// 3) Masih ada kandidat di luar jendela: ambil lewat indeks GIN. CTE MATERIALIZED mencegah planner menyusuri indeks
	//    created_at (yang tidak berhenti bila cocoknya sedikit); urutan dan pemotongan dilakukan setelah himpunan cocok terkumpul.
	s.tracePath(pathGIN)
	f = newFilters(c)
	k = f.a.add(tsq) + "::text::tsquery"
	n = f.a.add(limit)
	where := []string{"h.search_tsv @@ " + k}
	if f.author != "" {
		where = append(where, "h.author_id IN ("+f.authorIDs()+")")
	}
	where = append(where, f.afterCond("h"))
	ginSQL := "WITH hits AS MATERIALIZED (\n    SELECT h.id, h.created_at FROM articles h\n    " + and(where...) + "\n)\n" +
		"SELECT " + articleColumns + "\n" +
		"FROM (SELECT id FROM hits ORDER BY created_at DESC, id DESC LIMIT " + n + ") t\n" +
		"JOIN articles a ON a.id = t.id JOIN authors au ON au.id = a.author_id\n" +
		"ORDER BY a.created_at DESC, a.id DESC"
	return s.query(ctx, ginSQL, f.a.vals)
}

func (s *Store) query(ctx context.Context, sql string, vals []any) ([]article.Article, error) {
	rows, err := s.pool.Query(ctx, sql, vals...)
	if err != nil {
		return nil, fmt.Errorf("mengambil daftar artikel: %w", err)
	}
	defer rows.Close()

	var items []article.Article
	for rows.Next() {
		a, err := scanArticle(rows)
		if err != nil {
			return nil, fmt.Errorf("membaca artikel: %w", err)
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("membaca daftar artikel: %w", err)
	}
	return items, nil
}
