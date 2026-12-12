package durablejob

import "gorm.io/gorm"

func (s *Store) applyClaimLock(query *gorm.DB) *gorm.DB {
	if s.dialect == "postgres" {
		return postgresClaimLock(query)
	}
	return query
}
