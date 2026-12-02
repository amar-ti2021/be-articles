package article

import "context"

// ArticleStore adalah port penyimpanan artikel. Diimplementasikan adapter (internal/article/postgres).
//
// Pencarian adalah filter pada daftar yang sama: tidak ada port "Search" terpisah, karena urutannya tetap
// created_at DESC dengan atau tanpa keyword.
type ArticleStore interface {
	// CreateArticle menyimpan artikel baru dan mengembalikannya lengkap dengan nama author dan timestamp
	// dari database. Mengembalikan ErrAuthorNotFound jika AuthorID tidak ada.
	CreateArticle(ctx context.Context, n NewArticle) (Article, error)

	// UpdateArticle mengubah title dan/atau body (field nil tidak diubah) lalu mengembalikan artikel terbaru.
	// updated_at diperbarui; created_at TIDAK berubah, sehingga posisi artikel dalam daftar tetap.
	// Indeks pencarian ikut berubah otomatis. Mengembalikan ErrArticleNotFound jika artikel tidak ada.
	UpdateArticle(ctx context.Context, u ArticleUpdate) (Article, error)

	// ListArticles mengembalikan satu halaman artikel, terbaru lebih dulu (created_at DESC, id DESC).
	//
	// Aturan keyword: tiap kata boleh cocok lewat konfigurasi bahasa mana pun dan semua kata harus terpenuhi (AND).
	// Kata yang tidak menghasilkan lexeme (emoji, tanda baca, kata terlalu panjang) diabaikan; jika semua kata
	// diabaikan, hasilnya kosong. Lihat docs/search-limits.md.
	ListArticles(ctx context.Context, c ListCriteria) (Page, error)
}
