package durablejob

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func postgresClaimLock(query *gorm.DB) *gorm.DB {
	return query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
}
