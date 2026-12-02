package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"article-be/internal/article"
	"article-be/internal/article/postgres"
	"article-be/internal/cache"
	"article-be/internal/dbtest"
	"article-be/internal/transport/httpapi"
)

// liveAPI menjalankan server HTTP sungguhan di atas Service + Store + Postgres sungguhan.
type liveAPI struct {
	t       *testing.T
	baseURL string
	seed    func(name string) uuid.UUID
}

// liveOptions menyesuaikan server uji: cache dan pembungkus service (mis. untuk menghitung panggilan ke database).
type liveOptions struct {
	cache *cache.Cache
	wrap  func(httpapi.ArticleService) httpapi.ArticleService
}

func newLiveAPI(t *testing.T) *liveAPI { return newLiveAPIWith(t, liveOptions{}) }

func newLiveAPIWith(t *testing.T, opts liveOptions) *liveAPI {
	t.Helper()
	admin, dsn := dbtest.NewDatabase(t)
	if err := postgres.Migrate(dsn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	pool, err := postgres.NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var svc httpapi.ArticleService = article.NewService(postgres.NewStore(pool))
	if opts.wrap != nil {
		svc = opts.wrap(svc)
	}
	srv := httptest.NewServer(httpapi.New(httpapi.Config{Service: svc, ListCache: opts.cache, Ready: pool.Ping}))
	t.Cleanup(srv.Close)

	return &liveAPI{t: t, baseURL: srv.URL, seed: func(name string) uuid.UUID {
		id := uuid.New()
		if _, err := admin.Exec(context.Background(), `INSERT INTO authors (id, name) VALUES ($1, $2)`, id, name); err != nil {
			t.Fatalf("seed author: %v", err)
		}
		return id
	}}
}

type apiResult struct {
	status int
	header http.Header
	raw    string
	json   map[string]any
}

func (a *liveAPI) do(method, path string, body any) apiResult {
	a.t.Helper()
	var rd io.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			rd = strings.NewReader(b)
		default:
			enc, err := json.Marshal(b)
			if err != nil {
				a.t.Fatal(err)
			}
			rd = bytes.NewReader(enc)
		}
	}
	req, err := http.NewRequest(method, a.baseURL+path, rd)
	if err != nil {
		a.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	res := apiResult{status: resp.StatusCode, header: resp.Header, raw: string(raw)}
	_ = json.Unmarshal(raw, &res.json)
	return res
}

func (r apiResult) items() []map[string]any {
	var out []map[string]any
	list, _ := r.json["items"].([]any)
	for _, it := range list {
		out = append(out, it.(map[string]any))
	}
	return out
}

func (r apiResult) titles() []string {
	var out []string
	for _, it := range r.items() {
		out = append(out, it["title"].(string))
	}
	return out
}

func (a *liveAPI) post(author uuid.UUID, title, body string) map[string]any {
	a.t.Helper()
	res := a.do(http.MethodPost, "/articles", map[string]string{"author_id": author.String(), "title": title, "body": body})
	if res.status != http.StatusCreated {
		a.t.Fatalf("POST %q: status %d: %s", title, res.status, res.raw)
	}
	return res.json
}

func TestHTTPCreateThenListThroughRealServer(t *testing.T) {
	api := newLiveAPI(t)
	budi := api.seed("Budi Santoso")

	created := api.post(budi, "  Harga beras naik  ", "Pemerintah membahas harga beras 😀")
	if created["title"] != "Harga beras naik" {
		t.Errorf("title harus dipangkas: %q", created["title"])
	}
	if id, err := uuid.Parse(created["id"].(string)); err != nil || id.Version() != 7 {
		t.Errorf("id = %v, harus UUIDv7", created["id"])
	}
	if created["created_at"] != created["updated_at"] {
		t.Errorf("artikel baru: created_at %v != updated_at %v", created["created_at"], created["updated_at"])
	}
	if a := created["author"].(map[string]any); a["id"] != budi.String() || a["name"] != "Budi Santoso" {
		t.Errorf("author = %v", a)
	}

	list := api.do(http.MethodGet, "/articles", nil)
	if list.status != 200 || fmt.Sprint(list.titles()) != "[Harga beras naik]" || list.json["next_cursor"] != nil {
		t.Errorf("list = %d %s", list.status, list.raw)
	}
	if list.items()[0]["body"] != "Pemerintah membahas harga beras 😀" {
		t.Errorf("body tidak utuh: %v", list.items()[0]["body"])
	}
}

