// Package validator wraps go-playground/validator to produce clean,
// client-safe validation error messages that never leak internal field
// or struct implementation details.
package validator

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/go-playground/validator/v10"

	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
)

// validate is the shared, immutable validator instance initialized once at
// package load. It is stateless and safe for concurrent use, so there is
// no lazy mutation or sync.Once plumbing — just a plain immutable value.
var validate = validator.New(validator.WithRequiredStructEnabled())

// Struct validates the given struct using its `validate` tags and returns a
// *apperrors.AppError of type Validation with clean, human-readable field
// messages. It returns nil if validation succeeds.
// Text validates strings before they reach PostgreSQL text columns.
func Text(values ...string) error {
	for _, value := range values {
		if strings.ContainsRune(value, 0) || !utf8.ValidString(value) {
			return apperrors.NewValidationError("text must be valid UTF-8 without NUL characters")
		}
	}
	return nil
}
func validateText(v reflect.Value) error {
	if !v.IsValid() {
		return nil
	}
	if v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		return validateText(v.Elem())
	}
	switch v.Kind() {
	case reflect.String:
		return Text(v.String())
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if err := validateText(v.Field(i)); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := validateText(v.Index(i)); err != nil {
				return err
			}
		}
	}
	return nil
}
func Struct(s interface{}) error {
	if err := validateText(reflect.ValueOf(s)); err != nil {
		return err
	}
	if err := validate.Struct(s); err != nil {
		var invalidErr *validator.InvalidValidationError
		if errors.As(err, &invalidErr) {
			return apperrors.NewInternalError(err)
		}

		var validationErrs validator.ValidationErrors
		if errors.As(err, &validationErrs) {
			return apperrors.NewValidationError("validation failed", formatErrors(validationErrs)...)
		}

		return apperrors.NewInternalError(err)
	}

	return nil
}

func formatErrors(errs validator.ValidationErrors) []string {
	messages := make([]string, 0, len(errs))
	for _, fe := range errs {
		messages = append(messages, formatFieldError(fe))
	}
	return messages
}

func formatFieldError(fe validator.FieldError) string {
	field := strings.ToLower(fe.Field())

	switch fe.Tag() {
	case "required":
		return fmt.Sprintf("%s is required", field)
	case "email":
		return fmt.Sprintf("%s must be a valid email address", field)
	case "min":
		return fmt.Sprintf("%s must be at least %s characters/value", field, fe.Param())
	case "max":
		return fmt.Sprintf("%s must be at most %s characters/value", field, fe.Param())
	case "len":
		return fmt.Sprintf("%s must have length %s", field, fe.Param())
	case "gte":
		return fmt.Sprintf("%s must be greater than or equal to %s", field, fe.Param())
	case "lte":
		return fmt.Sprintf("%s must be less than or equal to %s", field, fe.Param())
	case "oneof":
		return fmt.Sprintf("%s must be one of [%s]", field, fe.Param())
	case "uuid", "uuid4":
		return fmt.Sprintf("%s must be a valid UUID", field)
	default:
		return fmt.Sprintf("%s is invalid", field)
	}
}
