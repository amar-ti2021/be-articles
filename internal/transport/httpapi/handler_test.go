package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"article-be/internal/article"
	"article-be/internal/transport/httpapi"
)

// fakeService merekam masukan dan mengembalikan hasil yang diatur test.
type fakeService struct {
	created []article.CreateInput
	updated []article.UpdateInput
	listed  []article.ListInput

	article article.Article
	page    article.Page
	err     error
	panicOn bool
}

func (f *fakeService) CreateArticle(_ context.Context, in article.CreateInput) (article.Article, error) {
	f.created = append(f.created, in)
	return f.article, f.err
}

func (f *fakeService) UpdateArticle(_ context.Context, in article.UpdateInput) (article.Article, error) {
	f.updated = append(f.updated, in)
	return f.article, f.err
}

func (f *fakeService) ListArticles(_ context.Context, in article.ListInput) (article.Page, error) {
	if f.panicOn {
		panic("boom: rahasia internal")
	}
	f.listed = append(f.listed, in)
	return f.page, f.err
}

var (
	sampleAuthor  = uuid.MustParse("11111111-1111-7111-8111-111111111111")
	sampleArticle = uuid.MustParse("22222222-2222-7222-8222-222222222222")
	sampleTime    = time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC)
)

func newSample() article.Article {
	return article.Article{
		ID:        sampleArticle,
		Author:    article.Author{ID: sampleAuthor, Name: "Budi Santoso"},
		Title:     "Judul",
		Body:      "isi <b>& 😀",
		CreatedAt: sampleTime,
		UpdatedAt: sampleTime.Add(time.Minute),
	}
}

type response struct {
	*httptest.ResponseRecorder
	json map[string]any
}

func (r response) errorField(t *testing.T, key string) any {
	t.Helper()
	e, ok := r.json["error"].(map[string]any)
	if !ok {
		t.Fatalf("respons tidak memuat amplop galat: %s", r.Body.String())
	}
	return e[key]
}

func (r response) firstDetail(t *testing.T) map[string]any {
	t.Helper()
	d, _ := r.errorField(t, "details").([]any)
	if len(d) == 0 {
		t.Fatalf("details kosong: %s", r.Body.String())
	}
	return d[0].(map[string]any)
}

func send(t *testing.T, h http.Handler, method, target, body string, headers map[string]string) response {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var parsed map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
			t.Fatalf("%s %s: respons bukan JSON (%v): %q", method, target, err, rec.Body.String())
		}
	}
	if ct := rec.Header().Get("Content-Type"); rec.Body.Len() > 0 && !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
	return response{rec, parsed}
}

var jsonHeader = map[string]string{"Content-Type": "application/json"}

func newHandler(svc httpapi.ArticleService) http.Handler {
	return httpapi.New(httpapi.Config{Service: svc})
}

func TestCreateArticleSuccess(t *testing.T) {
	svc := &fakeService{article: newSample()}
	body := `{"author_id":"` + strings.ToUpper(sampleAuthor.String()) + `","title":"  Judul ","body":"isi"}`
	res := send(t, newHandler(svc), http.MethodPost, "/articles", body, map[string]string{"Content-Type": "application/json; charset=utf-8"})

	if res.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", res.Code, res.Body.String())
	}
	if len(svc.created) != 1 || svc.created[0].AuthorID != sampleAuthor || svc.created[0].Title != "  Judul " {
		t.Errorf("masukan ke service = %+v (title mentah diteruskan; pemangkasan tugas service)", svc.created)
	}
	if res.json["id"] != sampleArticle.String() || res.json["title"] != "Judul" {
		t.Errorf("respons = %v", res.json)
	}
	author := res.json["author"].(map[string]any)
	if author["id"] != sampleAuthor.String() || author["name"] != "Budi Santoso" {
		t.Errorf("author = %v", author)
	}
	if res.json["created_at"] != "2026-12-01T10:00:00.123456Z" || res.json["updated_at"] != "2026-12-01T10:01:00.123456Z" {
		t.Errorf("format waktu = %v / %v", res.json["created_at"], res.json["updated_at"])
	}
	if strings.Contains(res.Body.String(), string(rune(92))+"u003c") || !strings.Contains(res.Body.String(), "<b>&") {
		t.Errorf("HTML tidak boleh di-escape: %s", res.Body.String())
	}
	if res.Header().Get("X-Request-Id") == "" {
		t.Error("X-Request-Id harus selalu ada")
	}
}

