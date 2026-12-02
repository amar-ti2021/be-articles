package article

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Service berisi use case artikel: validasi masukan, pembuatan ID, dan pemanggilan port.
type Service struct {
	store ArticleStore
	newID func() (uuid.UUID, error)
}

// NewService membuat Service. ID artikel dibuat di sini sebagai UUIDv7 (urut waktu).
func NewService(store ArticleStore) *Service {
	return &Service{store: store, newID: uuid.NewV7}
}

// CreateInput adalah masukan mentah untuk membuat artikel.
type CreateInput struct {
	AuthorID uuid.UUID
	Title    string
	Body     string
}

// CreateArticle memvalidasi masukan lalu menyimpan artikel. Title dan body disimpan setelah dipangkas.
func (s *Service) CreateArticle(ctx context.Context, in CreateInput) (Article, error) {
	if in.AuthorID == uuid.Nil {
		return Article{}, &ValidationError{Field: "author_id", Code: CodeRequired, Message: "author_id is required"}
	}
	title, err := validateRequiredText("title", in.Title, MaxTitleChars)
	if err != nil {
		return Article{}, err
	}
	body, err := validateRequiredText("body", in.Body, MaxBodyChars)
	if err != nil {
		return Article{}, err
	}
	id, err := s.newID()
	if err != nil {
		return Article{}, fmt.Errorf("membuat id artikel: %w", err)
	}
	return s.store.CreateArticle(ctx, NewArticle{ID: id, AuthorID: in.AuthorID, Title: title, Body: body})
}

// UpdateInput adalah masukan mentah untuk mengedit artikel. Field nil berarti tidak diubah.
type UpdateInput struct {
	ID    uuid.UUID
	Title *string
	Body  *string
}

// UpdateArticle mengedit title dan/atau body (minimal salah satu). Aturan validasinya sama dengan CreateArticle.
// Posisi artikel dalam daftar tidak berubah karena urutan memakai created_at.
func (s *Service) UpdateArticle(ctx context.Context, in UpdateInput) (Article, error) {
	if in.ID == uuid.Nil {
		return Article{}, &ValidationError{Field: "id", Code: CodeRequired, Message: "id is required"}
	}
	if in.Title == nil && in.Body == nil {
		return Article{}, &ValidationError{Code: CodeRequired, Message: "at least one of title or body is required"}
	}
	u := ArticleUpdate{ID: in.ID}
	if in.Title != nil {
		title, err := validateRequiredText("title", *in.Title, MaxTitleChars)
		if err != nil {
			return Article{}, err
		}
		u.Title = &title
	}
	if in.Body != nil {
		body, err := validateRequiredText("body", *in.Body, MaxBodyChars)
		if err != nil {
			return Article{}, err
		}
		u.Body = &body
	}
	return s.store.UpdateArticle(ctx, u)
}

// ListInput adalah masukan mentah untuk daftar artikel.
type ListInput struct {
	Keyword    string // parameter query
	AuthorName string // parameter author
	Limit      *int   // nil = DefaultPageSize
	Cursor     string // token buram dari halaman sebelumnya
}

// Canonical mengembalikan masukan yang setara dalam bentuk baku: filter yang hanya berisi spasi, tab, CR, atau LF
// menjadi "", dan Limit nil menjadi DefaultPageSize. Dua masukan dengan Canonical() sama selalu menghasilkan hasil yang
// sama, sehingga aman dipakai sebagai dasar kunci cache. Sengaja TIDAK menormalisasi lebih jauh (huruf besar/kecil,
// spasi di dalam nilai): aturan itu hanya didefinisikan di database. Kunci yang lebih halus dari kesetaraan sebenarnya
// hanya menurunkan hit rate; kunci yang lebih kasar menyajikan hasil yang salah.
func (in ListInput) Canonical() ListInput {
	out := in
	if isBlankFilter(out.Keyword) {
		out.Keyword = ""
	}
	if isBlankFilter(out.AuthorName) {
		out.AuthorName = ""
	}
	limit := DefaultPageSize
	if out.Limit != nil {
		limit = *out.Limit
	}
	out.Limit = &limit
	return out
}

func isBlankFilter(s string) bool { return strings.Trim(s, " \t\r\n") == "" }

// ListArticles memvalidasi masukan lalu mengambil satu halaman artikel.
func (s *Service) ListArticles(ctx context.Context, in ListInput) (Page, error) {
	keyword, err := validateFilter("query", in.Keyword, MaxQueryChars)
	if err != nil {
		return Page{}, err
	}
	author, err := validateFilter("author", in.AuthorName, MaxAuthorChars)
	if err != nil {
		return Page{}, err
	}

	limit := DefaultPageSize
	if in.Limit != nil {
		limit = *in.Limit
		if limit < 1 || limit > MaxPageSize {
			return Page{}, &ValidationError{
				Field: "limit", Code: CodeOutOfRange,
				Message: fmt.Sprintf("limit must be between 1 and %d", MaxPageSize),
			}
		}
	}

	var after *Cursor
	if in.Cursor != "" {
		c, err := ParseCursor(in.Cursor)
		if err != nil {
			return Page{}, err
		}
		after = &c
	}

	return s.store.ListArticles(ctx, ListCriteria{Keyword: keyword, AuthorName: author, Limit: limit, After: after})
}

// validateRequiredText memeriksa teks wajib: UTF-8 valid, tanpa NUL, tidak kosong setelah dipangkas, dan
// panjangnya (dalam karakter) tidak melebihi max. Mengembalikan teks yang sudah dipangkas.
func validateRequiredText(field, raw string, maxChars int) (string, error) {
	if err := checkCharacters(field, raw); err != nil {
		return "", err
	}
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", &ValidationError{Field: field, Code: CodeRequired, Message: field + " is required"}
	}
	if n := utf8.RuneCountInString(text); n > maxChars {
		return "", &ValidationError{
			Field: field, Code: CodeTooLong,
			Message: fmt.Sprintf("%s must be at most %d characters (got %d)", field, maxChars, n),
		}
	}
	return text, nil
}

// validateFilter memeriksa parameter filter opsional. Nilai yang hanya berisi spasi, tab, CR, atau LF dianggap
// tidak diberikan ("" dikembalikan). Selain itu nilai dikembalikan APA ADANYA: normalisasi nama author dilakukan
// di database oleh satu fungsi, supaya definisi "spasi" tidak ada dua versi (Go dan SQL).
// Panjang diukur pada nilai mentah, dalam karakter.
func validateFilter(field, raw string, maxChars int) (string, error) {
	if err := checkCharacters(field, raw); err != nil {
		return "", err
	}
	if n := utf8.RuneCountInString(raw); n > maxChars {
		return "", &ValidationError{
			Field: field, Code: CodeTooLong,
			Message: fmt.Sprintf("%s must be at most %d characters (got %d)", field, maxChars, n),
		}
	}
	if isBlankFilter(raw) {
		return "", nil
	}
	return raw, nil
}

// checkCharacters menolak UTF-8 tidak valid dan karakter NUL (U+0000), yang tidak bisa disimpan Postgres.
func checkCharacters(field, s string) error {
	if !utf8.ValidString(s) {
		return &ValidationError{Field: field, Code: CodeInvalidCharacters, Message: field + " must be valid UTF-8"}
	}
	if strings.ContainsRune(s, 0) {
		return &ValidationError{Field: field, Code: CodeInvalidCharacters, Message: field + " must not contain NUL characters"}
	}
	return nil
}
