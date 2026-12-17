package auth

import (
	"time"
)

// RegisterRequest is the payload for POST /auth/register.
type RegisterRequest struct {
	Name     string `json:"name" validate:"required,min=1,max=100" example:"John Doe"`
	Email    string `json:"email" validate:"required,email,max=254" example:"user@example.com"`
	Password string `json:"password" validate:"required,min=12,max=128" example:"SecurePassword123!"`
} // @name RegisterRequest

// LoginRequest is the payload for POST /auth/login.
type LoginRequest struct {
	Email    string `json:"email" validate:"required,email,max=254" example:"user@example.com"`
	Password string `json:"password" validate:"required,min=1,max=128" example:"SecurePassword123!"`
} // @name LoginRequest

// RefreshRequest is the payload for POST /auth/refresh.
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required,min=32,max=256"`
} // @name RefreshRequest

// LogoutRequest is the payload for POST /auth/logout.
type LogoutRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required,min=32,max=256"`
} // @name LogoutRequest

// TokenPair is the access and refresh token pair returned by login and
// refresh. Raw tokens appear here exactly once and are never logged.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type" example:"Bearer"`
	ExpiresIn    int64  `json:"expires_in" example:"600"`
} // @name TokenPair

// AuthUser is the authenticated user summary embedded in login responses.
type AuthUser struct {
	ID    string `json:"id"`
	Name  string `json:"name" example:"John Doe"`
	Email string `json:"email" example:"user@example.com"`
} // @name AuthUser

// LoginResponse is the response payload for POST /auth/login.
type LoginResponse struct {
	TokenPair
	User AuthUser `json:"user"`
} // @name LoginResponse

// RefreshResponse is the response payload for POST /auth/refresh.
type RefreshResponse struct {
	TokenPair
} // @name RefreshResponse

// RegisterResponse is the response payload for POST /auth/register.
type RegisterResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name" example:"John Doe"`
	Email     string    `json:"email" example:"user@example.com"`
	CreatedAt time.Time `json:"created_at"`
} // @name RegisterResponse

// ProfileResponse is the response payload for GET /me. It never contains
// password hashes or any other credential material.
type ProfileResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name" example:"John Doe"`
	Email     string    `json:"email" example:"user@example.com"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
} // @name ProfileResponse

// LogoutAllResponse is the response payload for POST /auth/logout-all.
type LogoutAllResponse struct {
	RevokedSessions int64 `json:"revoked_sessions" example:"3"`
} // @name LogoutAllResponse