func TestCreateArticleRejectsBadRequests(t *testing.T) {
	valid := `"author_id":"` + sampleAuthor.String() + `","title":"t","body":"b"`
	tests := []struct {
		name       string
		body       string
		headers    map[string]string
		wantStatus int
		wantCode   string
		wantField  string // kosong = tidak diperiksa
		wantDetail string
	}{
		{"tanpa Content-Type", `{` + valid + `}`, nil, 415, "unsupported_media_type", "", ""},
		{"Content-Type text/plain", `{` + valid + `}`, map[string]string{"Content-Type": "text/plain"}, 415, "unsupported_media_type", "", ""},
		{"JSON rusak", `{"title":`, jsonHeader, 400, "invalid_json", "", ""},
		{"body kosong", ``, jsonHeader, 400, "invalid_json", "", ""},
		{"bukan objek", `[1]`, jsonHeader, 400, "validation_failed", "", "invalid_type"},
		{"dua nilai JSON", `{` + valid + `}{}`, jsonHeader, 400, "invalid_json", "", ""},
		{"sampah setelah objek", `{` + valid + `} x`, jsonHeader, 400, "invalid_json", "", ""},
		{"field tidak dikenal", `{` + valid + `,"judul":"x"}`, jsonHeader, 400, "validation_failed", "judul", "unknown_field"},
		{"title bukan string", `{"author_id":"` + sampleAuthor.String() + `","title":123,"body":"b"}`, jsonHeader, 400, "validation_failed", "title", "invalid_type"},
		{"author_id bukan UUID", `{"author_id":"abc","title":"t","body":"b"}`, jsonHeader, 400, "validation_failed", "author_id", "invalid_format"},
		{"author_id UUID tanpa tanda hubung", `{"author_id":"11111111111171118111111111111111","title":"t","body":"b"}`, jsonHeader, 400, "validation_failed", "author_id", "invalid_format"},
		{"author_id format urn", `{"author_id":"urn:uuid:` + sampleAuthor.String() + `","title":"t","body":"b"}`, jsonHeader, 400, "validation_failed", "author_id", "invalid_format"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{article: newSample()}
			res := send(t, newHandler(svc), http.MethodPost, "/articles", tc.body, tc.headers)
			if res.Code != tc.wantStatus || res.errorField(t, "code") != tc.wantCode {
				t.Fatalf("status/code = %d/%v, want %d/%s: %s", res.Code, res.errorField(t, "code"), tc.wantStatus, tc.wantCode, res.Body.String())
			}
			if tc.wantField != "" {
				if d := res.firstDetail(t); d["field"] != tc.wantField || d["code"] != tc.wantDetail {
					t.Errorf("detail = %v, want field=%s code=%s", d, tc.wantField, tc.wantDetail)
				}
			}
			if len(svc.created) != 0 {
				t.Error("service tidak boleh dipanggil untuk permintaan rusak")
			}
		})
	}
}

func TestCreateArticleBodyTooLarge(t *testing.T) {
	h := httpapi.New(httpapi.Config{Service: &fakeService{}, MaxBodyBytes: 100})
	big := `{"author_id":"` + sampleAuthor.String() + `","title":"t","body":"` + strings.Repeat("a", 200) + `"}`
	res := send(t, h, http.MethodPost, "/articles", big, jsonHeader)
	if res.Code != http.StatusRequestEntityTooLarge || res.errorField(t, "code") != "payload_too_large" {
		t.Errorf("status/code = %d/%v: %s", res.Code, res.errorField(t, "code"), res.Body.String())
	}
}

