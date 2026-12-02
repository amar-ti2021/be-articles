package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"article-be/internal/article"
	"article-be/internal/article/postgres"
	"article-be/internal/dbtest"
)

type env struct {
	store *postgres.Store
	pool  *pgxpool.Pool
}

// newEnv membuat database uji terisolasi, menerapkan migrasi, dan membuka Store lewat NewPool (konfigurasi sungguhan).
func newEnv(t *testing.T) env {
	t.Helper()
	_, dsn := dbtest.NewDatabase(t)
	if err := postgres.Migrate(dsn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	pool, err := postgres.NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return env{store: postgres.NewStore(pool), pool: pool}
}

// newEnvWithPlannerParams seperti newEnv, tetapi setiap koneksi diberi parameter planner tambahan
// (mis. enable_indexscan=off) untuk memaksa rencana eksekusi tertentu.
func newEnvWithPlannerParams(t *testing.T, params map[string]string) env {
	t.Helper()
	_, dsn := dbtest.NewDatabase(t)
	if err := postgres.Migrate(dsn); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_custom_plan"
	for k, v := range params {
		cfg.ConnConfig.RuntimeParams[k] = v
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return env{store: postgres.NewStore(pool), pool: pool}
}

const tiedTotal = 25

// seedTied mengisi 25 artikel, 5 per nilai created_at (kembar), dengan mikrodetik, disisipkan menaik menurut id.
// Mengembalikan urutan yang diharapkan: created_at DESC, id DESC.
func seedTied(t *testing.T, e env) []uuid.UUID {
	t.Helper()
	author := e.author(t, "Budi")
	base := time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC) // 123456 mikrodetik

	type row struct {
		id uuid.UUID
		at time.Time
	}
	var rows []row
	for i := 1; i <= tiedTotal; i++ {
		at := base.Add(time.Duration((i-1)/5) * time.Hour)
		rows = append(rows, row{seqID(i), at})
		e.articleAt(t, seqID(i), author, fmt.Sprintf("a%02d", i), "b", at)
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].at.Equal(rows[j].at) {
			return rows[i].at.After(rows[j].at)
		}
		return rows[i].id.String() > rows[j].id.String()
	})
	var want []uuid.UUID
	for _, r := range rows {
		want = append(want, r.id)
	}
	return want
}

// walkAll menelusuri semua halaman lewat token cursor sungguhan (String/ParseCursor).
func walkAll(t *testing.T, e env, limit int) (got []uuid.UUID, pages int) {
	t.Helper()
	crit := article.ListCriteria{Limit: limit}
	for {
		page := list(t, e, crit)
		pages++
		got = append(got, ids(page.Items)...)
		if page.Next == nil {
			return got, pages
		}
		c, err := article.ParseCursor(page.Next.String())
		if err != nil {
			t.Fatal(err)
		}
		crit.After = &c
		if pages > tiedTotal {
			t.Fatal("pagination tidak berhenti")
		}
	}
}

