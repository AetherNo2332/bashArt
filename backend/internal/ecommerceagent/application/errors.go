package application

import (
	"errors"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/ecommerceagent"
)

// IsNotFound recognizes the ecommerce owners' record identities, including
// wrapped store errors. Persistence adapters retain the original cause and add
// these identities before returning errors to the application.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound) ||
		errors.Is(err, ecommerceagent.ErrCreativeNotFound) ||
		errors.Is(err, resource.ErrNotFound)
}