func TestHTTPValidation(t *testing.T) {
	api := newLiveAPI(t)
	budi := api.seed("Budi")

	tests := []struct {
		name       string
		method     string
		path       string
		body       any
		wantStatus int
		wantCode   string
		wantField  string
		wantDetail string
	}{
		{"title kosong", "POST", "/articles", map[string]string{"author_id": budi.String(), "title": "  ", "body": "b"}, 400, "validation_failed", "title", "required"},
		{"body kosong", "POST", "/articles", map[string]string{"author_id": budi.String(), "title": "t", "body": ""}, 400, "validation_failed", "body", "required"},
		{"title 256 karakter", "POST", "/articles", map[string]string{"author_id": budi.String(), "title": strings.Repeat("a", 256), "body": "b"}, 400, "validation_failed", "title", "too_long"},
		{"title 255 karakter multibyte (510 byte) diterima", "POST", "/articles", map[string]string{"author_id": budi.String(), "title": strings.Repeat("é", 255), "body": "b"}, 201, "", "", ""},
		{"body 100.001 karakter", "POST", "/articles", map[string]string{"author_id": budi.String(), "title": "t", "body": strings.Repeat("a", 100001)}, 400, "validation_failed", "body", "too_long"},
		{"NUL pada body", "POST", "/articles", `{"author_id":"` + budi.String() + `","title":"t","body":"a\u0000b"}`, 400, "validation_failed", "body", "invalid_characters"},
		{"author_id tidak ada", "POST", "/articles", map[string]string{"author_id": "00000000-0000-7000-8000-000000000001", "title": "t", "body": "b"}, 422, "author_not_found", "author_id", "not_found"},
		{"author_id hilang", "POST", "/articles", map[string]string{"title": "t", "body": "b"}, 400, "validation_failed", "author_id", "required"},
		{"limit 0", "GET", "/articles?limit=0", nil, 400, "validation_failed", "limit", "out_of_range"},
		{"limit 51", "GET", "/articles?limit=51", nil, 400, "validation_failed", "limit", "out_of_range"},
		{"limit -1", "GET", "/articles?limit=-1", nil, 400, "validation_failed", "limit", "out_of_range"},
		{"cursor palsu", "GET", "/articles?cursor=bukan-cursor", nil, 400, "validation_failed", "cursor", "invalid_cursor"},
		{"query 201 karakter", "GET", "/articles?query=" + strings.Repeat("a", 201), nil, 400, "validation_failed", "query", "too_long"},
		{"author 201 karakter", "GET", "/articles?author=" + strings.Repeat("a", 201), nil, 400, "validation_failed", "author", "too_long"},
		{"PATCH artikel tidak ada", "PATCH", "/articles/00000000-0000-7000-8000-000000000001", map[string]string{"title": "x"}, 404, "article_not_found", "", ""},
		{"PATCH tanpa field", "PATCH", "/articles/00000000-0000-7000-8000-000000000001", map[string]string{}, 400, "validation_failed", "", "required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := api.do(tc.method, tc.path, tc.body)
			if res.status != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %.300s", res.status, tc.wantStatus, res.raw)
			}
			if tc.wantCode == "" {
				return
			}
			e := res.json["error"].(map[string]any)
			if e["code"] != tc.wantCode {
				t.Errorf("code = %v, want %s", e["code"], tc.wantCode)
			}
			if tc.wantDetail != "" {
				d := e["details"].([]any)[0].(map[string]any)
				if d["code"] != tc.wantDetail || (tc.wantField != "" && d["field"] != tc.wantField) {
					t.Errorf("detail = %v, want field=%s code=%s", d, tc.wantField, tc.wantDetail)
				}
			}
		})
	}

	// Penolakan tidak boleh meninggalkan artikel setengah jadi: hanya artikel 'é' yang diterima di atas.
	if got := api.do("GET", "/articles?limit=50", nil); len(got.items()) != 1 {
		t.Errorf("jumlah artikel = %d, want 1: %s", len(got.items()), got.raw)
	}
}

