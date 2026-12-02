package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"article-be/internal/article"
	"article-be/internal/cache"
)

// Nilai bawaan yang dapat diubah lewat Config.
const (
	// DefaultMaxBodyBytes dalam BYTE (bukan karakter). 2 MiB cukup untuk body 100.000 karakter yang seluruhnya
	// ber-escape di JSON (sekitar 1,2 MB). Lihat docs/decisions.md ("Karakter vs byte").
	DefaultMaxBodyBytes = 2 << 20
	// DefaultRequestTimeout membatasi total waktu satu permintaan, termasuk query database.
	DefaultRequestTimeout = 10 * time.Second
)

// ArticleService adalah bagian dari article.Service yang dipakai transport. Antarmuka sempit ini memungkinkan
// test handler tanpa database.
type ArticleService interface {
	CreateArticle(ctx context.Context, in article.CreateInput) (article.Article, error)
	UpdateArticle(ctx context.Context, in article.UpdateInput) (article.Article, error)
	ListArticles(ctx context.Context, in article.ListInput) (article.Page, error)
}

// Config mengatur handler HTTP.
type Config struct {
	Service ArticleService
	// Ready dipanggil oleh GET /healthz; nil berarti selalu siap.
	Ready func(ctx context.Context) error
	// ListCache menyimpan respons GET /articles yang sukses; nil berarti tanpa cache. Kebasian dibatasi TTL cache:
	// tidak ada invalidasi saat POST atau PATCH (keputusan 10 di docs/decisions.md).
	ListCache      *cache.Cache
	Logger         *slog.Logger
	MaxBodyBytes   int64         // 0 = DefaultMaxBodyBytes
	RequestTimeout time.Duration // 0 = DefaultRequestTimeout
}

type handler struct {
	svc          ArticleService
	cache        *cache.Cache
	ready        func(ctx context.Context) error
	log          *slog.Logger
	maxBodyBytes int64
}

// New membangun http.Handler lengkap dengan middleware (request id, timeout, recover, log akses).
func New(cfg Config) http.Handler {
	h := &handler{svc: cfg.Service, cache: cfg.ListCache, ready: cfg.Ready, log: cfg.Logger, maxBodyBytes: cfg.MaxBodyBytes}
	if h.log == nil {
		h.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if h.maxBodyBytes <= 0 {
		h.maxBodyBytes = DefaultMaxBodyBytes
	}
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}

	mux := http.NewServeMux()
	// Pola tanpa metode: pencocokan metode dilakukan sendiri agar 405 memakai amplop galat JSON yang sama.
	mux.HandleFunc("/articles", h.articles)
	mux.HandleFunc("/articles/{id}", h.articleByID)
	mux.HandleFunc("/healthz", h.healthz)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		h.writeError(w, r, &apiError{status: http.StatusNotFound, code: codeNotFound, message: "no such route"})
	})
	return h.middleware(mux, timeout)
}

func (h *handler) methodNotAllowed(w http.ResponseWriter, r *http.Request, allow string) {
	w.Header().Set("Allow", allow)
	h.writeError(w, r, &apiError{status: http.StatusMethodNotAllowed, code: codeMethodNotAllowed, message: "method not allowed; use " + allow})
}

func (h *handler) articles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.createArticle(w, r)
	case http.MethodGet:
		h.listArticles(w, r)
	default:
		h.methodNotAllowed(w, r, "GET, POST")
	}
}

func (h *handler) articleByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		h.methodNotAllowed(w, r, "PATCH")
		return
	}
	h.updateArticle(w, r)
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		h.methodNotAllowed(w, r, "GET")
		return
	}
	if h.ready != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := h.ready(ctx); err != nil {
			h.log.WarnContext(r.Context(), "healthz: belum siap", slog.String("error", err.Error()))
			h.writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
	}
	h.writeJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
}

// --- POST /articles ---

