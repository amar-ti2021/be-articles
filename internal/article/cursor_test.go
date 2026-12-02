package article_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"article-be/internal/article"
)

func TestCursorRoundTripKeepsMicrosecondPrecision(t *testing.T) {
	id := uuid.MustParse("01890a5d-ac96-774b-bcce-b302099a8057")
	// Nanodetik di bawah mikrodetik harus hilang: itu presisi timestamptz Postgres.
	in := article.Cursor{CreatedAt: time.Date(2026, 12, 2, 10, 30, 15, 123456789, time.UTC), ID: id}

	got, err := article.ParseCursor(in.String())
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 2, 10, 30, 15, 123456000, time.UTC)
	if !got.CreatedAt.Equal(want) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, want)
	}
	if got.ID != id {
		t.Errorf("ID = %v, want %v", got.ID, id)
	}
}

func TestParseCursorRejectsBadTokens(t *testing.T) {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	const id = "01890a5d-ac96-774b-bcce-b302099a8057"

	tests := []struct{ name, token string }{
		{"kosong", ""},
		{"bukan base64", "%%%"},
		{"terlalu panjang", strings.Repeat("a", 201)},
		{"versi lain", enc("v2.1700000000000000." + id)},
		{"kurang bagian", enc("v1.1700000000000000")},
		{"kelebihan bagian", enc("v1.1700000000000000." + id + ".x")},
		{"waktu bukan angka", enc("v1.abc." + id)},
		{"uuid rusak", enc("v1.1700000000000000.bukan-uuid")},
		{"uuid huruf besar (bukan bentuk kanonik)", enc("v1.1700000000000000." + strings.ToUpper(id))},
		{"uuid tanpa tanda hubung", enc("v1.1700000000000000." + strings.ReplaceAll(id, "-", ""))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := article.ParseCursor(tc.token); !errors.Is(err, article.ErrInvalidCursor) {
				t.Errorf("err = %v, want ErrInvalidCursor", err)
			}
		})
	}
}
