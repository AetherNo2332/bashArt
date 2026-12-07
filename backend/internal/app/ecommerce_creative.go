package app

import "yingce/backend/internal/ecommercecatalog"

// Creative options are persisted with the same draft snapshot consumed by
// planning; the DTO and its value contract are owned by ecommercecatalog.
type EcommerceCreativeOptions = ecommercecatalog.CreativeOptions

func validateEcommerceCreativeOptions(options *EcommerceCreativeOptions) error {
	if err := ecommercecatalog.ValidateCreativeOptions(options); err != nil {
		return BadAuthRequest(err.Error())
	}
	return nil
}