func TestServiceErrorsAreMapped(t *testing.T) {
	valid := `{"author_id":"` + sampleAuthor.String() + `","title":"t","body":"b"}`
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantField  string
		wantDetail string
	}{
		{"validasi", &article.ValidationError{Field: "title", Code: article.CodeTooLong, Message: "title must be at most 255 characters"}, 400, "validation_failed", "title", "too_long"},
		{"author tidak ada", article.ErrAuthorNotFound, 422, "author_not_found", "author_id", "not_found"},
		{"artikel tidak ada", article.ErrArticleNotFound, 404, "article_not_found", "", ""},
		{"cursor rusak", article.ErrInvalidCursor, 400, "validation_failed", "cursor", "invalid_cursor"},
		{"timeout", context.DeadlineExceeded, 503, "unavailable", "", ""},
		{"galat tak dikenal", errors.New("pq: password=rahasia host=10.0.0.5"), 500, "internal_error", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := send(t, newHandler(&fakeService{err: tc.err}), http.MethodPost, "/articles", valid, jsonHeader)
			if res.Code != tc.wantStatus || res.errorField(t, "code") != tc.wantCode {
				t.Fatalf("status/code = %d/%v: %s", res.Code, res.errorField(t, "code"), res.Body.String())
			}
			if tc.wantField != "" {
				if d := res.firstDetail(t); d["field"] != tc.wantField || d["code"] != tc.wantDetail {
					t.Errorf("detail = %v", d)
				}
			}
			if strings.Contains(res.Body.String(), "rahasia") {
				t.Errorf("detail internal bocor ke klien: %s", res.Body.String())
			}
		})
	}
}

func TestUpdateArticle(t *testing.T) {
	path := "/articles/" + sampleArticle.String()
	t.Run("hanya body", func(t *testing.T) {
		svc := &fakeService{article: newSample()}
		res := send(t, newHandler(svc), http.MethodPatch, path, `{"body":"baru"}`, jsonHeader)
		if res.Code != 200 {
			t.Fatalf("status = %d: %s", res.Code, res.Body.String())
		}
		got := svc.updated[0]
		if got.ID != sampleArticle || got.Title != nil || got.Body == nil || *got.Body != "baru" {
			t.Errorf("masukan = %+v", got)
		}
	})
	t.Run("string kosong diteruskan (bukan sama dengan tidak ada)", func(t *testing.T) {
		svc := &fakeService{err: &article.ValidationError{Field: "title", Code: article.CodeRequired, Message: "title is required"}}
		res := send(t, newHandler(svc), http.MethodPatch, path, `{"title":""}`, jsonHeader)
		if res.Code != 400 || svc.updated[0].Title == nil {
			t.Errorf("status=%d input=%+v", res.Code, svc.updated)
		}
	})
	t.Run("tanpa field: service menolak", func(t *testing.T) {
		svc := &fakeService{err: &article.ValidationError{Code: article.CodeRequired, Message: "at least one of title or body is required"}}
		res := send(t, newHandler(svc), http.MethodPatch, path, `{}`, jsonHeader)
		if res.Code != 400 || svc.updated[0].Title != nil || svc.updated[0].Body != nil {
			t.Errorf("status=%d input=%+v", res.Code, svc.updated)
		}
	})
	t.Run("null ditolak", func(t *testing.T) {
		svc := &fakeService{}
		res := send(t, newHandler(svc), http.MethodPatch, path, `{"title":null}`, jsonHeader)
		if res.Code != 400 || res.firstDetail(t)["field"] != "title" || res.firstDetail(t)["code"] != "invalid_type" || len(svc.updated) != 0 {
			t.Errorf("status=%d %s", res.Code, res.Body.String())
		}
	})
	t.Run("angka ditolak, dua kesalahan dilaporkan sekaligus", func(t *testing.T) {
		res := send(t, newHandler(&fakeService{}), http.MethodPatch, path, `{"title":1,"body":null}`, jsonHeader)
		d, _ := res.errorField(t, "details").([]any)
		if res.Code != 400 || len(d) != 2 {
			t.Errorf("status=%d %s", res.Code, res.Body.String())
		}
	})
	t.Run("field tidak dikenal (author_id tidak bisa diedit)", func(t *testing.T) {
		res := send(t, newHandler(&fakeService{}), http.MethodPatch, path, `{"author_id":"`+sampleAuthor.String()+`"}`, jsonHeader)
		if res.Code != 400 || res.firstDetail(t)["code"] != "unknown_field" {
			t.Errorf("status=%d %s", res.Code, res.Body.String())
		}
	})
	t.Run("id bukan UUID", func(t *testing.T) {
		res := send(t, newHandler(&fakeService{}), http.MethodPatch, "/articles/abc", `{"title":"x"}`, jsonHeader)
		if res.Code != 400 || res.firstDetail(t)["field"] != "id" {
			t.Errorf("status=%d %s", res.Code, res.Body.String())
		}
	})
	t.Run("id nol UUID", func(t *testing.T) {
		res := send(t, newHandler(&fakeService{}), http.MethodPatch, "/articles/"+uuid.Nil.String(), `{"title":"x"}`, jsonHeader)
		if res.Code != 400 {
			t.Errorf("status=%d", res.Code)
		}
	})
	t.Run("artikel tidak ada", func(t *testing.T) {
		res := send(t, newHandler(&fakeService{err: article.ErrArticleNotFound}), http.MethodPatch, path, `{"title":"x"}`, jsonHeader)
		if res.Code != 404 || res.errorField(t, "code") != "article_not_found" {
			t.Errorf("status=%d %s", res.Code, res.Body.String())
		}
	})
}