func TestHTTPPaginationWalksEveryArticleOnce(t *testing.T) {
	api := newLiveAPI(t)
	budi := api.seed("Budi")
	const total = 23
	for i := 1; i <= total; i++ {
		api.post(budi, fmt.Sprintf("artikel %02d", i), "isi")
		time.Sleep(2 * time.Millisecond) // created_at berbeda; tie-break id diuji di test adapter
	}

	for _, limit := range []int{1, 5, 10, 23, 50} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			var got []string
			cursor, pages := "", 0
			for {
				path := fmt.Sprintf("/articles?limit=%d", limit)
				if cursor != "" {
					path += "&cursor=" + cursor
				}
				res := api.do("GET", path, nil)
				if res.status != 200 {
					t.Fatalf("status %d: %s", res.status, res.raw)
				}
				if n := len(res.items()); n > limit {
					t.Fatalf("halaman berisi %d > limit %d", n, limit)
				}
				got = append(got, res.titles()...)
				pages++
				next, _ := res.json["next_cursor"].(string)
				if next == "" {
					break
				}
				cursor = next
				if pages > total {
					t.Fatal("tidak berhenti")
				}
			}
			if len(got) != total {
				t.Fatalf("jumlah artikel = %d, want %d", len(got), total)
			}
			for i, title := range got { // terbaru dulu
				if want := fmt.Sprintf("artikel %02d", total-i); title != want {
					t.Fatalf("urutan[%d] = %q, want %q", i, title, want)
				}
			}
			if want := (total + limit - 1) / limit; pages != want {
				t.Errorf("halaman = %d, want %d", pages, want)
			}
		})
	}

	t.Run("limit bawaan 20", func(t *testing.T) {
		if n := len(api.do("GET", "/articles", nil).items()); n != 20 {
			t.Errorf("limit bawaan menghasilkan %d item, want 20", n)
		}
	})
}

func TestHTTPFiltersAndSameNameAuthors(t *testing.T) {
	api := newLiveAPI(t)
	sari1 := api.seed("Sari Dewi")
	sari2 := api.seed("  sari   dewi ")
	other := api.seed("Budi")

	api.post(sari1, "a1", "kebijakan pajak baru")
	api.post(sari2, "a2", "kebijakan pajak lama")
	api.post(other, "a3", "kebijakan pajak umum")
	api.post(sari1, "a4", "resep nasi goreng")

	got := func(q string) string { return fmt.Sprint(api.do("GET", "/articles?"+q, nil).titles()) }
	if v := got("author=SARI%20%20DEWI"); v != "[a4 a2 a1]" {
		t.Errorf("author => %s (dua author bernama sama harus ikut)", v)
	}
	if v := got("query=pajak"); v != "[a3 a2 a1]" {
		t.Errorf("query => %s", v)
	}
	if v := got("query=pajak&author=sari+dewi"); v != "[a2 a1]" {
		t.Errorf("query+author => %s", v)
	}
	if v := got("author=tidak+ada"); v != "[]" {
		t.Errorf("author tak dikenal => %s", v)
	}
	// Dua author bernama sama tetap dapat dibedakan lewat author.id pada hasil.
	ids := map[string]bool{}
	for _, it := range api.do("GET", "/articles?author=sari+dewi", nil).items() {
		ids[it["author"].(map[string]any)["id"].(string)] = true
	}
	if len(ids) != 2 || !ids[sari1.String()] || !ids[sari2.String()] {
		t.Errorf("author.id pada hasil = %v", ids)
	}
	// Kata tanpa lexeme diabaikan; hanya emoji = kosong, dan responsnya tetap 200.
	if res := api.do("GET", "/articles?query=%F0%9F%98%80", nil); res.status != 200 || len(res.items()) != 0 {
		t.Errorf("hanya emoji: %d %s", res.status, res.raw)
	}
}

