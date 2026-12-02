package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"article-be/internal/article"
)

// Kode galat tingkat atas (stabil, untuk klien).
const (
	codeValidationFailed = "validation_failed"
	codeInvalidJSON      = "invalid_json"
	codePayloadTooLarge  = "payload_too_large"
	codeUnsupportedMedia = "unsupported_media_type"
	codeAuthorNotFound   = "author_not_found"
	codeArticleNotFound  = "article_not_found"
	codeNotFound         = "not_found"
	codeMethodNotAllowed = "method_not_allowed"
	codeUnavailable      = "unavailable"
	codeInternal         = "internal_error"
	detailInvalidFormat  = "invalid_format"
	detailInvalidType    = "invalid_type"
	detailUnknownField   = "unknown_field"
	detailDuplicate      = "duplicate"
	detailInvalidCursor  = "invalid_cursor"
	detailNotFound       = "not_found"
	detailBadQueryString = "invalid_query_string"
)

// errorBody adalah amplop galat untuk semua respons non-2xx.
type errorBody struct {
	Error errorPayload `json:"error"`
}

type errorPayload struct {
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	Details   []fieldDetail `json:"details,omitempty"`
	RequestID string        `json:"request_id,omitempty"`
}

type fieldDetail struct {
	Field   string `json:"field,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// apiError adalah galat yang sudah dipetakan ke status HTTP.
type apiError struct {
	status  int
	code    string
	message string
	details []fieldDetail
}

func validationFailed(details ...fieldDetail) *apiError {
	return &apiError{status: http.StatusBadRequest, code: codeValidationFailed, message: "request is invalid", details: details}
}

func fieldProblem(field, code, message string) fieldDetail {
	return fieldDetail{Field: field, Code: code, Message: message}
}

// mapServiceError memetakan galat domain ke galat HTTP. Galat tak dikenal menjadi 500 tanpa membocorkan detail.
func mapServiceError(err error) *apiError {
	var ve *article.ValidationError
	switch {
	case errors.As(err, &ve):
		return validationFailed(fieldProblem(ve.Field, ve.Code, ve.Message))
	case errors.Is(err, article.ErrInvalidCursor):
		return validationFailed(fieldProblem("cursor", detailInvalidCursor, "cursor is invalid; start again from the first page"))
	case errors.Is(err, article.ErrAuthorNotFound):
		return &apiError{
			status: http.StatusUnprocessableEntity, code: codeAuthorNotFound, message: "author does not exist",
			details: []fieldDetail{fieldProblem("author_id", detailNotFound, "no author with this id")},
		}
	case errors.Is(err, article.ErrArticleNotFound):
		return &apiError{status: http.StatusNotFound, code: codeArticleNotFound, message: "article does not exist"}
	case errors.Is(err, context.DeadlineExceeded):
		return &apiError{status: http.StatusServiceUnavailable, code: codeUnavailable, message: "request timed out"}
	case errors.Is(err, context.Canceled):
		return &apiError{status: http.StatusServiceUnavailable, code: codeUnavailable, message: "request canceled"}
	default:
		return &apiError{status: http.StatusInternalServerError, code: codeInternal, message: "internal error"}
	}
}

// classifyDecodeError memetakan galat decoding JSON ke galat HTTP.
func classifyDecodeError(err error) *apiError {
	var (
		tooLarge *http.MaxBytesError
		typeErr  *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &tooLarge):
		return &apiError{status: http.StatusRequestEntityTooLarge, code: codePayloadTooLarge, message: "request body is too large"}
	case errors.As(err, &typeErr):
		return validationFailed(fieldProblem(typeErr.Field, detailInvalidType, "has the wrong JSON type"))
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		name := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return validationFailed(fieldProblem(name, detailUnknownField, "unknown field"))
	default:
		return &apiError{status: http.StatusBadRequest, code: codeInvalidJSON, message: "request body is not valid JSON"}
	}
}

func (h *handler) writeError(w http.ResponseWriter, r *http.Request, e *apiError) {
	if e.status >= 500 {
		h.log.ErrorContext(r.Context(), "permintaan gagal", slog.Int("status", e.status), slog.String("code", e.code))
	}
	h.writeJSON(w, r, e.status, errorBody{Error: errorPayload{
		Code: e.code, Message: e.message, Details: e.details, RequestID: requestIDFrom(r.Context()),
	}})
}
