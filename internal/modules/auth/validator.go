package auth

import "github.com/yourorg/presentation-slot-management/pkg/validator"

// ValidateRegisterRequest validates a RegisterRequest.
func ValidateRegisterRequest(req RegisterRequest) error {
	return validator.Struct(req)
}

// ValidateLoginRequest validates a LoginRequest.
func ValidateLoginRequest(req LoginRequest) error {
	return validator.Struct(req)
}

// ValidateRefreshRequest validates a RefreshRequest.
func ValidateRefreshRequest(req RefreshRequest) error {
	return validator.Struct(req)
}

// ValidateLogoutRequest validates a LogoutRequest.
func ValidateLogoutRequest(req LogoutRequest) error {
	return validator.Struct(req)
}