type createRequest struct {
	AuthorID string `json:"author_id"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

func (h *handler) createArticle(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if e := h.decodeJSON(w, r, &req); e != nil {
		h.writeError(w, r, e)
		return
	}
	authorID, problem := parseOptionalUUID("author_id", req.AuthorID)
	if problem != nil {
		h.writeError(w, r, validationFailed(*problem))
		return
	}
	created, err := h.svc.CreateArticle(r.Context(), article.CreateInput{AuthorID: authorID, Title: req.Title, Body: req.Body})
	if err != nil {
		h.writeError(w, r, mapServiceError(err))
		return
	}
	h.writeJSON(w, r, http.StatusCreated, toArticleDTO(created))
}

// --- PATCH /articles/{id} ---

// updateRequest memakai json.RawMessage agar "field tidak ada" (tidak diubah) dapat dibedakan dari null (ditolak).
type updateRequest struct {
	Title json.RawMessage `json:"title"`
	Body  json.RawMessage `json:"body"`
}

func (h *handler) updateArticle(w http.ResponseWriter, r *http.Request) {
	id, problem := parseOptionalUUID("id", r.PathValue("id"))
	if problem == nil && id == uuid.Nil {
		problem = &fieldDetail{Field: "id", Code: detailInvalidFormat, Message: "must be a UUID"}
	}
	if problem != nil {
		h.writeError(w, r, validationFailed(*problem))
		return
	}

	var req updateRequest
	if e := h.decodeJSON(w, r, &req); e != nil {
		h.writeError(w, r, e)
		return
	}
	title, p1 := optionalString("title", req.Title)
	body, p2 := optionalString("body", req.Body)
	if p1 != nil || p2 != nil {
		var details []fieldDetail
		for _, p := range []*fieldDetail{p1, p2} {
			if p != nil {
				details = append(details, *p)
			}
		}
		h.writeError(w, r, validationFailed(details...))
		return
	}

	updated, err := h.svc.UpdateArticle(r.Context(), article.UpdateInput{ID: id, Title: title, Body: body})
	if err != nil {
		h.writeError(w, r, mapServiceError(err))
		return
	}
	h.writeJSON(w, r, http.StatusOK, toArticleDTO(updated))
}

// --- GET /articles ---

type listResponse struct {
	Items      []articleDTO `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

func (h *handler) listArticles(w http.ResponseWriter, r *http.Request) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		h.writeError(w, r, validationFailed(fieldProblem("", detailBadQueryString, "query string is malformed")))
		return
	}

	var details []fieldDetail
	single := func(name string) string {
		vals := params[name]
		switch len(vals) {
		case 0:
			return ""
		case 1:
			return vals[0]
		default:
			details = append(details, fieldProblem(name, detailDuplicate, "must be given at most once"))
			return ""
		}
	}
	in := article.ListInput{Keyword: single("query"), AuthorName: single("author"), Cursor: single("cursor")}

	if raw, present := params["limit"]; present {
		if len(raw) > 1 {
			details = append(details, fieldProblem("limit", detailDuplicate, "must be given at most once"))
		} else if n, convErr := strconv.Atoi(raw[0]); convErr != nil {
			details = append(details, fieldProblem("limit", detailInvalidFormat, "must be an integer"))
		} else {
			in.Limit = &n
		}
	}
	if len(details) > 0 {
		h.writeError(w, r, validationFailed(details...))
		return
	}

	body, source, err := h.listBody(r.Context(), in)
	if err != nil {
		var pe *cache.PanicError
		if errors.As(err, &pe) {
			h.log.ErrorContext(r.Context(), "panic saat memuat daftar", slog.Any("panic", pe.Value), slog.String("stack", string(pe.Stack)))
		}
		h.writeError(w, r, mapServiceError(err))
		return
	}
	if source != "" {
		w.Header().Set("X-Cache", source) // HIT, MISS, atau SHARED (menunggu pemuatan permintaan lain)
	}
	h.writeRawJSON(w, http.StatusOK, body)
}

