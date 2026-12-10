package appearance

import "yingce/backend/internal/kernel"

// badRequest mirrors app.BadAuthRequest; both return the same *kernel.AppError
// so HTTP projection and errors.As keep working across the package boundary.
func badRequest(message string) *kernel.AppError {
	return kernel.BadAuthRequest(message)
}
