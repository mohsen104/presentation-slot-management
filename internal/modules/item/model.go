// Package item provides an independent CRUD example for new features.
package item

import "github.com/yourorg/presentation-slot-management/internal/platform/utils"

// Item is the example domain entity.
type Item struct {
	utils.BaseModel
	Name        string
	Description string
	Active      bool
}