func TestListArticlesParameters(t *testing.T) {
	t.Run("tanpa parameter", func(t *testing.T) {
		svc := &fakeService{}
		res := send(t, newHandler(svc), http.MethodGet, "/articles", "", nil)
		if res.Code != 200 {
			t.Fatalf("status = %d", res.Code)
		}
		items, ok := res.json["items"].([]any)
		if !ok || len(items) != 0 {
			t.Errorf("items harus [] (bukan null): %s", res.Body.String())
		}
		if v, present := res.json["next_cursor"]; !present || v != nil {
			t.Errorf("next_cursor harus null: %s", res.Body.String())
		}
		if in := svc.listed[0]; in.Keyword != "" || in.AuthorName != "" || in.Limit != nil || in.Cursor != "" {
			t.Errorf("masukan = %+v", in)
		}
	})
	t.Run("semua parameter diteruskan apa adanya", func(t *testing.T) {
		svc := &fakeService{}
		send(t, newHandler(svc), http.MethodGet, "/articles?query=pajak+%F0%9F%98%80&author=%20Sari%20%20Dewi&limit=7&cursor=abc", "", nil)
		in := svc.listed[0]
		if in.Keyword != "pajak 😀" || in.AuthorName != " Sari  Dewi" || in.Limit == nil || *in.Limit != 7 || in.Cursor != "abc" {
			t.Errorf("masukan = %+v", in)
		}
	})
	t.Run("hasil dan next_cursor", func(t *testing.T) {
		c := article.Cursor{CreatedAt: sampleTime, ID: sampleArticle}
		svc := &fakeService{page: article.Page{Items: []article.Article{newSample()}, Next: &c}}
		res := send(t, newHandler(svc), http.MethodGet, "/articles", "", nil)
		if res.json["next_cursor"] != c.String() || len(res.json["items"].([]any)) != 1 {
			t.Errorf("respons = %s", res.Body.String())
		}
	})
	bad := []struct{ name, query, field, code string }{
		{"limit bukan angka", "limit=abc", "limit", "invalid_format"},
		{"limit kosong", "limit=", "limit", "invalid_format"},
		{"limit pecahan", "limit=1.5", "limit", "invalid_format"},
		{"limit ganda", "limit=1&limit=2", "limit", "duplicate"},
		{"query ganda", "query=a&query=b", "query", "duplicate"},
		{"author ganda", "author=a&author=b", "author", "duplicate"},
		{"cursor ganda", "cursor=a&cursor=b", "cursor", "duplicate"},
		{"query string rusak", "query=%zz", "", "invalid_query_string"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{}
			res := send(t, newHandler(svc), http.MethodGet, "/articles?"+tc.query, "", nil)
			if res.Code != 400 {
				t.Fatalf("status = %d: %s", res.Code, res.Body.String())
			}
			d := res.firstDetail(t)
			if d["code"] != tc.code || (tc.field != "" && d["field"] != tc.field) {
				t.Errorf("detail = %v", d)
			}
			if len(svc.listed) != 0 {
				t.Error("service tidak boleh dipanggil")
			}
		})
	}
	t.Run("limit di luar rentang dilaporkan service sebagai 400", func(t *testing.T) {
		svc := &fakeService{err: &article.ValidationError{Field: "limit", Code: article.CodeOutOfRange, Message: "limit must be between 1 and 50"}}
		res := send(t, newHandler(svc), http.MethodGet, "/articles?limit=51", "", nil)
		if res.Code != 400 || res.firstDetail(t)["code"] != "out_of_range" {
			t.Errorf("status=%d %s", res.Code, res.Body.String())
		}
	})
}

