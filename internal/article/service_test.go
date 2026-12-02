package article_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"article-be/internal/article"
)

type fakeStore struct {
	created   []article.NewArticle
	createErr error

	updated   []article.ArticleUpdate
	updateErr error

	listed  []article.ListCriteria
	page    article.Page
	listErr error
}

func (f *fakeStore) CreateArticle(_ context.Context, n article.NewArticle) (article.Article, error) {
	f.created = append(f.created, n)
	if f.createErr != nil {
		return article.Article{}, f.createErr
	}
	return article.Article{ID: n.ID, Author: article.Author{ID: n.AuthorID}, Title: n.Title, Body: n.Body}, nil
}

func (f *fakeStore) UpdateArticle(_ context.Context, u article.ArticleUpdate) (article.Article, error) {
	f.updated = append(f.updated, u)
	if f.updateErr != nil {
		return article.Article{}, f.updateErr
	}
	a := article.Article{ID: u.ID}
	if u.Title != nil {
		a.Title = *u.Title
	}
	if u.Body != nil {
		a.Body = *u.Body
	}
	return a, nil
}

func (f *fakeStore) ListArticles(_ context.Context, c article.ListCriteria) (article.Page, error) {
	f.listed = append(f.listed, c)
	return f.page, f.listErr
}

func validationOf(t *testing.T, err error) *article.ValidationError {
	t.Helper()
	var ve *article.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	return ve
}

func TestCreateArticleValidation(t *testing.T) {
	author := uuid.New()

	tests := []struct {
		name        string
		in          article.CreateInput
		wantField   string // kosong = harus berhasil
		wantCode    string
		wantTitle   string // judul yang diharapkan sampai ke store (setelah dipangkas)
		wantBodyLen int    // jumlah karakter body yang diharapkan sampai ke store
	}{
		{name: "valid dan dipangkas", in: article.CreateInput{AuthorID: author, Title: "  Judul \n", Body: "\n isi artikel \t"},
			wantTitle: "Judul", wantBodyLen: len("isi artikel")},
		{name: "author kosong", in: article.CreateInput{Title: "t", Body: "b"}, wantField: "author_id", wantCode: article.CodeRequired},
		{name: "title kosong", in: article.CreateInput{AuthorID: author, Title: "", Body: "b"}, wantField: "title", wantCode: article.CodeRequired},
		{name: "title hanya spasi", in: article.CreateInput{AuthorID: author, Title: " \t\n ", Body: "b"}, wantField: "title", wantCode: article.CodeRequired},
		{name: "title hanya NBSP dipangkas (Unicode)", in: article.CreateInput{AuthorID: author, Title: "  ", Body: "b"}, wantField: "title", wantCode: article.CodeRequired},
		{name: "title 255 karakter", in: article.CreateInput{AuthorID: author, Title: strings.Repeat("a", 255), Body: "b"}, wantTitle: strings.Repeat("a", 255), wantBodyLen: 1},
		{name: "title 255 karakter multibyte (510 byte)", in: article.CreateInput{AuthorID: author, Title: strings.Repeat("é", 255), Body: "b"}, wantTitle: strings.Repeat("é", 255), wantBodyLen: 1},
		{name: "title 255 emoji (1020 byte)", in: article.CreateInput{AuthorID: author, Title: strings.Repeat("😀", 255), Body: "b"}, wantTitle: strings.Repeat("😀", 255), wantBodyLen: 1},
		{name: "title 256 karakter", in: article.CreateInput{AuthorID: author, Title: strings.Repeat("a", 256), Body: "b"}, wantField: "title", wantCode: article.CodeTooLong},
		{name: "title 256 emoji", in: article.CreateInput{AuthorID: author, Title: strings.Repeat("😀", 256), Body: "b"}, wantField: "title", wantCode: article.CodeTooLong},
		{name: "title 255 setelah dipangkas dari 300 mentah", in: article.CreateInput{AuthorID: author, Title: strings.Repeat(" ", 20) + strings.Repeat("a", 255) + strings.Repeat(" ", 25), Body: "b"}, wantTitle: strings.Repeat("a", 255), wantBodyLen: 1},
		{name: "body kosong", in: article.CreateInput{AuthorID: author, Title: "t", Body: ""}, wantField: "body", wantCode: article.CodeRequired},
		{name: "body 100.000 karakter", in: article.CreateInput{AuthorID: author, Title: "t", Body: strings.Repeat("a", 100000)}, wantTitle: "t", wantBodyLen: 100000},
		{name: "body 100.000 karakter multibyte (200.000 byte)", in: article.CreateInput{AuthorID: author, Title: "t", Body: strings.Repeat("é", 100000)}, wantTitle: "t", wantBodyLen: 100000},
		{name: "body 100.001 karakter", in: article.CreateInput{AuthorID: author, Title: "t", Body: strings.Repeat("a", 100001)}, wantField: "body", wantCode: article.CodeTooLong},
		{name: "NUL di title", in: article.CreateInput{AuthorID: author, Title: "a\x00b", Body: "b"}, wantField: "title", wantCode: article.CodeInvalidCharacters},
		{name: "UTF-8 tidak valid di body", in: article.CreateInput{AuthorID: author, Title: "t", Body: "abc\xff\xfe"}, wantField: "body", wantCode: article.CodeInvalidCharacters},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			got, err := article.NewService(store).CreateArticle(context.Background(), tc.in)

			if tc.wantField != "" {
				ve := validationOf(t, err)
				if ve.Field != tc.wantField || ve.Code != tc.wantCode {
					t.Errorf("ValidationError = {%s %s}, want {%s %s}", ve.Field, ve.Code, tc.wantField, tc.wantCode)
				}
				if len(store.created) != 0 {
					t.Error("store tidak boleh dipanggil untuk masukan tidak valid")
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got.Title != tc.wantTitle {
				t.Errorf("title sampai ke store = %q, want %q", shorten(got.Title), shorten(tc.wantTitle))
			}
			if n := len([]rune(got.Body)); n != tc.wantBodyLen {
				t.Errorf("body sampai ke store = %d karakter, want %d", n, tc.wantBodyLen)
			}
		})
	}
}

