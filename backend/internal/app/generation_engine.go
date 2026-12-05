package app

import (
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// GenerationEngine 是组合根持有的 generation 域入口；插件注册表在构造期注入，
// 没有插件运行时由 Engine 使用官方回退表。
func (s *Service) GenerationEngine() *generation.Engine {
	if s == nil {
		return nil
	}
	s.generationOnce.Do(func() {
		var registry *protocol.Registry
		if s.pluginRuntime != nil {
			registry = s.pluginRuntime.registrySnapshot()
		}
		s.generationEngine = generation.NewEngine(generation.Deps{Registry: registry})
	})
	return s.generationEngine
}
