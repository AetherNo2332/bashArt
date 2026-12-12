package channeladmin

// NormalizeAdminPage keeps the shared administration page bounds in one owner.
func NormalizeAdminPage(page, limit int) (int, int) {
	return normalizeAdminPage(page, limit)
}