func TestCreateArticleGeneratesUUIDv7(t *testing.T) {
	store := &fakeStore{}
	svc := article.NewService(store)
	author := uuid.New()

	for i := 0; i < 2; i++ {
		if _, err := svc.CreateArticle(context.Background(), article.CreateInput{AuthorID: author, Title: "t", Body: "b"}); err != nil {
			t.Fatal(err)
		}
	}
	a, b := store.created[0].ID, store.created[1].ID
	if a.Version() != 7 || b.Version() != 7 {
		t.Errorf("versi UUID = %d dan %d, want 7", a.Version(), b.Version())
	}
	if a == b {
		t.Error("dua artikel harus punya ID berbeda")
	}
}

func TestCreateArticlePassesStoreErrorsThrough(t *testing.T) {
	store := &fakeStore{createErr: article.ErrAuthorNotFound}
	_, err := article.NewService(store).CreateArticle(context.Background(),
		article.CreateInput{AuthorID: uuid.New(), Title: "t", Body: "b"})
	if !errors.Is(err, article.ErrAuthorNotFound) {
		t.Errorf("err = %v, want ErrAuthorNotFound", err)
	}
}

func intPtr(v int) *int { return &v }

func TestListArticlesBuildsCriteria(t *testing.T) {
	cursor := article.Cursor{CreatedAt: time.Date(2026, 12, 2, 10, 0, 0, 5000, time.UTC), ID: uuid.MustParse("01890a5d-ac96-774b-bcce-b302099a8057")}

	tests := []struct {
		name string
		in   article.ListInput
		want article.ListCriteria
	}{
		{"default", article.ListInput{}, article.ListCriteria{Limit: 20}},
		{"limit 1", article.ListInput{Limit: intPtr(1)}, article.ListCriteria{Limit: 1}},
		{"limit 50", article.ListInput{Limit: intPtr(50)}, article.ListCriteria{Limit: 50}},
		{"query hanya whitespace dianggap tidak ada", article.ListInput{Keyword: " \t\r\n "}, article.ListCriteria{Limit: 20}},
		{"author hanya whitespace dianggap tidak ada", article.ListInput{AuthorName: "   "}, article.ListCriteria{Limit: 20}},
		{"nilai mentah diteruskan apa adanya (normalisasi ada di DB)", article.ListInput{Keyword: "  Halo  Dunia ", AuthorName: "  SARI   dewi\t"},
			article.ListCriteria{Keyword: "  Halo  Dunia ", AuthorName: "  SARI   dewi\t", Limit: 20}},
		{"NBSP bukan whitespace menurut definisi proyek, jadi diteruskan", article.ListInput{Keyword: " "}, article.ListCriteria{Keyword: " ", Limit: 20}},
		{"query 200 karakter", article.ListInput{Keyword: strings.Repeat("a", 200)}, article.ListCriteria{Keyword: strings.Repeat("a", 200), Limit: 20}},
		{"query 200 emoji (800 byte)", article.ListInput{Keyword: strings.Repeat("😀", 200)}, article.ListCriteria{Keyword: strings.Repeat("😀", 200), Limit: 20}},
		{"cursor valid", article.ListInput{Cursor: cursor.String()}, article.ListCriteria{Limit: 20, After: &cursor}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			if _, err := article.NewService(store).ListArticles(context.Background(), tc.in); err != nil {
				t.Fatal(err)
			}
			got := store.listed[0]
			if got.Keyword != tc.want.Keyword || got.AuthorName != tc.want.AuthorName || got.Limit != tc.want.Limit {
				t.Errorf("criteria = {%q %q %d}, want {%q %q %d}", got.Keyword, got.AuthorName, got.Limit, tc.want.Keyword, tc.want.AuthorName, tc.want.Limit)
			}
			if (got.After == nil) != (tc.want.After == nil) || (got.After != nil && *got.After != *tc.want.After) {
				t.Errorf("After = %v, want %v", got.After, tc.want.After)
			}
		})
	}
}

func TestListArticlesRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name      string
		in        article.ListInput
		wantField string
		wantCode  string
	}{
		{"limit 0", article.ListInput{Limit: intPtr(0)}, "limit", article.CodeOutOfRange},
		{"limit negatif", article.ListInput{Limit: intPtr(-5)}, "limit", article.CodeOutOfRange},
		{"limit 51", article.ListInput{Limit: intPtr(51)}, "limit", article.CodeOutOfRange},
		{"query 201 karakter", article.ListInput{Keyword: strings.Repeat("a", 201)}, "query", article.CodeTooLong},
		{"query 201 emoji", article.ListInput{Keyword: strings.Repeat("😀", 201)}, "query", article.CodeTooLong},
		{"author 201 karakter", article.ListInput{AuthorName: strings.Repeat("a", 201)}, "author", article.CodeTooLong},
		{"NUL di query", article.ListInput{Keyword: "a\x00b"}, "query", article.CodeInvalidCharacters},
		{"UTF-8 tidak valid di author", article.ListInput{AuthorName: "\xff"}, "author", article.CodeInvalidCharacters},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			_, err := article.NewService(store).ListArticles(context.Background(), tc.in)
			ve := validationOf(t, err)
			if ve.Field != tc.wantField || ve.Code != tc.wantCode {
				t.Errorf("ValidationError = {%s %s}, want {%s %s}", ve.Field, ve.Code, tc.wantField, tc.wantCode)
			}
			if len(store.listed) != 0 {
				t.Error("store tidak boleh dipanggil untuk masukan tidak valid")
			}
		})
	}

	t.Run("cursor rusak", func(t *testing.T) {
		store := &fakeStore{}
		_, err := article.NewService(store).ListArticles(context.Background(), article.ListInput{Cursor: "rusak!"})
		if !errors.Is(err, article.ErrInvalidCursor) {
			t.Errorf("err = %v, want ErrInvalidCursor", err)
		}
		if len(store.listed) != 0 {
			t.Error("store tidak boleh dipanggil untuk cursor rusak")
		}
	})
}

func shorten(s string) string {
	r := []rune(s)
	if len(r) > 20 {
		return string(r[:20]) + "…"
	}
	return s
}

func strPtr(s string) *string { return &s }

func TestUpdateArticleValidation(t *testing.T) {
	id := uuid.New()
	tests := []struct {
		name      string
		in        article.UpdateInput
		wantField string // kosong = harus berhasil
		wantCode  string
		wantTitle *string
		wantBody  *string
	}{
		{name: "hanya title, dipangkas", in: article.UpdateInput{ID: id, Title: strPtr("  Baru \n")}, wantTitle: strPtr("Baru")},
		{name: "hanya body", in: article.UpdateInput{ID: id, Body: strPtr("isi baru")}, wantBody: strPtr("isi baru")},
		{name: "title dan body", in: article.UpdateInput{ID: id, Title: strPtr("t"), Body: strPtr("b")}, wantTitle: strPtr("t"), wantBody: strPtr("b")},
		{name: "id kosong", in: article.UpdateInput{Title: strPtr("t")}, wantField: "id", wantCode: article.CodeRequired},
		{name: "tidak ada field yang diubah", in: article.UpdateInput{ID: id}, wantField: "", wantCode: article.CodeRequired},
		{name: "title string kosong bukan 'tidak diubah'", in: article.UpdateInput{ID: id, Title: strPtr("")}, wantField: "title", wantCode: article.CodeRequired},
		{name: "title hanya spasi", in: article.UpdateInput{ID: id, Title: strPtr(" \t ")}, wantField: "title", wantCode: article.CodeRequired},
		{name: "title 256 karakter", in: article.UpdateInput{ID: id, Title: strPtr(strings.Repeat("a", 256))}, wantField: "title", wantCode: article.CodeTooLong},
		{name: "body 100.001 karakter", in: article.UpdateInput{ID: id, Body: strPtr(strings.Repeat("a", 100001))}, wantField: "body", wantCode: article.CodeTooLong},
		{name: "NUL di body", in: article.UpdateInput{ID: id, Body: strPtr("a\x00")}, wantField: "body", wantCode: article.CodeInvalidCharacters},
		{name: "body valid tetapi title tidak: tidak ada perubahan parsial", in: article.UpdateInput{ID: id, Title: strPtr(""), Body: strPtr("ok")}, wantField: "title", wantCode: article.CodeRequired},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			_, err := article.NewService(store).UpdateArticle(context.Background(), tc.in)

			if tc.wantCode != "" {
				ve := validationOf(t, err)
				if ve.Field != tc.wantField || ve.Code != tc.wantCode {
					t.Errorf("ValidationError = {%q %s}, want {%q %s}", ve.Field, ve.Code, tc.wantField, tc.wantCode)
				}
				if len(store.updated) != 0 {
					t.Error("store tidak boleh dipanggil untuk masukan tidak valid")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := store.updated[0]
			if (got.Title == nil) != (tc.wantTitle == nil) || (got.Title != nil && *got.Title != *tc.wantTitle) {
				t.Errorf("Title ke store = %v, want %v", got.Title, tc.wantTitle)
			}
			if (got.Body == nil) != (tc.wantBody == nil) || (got.Body != nil && *got.Body != *tc.wantBody) {
				t.Errorf("Body ke store = %v, want %v", got.Body, tc.wantBody)
			}
		})
	}
}

