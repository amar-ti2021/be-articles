package article

import (
	"errors"
	"fmt"
)

var (
	// ErrAuthorNotFound: author_id pada artikel baru tidak ada.
	ErrAuthorNotFound = errors.New("author not found")
	// ErrArticleNotFound: artikel yang akan diedit tidak ada.
	ErrArticleNotFound = errors.New("article not found")
	// ErrInvalidCursor: token cursor rusak atau bukan buatan layanan ini.
	ErrInvalidCursor = errors.New("invalid cursor")
)

// Kode ValidationError (stabil, untuk klien).
const (
	CodeRequired          = "required"
	CodeTooLong           = "too_long"
	CodeInvalidCharacters = "invalid_characters"
	CodeOutOfRange        = "out_of_range"
)

// ValidationError menyatakan satu field masukan tidak valid.
type ValidationError struct {
	Field   string
	Code    string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Message)
}
