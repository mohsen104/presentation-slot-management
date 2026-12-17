package item

import (
	"time"

	"github.com/yourorg/presentation-slot-management/pkg/pagination"
)

// CreateRequest is the creation payload; active defaults to true.
type CreateRequest struct {
	Name        string `json:"name" validate:"required,min=1,max=100" example:"Sample item"`
	Description string `json:"description" validate:"max=2000" example:"Example resource"`
	Active      *bool  `json:"active,omitempty"`
} // @name CreateItemRequest

// UpdateRequest supports partial updates; false and empty description are valid.
// Omitted/null fields remain unchanged. An empty effective patch is rejected.
type UpdateRequest struct {
	Name        *string `json:"name,omitempty" validate:"omitempty,min=1,max=100"`
	Description *string `json:"description,omitempty" validate:"omitempty,max=2000"`
	Active      *bool   `json:"active,omitempty"`
} // @name UpdateItemRequest

// ListRequest includes common paging/search/sorting and the optional active filter.
type ListRequest struct {
	pagination.Request
	Active *bool `form:"active"`
} // @name ListItemsRequest

// Response exposes the public fields of an item.
type Response struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Active      bool      `json:"active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
} // @name ItemResponse

// ListResponse is the paginated response.
type ListResponse struct {
	Items []Response      `json:"items"`
	Meta  pagination.Meta `json:"meta"`
} // @name ItemListResponse

// ToResponse converts the domain entity to a public DTO.
func ToResponse(i Item) Response {
	return Response{ID: i.ID.String(), Name: i.Name, Description: i.Description, Active: i.Active, CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt}
}
