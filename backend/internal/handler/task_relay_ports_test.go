package handler

import "yingce/backend/internal/service"

// These assignments keep existing service-backed fixtures honest without
// widening the production handler contracts to the concrete service.
var (
	_ TaskMediaPort          = (*service.Service)(nil)
	_ CustomRelayMessagePort = (*service.Service)(nil)
)
