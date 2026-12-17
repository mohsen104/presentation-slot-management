// Package pagination provides reusable, generic pagination, filtering,
// and sorting utilities shared by all list endpoints.
package pagination

import (
	"math"
	"strings"
)

// Default pagination values.
const (
	DefaultPage  = 1
	DefaultLimit = 20
	MaxLimit     = 100
	MaxOffset    = 2147483647

	SortAsc  = "asc"
	SortDesc = "desc"
)

// Request represents the common pagination, search, and sort parameters
// accepted by list endpoints. Feature-specific filters should be composed
// alongside this struct in each feature's own query DTO.
type Request struct {
	Page    int    `form:"page"`
	Limit   int    `form:"limit"`
	Search  string `form:"search"`
	SortBy  string `form:"sort_by"`
	SortDir string `form:"sort_dir"`
}

// Normalize applies defaults and bounds so callers never need to
// special-case zero values, negative numbers, or oversized limits.
func (r *Request) Normalize() {
	if r.Page <= 0 {
		r.Page = DefaultPage
	}
	if r.Limit <= 0 {
		r.Limit = DefaultLimit
	}
	if r.Limit > MaxLimit {
		r.Limit = MaxLimit
	}

	if maxPage := MaxOffset/r.Limit + 1; r.Page > maxPage {
		r.Page = maxPage
	}
	r.Search = strings.TrimSpace(r.Search)
	dir := strings.ToLower(strings.TrimSpace(r.SortDir))
	if dir != SortAsc && dir != SortDesc {
		dir = SortDesc
	}
	r.SortDir = dir
}

// Offset returns the SQL OFFSET value for the current page.
func (r Request) Offset() int {
	return (r.Page - 1) * r.Limit
}

// Meta describes pagination metadata returned alongside a list of results.
type Meta struct {
	Page        int   `json:"page"`
	Limit       int   `json:"limit"`
	Total       int64 `json:"total"`
	TotalPages  int   `json:"total_pages"`
	HasNext     bool  `json:"has_next"`
	HasPrevious bool  `json:"has_previous"`
}

// NewMeta builds pagination Meta from the request and the total row count.
func NewMeta(req Request, total int64) Meta {
	totalPages := 0
	if req.Limit > 0 {
		totalPages = int(math.Ceil(float64(total) / float64(req.Limit)))
	}

	return Meta{
		Page:        req.Page,
		Limit:       req.Limit,
		Total:       total,
		TotalPages:  totalPages,
		HasNext:     req.Page < totalPages,
		HasPrevious: req.Page > 1,
	}
}

// Result wraps a page of items together with their pagination metadata.
type Result[T any] struct {
	Items []T  `json:"items"`
	Meta  Meta `json:"meta"`
}

// NewResult builds a Result from items, the request, and the total count.
func NewResult[T any](items []T, req Request, total int64) Result[T] {
	if items == nil {
		items = []T{}
	}
	return Result[T]{
		Items: items,
		Meta:  NewMeta(req, total),
	}
}

// AllowedSortColumn validates that the requested sort column is within an
// allow-list, preventing SQL injection via dynamic ORDER BY clauses and
// guarding against sorting on unintended columns.
func AllowedSortColumn(column string, allowed []string, fallback string) string {
	for _, a := range allowed {
		if a == column {
			return column
		}
	}
	return fallback
}