func TestUpdateArticlePassesNotFoundThrough(t *testing.T) {
	store := &fakeStore{updateErr: article.ErrArticleNotFound}
	_, err := article.NewService(store).UpdateArticle(context.Background(), article.UpdateInput{ID: uuid.New(), Title: strPtr("t")})
	if !errors.Is(err, article.ErrArticleNotFound) {
		t.Errorf("err = %v, want ErrArticleNotFound", err)
	}
}

func TestListInputCanonical(t *testing.T) {
	five := 5
	tests := []struct {
		name string
		in   article.ListInput
		want article.ListInput
	}{
		{"semua kosong, limit bawaan dibuat eksplisit", article.ListInput{}, article.ListInput{Limit: intPtr(article.DefaultPageSize)}},
		{"filter hanya whitespace menjadi kosong", article.ListInput{Keyword: " \t\r\n", AuthorName: "  "}, article.ListInput{Limit: intPtr(article.DefaultPageSize)}},
		{"nilai bermakna tidak diubah sama sekali", article.ListInput{Keyword: "  Pajak  Baru ", AuthorName: "Sari  DEWI", Limit: &five, Cursor: "abc"},
			article.ListInput{Keyword: "  Pajak  Baru ", AuthorName: "Sari  DEWI", Limit: intPtr(5), Cursor: "abc"}},
		{"NBSP bukan whitespace menurut definisi proyek", article.ListInput{Keyword: " "}, article.ListInput{Keyword: " ", Limit: intPtr(article.DefaultPageSize)}},
		{"limit di luar rentang tidak diperbaiki", article.ListInput{Limit: intPtr(999)}, article.ListInput{Limit: intPtr(999)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.in.Canonical()
			if got.Keyword != tc.want.Keyword || got.AuthorName != tc.want.AuthorName || got.Cursor != tc.want.Cursor || *got.Limit != *tc.want.Limit {
				t.Errorf("Canonical() = %+v (limit %d), want %+v (limit %d)", got, *got.Limit, tc.want, *tc.want.Limit)
			}
		})
	}

	// Konsistensi dengan Service: masukan yang Canonical-nya sama harus menghasilkan ListCriteria yang sama.
	a, b := &fakeStore{}, &fakeStore{}
	in1 := article.ListInput{Keyword: " \t", AuthorName: "x"}
	in2 := article.ListInput{AuthorName: "x", Limit: intPtr(article.DefaultPageSize)}
	if _, err := article.NewService(a).ListArticles(context.Background(), in1); err != nil {
		t.Fatal(err)
	}
	if _, err := article.NewService(b).ListArticles(context.Background(), in2); err != nil {
		t.Fatal(err)
	}
	if a.listed[0].Keyword != b.listed[0].Keyword || a.listed[0].AuthorName != b.listed[0].AuthorName || a.listed[0].Limit != b.listed[0].Limit {
		t.Errorf("masukan setara menghasilkan kriteria berbeda: %+v vs %+v", a.listed[0], b.listed[0])
	}
	// Canonical idempoten dan tidak mengubah masukan asli.
	orig := article.ListInput{Keyword: " "}
	_ = orig.Canonical()
	if orig.Limit != nil || orig.Keyword != " " {
		t.Errorf("masukan asli berubah: %+v", orig)
	}
}