func (e env) author(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO authors (id, name) VALUES ($1, $2)`, id, name); err != nil {
		t.Fatalf("insert author %q: %v", name, err)
	}
	return id
}

// articleAt menyisipkan artikel dengan created_at (dan ID, jika id != Nil) yang dikendalikan test.
func (e env) articleAt(t *testing.T, id, author uuid.UUID, title, body string, at time.Time) uuid.UUID {
	t.Helper()
	if id == uuid.Nil {
		id = uuid.New()
	}
	_, err := e.pool.Exec(context.Background(),
		`INSERT INTO articles (id, author_id, title, body, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $5)`,
		id, author, title, body, at)
	if err != nil {
		t.Fatalf("insert artikel %q: %v", title, err)
	}
	return id
}

func seqID(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("00000000-0000-7000-8000-%012d", n))
}

func ids(items []article.Article) []uuid.UUID {
	out := make([]uuid.UUID, len(items))
	for i, a := range items {
		out[i] = a.ID
	}
	return out
}

func titles(items []article.Article) []string {
	out := make([]string, len(items))
	for i, a := range items {
		out[i] = a.Title
	}
	sort.Strings(out)
	return out
}

func list(t *testing.T, e env, c article.ListCriteria) article.Page {
	t.Helper()
	if c.Limit == 0 {
		c.Limit = article.MaxPageSize
	}
	page, err := e.store.ListArticles(context.Background(), c)
	if err != nil {
		t.Fatalf("ListArticles: %v", err)
	}
	return page
}

func TestCreateArticleReturnsAuthorAndTimestamps(t *testing.T) {
	e := newEnv(t)
	author := e.author(t, "Budi Santoso")

	body := "baris satu\nbaris dua 😀 é"
	before := time.Now().Add(-time.Minute)
	got, err := e.store.CreateArticle(context.Background(), article.NewArticle{ID: uuid.New(), AuthorID: author, Title: "Judul", Body: body})
	if err != nil {
		t.Fatal(err)
	}

	if got.Author.ID != author || got.Author.Name != "Budi Santoso" {
		t.Errorf("author = %+v", got.Author)
	}
	if got.Title != "Judul" || got.Body != body {
		t.Errorf("title/body tidak utuh: %q / %q", got.Title, got.Body)
	}
	if !got.CreatedAt.Equal(got.UpdatedAt) {
		t.Errorf("created_at %v != updated_at %v pada artikel baru", got.CreatedAt, got.UpdatedAt)
	}
	if got.CreatedAt.Before(before) || got.CreatedAt.After(time.Now().Add(time.Minute)) {
		t.Errorf("created_at %v tidak wajar", got.CreatedAt)
	}
	if got.CreatedAt.Location() != time.UTC {
		t.Errorf("created_at harus UTC, got %v", got.CreatedAt.Location())
	}
}

func TestCreateArticleUnknownAuthor(t *testing.T) {
	e := newEnv(t)
	_, err := e.store.CreateArticle(context.Background(), article.NewArticle{ID: uuid.New(), AuthorID: uuid.New(), Title: "t", Body: "b"})
	if !errors.Is(err, article.ErrAuthorNotFound) {
		t.Errorf("err = %v, want ErrAuthorNotFound", err)
	}
}

func TestCreateArticleDuplicateIDIsNotReportedAsMissingAuthor(t *testing.T) {
	e := newEnv(t)
	author := e.author(t, "Budi")
	n := article.NewArticle{ID: uuid.New(), AuthorID: author, Title: "t", Body: "b"}
	if _, err := e.store.CreateArticle(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	_, err := e.store.CreateArticle(context.Background(), n)
	if err == nil || errors.Is(err, article.ErrAuthorNotFound) {
		t.Errorf("err = %v, want error selain ErrAuthorNotFound", err)
	}
}

func TestListNewestFirstWithIDTiebreak(t *testing.T) {
	e := newEnv(t)
	author := e.author(t, "Budi")
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	// Dua artikel dengan created_at sama persis: urutan ditentukan id DESC.
	e.articleAt(t, seqID(1), author, "lama", "b", base)
	e.articleAt(t, seqID(2), author, "kembar-kecil", "b", base.Add(time.Hour))
	e.articleAt(t, seqID(3), author, "kembar-besar", "b", base.Add(time.Hour))
	e.articleAt(t, seqID(4), author, "baru", "b", base.Add(2*time.Hour))

	got := list(t, e, article.ListCriteria{})
	want := []uuid.UUID{seqID(4), seqID(3), seqID(2), seqID(1)}
	if fmt.Sprint(ids(got.Items)) != fmt.Sprint(want) {
		t.Errorf("urutan = %v, want %v", ids(got.Items), want)
	}
	if got.Next != nil {
		t.Errorf("Next = %v, want nil", got.Next)
	}
}

func TestListEmptyTable(t *testing.T) {
	e := newEnv(t)
	got := list(t, e, article.ListCriteria{})
	if len(got.Items) != 0 || got.Next != nil {
		t.Errorf("hasil = %+v, want kosong", got)
	}
}

// Berjalan melalui token cursor sungguhan (String/ParseCursor) pada data dengan created_at kembar dan mikrodetik.
func TestKeysetPaginationVisitsEveryArticleOnce(t *testing.T) {
	e := newEnv(t)
	want := seedTied(t, e)

	for _, limit := range []int{4, 5, 24, 25, 50} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			got, pages := walkAll(t, e, limit)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("urutan/isi tidak sama.\n got  %v\n want %v", got, want)
			}
			if wantPages := (tiedTotal + limit - 1) / limit; pages != wantPages {
				t.Errorf("jumlah halaman = %d, want %d (halaman terakhir tepat limit tidak boleh menghasilkan halaman kosong)", pages, wantPages)
			}
		})
	}
}

// Urutan dan keyset TIDAK boleh bergantung pada pilihan planner. Di sini semua jalur indeks dimatikan sehingga
// Postgres memakai seqscan + sort; tanpa tie-breaker id pada ORDER BY, artikel dengan created_at kembar akan
// terurut sembarang dan pagination menghasilkan duplikat atau artikel terlewat. (Pada rencana indeks, indeks
// (created_at DESC, id DESC) kebetulan menyembunyikan kekurangan itu.)
func TestOrderingAndKeysetDoNotDependOnPlanner(t *testing.T) {
	e := newEnvWithPlannerParams(t, map[string]string{
		"enable_indexscan": "off", "enable_indexonlyscan": "off", "enable_bitmapscan": "off",
	})
	var setting string
	if err := e.pool.QueryRow(context.Background(), `SHOW enable_indexscan`).Scan(&setting); err != nil || setting != "off" {
		t.Fatalf("parameter planner tidak terpasang: %q err=%v", setting, err)
	}
	want := seedTied(t, e)

	for _, limit := range []int{4, 5, 50} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			got, _ := walkAll(t, e, limit)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("tanpa indeks, urutan/isi tidak sama.\n got  %v\n want %v", got, want)
			}
		})
	}
}

// Sifat utama keyset: artikel baru yang masuk di antara dua permintaan tidak menggeser halaman berikutnya.
func TestKeysetIsStableWhenNewArticlesArrive(t *testing.T) {
	e := newEnv(t)
	author := e.author(t, "Budi")
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 9; i++ {
		e.articleAt(t, seqID(i), author, fmt.Sprintf("a%d", i), "b", base.Add(time.Duration(i)*time.Minute))
	}

	first := list(t, e, article.ListCriteria{Limit: 3}) // a9 a8 a7
	if first.Next == nil {
		t.Fatal("Next seharusnya ada")
	}

	e.articleAt(t, seqID(100), author, "baru-masuk", "b", base.Add(24*time.Hour)) // lebih baru dari semuanya

	second := list(t, e, article.ListCriteria{Limit: 3, After: first.Next})
	want := []uuid.UUID{seqID(6), seqID(5), seqID(4)}
	if fmt.Sprint(ids(second.Items)) != fmt.Sprint(want) {
		t.Errorf("halaman 2 = %v, want %v (tanpa duplikat dan tanpa terlewat)", ids(second.Items), want)
	}

	// Halaman pertama yang diambil ulang kini memuat artikel baru.
	again := list(t, e, article.ListCriteria{Limit: 3})
	if again.Items[0].Title != "baru-masuk" {
		t.Errorf("artikel baru seharusnya di urutan pertama, got %q", again.Items[0].Title)
	}
}

func TestAuthorFilterMatchesAllAuthorsWithSameNormalizedName(t *testing.T) {
	e := newEnv(t)
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	sari1 := e.author(t, "Sari Dewi")
	sari2 := e.author(t, "  sari   DEWI ") // nama berbeda tulisan, sama setelah normalisasi
	lestari := e.author(t, "Sari Dewi Lestari")
	nbsp := e.author(t, "Rina Putri") // NBSP bukan whitespace menurut definisi proyek
	budi := e.author(t, "Budi")

	e.articleAt(t, seqID(1), sari1, "sari1-a", "b", base)
	e.articleAt(t, seqID(2), sari1, "sari1-b", "b", base.Add(1*time.Hour))
	e.articleAt(t, seqID(3), sari2, "sari2-a", "b", base.Add(2*time.Hour))
	e.articleAt(t, seqID(4), lestari, "lestari", "b", base.Add(3*time.Hour))
	e.articleAt(t, seqID(5), budi, "budi", "b", base.Add(4*time.Hour))
	e.articleAt(t, seqID(6), nbsp, "nbsp", "b", base.Add(5*time.Hour))

	tests := []struct {
		name   string
		filter string
		want   []string
	}{
		{"nama persis", "Sari Dewi", []string{"sari1-a", "sari1-b", "sari2-a"}},
		{"huruf besar/kecil, spasi tepi, whitespace berulang, tab", "  SARI \t dewi\n", []string{"sari1-a", "sari1-b", "sari2-a"}},
		{"nama lebih panjang tidak ikut", "Sari Dewi Lestari", []string{"lestari"}},
		{"nama tidak ada", "Tidak Ada", nil},
		{"awalan saja tidak cocok", "Sari", nil},
		{"NBSP tidak dianggap spasi (batas yang dinyatakan)", "Rina Putri", nil},
		{"NBSP persis cocok", "Rina Putri", []string{"nbsp"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := list(t, e, article.ListCriteria{AuthorName: tc.filter})
			if fmt.Sprint(titles(got.Items)) != fmt.Sprint(append([]string(nil), tc.want...)) && !(len(got.Items) == 0 && len(tc.want) == 0) {
				t.Errorf("hasil = %v, want %v", titles(got.Items), tc.want)
			}
		})
	}

	t.Run("setiap artikel membawa author.id dan nama apa adanya", func(t *testing.T) {
		got := list(t, e, article.ListCriteria{AuthorName: "sari dewi"})
		byTitle := map[string]article.Author{}
		for _, a := range got.Items {
			byTitle[a.Title] = a.Author
		}
		if byTitle["sari1-a"].ID != sari1 || byTitle["sari1-a"].Name != "Sari Dewi" {
			t.Errorf("sari1-a author = %+v", byTitle["sari1-a"])
		}
		if byTitle["sari2-a"].ID != sari2 || byTitle["sari2-a"].Name != "  sari   DEWI " {
			t.Errorf("sari2-a author = %+v (nama asli tidak boleh diubah)", byTitle["sari2-a"])
		}
	})
}

type searchDoc struct{ title, body string }

func TestKeywordSearch(t *testing.T) {
	e := newEnv(t)
	author := e.author(t, "Budi")
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	docs := []searchDoc{
		{"d1", "Pemerintah menerbitkan aturan baru tentang pajak penghasilan"},
		{"d2", "Dia sedang menulis laporan keuangan"},
		{"d3", "The company is running a new startup program"},
		{"d4", "Meeting kemarin membahas running budget perusahaan"},
		{"d5", "Pajak naik; the company is running"},
		{"d6", "halo😀dunia"},
		{"d7", "Harga beras naik"},
	}
	for i, d := range docs {
		e.articleAt(t, seqID(i+1), author, d.title, d.body, base.Add(time.Duration(i)*time.Hour))
	}

	longWord := strings.Repeat("a", 3000)
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{"Indonesia: bentuk sama", "menerbitkan", []string{"d1"}},
		{"Indonesia: kata turunan lain, stem sama", "penulis", []string{"d2"}},
		{"Indonesia: kata akar tidak menemukan turunan (keterbatasan)", "terbit", nil},
		{"huruf besar/kecil", "BERAS", []string{"d7"}},
		{"Inggris: stem", "run", []string{"d3", "d4", "d5"}},
		{"AND antar kata", "company startup", []string{"d3"}},
		{"campuran: stemmer Indonesia + Inggris dalam satu query", "bahas run", []string{"d4"}},
		{"per kata: tiap kata boleh lewat konfigurasi berbeda", "runs perpajakan", []string{"d5"}},
		{"kata umum Inggris cocok lewat indeks Indonesia (tanpa stopword kustom)", "the", []string{"d3", "d5"}},
		{"emoji diabaikan, kata lain tetap dipakai", "halo 😀", []string{"d6"}},
		{"hanya emoji: hasil kosong", "😀", nil},
		{"hanya NBSP (tidak kosong menurut definisi proyek, tapi tanpa kata): hasil kosong", " ", nil},
		{"kata di atas 2046 byte diabaikan, kata lain dipakai", "halo " + longWord, []string{"d6"}},
		{"hanya kata di atas 2046 byte: hasil kosong", longWord, nil},
		{"tidak ada yang cocok", "gula", nil},
		{"lintas bahasa tidak ada", "rice", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := list(t, e, article.ListCriteria{Keyword: tc.query})
			if g := titles(got.Items); len(g) != len(tc.want) || (len(g) > 0 && fmt.Sprint(g) != fmt.Sprint(tc.want)) {
				t.Errorf("query %q => %v, want %v", tc.query, g, tc.want)
			}
		})
	}
}

func TestKeywordCombinedWithAuthorAndPagination(t *testing.T) {
	e := newEnv(t)
	sari := e.author(t, "Sari Dewi")
	budi := e.author(t, "Budi Santoso")
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	e.articleAt(t, seqID(1), sari, "d1", "company running one", base.Add(1*time.Hour))
	e.articleAt(t, seqID(2), budi, "d2", "company running two", base.Add(2*time.Hour))
	e.articleAt(t, seqID(3), sari, "d3", "company running three", base.Add(3*time.Hour))
	e.articleAt(t, seqID(4), budi, "d4", "company walking four", base.Add(4*time.Hour))
	e.articleAt(t, seqID(5), sari, "d5", "company running five", base.Add(5*time.Hour))

	t.Run("author + keyword", func(t *testing.T) {
		got := list(t, e, article.ListCriteria{Keyword: "run", AuthorName: "sari dewi"})
		if fmt.Sprint(titles(got.Items)) != "[d1 d3 d5]" {
			t.Errorf("hasil = %v", titles(got.Items))
		}
	})

	t.Run("keyword + keyset melewati artikel yang tidak cocok", func(t *testing.T) {
		p1 := list(t, e, article.ListCriteria{Keyword: "run", Limit: 2}) // d5 d3 d2 d1 cocok
		if fmt.Sprint(ids(p1.Items)) != fmt.Sprint([]uuid.UUID{seqID(5), seqID(3)}) || p1.Next == nil {
			t.Fatalf("halaman 1 = %v next=%v", ids(p1.Items), p1.Next)
		}
		p2 := list(t, e, article.ListCriteria{Keyword: "run", Limit: 2, After: p1.Next})
		if fmt.Sprint(ids(p2.Items)) != fmt.Sprint([]uuid.UUID{seqID(2), seqID(1)}) || p2.Next != nil {
			t.Errorf("halaman 2 = %v next=%v", ids(p2.Items), p2.Next)
		}
	})
}

// Seluruh jalur dari service: validasi, ID UUIDv7, penyimpanan nyata, token cursor.
func TestServiceEndToEndWithPostgres(t *testing.T) {
	e := newEnv(t)
	svc := article.NewService(e.store)
	ctx := context.Background()
	author := e.author(t, "Budi Santoso")

	var created []article.Article
	for i := 1; i <= 5; i++ {
		a, err := svc.CreateArticle(ctx, article.CreateInput{AuthorID: author, Title: fmt.Sprintf("  Judul %d  ", i), Body: "isi artikel tentang pajak"})
		if err != nil {
			t.Fatal(err)
		}
		if a.ID.Version() != 7 || a.Title != fmt.Sprintf("Judul %d", i) {
			t.Fatalf("artikel = %+v", a)
		}
		created = append(created, a)
	}

	limit := 2
	var got []string
	token := ""
	for pages := 0; pages < 10; pages++ {
		page, err := svc.ListArticles(ctx, article.ListInput{Keyword: "pajak", Limit: &limit, Cursor: token})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range page.Items {
			got = append(got, a.Title)
		}
		if page.Next == nil {
			break
		}
		token = page.Next.String()
	}
	// Terbaru dulu = urutan pembuatan terbalik.
	want := []string{"Judul 5", "Judul 4", "Judul 3", "Judul 2", "Judul 1"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("urutan = %v, want %v", got, want)
	}

	if _, err := svc.CreateArticle(ctx, article.CreateInput{AuthorID: uuid.New(), Title: "t", Body: "b"}); !errors.Is(err, article.ErrAuthorNotFound) {
		t.Errorf("author tak dikenal: err = %v, want ErrAuthorNotFound", err)
	}
}

func TestUpdateArticleKeepsCreatedAtAndMovesSearchResults(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	author := e.author(t, "Budi")
	base := time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC)

	target := e.articleAt(t, seqID(1), author, "Judul lama", "membahas pajak penghasilan", base)
	e.articleAt(t, seqID(2), author, "lebih baru", "bukan target", base.Add(time.Hour))

	titlesOf := func(keyword string) []string {
		return titles(list(t, e, article.ListCriteria{Keyword: keyword}).Items)
	}
	if got := titlesOf("pajak"); fmt.Sprint(got) != "[Judul lama]" {
		t.Fatalf("sebelum edit, pajak => %v", got)
	}
	if got := titlesOf("beras"); len(got) != 0 {
		t.Fatalf("sebelum edit, beras => %v", got)
	}

	newBody := "sekarang membahas harga beras"
	got, err := e.store.UpdateArticle(ctx, article.ArticleUpdate{ID: target, Body: &newBody})
	if err != nil {
		t.Fatal(err)
	}

	if !got.CreatedAt.Equal(base) {
		t.Errorf("created_at berubah: %v, want %v", got.CreatedAt, base)
	}
	if !got.UpdatedAt.After(base) {
		t.Errorf("updated_at %v harus lebih baru dari created_at %v", got.UpdatedAt, base)
	}
	if got.Title != "Judul lama" || got.Body != newBody {
		t.Errorf("title/body = %q / %q (title tidak boleh berubah saat hanya body diedit)", got.Title, got.Body)
	}
	if got.Author.ID != author || got.Author.Name != "Budi" {
		t.Errorf("author = %+v", got.Author)
	}

	// Pencarian mengikuti isi baru.
	if got := titlesOf("pajak"); len(got) != 0 {
		t.Errorf("setelah edit, pajak => %v, want kosong", got)
	}
	if got := titlesOf("beras"); fmt.Sprint(got) != "[Judul lama]" {
		t.Errorf("setelah edit, beras => %v", got)
	}

	// Urutan tidak berubah: artikel yang diedit tetap di bawah yang lebih baru.
	all := list(t, e, article.ListCriteria{})
	if fmt.Sprint(ids(all.Items)) != fmt.Sprint([]uuid.UUID{seqID(2), seqID(1)}) {
		t.Errorf("urutan setelah edit = %v", ids(all.Items))
	}

	// Edit title saja: body tetap, dan title baru bisa dicari.
	newTitle := "Panen raya"
	got, err = e.store.UpdateArticle(ctx, article.ArticleUpdate{ID: target, Title: &newTitle})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != newTitle || got.Body != newBody || !got.CreatedAt.Equal(base) {
		t.Errorf("setelah edit title: %+v", got)
	}
	if got := titlesOf("panen"); fmt.Sprint(got) != "[Panen raya]" {
		t.Errorf("title baru tidak bisa dicari: %v", got)
	}
}

func TestUpdateArticleNotFound(t *testing.T) {
	e := newEnv(t)
	title := "x"
	_, err := e.store.UpdateArticle(context.Background(), article.ArticleUpdate{ID: uuid.New(), Title: &title})
	if !errors.Is(err, article.ErrArticleNotFound) {
		t.Errorf("err = %v, want ErrArticleNotFound", err)
	}
}

// created_at di masa depan (mis. data impor): updated_at tidak boleh melanggar CHECK updated_at >= created_at.
func TestUpdateArticleWithFutureCreatedAtRespectsCheckConstraint(t *testing.T) {
	e := newEnv(t)
	author := e.author(t, "Budi")
	future := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Microsecond)
	id := e.articleAt(t, seqID(1), author, "t", "b", future)

	title := "baru"
	got, err := e.store.UpdateArticle(context.Background(), article.ArticleUpdate{ID: id, Title: &title})
	if err != nil {
		t.Fatalf("edit gagal: %v", err)
	}
	if got.UpdatedAt.Before(got.CreatedAt) || !got.CreatedAt.Equal(future) {
		t.Errorf("created_at=%v updated_at=%v", got.CreatedAt, got.UpdatedAt)
	}
}
