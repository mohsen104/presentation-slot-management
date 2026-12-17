package file

import (
	"time"

	"github.com/yourorg/presentation-slot-management/pkg/pagination"
)

// Response is the public metadata of one owned file.
type Response struct {
	ID           string    `json:"id"`
	OriginalName string    `json:"original_name"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	SizeBytes    int64     `json:"size_bytes"`
	DetectedMIME string    `json:"detected_mime"`
	SHA256       string    `json:"sha256"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
} // @name FileResponse

// UpdateRequest changes display metadata without replacing object contents.
type UpdateRequest struct {
	Name        *string `json:"name,omitempty" validate:"omitempty,min=1,max=255"`
	Description *string `json:"description,omitempty" validate:"omitempty,max=2000"`
} // @name UpdateFileRequest

// ListRequest includes pagination, search and exact MIME/status filters.
type ListRequest struct {
	pagination.Request
	MIME   string `form:"mime"`
	Status string `form:"status"`
} // @name ListFilesRequest

// ListResponse is a page of file metadata.
type ListResponse struct {
	Items []Response      `json:"items"`
	Meta  pagination.Meta `json:"meta"`
} // @name FileListResponse

// UsageResponse includes pending/deleting reservations until cleanup finishes.
type UsageResponse struct {
	UsedBytes      int64 `json:"used_bytes"`
	QuotaBytes     int64 `json:"quota_bytes"`
	AvailableBytes int64 `json:"available_bytes"`
	MaxFileBytes   int64 `json:"max_file_bytes"`
} // @name FileUsageResponse

// ToResponse deliberately omits owner IDs and object keys.
func ToResponse(f File) Response {
	return Response{ID: f.ID.String(), OriginalName: f.OriginalName, Name: f.Name, Description: f.Description, SizeBytes: f.SizeBytes, DetectedMIME: f.DetectedMIME, SHA256: f.SHA256, Status: f.Status, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt}
}
