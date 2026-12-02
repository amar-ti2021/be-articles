package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"article-be/internal/article"
)

// Store mengimplementasikan article.ArticleStore di atas Postgres.
type Store struct {
	pool *pgxpool.Pool
}

var _ article.ArticleStore = (*Store)(nil)

// NewStore membuat Store dari pool yang dibuat NewPool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const (
	sqlStateForeignKeyViolation = "23503"
	authorFKConstraint          = "articles_author_id_fkey"
)

const articleColumns = `a.id, a.author_id, au.name, a.title, a.body, a.created_at, a.updated_at`

// CreateArticle menyimpan artikel lalu membacanya kembali bersama nama author dalam satu statement.
func (s *Store) CreateArticle(ctx context.Context, n article.NewArticle) (article.Article, error) {
	const q = `
WITH a AS (
    INSERT INTO articles (id, author_id, title, body)
    VALUES ($1, $2, $3, $4)
    RETURNING id, author_id, title, body, created_at, updated_at
)
SELECT ` + articleColumns + `
FROM a JOIN authors au ON au.id = a.author_id`

	got, err := scanArticle(s.pool.QueryRow(ctx, q, n.ID, n.AuthorID, n.Title, n.Body))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == sqlStateForeignKeyViolation && pgErr.ConstraintName == authorFKConstraint {
			return article.Article{}, article.ErrAuthorNotFound
		}
		return article.Article{}, fmt.Errorf("menyimpan artikel: %w", err)
	}
	return got, nil
}

// UpdateArticle mengubah title/body dan updated_at dalam satu statement. created_at tidak disentuh.
// GREATEST(now(), created_at) menjaga CHECK updated_at >= created_at jika jam server mundur atau
// created_at berada di masa depan (mis. data impor).
func (s *Store) UpdateArticle(ctx context.Context, u article.ArticleUpdate) (article.Article, error) {
	const q = `
WITH a AS (
    UPDATE articles
    SET title      = COALESCE($2::text, title),
        body       = COALESCE($3::text, body),
        updated_at = GREATEST(now(), created_at)
    WHERE id = $1
    RETURNING id, author_id, title, body, created_at, updated_at
)
SELECT ` + articleColumns + `
FROM a JOIN authors au ON au.id = a.author_id`

	got, err := scanArticle(s.pool.QueryRow(ctx, q, u.ID, u.Title, u.Body))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return article.Article{}, article.ErrArticleNotFound
		}
		return article.Article{}, fmt.Errorf("mengedit artikel: %w", err)
	}
	return got, nil
}

// ListArticles mengambil satu halaman memakai keyset pada (created_at DESC, id DESC).
func (s *Store) ListArticles(ctx context.Context, c article.ListCriteria) (article.Page, error) {
	var (
		args  []any
		where []string
	)
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if c.Keyword != "" {
		// Keyword yang tidak mengandung kata sama sekali (mis. hanya NBSP) tidak bisa cocok dengan apa pun.
		terms := strings.Fields(c.Keyword)
		if len(terms) == 0 {
			return article.Page{}, nil
		}
		tsq, err := s.buildTSQuery(ctx, terms)
		if err != nil {
			return article.Page{}, err
		}
		if tsq == nil { // semua kata tidak menghasilkan lexeme: hasil kosong
			return article.Page{}, nil
		}
		where = append(where, "a.search_tsv @@ "+arg(*tsq)+"::text::tsquery")
	}
	if c.AuthorName != "" {
		where = append(where, "a.author_id IN (SELECT id FROM authors WHERE normalize_author_name(name) = normalize_author_name("+arg(c.AuthorName)+"::text))")
	}
	if c.After != nil {
		where = append(where, "(a.created_at, a.id) < ("+arg(c.After.CreatedAt)+"::timestamptz, "+arg(c.After.ID)+"::uuid)")
	}

	q := "SELECT " + articleColumns + "\nFROM articles a JOIN authors au ON au.id = a.author_id"
	if len(where) > 0 {
		q += "\nWHERE " + strings.Join(where, "\n  AND ")
	}
	// Meminta satu baris lebih untuk mengetahui apakah ada halaman berikutnya tanpa COUNT.
	q += "\nORDER BY a.created_at DESC, a.id DESC\nLIMIT " + arg(c.Limit+1)

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return article.Page{}, fmt.Errorf("mengambil daftar artikel: %w", err)
	}
	defer rows.Close()

	items := make([]article.Article, 0, c.Limit+1)
	for rows.Next() {
		a, err := scanArticle(rows)
		if err != nil {
			return article.Page{}, fmt.Errorf("membaca artikel: %w", err)
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return article.Page{}, fmt.Errorf("membaca daftar artikel: %w", err)
	}

	page := article.Page{Items: items}
	if len(items) > c.Limit {
		page.Items = items[:c.Limit]
		last := page.Items[c.Limit-1]
		page.Next = &article.Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}

// buildTSQuery membangun tsquery dari kata-kata keyword dan mengembalikannya sebagai teks, atau nil bila tidak ada
// kata yang menghasilkan lexeme.
//
// Tiap kata dicocokkan lewat konfigurasi Indonesia ATAU Inggris (OR), dan semua kata harus terpenuhi (AND).
// Kata tanpa lexeme dibuang di sini; kalau tidak, satu emoji akan menggagalkan seluruh AND.
// Dibangun dalam query terpisah (bukan subquery) agar planner melihat nilai tsquery sebagai konstanta
// pada query utama dan bisa memperkirakan seberapa umum keyword-nya.
func (s *Store) buildTSQuery(ctx context.Context, terms []string) (*string, error) {
	const q = `
SELECT string_agg('(' || q::text || ')', ' & ')
FROM (
    SELECT plainto_tsquery('indonesian', t) || plainto_tsquery('english', t) AS q
    FROM unnest($1::text[]) AS t
) s
WHERE numnode(q) > 0`

	var out *string
	if err := s.pool.QueryRow(ctx, q, terms).Scan(&out); err != nil {
		return nil, fmt.Errorf("membangun tsquery: %w", err)
	}
	return out, nil
}

// scanner dipenuhi pgx.Row maupun pgx.Rows.
type scanner interface {
	Scan(dest ...any) error
}

func scanArticle(row scanner) (article.Article, error) {
	var a article.Article
	err := row.Scan(&a.ID, &a.Author.ID, &a.Author.Name, &a.Title, &a.Body, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return article.Article{}, err
	}
	a.CreatedAt = a.CreatedAt.UTC()
	a.UpdatedAt = a.UpdatedAt.UTC()
	return a, nil
}

var _ scanner = pgx.Row(nil)
