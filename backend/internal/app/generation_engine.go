package app

import (
	"yingce/backend/internal/generation"
)

// GenerationEngine 统一公开入口与内部执行使用的实例，并保留插件注册表的动态快照。
func (s *Service) GenerationEngine() *generation.Engine {
	if s == nil {
		return nil
	}
	s.generationOnce.Do(func() {
		s.generation = newGenerationEngine(s)
	})
	return s.generation
}
