package app

// cloudAgentToolService 取本轮已注入的服务。预执行与主运行共用同一份注入，
// 因此这里没有第二套服务查找逻辑。
func cloudAgentToolService(services []*Service) *Service {
	if len(services) == 0 {
		return nil
	}
	return services[0]
}
