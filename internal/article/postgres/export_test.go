package postgres

// WithTrace mengisi hook jalur eksekusi ListArticles. Hanya tersedia untuk test.
func WithTrace(fn func(path string)) Option { return func(s *Store) { s.trace = fn } }

// Nama jalur, diekspor untuk test.
const (
	PathNewest          = pathNewest
	PathAuthor          = pathAuthor
	PathWindow          = pathWindow
	PathWindowExhausted = pathWindowExhausted
	PathGIN             = pathGIN
)
