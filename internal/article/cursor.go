package article

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const maxCursorTokenLen = 200

// Cursor adalah posisi keyset: artikel terakhir pada halaman sebelumnya.
//
// CreatedAt dikodekan sebagai mikrodetik karena itu presisi timestamptz Postgres. Presisi lebih halus
// (nanodetik Go) akan membuat perbandingan keyset meleset.
type Cursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// String mengodekan cursor menjadi token buram (base64url) yang aman dipakai di URL.
// Token tidak ditandatangani: ia hanya memuat posisi, bukan rahasia.
func (c Cursor) String() string {
	raw := fmt.Sprintf("v1.%d.%s", c.CreatedAt.UnixMicro(), c.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// ParseCursor membaca token hasil Cursor.String. Token apa pun yang tidak sesuai menghasilkan ErrInvalidCursor.
func ParseCursor(token string) (Cursor, error) {
	if token == "" || len(token) > maxCursorTokenLen {
		return Cursor{}, ErrInvalidCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return Cursor{}, ErrInvalidCursor
	}
	parts := strings.Split(string(raw), ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return Cursor{}, ErrInvalidCursor
	}
	micro, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return Cursor{}, ErrInvalidCursor
	}
	id, err := uuid.Parse(parts[2])
	if err != nil || id.String() != parts[2] { // hanya bentuk kanonik huruf kecil
		return Cursor{}, ErrInvalidCursor
	}
	return Cursor{CreatedAt: time.UnixMicro(micro).UTC(), ID: id}, nil
}
