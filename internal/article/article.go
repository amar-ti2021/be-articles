package article

import (
	"time"

	"github.com/google/uuid"
)

// Batas validasi. Satuan: KARAKTER (code point Unicode), bukan byte. Lihat docs/decisions.md ("Karakter vs byte").
const (
	MaxTitleChars  = 255
	MaxBodyChars   = 100_000
	MaxQueryChars  = 200
	MaxAuthorChars = 200

	// DefaultPageSize dan MaxPageSize membatasi GET /articles. Maksimum 50 karena tiap item membawa body penuh.
	DefaultPageSize = 20
	MaxPageSize     = 50
)

// Author adalah penulis artikel. Nama TIDAK unik.
type Author struct {
	ID   uuid.UUID
	Name string
}

// Article adalah artikel beserta penulisnya.
type Article struct {
	ID        uuid.UUID
	Author    Author
	Title     string
	Body      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewArticle adalah data artikel baru yang sudah divalidasi dan sudah punya ID.
type NewArticle struct {
	ID       uuid.UUID
	AuthorID uuid.UUID
	Title    string
	Body     string
}

// ArticleUpdate adalah perubahan sebagian pada title dan/atau body yang sudah divalidasi.
// Field nil berarti tidak diubah. created_at dan author tidak pernah berubah.
type ArticleUpdate struct {
	ID    uuid.UUID
	Title *string
	Body  *string
}

// ListCriteria adalah kriteria daftar artikel yang sudah divalidasi. Urutan selalu created_at DESC, id DESC.
type ListCriteria struct {
	// Keyword adalah teks mentah dari pengguna ("" = tanpa filter). Tidak berisi sintaks pencarian;
	// arti pencocokannya diatur adapter.
	Keyword string
	// AuthorName adalah nama mentah ("" = tanpa filter). Adapter mencocokkan SEMUA author dengan nama itu
	// setelah normalisasi (huruf kecil, spasi tepi dipangkas, whitespace berulang digabung).
	AuthorName string
	// Limit sudah divalidasi: 1..MaxPageSize.
	Limit int
	// After adalah posisi terakhir halaman sebelumnya (nil = halaman pertama).
	After *Cursor
}

// Page adalah satu halaman hasil. Next nil berarti tidak ada halaman berikutnya.
type Page struct {
	Items []Article
	Next  *Cursor
}
