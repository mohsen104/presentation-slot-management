package item

import "errors"

// Repository error sentinels keep driver details out of the service layer.
var (
	ErrNotFound   = errors.New("item not found")
	ErrNameExists = errors.New("item name already exists")
)