func TestRoutingErrorsUseTheErrorEnvelope(t *testing.T) {
	h := newHandler(&fakeService{})
	tests := []struct {
		method, path string
		wantStatus   int
		wantCode     string
		wantAllow    string
	}{
		{http.MethodDelete, "/articles", 405, "method_not_allowed", "GET, POST"},
		{http.MethodPut, "/articles/" + sampleArticle.String(), 405, "method_not_allowed", "PATCH"},
		{http.MethodGet, "/articles/" + sampleArticle.String(), 405, "method_not_allowed", "PATCH"},
		{http.MethodPost, "/healthz", 405, "method_not_allowed", "GET"},
		{http.MethodGet, "/tidak-ada", 404, "not_found", ""},
		{http.MethodGet, "/articles/", 404, "not_found", ""},
		{http.MethodGet, "/articles/a/b", 404, "not_found", ""},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			res := send(t, h, tc.method, tc.path, "", nil)
			if res.Code != tc.wantStatus || res.errorField(t, "code") != tc.wantCode {
				t.Errorf("status/code = %d/%v: %s", res.Code, res.errorField(t, "code"), res.Body.String())
			}
			if got := res.Header().Get("Allow"); got != tc.wantAllow {
				t.Errorf("Allow = %q, want %q", got, tc.wantAllow)
			}
		})
	}
}

func TestRequestIDIsEchoedOrGenerated(t *testing.T) {
	h := newHandler(&fakeService{})
	res := send(t, h, http.MethodGet, "/nope", "", map[string]string{"X-Request-Id": "abc-123"})
	if res.Header().Get("X-Request-Id") != "abc-123" || res.errorField(t, "request_id") != "abc-123" {
		t.Errorf("request id tidak dipakai ulang: header=%q body=%s", res.Header().Get("X-Request-Id"), res.Body.String())
	}
	res = send(t, h, http.MethodGet, "/nope", "", map[string]string{"X-Request-Id": "bad id\nwith newline"})
	if id := res.Header().Get("X-Request-Id"); id == "" || strings.ContainsAny(id, " \n") {
		t.Errorf("request id tidak valid harus diganti: %q", id)
	}
}

func TestPanicBecomesGenericInternalError(t *testing.T) {
	res := send(t, newHandler(&fakeService{panicOn: true}), http.MethodGet, "/articles", "", nil)
	if res.Code != 500 || res.errorField(t, "code") != "internal_error" || strings.Contains(res.Body.String(), "rahasia") {
		t.Errorf("status=%d %s", res.Code, res.Body.String())
	}
}

func TestHealthz(t *testing.T) {
	ok := httpapi.New(httpapi.Config{Service: &fakeService{}, Ready: func(context.Context) error { return nil }})
	if res := send(t, ok, http.MethodGet, "/healthz", "", nil); res.Code != 200 || res.json["status"] != "ok" {
		t.Errorf("siap: %d %s", res.Code, res.Body.String())
	}
	down := httpapi.New(httpapi.Config{Service: &fakeService{}, Ready: func(context.Context) error { return errors.New("db mati") }})
	if res := send(t, down, http.MethodGet, "/healthz", "", nil); res.Code != 503 || strings.Contains(res.Body.String(), "db mati") {
		t.Errorf("tidak siap: %d %s", res.Code, res.Body.String())
	}
}