// listBody menghasilkan byte JSON respons daftar, lewat cache jika ada. Hanya respons sukses yang pernah disimpan.
// Kunci dibentuk dari masukan berbentuk baku (ListInput.Canonical) sehingga definisi "setara" hanya ada di domain.
func (h *handler) listBody(ctx context.Context, in article.ListInput) ([]byte, string, error) {
	load := func(ctx context.Context) ([]byte, error) {
		page, err := h.svc.ListArticles(ctx, in)
		if err != nil {
			return nil, err
		}
		resp := listResponse{Items: make([]articleDTO, 0, len(page.Items))}
		for _, a := range page.Items {
			resp.Items = append(resp.Items, toArticleDTO(a))
		}
		if page.Next != nil {
			token := page.Next.String()
			resp.NextCursor = &token
		}
		return marshalJSON(resp)
	}
	if h.cache == nil {
		body, err := load(ctx)
		return body, "", err
	}
	body, src, err := h.cache.Get(ctx, listCacheKey(in), load)
	return body, src.String(), err
}

// listCacheKey: setiap bidang diawali panjangnya sehingga tidak ada dua masukan berbeda yang menghasilkan kunci sama
// (mis. query "a|a=1:b" dengan author kosong).
func listCacheKey(in article.ListInput) string {
	c := in.Canonical()
	return fmt.Sprintf("q=%d:%s|a=%d:%s|l=%d|c=%d:%s",
		len(c.Keyword), c.Keyword, len(c.AuthorName), c.AuthorName, *c.Limit, len(c.Cursor), c.Cursor)
}

// --- bantu ---

// decodeJSON membaca tepat satu nilai JSON dari body (maksimum h.maxBodyBytes byte) ke dst.
func (h *handler) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) *apiError {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return &apiError{status: http.StatusUnsupportedMediaType, code: codeUnsupportedMedia, message: "Content-Type must be application/json"}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, h.maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return classifyDecodeError(err)
	}
	// Tidak boleh ada data setelah nilai JSON pertama.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return &apiError{status: http.StatusBadRequest, code: codeInvalidJSON, message: "request body must contain a single JSON value"}
		}
		return classifyDecodeError(err)
	}
	return nil
}

// parseOptionalUUID menerima hanya bentuk kanonik 36 karakter (huruf besar/kecil). "" menghasilkan uuid.Nil tanpa
// galat, supaya service yang melaporkan "required".
func parseOptionalUUID(field, raw string) (uuid.UUID, *fieldDetail) {
	if raw == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		return uuid.Nil, &fieldDetail{Field: field, Code: detailInvalidFormat, Message: "must be a UUID in the form xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"}
	}
	return id, nil
}

// optionalString: raw nil = field tidak ada (tidak diubah); null atau bukan string = ditolak.
func optionalString(field string, raw json.RawMessage) (*string, *fieldDetail) {
	if raw == nil {
		return nil, nil
	}
	var s string
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &s) != nil {
		return nil, &fieldDetail{Field: field, Code: detailInvalidType, Message: "must be a string; omit the field to leave it unchanged"}
	}
	return &s, nil
}

// writeJSON menulis respons JSON. Dibuat dulu di buffer agar kegagalan encode tidak menghasilkan respons separuh.
func (h *handler) writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	body, err := marshalJSON(v)
	if err != nil {
		h.log.ErrorContext(r.Context(), "encode respons gagal", slog.String("error", err.Error()))
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"internal_error","message":"internal error"}}` + "\n"))
		return
	}
	h.writeRawJSON(w, status, body)
}

// marshalJSON: HTML tidak di-escape, diakhiri newline.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeRawJSON menulis byte JSON yang sudah jadi. Slice-nya bisa milik cache: hanya dibaca, tidak diubah.
func (h *handler) writeRawJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
