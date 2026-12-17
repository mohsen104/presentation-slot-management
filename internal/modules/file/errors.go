package file

import (
	"errors"

	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
)

// Persistence boundary sentinels.
var (
	ErrNotFound = errors.New("file not found")
	ErrQuota    = errors.New("storage quota exceeded")
)

func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return apperrors.NewNotFoundError("file not found")
	case errors.Is(err, ErrQuota):
		return apperrors.NewConflictError("storage quota exceeded")
	default:
		return apperrors.NewInternalError(err)
	}
}
