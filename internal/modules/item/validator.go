package item

import (
	"strings"

	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

// normalizeCreate applies the same normalization to HTTP and internal callers.
func normalizeCreate(req *CreateRequest) error {
	req.Name = strings.TrimSpace(req.Name)
	return validator.Struct(req)
}

func normalizeUpdate(req *UpdateRequest) error {
	if req.Name == nil && req.Description == nil && req.Active == nil {
		return apperrors.NewValidationError("at least one field is required")
	}
	if req.Name != nil {
		value := strings.TrimSpace(*req.Name)
		req.Name = &value
	}
	return validator.Struct(req)
}
