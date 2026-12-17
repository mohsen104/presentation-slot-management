// Package httpx provides feature-independent HTTP binding helpers.
package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
)

// BindJSON accepts one JSON object and rejects unknown fields and trailing data.
func BindJSON(c *gin.Context, dst any) error {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	var object json.RawMessage
	if err := dec.Decode(&object); err != nil {
		return bindError(err)
	}
	if !utf8.Valid(object) {
		return apperrors.NewBadRequestError("request body must be valid UTF-8")
	}
	if len(object) == 0 || object[0] != '{' {
		return apperrors.NewBadRequestError("request body must be a JSON object")
	}
	// Use the strict decoder on the object too, after rejecting non-object input.
	strict := json.NewDecoder(bytes.NewReader(object))
	strict.DisallowUnknownFields()
	if err := strict.Decode(dst); err != nil {
		return bindError(err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		if err != nil {
			return bindError(err)
		}
		return apperrors.NewBadRequestError("request body must contain one JSON object")
	}
	return nil
}
func bindError(err error) error {
	var sizeErr *http.MaxBytesError
	if errors.As(err, &sizeErr) {
		return &apperrors.AppError{Type: apperrors.TypePayloadTooLarge, Message: "request body too large"}
	}
	return apperrors.NewBadRequestError("invalid request body")
}
