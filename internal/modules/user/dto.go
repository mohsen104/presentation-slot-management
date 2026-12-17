package user

import (
	"time"

	"github.com/yourorg/presentation-slot-management/pkg/pagination"
)

// CreateUserRequest is the payload for POST /users.
type CreateUserRequest struct {
	Password string `json:"password" validate:"required,min=12,max=128"`
	Name     string `json:"name" validate:"required,min=1,max=100" example:"Mohsen"`
	Email    string `json:"email" validate:"required,email,max=254" example:"mohsen@example.com"`
} // @name CreateUserRequest

// UpdateUserRequest is the payload for PATCH /users/:id.
type UpdateUserRequest struct {
	Name  *string `json:"name,omitempty" validate:"omitempty,min=1,max=100" example:"Mohsen"`
	Email *string `json:"email,omitempty" validate:"omitempty,email,max=254" example:"mohsen@example.com"`
} // @name UpdateUserRequest

// ListUsersRequest contains query parameters for GET /users.
type ListUsersRequest struct {
	pagination.Request
} // @name ListUsersRequest

// UserResponse is the public representation of a user.
type UserResponse struct {
	ID        string    `json:"id" example:"1"`
	Name      string    `json:"name" example:"Mohsen"`
	Email     string    `json:"email" example:"mohsen@example.com"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
} // @name UserResponse

// ToUserResponse converts a domain User into an API response.
func ToUserResponse(u User) UserResponse {
	return UserResponse{
		ID:        u.ID.String(),
		Name:      u.Name,
		Email:     u.Email,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}

// ToUserResponseList converts a slice of users into API responses.
func ToUserResponseList(users []User) []UserResponse {
	result := make([]UserResponse, 0, len(users))
	for _, u := range users {
		result = append(result, ToUserResponse(u))
	}
	return result
}

// UserListResponse is the response payload for GET /users.
type UserListResponse struct {
	Items []UserResponse  `json:"items"`
	Meta  pagination.Meta `json:"meta"`
} // @name UserListResponse
