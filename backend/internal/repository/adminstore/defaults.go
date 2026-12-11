package adminstore

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills/defaults"
)

var _ defaults.Store = (*Store)(nil)
var _ defaults.SeedTx = (*Store)(nil)
var _ defaults.SeedTransactionPort = (*Store)(nil)

func (s *Store) Skill(id string) (*model.Skill, error) {
	v, err := s.Repository.Skill(id)
	return v, mapNotFound(err, defaults.ErrNotFound)
}

func (s *Store) SkillVersion(id string) (*model.SkillVersion, error) {
	v, err := s.Repository.SkillVersion(id)
	return v, mapNotFound(err, defaults.ErrNotFound)
}

// WithSeedTx keeps the seed write set in one transaction while mapping its
// reads through the same domain errors as the root store.
func (s *Store) WithSeedTx(fn func(defaults.SeedTx) error) error {
	return s.Repository.Transaction(func(tx *repository.Repository) error { return fn(New(tx)) })
}