// Skenario yang diminta: edit memperbarui hasil pencarian, tanpa mengubah created_at dan posisi dalam daftar.
func TestHTTPEditUpdatesSearchWithoutChangingCreatedAt(t *testing.T) {
	api := newLiveAPI(t)
	budi := api.seed("Budi")

	target := api.post(budi, "Laporan", "membahas pajak penghasilan")
	time.Sleep(5 * time.Millisecond)
	api.post(budi, "Lebih baru", "tentang cuaca")
	id := target["id"].(string)

	search := func(q string) []string { return api.do("GET", "/articles?query="+q, nil).titles() }
	if fmt.Sprint(search("pajak")) != "[Laporan]" || len(search("beras")) != 0 {
		t.Fatalf("kondisi awal salah: pajak=%v beras=%v", search("pajak"), search("beras"))
	}

	res := api.do("PATCH", "/articles/"+id, map[string]string{"body": "sekarang membahas harga beras"})
	if res.status != 200 {
		t.Fatalf("PATCH status %d: %s", res.status, res.raw)
	}
	if res.json["created_at"] != target["created_at"] {
		t.Errorf("created_at berubah: %v -> %v", target["created_at"], res.json["created_at"])
	}
	created, _ := time.Parse(time.RFC3339Nano, res.json["created_at"].(string))
	updated, _ := time.Parse(time.RFC3339Nano, res.json["updated_at"].(string))
	if !updated.After(created) {
		t.Errorf("updated_at %v harus lebih baru dari created_at %v", updated, created)
	}
	if res.json["title"] != "Laporan" || res.json["body"] != "sekarang membahas harga beras" {
		t.Errorf("title tidak boleh berubah saat hanya body diedit: %v", res.json)
	}

	// Hasil pencarian mengikuti isi baru.
	if len(search("pajak")) != 0 || fmt.Sprint(search("beras")) != "[Laporan]" {
		t.Errorf("setelah edit: pajak=%v beras=%v", search("pajak"), search("beras"))
	}
	// Posisi tetap: artikel yang diedit tidak melompat ke atas.
	all := api.do("GET", "/articles", nil)
	if fmt.Sprint(all.titles()) != "[Lebih baru Laporan]" {
		t.Errorf("urutan setelah edit = %v", all.titles())
	}
	// created_at di daftar sama dengan sebelum edit; updated_at ikut berubah.
	for _, it := range all.items() {
		if it["title"] == "Laporan" && (it["created_at"] != target["created_at"] || it["updated_at"] != res.json["updated_at"]) {
			t.Errorf("daftar tidak konsisten dengan respons PATCH: %v", it)
		}
	}

	// Edit title: kata baru dapat dicari lewat title.
	res = api.do("PATCH", "/articles/"+id, map[string]string{"title": "Panen raya"})
	if res.status != 200 || fmt.Sprint(search("panen")) != "[Panen raya]" {
		t.Errorf("edit title: %d %s / %v", res.status, res.raw, search("panen"))
	}

	// Edit tidak valid tidak mengubah apa pun.
	for _, bad := range []any{map[string]string{"title": " "}, map[string]string{"title": "ok", "body": ""}, `{"title":null}`} {
		if r := api.do("PATCH", "/articles/"+id, bad); r.status != 400 {
			t.Errorf("PATCH %v status = %d, want 400", bad, r.status)
		}
	}
	after := api.do("GET", "/articles?query=beras", nil).items()
	if len(after) != 1 || after[0]["title"] != "Panen raya" || after[0]["body"] != "sekarang membahas harga beras" {
		t.Errorf("edit yang ditolak mengubah data: %v", after)
	}
}

func TestHTTPBodyLimitAndHealth(t *testing.T) {
	api := newLiveAPI(t)
	budi := api.seed("Budi")

	// Kasus terburuk batas karakter: 100.000 emoji (1 karakter masing-masing) yang dikirim sebagai pasangan surrogat
	// ter-escape, 12 byte per karakter = 1.200.000 byte, di bawah 2 MiB. Literal dirakit dari kode titik agar tidak
	// bergantung pada cara berkas sumber menulis escape.
	bs := string(rune(92))
	pair := bs + "ud83d" + bs + "ude00"
	worst := `{"author_id":"` + budi.String() + `","title":"kontrol","body":"` + strings.Repeat(pair, 100000) + `"}`
	if len(worst) < 1_200_000 || len(worst) > 2<<20 {
		t.Fatalf("ukuran kasus terburuk = %d byte, di luar dugaan", len(worst))
	}
	res := api.do("POST", "/articles", worst)
	if res.status != 201 {
		t.Fatalf("body 100.000 karakter ber-escape penuh (%d byte) ditolak: %d %.200s", len(worst), res.status, res.raw)
	}
	if got := []rune(res.json["body"].(string)); len(got) != 100000 || got[0] != '😀' {
		t.Errorf("body tersimpan = %d karakter", len(got))
	}
	// Di atas 2 MiB: 413.
	huge := `{"author_id":"` + budi.String() + `","title":"t","body":"` + strings.Repeat("a", 2<<20) + `"}`
	if res := api.do("POST", "/articles", huge); res.status != http.StatusRequestEntityTooLarge {
		t.Errorf("body > 2 MiB: status = %d, want 413", res.status)
	}
	if res := api.do("GET", "/healthz", nil); res.status != 200 {
		t.Errorf("healthz = %d %s", res.status, res.raw)
	}
}
