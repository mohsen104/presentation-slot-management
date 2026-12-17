package file

import (
	"fmt"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

func cleanName(raw string) (string, error) {
	raw = strings.ReplaceAll(raw, "\\", "/")
	name := strings.TrimSpace(path.Base(raw))
	if name == "." || name == "/" || name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 255 {
		return "", apperrors.NewValidationError("invalid file name")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", apperrors.NewValidationError("invalid file name")
		}
	}
	return name, nil
}
func validateUpload(name, description string, data []byte, maxBytes int64, allowed []string) (string, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return "", "", err
	}
	if len(data) == 0 {
		return "", "", apperrors.NewValidationError("empty files are not allowed")
	}
	if int64(len(data)) > maxBytes {
		return "", "", &apperrors.AppError{Type: apperrors.TypePayloadTooLarge, Message: "file exceeds maximum size"}
	}
	if strings.ContainsRune(description, 0) || !utf8.ValidString(description) || utf8.RuneCountInString(description) > 2000 {
		return "", "", apperrors.NewValidationError("description must be at most 2000 characters")
	}
	detected := strings.Split(http.DetectContentType(data), ";")[0]
	for _, mime := range allowed {
		if detected == mime {
			return name, detected, nil
		}
	}
	return "", "", apperrors.NewValidationError(fmt.Sprintf("file content type %s is not allowed", detected))
}
func validateUpdate(req *UpdateRequest) error {
	if req.Name == nil && req.Description == nil {
		return apperrors.NewValidationError("at least one field is required")
	}
	if req.Name != nil {
		name, err := cleanName(*req.Name)
		if err != nil {
			return err
		}
		req.Name = &name
	}
	if req.Description != nil && strings.ContainsRune(*req.Description, 0) {
		return apperrors.NewValidationError("invalid description")
	}
	return validator.Struct(req)
}
